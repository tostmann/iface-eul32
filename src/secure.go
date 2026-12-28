// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Devices that encrypt. Each telegram is encrypted with a key of the device's own and a counter that goes up with every telegram, and
// signed with both: nobody else can read it, change it, or send it once more. The addon does that itself and not the radio module: it
// has to work over the network, and with another stick.

const (
	rorgSecure   = 0x30 // it does not say what kind of telegram is in it: a rocker's
	rorgSecureR  = 0x31 // it does
	rorgOpened   = 0x32 // a radio module has decrypted it. But it gives the same to one that came so through the air: never believe it
	rorgChained  = 0x33 // … one that is too long for a single telegram
	rorgSecretTI = 0x35 // the device tells its key

	keySize       = 16
	counterWindow = 128                    // so far a device that does not send its counter may be ahead …
	searchWindow  = 4096                   // … and so far if two telegrams agree about it, see further
	chainTime     = 500 * time.Millisecond // between two telegrams that belong together: a module sends them one after the other
	mostChained   = 256                    // bytes: longer than any telegram there is
)

var (
	errSecureShort = errors.New("too short")
	errSecureOld   = errors.New("its counter has been used already")
	errSecureWrong = errors.New("the signature is wrong")
)

// level is the byte in which a device says how it encrypts and signs.
type level byte

// counter says how many bytes the counter has that both reckon with, how many of them stand in a telegram, and whether it may
// begin anew at 0.
func (l level) counter() (size, sent int, rolls bool) {
	switch l >> 5 {
	case 2:
		return 2, 0, true
	case 3:
		return 2, 2, true
	case 4:
		return 3, 0, true
	case 5:
		return 3, 3, false
	case 6:
		return 4, 3, false
	case 7:
		return 4, 4, false
	}
	return 0, 0, false
}

// signature is how many bytes of it stand in a telegram.
func (l level) signature() int { return [4]int{0, 3, 4, 0}[l>>3&3] }

// safe says whether that keeps anybody out: there have been devices without a counter, without a signature, or without a key.
func (l level) safe() bool {
	size, _, _ := l.counter()
	return size > 0 && l.signature() > 0 && l&7 == 3
}

// lock is what a device and the addon share for the telegrams of one of the two.
type lock struct {
	Key   secret `json:"key"`
	Level level  `json:"level"`
	Next  uint64 `json:"next"` // the least counter that has not been used
}

// secret is a key. Whoever prints it by mistake sees nothing of it.
type secret []byte

func (secret) Format(to fmt.State, _ rune) { fmt.Fprint(to, "a key") }

// parseKey reads a key as people copy it from a label: 32 hex digits, perhaps two more to check them: the CRC8 that
// ESP3 uses, too.
func parseKey(s string) (secret, error) {
	s = strings.TrimPrefix(strings.ToLower(strings.NewReplacer(" ", "", ":", "", "-", "").Replace(s)), "0x")
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != keySize && len(b) != keySize+1 {
		return nil, errors.New("a key has 32 hex digits")
	}
	if len(b) > keySize && crc8(b[:keySize]) != b[keySize] {
		return nil, errors.New("the last two digits do not fit the others, one of them is wrong")
	}
	return b[:keySize], nil
}

// box is a key made ready for use.
type box struct {
	cipher.Block
	full, short [aes.BlockSize]byte // what goes into the last part of what is signed, if that is full and if it is not
}

func (k secret) box() *box {
	c, err := aes.NewCipher(k)
	if err != nil {
		panic(err) // somebody has let in a key of another size
	}
	double := func(k [aes.BlockSize]byte) (out [aes.BlockSize]byte) {
		hi, lo := binary.BigEndian.Uint64(k[:]), binary.BigEndian.Uint64(k[8:])
		binary.BigEndian.PutUint64(out[:], hi<<1|lo>>63)
		binary.BigEndian.PutUint64(out[8:], lo<<1^hi>>63*0x87)
		return out
	}
	b := &box{Block: c}
	c.Encrypt(b.full[:], b.full[:])
	b.full = double(b.full)
	b.short = double(b.full)
	return b
}

// count is a counter as it is encrypted and signed.
func (l *lock) count(n uint64) []byte {
	size, _, _ := l.Level.counter()
	return binary.BigEndian.AppendUint64(nil, n)[8-size:]
}

