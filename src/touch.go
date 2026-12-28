// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"errors"
	"slices"
	"time"
)

// For what obeys rocker switches only, the addon plays one. A key goes down and comes up again, and nobody says whether anybody
// has heard it. A second telegram would be a second press, so none goes out twice.

const (
	shortTouch  = 150 * time.Millisecond
	betweenKeys = 100 * time.Millisecond
	liftAgain   = time.Second
	mostTouches = 20
)

// tap is a press that waits until the key before is up again.
type tap struct {
	m    *message
	data []byte
	hold time.Duration
	done chan error // the gateway has sent that it is down, or could not
}

var keyUp = &message{For: "set", RORG: 0xf6, All: true, Once: true} // whichever it was. If the line breaks, liftNow sends it again

// touch presses a key. With the hub's lock.
func (h *hub) touch(d *device, ch int, key string) (any, error) {
	t := &tap{m: d.p.message("set", ch, key), hold: shortTouch, done: make(chan error, 1)}
	var err error
	if t.data, err = t.m.payload(ch, nil); err != nil {
		return nil, err
	}
	if key == "PRESS_LONG" {
		t.hold = time.Duration(d.amount(-1, "LONG_PRESS_TIME") * float64(time.Second))
	}
	if len(d.touches) >= mostTouches {
		return nil, errors.New("too many keys are waiting to be pressed")
	}
	if d.touches = append(d.touches, t); len(d.touches) == 1 {
		h.press(d)
	}
	return later(func() (any, error) {
		if err := <-t.done; err != nil {
			return nil, asFault(err)
		}
		h.mu.Lock()
		h.tell(d, ch, key, true) // somebody may wait for the key of a switch
		h.release()
		return "", nil
	}), nil
}

// press lets the first key go down that waits, and up again. With the hub's lock.
func (h *hub) press(d *device) {
	next := func() {
		if len(d.touches) > 0 {
			d.touches = d.touches[1:]
			h.press(d)
		}
	}
	if len(d.touches) == 0 {
		return
	}
	t := d.touches[0]
	_, err := h.transmit(d, t.m, t.data, rankCommand, "", commandPatience, func(err error) {
		t.done <- err
		h.mu.Lock()
		defer h.release()
		switch {
		case err == nil:
			h.lift(d, t.hold, next)
		case errors.Is(err, errUnsure): // it may be down
			h.lift(d, shortTouch, next)
		default:
			next()
		}
	})
	if err != nil {
		t.done <- err
		next()
	}
}

// errLeaves: a key that goes down now nobody would let come up.
var errLeaves = errors.New("the addon is being stopped")

// keyDown is a key that is down, until the gateway has sent that it is up again.
type keyDown struct {
	d     *device
	stop  func() bool // ends the time until it comes up
	up    func()      // it is up, with the hub's lock
	then  func()      // goes on a moment after that
	maybe bool        // it may have come up before
}

// lift lets a key come up after so long. The copy in memory says that it is down: if the addon ends before, it is lifted when that
// starts again. With the hub's lock.
func (h *hub) lift(d *device, after time.Duration, then func()) {
	k := &keyDown{d: d, then: then}
	h.down = append(h.down, k)
	h.copySoon()
	h.liftIn(k, after)
}

// isDown says whether a key of the device is down. With the hub's lock.
func (h *hub) isDown(d *device) bool {
	return slices.ContainsFunc(h.down, func(k *keyDown) bool { return k.d == d })
}

func (h *hub) liftIn(k *keyDown, after time.Duration) {
	k.stop = h.clock.AfterFunc(after, func() {
		h.mu.Lock()
		defer h.release()
		h.liftNow(k)
	})
}

// liftNow says that the key is up. What is dimmed or driven as long as somebody holds it would go on for ever, so that is tried
// until the gateway has sent it, or is another one: then nobody can say that any more. With the hub's lock.
func (h *hub) liftNow(k *keyDown) {
	failed := func(err error) {
		for _, t := range k.d.touches[min(1, len(k.d.touches)):] { // they do not wait as long as that
			t.done <- err
		}
		k.d.touches = k.d.touches[:min(1, len(k.d.touches))]
		if errors.Is(err, errUnsure) && !k.maybe {
			k.maybe = true
			h.copySoon()
		}
		h.liftIn(k, liftAgain)
	}
	if h.missing() == nil && !h.module.sends(k.d.As) {
		h.isUp(k)
		return
	}
	_, err := h.transmit(k.d, keyUp, []byte{0}, rankStop, "", commandPatience, func(err error) {
		h.mu.Lock()
		defer h.release()
		if err != nil {
			failed(err)
			return
		}
		h.isUp(k)
	})
	if err != nil {
		failed(err)
	}
}

// isUp goes on when a key is no longer down. With the hub's lock.
func (h *hub) isUp(k *keyDown) {
	h.down = slices.DeleteFunc(h.down, func(x *keyDown) bool { return x == k })
	h.copySoon()
	if k.up != nil {
		k.up()
	}
	if k.then != nil {
		h.clock.AfterFunc(betweenKeys, func() {
			h.mu.Lock()
			defer h.release()
			k.then()
		})
	}
}

// liftAll lets every key come up that is down, for nobody will do that when the addon has ended. It waits so long for the gateway
// at most.
func (h *hub) liftAll(within time.Duration) {
	h.mu.Lock()
	h.leaves = true
	h.release()
	h.outbox.drop(false) // nobody has heard those yet
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		more := h.outbox.presses() // looked at first: when it is over, its key is down
		h.mu.Lock()
		for _, k := range slices.Clone(h.down) {
			if f := &k.d.hand; f.key == k && !f.drives && f.until.Sub(h.clock.Now()) < time.Until(end)-100*time.Millisecond {
				continue // else nobody knows whether that was a long press, or a short one
			} else if k.stop() {
				h.liftNow(k)
			}
		}
		down := len(h.down)
		h.release()
		if down == 0 && !more {
			return
		}
	}
}
