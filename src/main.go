// SPDX-License-Identifier: GPL-2.0-or-later

// iface-eul32: an openccu-lite addon that brings EnOcean devices into the system over a gateway that speaks ESP3, such as the EUL32.
package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

const version = "0.1.0-beta.4"

// iface-eul32 [settings directory [directory of what may be lost [directory in memory]]]
func main() {
	port := os.Getenv("EUL32_PORT")
	if port == "" {
		port = "31323"
	}
	if os.Getenv("GATEWAY_INTERFACE") != "" { // the settings page, called by the system's web server
		if err := servePage("http://127.0.0.1:" + port + "/"); err != nil {
			log.Fatal(err)
		}
		return
	}
	log.SetOutput(io.MultiWriter(os.Stderr, &logTail))
	dir := "."
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	state := dir
	if len(os.Args) > 2 {
		state = os.Args[2]
		if err := prepareState(state); err != nil {
			log.Printf("the last readings will not be kept: %v", err)
		}
	}
	memory := ""
	if len(os.Args) > 3 {
		memory = os.Args[3]
	}
	h, err := newHub(dir, state, memory, systemClock{})
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		log.Fatal(err)
	}
	if memory != "" {
		h.crash = watchCrashes(memory)
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT) // before anything runs that has to be ended properly
	reconfigure := make(chan string, 1)
	h.reconfigure = reconfigure
	h.connecting = h.config.Endpoint != ""
	if h.connecting {
		h.transportState = "connecting"
	}
	log.Printf("iface-eul32 %s: %s on %s, %d devices, endpoint %q", version, ifaceName, listener.Addr(), len(h.devices), h.config.Endpoint)

	radio, stopRadio := context.WithCancel(context.Background())
	rest, stopRest := context.WithCancel(context.Background())
	var radioDone, restDone sync.WaitGroup
	radioDone.Go(func() { superviseTransport(radio, h, reconfigure) })
	restDone.Go(func() { h.tellSystem(rest) })
	restDone.Go(func() { h.alive(rest) })
	h.watch()
	h.mu.Lock()
	if h.crash != nil {
		h.trouble("", "the addon has crashed")
	}
	for _, d := range h.devices { // before anybody can give one another name
		h.name(d)
	}
	h.mu.Unlock()
	server := &http.Server{Handler: serve(h.handle), ReadHeaderTimeout: 5 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	h.restoreClients()

	code := 0
	select {
	case sig := <-signals:
		log.Printf("received %s", sig)
	case err := <-failed:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP server: %v", err)
			code = 1
		}
	}
	h.liftAll(2 * time.Second)
	// first what brings something new, then the last write
	stopRadio()
	radioDone.Wait()
	h.outbox.close() // whoever waits for the gateway gets an answer
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	stopRest()
	restDone.Wait()
	h.close()
	os.Exit(code)
}
