// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// When a device does not do what its profile says, somebody who knows the profiles can name a telegram, and the user lets the device
// have it: what it does then, and what it answers, tells more than any manual. It goes only to a device that is told something anyway,
// with the ID it is told the rest with, and once.

const (
	watchesFor = 10 * time.Second // what is heard so long after it is shown with it: behind a FAM14 an answer can take as long
	waitsFor   = 2 * time.Hour    // for a device that sleeps to report
)

// attempt is the last telegram of that kind. A new one takes its place, also if it has not gone out yet.
type attempt struct {
	d       *device
	rorg    byte
	data    []byte
	ordered time.Time
	at      time.Time // when it went out, zero: it has not yet
	from    int       // the entries of the diary since then
	fail    string    // why it did not
	unsure  bool      // nobody knows whether it did
}

func (t *attempt) String() string { return fmt.Sprintf("%02X % X", t.rorg, t.data) }

// waits says whether it is still to go out, to a device that sleeps until it reports next.
func (t *attempt) waits(now time.Time) bool {
	return t != nil && t.at.IsZero() && t.fail == "" && now.Sub(t.ordered) < waitsFor
}

// telegramIn reads a telegram as somebody writes it down: A5 01 00 00 09. Only the kinds that profiles have; no key is among them.
func telegramIn(s string) (rorg byte, data []byte, err error) {
	b, err := hex.DecodeString(strings.NewReplacer(" ", "", ":", "", "-", "", ",", "", "0x", "", "0X", "").Replace(strings.TrimSpace(s)))
	if err != nil || len(b) < 2 {
		return 0, nil, errors.New("a telegram is needed, like A5 01 00 00 09: what kind it is, and then its data")
	}
	switch rorg, data = b[0], b[1:]; {
	case rorg != 0xf6 && rorg != 0xd5 && rorg != 0xa5 && rorg != 0xd2:
		return 0, nil, errors.New("a telegram begins with F6, D5, A5 or D2")
	case (rorg == 0xf6 || rorg == 0xd5) && len(data) != 1:
		return 0, nil, fmt.Errorf("%02X has 1 byte of data, not %d", rorg, len(data))
	case rorg == 0xa5 && len(data) != 4:
		return 0, nil, fmt.Errorf("A5 has 4 bytes of data, not %d", len(data))
	}
	return rorg, data, nil // how many D2 may have depends on the device, see orderTo
}

// try lets a device have a telegram. With the hub's lock.
func (h *hub) try(d *device, s string) (any, error) {
	rorg, data, err := telegramIn(s)
	switch {
	case err != nil:
		return nil, err
	case !d.p.sends():
		return nil, errors.New("nothing is sent to this device, it only sends")
	case len(d.touches) > 0 || h.isDown(d):
		return nil, errors.New("a key is just being pressed: try again in a moment")
	}
	t := &attempt{d: d, rorg: rorg, data: data, ordered: h.clock.Now()}
	if d.valve != nil || d.panel != nil { // it listens only when it has reported
		if d.As == 0 {
			return nil, errors.New("the device does not know this gateway yet: pair it first")
		}
		h.attempt = t
		h.remark("it goes out when the device reports next")
		return "", nil
	}
	o, err := h.goesOut(t, rankCommand, "", commandPatience)
	if err != nil {
		return nil, err
	}
	h.attempt = t
	return later(func() (any, error) {
		if err := <-o.result; err != nil && !errors.Is(err, errUnsure) { // that the page says
			return nil, asFault(err)
		}
		return "", nil
	}), nil
}

// goesOut puts it into the outbox. A key that goes down with it comes up again by itself. With the hub's lock.
func (h *hub) goesOut(t *attempt, rank int, name string, wait time.Duration) (*order, error) {
	d := t.d
	// keys and contacts speak to everybody, whoever they are for
	m := &message{For: "try", RORG: t.rorg, Once: true, Up: t.rorg == 0xf6 && t.data[0] != 0, All: d.p.alone() || t.rorg == 0xf6 || t.rorg == 0xd5}
	t.from = h.diary.count()
	for ch := 1; ch < len(d.Channels) && d.p.timed(); ch++ { // where a blind goes with that the addon does not reckon
		if d.Channels[ch].Type == "BLIND" {
			d.account(ch).unsettled()
		}
	}
	return h.transmit(d, m, t.data, rank, name, wait, func(err error) {
		h.mu.Lock()
		defer h.release()
		t.at, t.unsure = h.clock.Now(), errors.Is(err, errUnsure)
		if err != nil && !t.unsure {
			t.fail = err.Error()
		}
		if m.Up && t.fail == "" {
			h.lift(d, shortTouch, nil)
		}
	})
}

// answersWith lets a device that has just reported have the telegram that waits for it, instead of what the addon would say. False: there
// is none. With the hub's lock.
func (h *hub) answersWith(d *device, wait time.Duration) bool {
	t := h.attempt
	if !t.waits(h.clock.Now()) || t.d != d {
		return false
	}
	if _, err := h.goesOut(t, rankAnswer, d.Address+":answer", wait); err != nil {
		t.fail = err.Error()
	}
	return true
}

// tried says for the settings page what became of the last one. With the hub's lock.
func (h *hub) tried() M {
	t, now := h.attempt, h.clock.Now()
	if t == nil || h.devices[t.d.Sender] != t.d {
		return M{}
	}
	m := M{"address": t.d.Address, "name": t.d.Name, "telegram": t.String(), "fail": t.fail, "unsure": t.unsure, "waits": t.waits(now), "at": stamp(t.at), "over": true, "seconds": int(watchesFor / time.Second)}
	if t.at.IsZero() {
		m["over"] = !t.waits(now)
		return m
	}
	m["over"] = now.Sub(t.at) >= watchesFor
	a, lines := h.aliases(h.sorted()), A{}
	for _, e := range h.diary.since(t.from) {
		if e.at.Sub(t.at) < watchesFor {
			lines = append(lines, a.entry(e))
		}
	}
	m["lines"], m["number"] = lines, a.alias(t.d.Sender)
	return m
}