// later says whether a counter is ahead of the one that is due. Of one that begins anew, half of all numbers are.
func (l *lock) later(n uint64) bool {
	size, _, rolls := l.Level.counter()
	if end := uint64(1) << (8 * size); rolls {
		ahead := (n - l.Next) % end
		return ahead > 0 && ahead < end/2
	}
	return n > l.Next
}

// finds says whether a telegram with this counter would be taken: then nobody has to be told how far the device is.
func (l *lock) finds(n uint64) bool {
	size, sent, rolls := l.Level.counter()
	switch {
	case rolls:
		return (n-l.Next)%(1<<(8*size)) < counterWindow
	case sent < size:
		return n >= l.Next && n-l.Next < 1<<(8*sent)
	}
	return n >= l.Next
}

// signed says whether a telegram with this counter has the right signature.
func (l *lock) signed(b *box, rorg byte, text []byte, n uint64, signature []byte) bool {
	return subtle.ConstantTimeCompare(b.sign(rorg, text, l.count(n))[:len(signature)], signature) == 1
}

// open takes out of a secure telegram what was put into it. The counter goes on only if the signature is right.
func (l *lock) open(rorg byte, data []byte) ([]byte, error) {
	return l.within(counterWindow, rorg, data)
}

// within does so for a device that does not send its counter if that is no farther ahead.
func (l *lock) within(window uint64, rorg byte, data []byte) ([]byte, error) {
	size, sent, rolls := l.Level.counter()
	n := len(data) - sent - l.Level.signature()
	if n < 1 {
		return nil, errSecureShort
	}
	text, said, signature := data[:n], data[n:n+sent], data[n+sent:]
	b, end := l.Key.box(), uint64(1)<<(8*size)
	take := func(n uint64) ([]byte, error) {
		if l.Next = n + 1; rolls {
			l.Next %= end
		}
		return b.veil(l.count(n), text), nil
	}
	if sent == 0 {
		for ahead := range window {
			if n := (l.Next + ahead) % end; l.signed(b, rorg, text, n, signature) {
				return take(n)
			}
		}
		return nil, errSecureWrong
	}
	is := uint64(0)
	for _, x := range said {
		is = is<<8 | uint64(x)
	}
	if sent < size { // the device keeps the rest to itself
		if is |= l.Next &^ 0xffffff; is < l.Next {
			is += 1 << 24
		}
	}
	switch {
	case !l.signed(b, rorg, text, is, signature):
		return nil, errSecureWrong
	case rolls && (is-l.Next)%end >= counterWindow || !rolls && (is < l.Next || is >= end):
		return nil, errSecureOld
	}
	return take(is)
}

// further looks where the counter may be of a device that does not send it and has sent much that nobody heard. A signature is short:
// among so many counters a wrong one fits now and then, so the next telegram has to fit one that follows.
func (l *lock) further(rorg byte, data []byte) (at []uint64) {
	size, sent, _ := l.Level.counter()
	n := len(data) - l.Level.signature()
	if sent > 0 || n < 1 {
		return nil
	}
	b := l.Key.box()
	for ahead := uint64(counterWindow); ahead < searchWindow; ahead++ {
		if n1 := (l.Next + ahead) % (1 << (8 * size)); l.signed(b, rorg, data[:n], n1, data[n:]) {
			at = append(at, n1)
		}
	}
	return at
}

// close puts a telegram into a secure one, with the next counter. An error: there is none left.
func (l *lock) close(rorg byte, data []byte) ([]byte, error) {
	size, sent, rolls := l.Level.counter()
	if !rolls && l.Next >= 1<<(8*size) {
		return nil, errSecureOld
	}
	b, c := l.Key.box(), l.count(l.Next) // of one that begins anew, the lower bytes
	text := b.veil(c, data)
	if l.Next++; rorg == rorgSecure && len(data) == 1 { // a rocker sends four bits, and signs only those
		text[0] &= 0x0f
	}
	return slices.Concat(text, c[size-sent:], b.sign(rorg, text, c)[:l.Level.signature()]), nil
}

// vaes is where the encryption begins.
var vaes = [aes.BlockSize]byte{0x34, 0x10, 0xde, 0x8f, 0x1a, 0xba, 0x3e, 0xff, 0x9f, 0x5a, 0x11, 0x71, 0x72, 0xea, 0xca, 0xbd}

