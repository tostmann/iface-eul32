// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
)

// Pairing: for a minute the addon takes the devices that introduce themselves with their profile. Keys do not, they stay on the
// list for the user. Many actuators want an answer. They wait half a second for it, so it goes out first,
// and then the device is stored. Radiator valves ask in another way, and get an answer at any time if they are known:
// after a change of the battery one may ask again, and would stay deaf.

const (
	pairingTime    = time.Minute
	longestPairing = 10 * time.Minute
	greetingBy     = 450 * time.Millisecond
	settleTime     = 3 * time.Second // a device that was just paired has to come to itself
	mostGuests     = 20
)

// The answer to a universal teach-in. The same bits of the question say what the device wants.
const (
	teachNo      = 0
	teachYes     = 1
	teachGone    = 2
	teachUnknown = 3 // … profile
	wantsOut     = 1
)

// guest is what came of a device that introduced itself while pairing was on, for the settings page.
type guest struct {
	Sender          uint32
	Profile, Result string
	At              time.Time
}

// openDoor begins the time in which devices are taken, or ends it with 0. With the hub's lock.
func (h *hub) openDoor(d time.Duration) {
	if d > 0 && !h.pairing() {
		h.guests, h.met, h.offers = nil, map[uint32]time.Time{}, map[uint32]*telling{}
	}
	h.asksWho = h.asksWho || d > 0
	h.doorUntil = h.clock.Now().Add(min(d, longestPairing))
	h.outbox.wake() // the gateway has to be told
}

func (h *hub) pairing() bool { return h.clock.Now().Before(h.doorUntil) }

// introduce takes a device that says who it is while pairing is on. False: it is none, or it said something else. One that has done
// so encrypted gets no answer: this version only listens to those. With the hub's lock.
func (h *hub) introduce(r Radio, sealed bool) bool {
	who, is := teachIn(r)
	universal := r.RORG == 0xd4 && len(r.Payload) == 7 && r.Payload[0]&15 == 0
	leaves := universal && r.Payload[0]>>4&3 == wantsOut
	now, d, p := h.clock.Now(), h.speaker(r.SenderID), findProfile(who.Profile)
	if responds(r) { // it answers to a teach-in telegram: an actuator to ours, see schooled, or another gateway to that of a valve
		return false
	}
	sleeps := is && p != nil && p.replies()
	if !h.pairing() && !(sleeps && d != nil && d.Profile == who.Profile) || who.Profile == "" && !leaves || !is && !leaves {
		return false
	}
	if at, ok := h.met[r.SenderID]; ok && now.Sub(at) < greetingBy { // once more, through a repeater
		return true
	}
	h.met[r.SenderID] = now
	code, result := byte(teachYes), "paired"
	switch {
	case leaves:
		if code, result = teachGone, "it says that it was reset"; d != nil {
			result += "; remove it here if it is no longer in use"
		}
	case p == nil:
		code, result = teachUnknown, whyNot(who.Profile)
	case d != nil && d.Profile != who.Profile:
		code, result = teachNo, "it is here as "+d.Profile+" already; remove it first"
	case d != nil:
		result = "paired once more"
	case h.occupied(r.SenderID) != nil:
		code, result = teachNo, "not paired: "+h.occupied(r.SenderID).Error()
	}
	as, err := h.module.Base, error(nil)
	if sleeps && code == teachYes && !sealed {
		as, err = h.idFor(d)
	}
	take := func(err error) {
		delete(h.promised, as)
		if err == nil && code == teachYes {
			if d == nil {
				err = h.addDevice(r.SenderID, who.Profile, "", cameByPairing)
			}
			if d = h.speaker(r.SenderID); d != nil && (universal || sleeps) && !sealed {
				h.taught(d, as, who.Maker)
			}
		}
		if err != nil {
			result = "not paired: " + err.Error()
		}
		h.greeted(guest{r.SenderID, who.Profile, result, now})
	}
	answer := append([]byte{}, r.Payload...)
	switch {
	case err != nil:
		take(err)
		return true
	case sealed:
		if universal && r.Payload[0]&0x40 == 0 || sleeps {
			result += ", but only to listen to: it waits for an answer, and this version cannot encrypt one"
		}
		take(nil)
		return true
	case universal && r.Payload[0]&0x40 == 0: // one way or both, the answer, and that it is one
		answer[0] = r.Payload[0]&0x80 | code<<4 | 1
	case !universal && sleeps && code == teachYes: // the profile is known, the gateway stored, and it is an answer
		answer[3] = 0xf0
	default: // it wants no answer
		take(nil)
		return true
	}
	o, err := orderTo(r.SenderID, as, r.RORG, answer)
	if err == nil {
		o.rank, o.then = rankAnswer, func(err error) {
			h.mu.Lock()
			defer h.release()
			take(err)
		}
		if err = errSilent; as != 0 {
			err = h.post(o, greetingBy)
		}
	}
	if err != nil {
		take(err)
	}
	return true
}

