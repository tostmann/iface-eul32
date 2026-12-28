// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"crypto/rand"
	"errors"
	"log"
	"slices"
	"time"
)

// What goes to a device can be encrypted, too. Eltako's actuators of the series 61, 62 and 71 and the FAM14 learn "encrypted sensors".
// The one that Eltako sells for that is a rocker with the module PTM 210, and a tool that presses two of its nipples at once: then it
// signs with a counter of 16 bits that it does not send. So
// that is how the addon does it, under the ID that the device has learned. What the device reports stays as it is.

const (
	ownLevel      = level(0x4b)
	countersAhead = 10 // so many counters are marked on disk as used before they are: none may go out twice, even after a power cut
	mostUnheard   = 50 // telegrams that may be lost in a row before the device gives up: Eltako's FSR61NP and FSR71NP. The FAM14: 128

	// So far the counter jumps when the key is from a backup and is told once more: what has gone out since then has used the next ones,
	// and somebody may have recorded it. It is a quarter of all there are, so that the key can be told another time or two.
	countersBeyond = 1 << 14
)

// ready is the telegram as it goes out.
func (o *order) ready() ([]byte, error) {
	if o.seal != nil {
		return o.seal()
	}
	return o.packet, nil
}

// veiled is a telegram as the device is to hear it, made at the very moment it goes out: what only waits must not use up a counter.
func (h *hub) veiled(d *device, plain []byte, rorg byte, data []byte) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	b := h.bonds[d.radio()]
	if b == nil || b.Out.Key == nil {
		return plain, nil
	}
	outer, inside := byte(rorgSecureR), append([]byte{rorg}, data...)
	if rorg == 0xf6 { // a rocker says it in four bits
		code := slices.Index(plainRocker[:], [2]byte{data[0], rockerStatus(data[0])})
		if code < 0 {
			return nil, errors.New("an encrypted rocker has no telegram for that")
		}
		outer, inside = rorgSecure, []byte{byte(code)}
	}
	if b.Out.Next >= b.stored {
		before := b.stored
		b.stored = b.Out.Next + countersAhead
		if err := h.saveBonds(); err != nil {
			b.stored = before
			return nil, err
		}
	}
	text, err := b.Out.close(outer, inside)
	if err != nil {
		return nil, err
	}
	o, err := orderTo(everybody, d.As, outer, text)
	if err != nil {
		return nil, err
	}
	h.saveWithin(stateDelay)
	return o.packet, nil
}

// encrypt has what goes to a device encrypted from now on, or not any more. The device is told the key, and it has to be listening
// for that. If it was not, it gets the same key once more. With the hub's lock.
func (h *hub) encrypt(d *device, on bool) (any, error) {
	b, now := bond{}, h.clock.Now()
	if before := h.bonds[d.radio()]; before != nil {
		b = *before
	}
	switch {
	case !d.p.alone():
		return nil, errors.New("this version cannot encrypt what goes to such a device")
	case !on && b.Out.Key == nil:
		return nil, errors.New("it is not encrypted")
	case !on:
		b.Out, b.Told, b.stored = lock{}, time.Time{}, 0
		return "", h.rebind(d.radio(), &b)
	}
	if err := h.missing(); err != nil {
		return nil, err
	}
	if err := h.adopt(d); err != nil {
		return nil, err
	}
	fresh := b.Out.Key == nil
	if fresh {
		key := make(secret, keySize)
		rand.Read(key)
		b.Out, b.Told, b.stored, b.heard = lock{Key: key, Level: ownLevel}, now, 0, 0
	} else if b.OldOut {
		b.Out.Next += countersBeyond
		b.stored, b.heard = b.Out.Next, b.Out.Next
	}
	if fresh || b.OldOut {
		if err := h.rebind(d.radio(), &b); err != nil {
			return nil, err
		}
	}
	orders := []*order{}
	for _, half := range b.Out.halves(d.p.kind(d.p.Send[0].RORG) == 0xf6) { // it is a rocker if it sends like one
		o, err := orderTo(everybody, d.As, rorgSecretTI, half)
		if err != nil {
			return nil, err
		}
		o.rank = rankCommand
		if err = h.post(o, commandPatience); err != nil {
			return nil, err
		}
		orders = append(orders, o)
	}
	return later(func() (any, error) {
		var failed error
		for _, o := range orders {
			if err := <-o.result; err != nil {
				failed = err
			}
		}
		if failed == nil {
			h.mu.Lock()
			defer h.release()
			if b := h.bonds[d.radio()]; b != nil && b.OldOut { // now it knows the counter, too
				c := *b
				c.OldOut = false
				return "", h.rebind(d.radio(), &c)
			}
			return "", nil
		}
		if fresh { // nobody has heard it, so it must not count
			h.mu.Lock()
			defer h.release()
			if h.devices[d.Sender] == d {
				h.encrypt(d, false)
			}
		}
		return nil, asFault(failed)
	}), nil
}

// halves are the two telegrams that tell a key, as a rocker sends them: the second one has the last nine bytes.
func (l *lock) halves(rocker bool) [][]byte {
	info, all := byte(0x20), append(l.count(l.Next), l.Key...)
	if rocker {
		info |= 4
	}
	return [][]byte{append([]byte{info, byte(l.Level)}, all[:len(all)-9]...), append([]byte{0x40}, all[len(all)-9:]...)}
}

// countExactly writes how far the counters are when the addon ends: many starts without a telegram in between must not use them up.
// With the hub's lock.
func (h *hub) countExactly() {
	ahead := false
	for _, b := range h.bonds {
		if b.stored > b.Out.Next {
			b.stored, ahead = b.Out.Next, true
		}
	}
	if ahead {
		if err := h.saveBonds(); err != nil {
			log.Printf("the keys could not be written: %v", err)
		}
	}
}

// unheard is how many telegrams went to the device since it was heard last. If it had no power meanwhile it may have lost the counter.
func (b *bond) unheard() int {
	if b == nil || b.Out.Key == nil {
		return 0
	}
	return int(b.Out.Next - b.heard)
}