// veil encrypts, and decrypts what was encrypted: AES makes a stream of bytes from the counter, and each block of it goes into the
// next one.
func (b *box) veil(counter, data []byte) []byte {
	begin, stream, out := vaes, [aes.BlockSize]byte{}, make([]byte, len(data))
	subtle.XORBytes(begin[:], begin[:], counter)
	for i := 0; i < len(data); i += aes.BlockSize {
		subtle.XORBytes(stream[:], stream[:], begin[:])
		b.Encrypt(stream[:], stream[:])
		subtle.XORBytes(out[i:], data[i:], stream[:])
	}
	return out
}

// sign is the signature of a telegram: an AES-CMAC.
func (b *box) sign(rorg byte, text, counter []byte) []byte {
	return b.cmac(slices.Concat([]byte{rorg}, text, counter))
}

func (b *box) cmac(message []byte) []byte {
	last := &b.full
	if over := len(message) % aes.BlockSize; over > 0 || len(message) == 0 {
		last = &b.short
		message = append(append(slices.Clip(message), 0x80), make([]byte, aes.BlockSize-1-over)...)
	}
	x := make([]byte, aes.BlockSize)
	for i := 0; i < len(message); i += aes.BlockSize {
		subtle.XORBytes(x, x, message[i:i+aes.BlockSize])
		if i+aes.BlockSize == len(message) {
			subtle.XORBytes(x, x, last[:])
		}
		b.Encrypt(x, x)
	}
	return x
}

// chain puts together what comes in several telegrams, in whatever order.
type chain struct {
	number byte // which one it is
	info   byte // what else the first part has said
	parts  map[byte][]byte
	last   time.Time
}

// add takes a part and gives the whole as far as it is there without a gap.
func (c *chain) add(number, index byte, part []byte, now time.Time, patience time.Duration) []byte {
	if c.parts == nil || c.number != number || now.Sub(c.last) > patience {
		*c = chain{number: number, parts: map[byte][]byte{}}
	}
	c.parts[index], c.last = part, now
	var whole []byte
	for i := byte(0); c.parts[i] != nil && len(whole) <= mostChained; i++ {
		whole = append(whole, c.parts[i]...)
	}
	return whole
}

// chained takes a telegram of a chain and gives what all of them say together, nil if some are still missing.
func (c *chain) chained(data []byte, now time.Time) []byte {
	if len(data) < 2 || data[0]>>6 == 0 {
		return nil
	}
	whole := c.add(data[0]>>6, data[0]&0x3f, slices.Clone(data[1:]), now, chainTime)
	if len(whole) < 2 {
		return nil
	}
	length := int(binary.BigEndian.Uint16(whole))
	if whole = whole[2:]; length > mostChained || len(whole) < length {
		return nil
	}
	*c = chain{}
	return whole[:length]
}

// offer is what a device says of its key.
type offer struct {
	lock
	counter []byte
	shared  bool // counter and key are still encrypted with a key both have known before
	rocker  bool // it is a rocker, so nobody has to ask for its profile
	both    bool // it wants to be told a key, too
}

// offered takes a part of a secure teach-in and gives the whole, nil if some is still missing. Radio modules divide it anew, so
// that nobody can rely on where the key begins. A rocker sends the first part when it is pressed and the second one when it is let
// go. There is no limit to the time between them.
func (c *chain) offered(data []byte, now time.Time) *offer {
	if len(data) < 2 {
		return nil
	}
	whole := c.add(0, data[0]>>6, slices.Clone(data[1:]), now, longestPairing)
	if data[0]>>6 == 0 {
		c.info = data[0]
	}
	if len(whole) == 0 {
		return nil
	}
	size, _, _ := level(whole[0]).counter()
	if len(whole) != 1+size+keySize {
		return nil
	}
	o := &offer{lock: lock{Key: whole[1+size:], Level: level(whole[0])}, counter: whole[1 : 1+size], shared: c.info&8 != 0, rocker: c.info&4 != 0}
	o.both = !o.rocker && c.info&3 == 1
	*c = chain{}
	if !o.shared {
		o.unveiled(o.counter, o.Key)
	}
	return o
}

// unveil reads counter and key with the key both have known before. Nothing in there says whether that was
// the right one.
func (o *offer) unveil(with secret) {
	plain := with.box().veil([]byte{0, 0}, slices.Concat(o.counter, o.Key))
	o.unveiled(plain[:len(o.counter)], plain[len(o.counter):])
}

func (o *offer) unveiled(counter, key []byte) {
	o.Key, o.Next, o.shared = key, 0, false
	for _, x := range counter {
		o.Next = o.Next<<8 | uint64(x)
	}
}