// greeted notes what became of a device that wanted to be paired. With the hub's lock.
func (h *hub) greeted(g guest) {
	log.Printf("pairing: %s %s: %s", senderLabel(g.Sender), g.Profile, g.Result)
	if strings.HasPrefix(g.Result, "not paired") || g.Profile != "" && findProfile(g.Profile) == nil {
		h.trouble("pairing "+senderLabel(g.Sender), fmt.Sprintf("pairing: %s %s: %s", senderLabel(g.Sender), g.Profile, g.Result))
	} else {
		h.works("pairing " + senderLabel(g.Sender))
	}
	if h.pairing() {
		h.guests = append(h.guests, g)
		h.guests = h.guests[max(0, len(h.guests)-mostGuests):]
	}
}

// idFor is the ID by which a valve is to know the gateway, with nil a new valve. Until it has got it, that ID is promised to it: the next
// one may ask meanwhile. With the hub's lock.
func (h *hub) idFor(d *device) (uint32, error) {
	if d != nil && h.module.sends(d.As) {
		return d.As, nil
	}
	if err := h.missing(); err != nil {
		return 0, err
	}
	free, err := h.offsetFor(d, -1)
	as := h.module.Base + uint32(free)
	if err == nil {
		h.promised[as] = true
	}
	return as, err
}

// taught notes whom a device obeys now, and who has made it. A little later it gets its settings: those the user has stored in it
// before, and when a meter reports, for no meter does so by itself in the same way. With the hub's lock.
func (h *hub) taught(d *device, as uint32, maker int) {
	if maker = max(maker, 0); d.As != as || maker != 0 && d.Maker != maker || d.Learned != learnedPaired {
		d.Learned, d.Since = learnedPaired, h.clock.Now()
		if d.As = as; maker != 0 {
			d.Maker = maker
		}
		if d.p.apart() && h.module.sends(as) {
			h.offset = max(h.offset, int(as-h.module.Base))
		}
		if err := h.saveDevices(); err != nil {
			log.Printf("save devices: %v", err)
		}
	}
	h.stand(d, h.clock.Now())
	h.restore(d)
}

// restore gives a device the settings the user has stored in it before, once it has come to itself. With the hub's lock.
func (h *hub) restore(d *device) {
	h.clock.AfterFunc(settleTime, func() {
		h.mu.Lock()
		defer h.release()
		if h.devices[d.Sender] != d {
			return
		}
		var wishes []*wish
		for i := range d.p.Send {
			m := &d.p.Send[i]
			for ch := m.Channels[0]; ch <= m.Channels[1] && m.For == "save"; ch++ {
				if slices.ContainsFunc(m.Parts, func(p part) bool { return d.known(ch, p.Key) }) || d.Channels[ch].Type == "POWERMETER" {
					if w, err := h.savingFor(d, ch, m, nil); err != nil {
						log.Printf("%s:%d did not get its settings back: %v", d.Address, ch, err)
					} else {
						wishes = append(wishes, w)
					}
				}
			}
		}
		if _, err := h.begin(d, wishes...); err != nil {
			log.Printf("%s: %v", d.Address, err)
		}
		h.askFor(d, -1)
	})
}

// invited says what pairing has brought so far, the last one first.
func (h *hub) invited() A {
	out := A{}
	for i := len(h.guests) - 1; i >= 0; i-- {
		g := h.guests[i]
		title := ""
		if p := findProfile(g.Profile); p != nil {
			title = p.Title
		}
		out = append(out, M{"sender": senderLabel(g.Sender), "profile": g.Profile, "title": title, "result": g.Result, "at": stamp(g.At)})
	}
	return out
}

// left is how many seconds pairing is still on.
func (h *hub) left() int {
	return max(0, int((h.doorUntil.Sub(h.clock.Now())+time.Second-1)/time.Second))
}
