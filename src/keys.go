// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"slices"
	"time"
)

// A key without a battery sends twice: when it goes down, with its name, and when it comes up, without. Either telegram can
// get lost. So a device has a set of held keys, and each ends one day:
//
//	down, up within LONG_PRESS_TIME      PRESS_SHORT
//	down, still down after that time     PRESS_LONG, and PRESS_LONG_RELEASE when it comes up
//	a key goes down again                the key before must have come up, unheard
//	nothing for half a minute            it must have come up, unheard

const (
	heldAtMost = 30 * time.Second
	sameTouch  = 500 * time.Millisecond // two telegrams of one touch: two keys at once, or a repetition
)

type heldKey struct {
	since time.Time
	long  bool
	stop  func() bool
}

// keys takes the set of keys a telegram says are down now. With the hub's lock.
func (h *hub) keys(d *device, down []int) {
	now := h.clock.Now()
	for _, ch := range heldNow(d) {
		if !slices.Contains(down, ch) || now.Sub(d.held[ch].since) > sameTouch {
			h.letGo(d, ch)
		}
	}
	for _, ch := range down {
		if d.held[ch] == nil {
			k := &heldKey{since: now}
			d.held[ch] = k
			after := time.Duration(d.amount(-1, "LONG_PRESS_TIME") * float64(time.Second))
			k.stop = h.clock.AfterFunc(after, func() { h.stillHeld(d, ch, k, heldAtMost-after) })
		}
	}
}

func heldNow(d *device) []int {
	out := []int{}
	for ch := range d.held {
		out = append(out, ch)
	}
	slices.Sort(out)
	return out
}

func (h *hub) letGo(d *device, ch int) {
	k := d.held[ch]
	k.stop()
	delete(d.held, ch)
	if k.long {
		h.tell(d, ch, "PRESS_LONG_RELEASE", true)
	} else {
		h.tell(d, ch, "PRESS_SHORT", true)
	}
}

func (h *hub) stillHeld(d *device, ch int, k *heldKey, rest time.Duration) {
	h.mu.Lock()
	defer h.release()
	if d.held[ch] != k { // the timer of a touch that is over
		return
	}
	if k.long {
		h.letGo(d, ch)
		return
	}
	k.long = true
	h.tell(d, ch, "PRESS_LONG", true)
	k.stop = h.clock.AfterFunc(rest, func() { h.stillHeld(d, ch, k, 0) })
}

// dropKeys forgets the held keys without a word. With the hub's lock.
func (d *device) dropKeys() {
	for ch, k := range d.held {
		k.stop()
		delete(d.held, ch)
	}
}
