// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	portPath = regexp.MustCompile(`^/dev/[A-Za-z0-9._:/-]*[A-Za-z0-9]$`)
	hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?$`)
)

// checkEndpoint says whether this is something the addon may open: a device, or a host with a port. "" is no gateway at all.
func checkEndpoint(endpoint string) error {
	if endpoint == "" {
		return nil
	}
	if address, ok := strings.CutPrefix(endpoint, "tcp://"); ok {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return errors.New("a TCP address needs a host and a port, like tcp://192.168.1.20:2329")
		}
		if net.ParseIP(host) == nil && !hostName.MatchString(host) {
			return errors.New("this is not the name or the address of a host")
		}
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return errors.New("the port must be a number from 1 to 65535")
		}
		return nil
	}
	if !portPath.MatchString(endpoint) || filepath.Clean(endpoint) != endpoint {
		return errors.New("this is neither a serial port (/dev/...) nor a TCP address (tcp://host:port)")
	}
	return nil
}

func ioctl(fd, request, arg uintptr) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, request, arg); errno != 0 {
		return errno
	}
	return nil
}

// openSerial opens the line to the gateway: 57600 baud, 8N1, nobody else on it.
func openSerial(path string) (io.ReadWriteCloser, error) {
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	c, err := f.SyscallConn() // not f.Fd(): reads would block, and Close could not end them
	if err == nil {
		var e error
		err = c.Control(func(fd uintptr) {
			t := syscall.Termios{Cflag: syscall.CS8 | syscall.CREAD | syscall.CLOCAL | syscall.B57600, Ispeed: syscall.B57600, Ospeed: syscall.B57600}
			t.Cc[syscall.VMIN] = 1
			if e = ioctl(fd, syscall.TIOCEXCL, 0); e == nil {
				if e = ioctl(fd, syscall.TCSETS, uintptr(unsafe.Pointer(&t))); e == nil {
					e = ioctl(fd, 0x540B, 2) // TCFLSH: what lies there is old
				}
			}
		})
		if err == nil {
			err = e
		}
	}
	if err != nil {
		f.Close()
		return nil, &os.PathError{Op: "serial setup of", Path: path, Err: err}
	}
	return f, nil
}

// reason says in a few words why the gateway is not there. The endpoint itself stands beside it.
func reason(err error) string {
	var errno syscall.Errno
	var timeout net.Error
	switch {
	case errors.As(err, &errno):
		return errno.Error()
	case errors.As(err, &timeout) && timeout.Timeout():
		return "no answer"
	}
	return err.Error()
}

func openEndpoint(ctx context.Context, endpoint string) (io.ReadWriteCloser, error) {
	if err := checkEndpoint(endpoint); err != nil {
		return nil, err
	}
	if address, ok := strings.CutPrefix(endpoint, "tcp://"); ok {
		d := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		return d.DialContext(ctx, "tcp", address)
	}
	return openSerial(endpoint)
}

// runTransport keeps a conversation with the gateway at the endpoint until ctx ends. It opens nothing else.
func (h *hub) runTransport(ctx context.Context, endpoint string, frames chan<- Packet, status func(bool, string)) {
	for ctx.Err() == nil {
		line, err := openEndpoint(ctx, endpoint)
		if err == nil {
			err = h.converse(ctx, line, frames, status)
		}
		if ctx.Err() == nil {
			status(false, reason(err))
		}
		select {
		case <-ctx.Done():
		case <-time.After(openPause):
		}
	}
}

// A packet may take so long. The longest one is on a serial line for 0.2 s; a network that loses something sends it again after
// 0.2 s, 0.4 s and so on. What is not complete by then never will be: a byte got lost, or it was noise that looked like the head
// of a packet. Waiting for the rest would hold back the telegrams that follow, which are complete.
var (
	longestPacket  = time.Second
	longestOverNet = 3 * time.Second
)

const lastLook = 20 * time.Millisecond

// arrived says when the bytes from a place in the stream on came.
type arrived struct {
	from int
	at   time.Time
}

// read hands on what comes over the line, packet by packet, until the line ends. held says until when it waits for the rest of
// one that is not complete, and all that follows waits with it.
func read(line io.Reader, held *atomic.Pointer[time.Time], each func(Packet)) error {
	var parser Parser
	var came []arrived
	// began is when the packet began that is not complete: each one has its own time, also those behind it that are noise
	began := func() time.Time {
		for len(came) > 1 && came[1].from <= parser.done {
			came = came[1:]
		}
		return came[0].at
	}
	limit, limited := line.(interface{ SetReadDeadline(time.Time) error })
	longest := longestPacket
	if _, ok := line.(net.Conn); ok {
		longest = longestOverNet
	}
	buf := make([]byte, 4096)
	for {
		last := false
		if limited {
			var until time.Time // none: the next telegram may take its time
			held.Store(nil)
			if parser.Waiting() {
				until = began().Add(longest)
				if last = time.Until(until) < lastLook; last { // handing on the packets before took long, and the rest may lie there
					until = time.Now().Add(lastLook)
				}
				held.Store(&until)
			}
			if err := limit.SetReadDeadline(until); err != nil {
				log.Printf("gateway: noise on the line can hold telegrams back: %v", err)
				limited = false
			}
		}
		n, err := line.Read(buf)
		done := parser.done
		if came = append(came, arrived{done + len(parser.buf), time.Now()}); !parser.Waiting() {
			came = came[len(came)-1:]
		}
		packets := parser.Feed(buf[:n])
		if errors.Is(err, os.ErrDeadlineExceeded) || last && err == nil && parser.done == done {
			for err = nil; parser.Waiting() && time.Since(began()) >= longest; {
				packets = append(packets, parser.Skip()...)
			}
		}
		for _, pkt := range packets {
			each(pkt)
		}
		if err == io.EOF {
			return errors.New("the gateway closed the connection")
		}
		if err != nil {
			return err
		}
	}
}
