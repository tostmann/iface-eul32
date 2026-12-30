// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"log"
	"time"
)

// Smart Acknowledge: a device that has hardly any energy sends its telegram, sleeps for a time both have agreed on, and then
// fetches the answer from a mailbox. The radio module keeps the mailboxes: a telegram to a device that has one goes there by
// itself. The addon tells the module when such devices may apply, decides about each of them within half a second, and gives
// the mailboxes back when the module has lost them, for without power it forgets them.
//
// Such devices know the gateway by the module's own ID, not by one of those it only sends with: that is how to tell them.

const (
	packetSmart   = 0x06
	mailDoor      = 0x01 // whether devices may apply
	mailFor       = 0x03 // whether a device has a mailbox
	mailList      = 0x06
	mailKeep      = 0x08 // so many
	eventApplies  = 0x02
	returnError   = 0x01
	returnUnknown = 0x02 // the module cannot do that

	applicantTaken   = 0x00
	applicantUnknown = 0x11 // … profile
	applicantTooMany = 0x12 // no mailbox is left
	applicantNo      = 0x13 // the addon cannot take it
	applicantLeaves  = 0x20 // it loses its mailbox

	mailboxes    = 19                     // the module refuses to keep more than it can
	fetchesAfter = 500 * time.Millisecond // 550 ms are the most
)

// fetchTime is fetchesAfter as it stands in a packet.
func fetchTime() []byte {
	return binary.BigEndian.AppendUint16(nil, uint16(fetchesAfter/time.Millisecond))
}

// errand is something the module has to be told about its mailboxes.
type errand struct {
	what string
	data []byte
	then func(said []byte) // with the hub's lock
}

// errand is the next one, nil if there is none, and counts as done with that. With the hub's lock.
func (h *hub) errand() *errand {
	chip, now := h.module.Chip, h.clock.Now()
	if chip == 0 || h.mailless {
		return nil
	}
	left := h.doorUntil.Sub(now)
	needed := left > 0
	for _, d := range h.devices {
		needed = needed || d.As == chip
	}
	if needed && !h.keeping { // some do so from the start. One that does not says yes to all that follows, and there is no mailbox
		h.keeping = true
		return &errand{"to keep mailboxes", []byte{mailKeep, mailboxes}, nil}
	}
	if h.asksWho {
		h.asksWho = false
		return &errand{"to say who has a mailbox", []byte{mailList}, h.holders}
	}
	if !h.applying.Equal(h.doorUntil) && (left > 0 || h.applying.After(now)) {
		h.applying = h.doorUntil
		data := []byte{mailDoor, 0, 0, 0, 0, 0, 0} // the third byte: only devices the module hears itself
		if left > 0 {
			data[1] = 1
			binary.BigEndian.PutUint32(data[3:], uint32(left/time.Millisecond))
		}
		return &errand{"to let devices apply", data, nil}
	}
	box := func(sender uint32, code byte) *errand {
		data := append(append([]byte{mailFor}, fetchTime()...), code)
		data = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(data, chip), sender)
		return &errand{"the mailbox of " + senderLabel(sender), data, nil}
	}
	for sender := range h.boxes {
		if d := h.speaker(sender); d == nil || d.As != chip {
			delete(h.boxes, sender)
			return box(sender, applicantLeaves)
		}
	}
	for _, d := range h.devices {
		if sender := d.radio(); d.As == chip && !h.boxes[sender] {
			h.boxes[sender] = true
			return box(sender, applicantTaken)
		}
	}
	return nil
}

// holders takes the list of the mailboxes, nine bytes for each, that begin with its device. One of a device that is gone would be in
// the way of others, for there are only 19: it was removed while the gateway was away, or the settings are older, from a backup. And
// one may be missing: see applies. The next errands put that right. With the hub's lock.
func (h *hub) holders(list []byte) {
	clear(h.boxes)
	for ; len(list) >= 9; list = list[9:] {
		if sender := binary.BigEndian.Uint32(list); h.speaker(sender) != nil || !h.known(sender) { // or a later version may know it
			h.boxes[sender] = true
		}
	}
}

// mail runs the errands there are.
func (h *hub) mail(ctx context.Context, l *link) error {
	for {
		h.mu.Lock()
		e := h.errand()
		h.mu.Unlock()
		if e == nil {
			return nil
		}
		a, err := l.query(ctx, packetSmart, e.data...)
		if err != nil {
			return err
		}
		if code := a.Data[0]; code == returnUnknown {
			h.mu.Lock()
			h.mailless = true
			h.mu.Unlock()
			log.Printf("gateway: it has no mailboxes for Smart Acknowledge")
		} else if code == returnError && e.data[0] == mailFor && e.data[3] == applicantLeaves {
			// there is none
		} else if code != returnOK {
			log.Printf("gateway: %s: it refused that (code %02X)", e.what, code)
		} else if e.then != nil {
			h.mu.Lock()
			e.then(a.Data[1:])
			h.mu.Unlock()
		}
	}
}

// applies decides about a device that wants a mailbox. The module waits for the answer; the rest has time until that is on its way.
func (h *hub) applies(event []byte) (answer []byte, then func()) {
	h.mu.Lock()
	defer h.release()
	maker, sender := int(event[2]&7)<<8|int(event[3]), binary.BigEndian.Uint32(event[12:])
	who := fmt.Sprintf("%02X-%02X-%02X", event[4], event[5], event[6])
	// it may say nothing at all about itself: it was sending when it should have asked, measured. That does not mean it is full
	has, room := event[1]&8 != 0, event[1]&4 != 0 || event[1]&15 == 0
	now, d, p := h.clock.Now(), h.speaker(sender), findProfile(who)
	code, result := byte(applicantTaken), "paired"
	switch {
	case !h.pairing():
		code, result = applicantNo, "pairing is over"
	case p == nil:
		code, result = applicantUnknown, whyNot(who)
	case d != nil && d.Profile != who:
		code, result = applicantNo, "it is here as "+d.Profile+" already; remove it first"
	case !has && !room:
		code, result = applicantTooMany, "not paired: the gateway has no mailbox left for it. Every device paired with Smart Acknowledge needs one"
	case d != nil:
		result = "paired once more"
	case h.occupied(sender) != nil:
		code, result = applicantNo, "not paired: "+h.occupied(sender).Error()
	}
	answer, _ = EncodePacket(packetResponse, append(append([]byte{returnOK}, fetchTime()...), code), nil)
	return answer, func() {
		h.mu.Lock()
		defer h.release()
		if code == applicantTaken {
			d, err := h.speaker(sender), error(nil)
			if d == nil {
				err = h.addDevice(sender, who, "", cameByPairing)
			}
			if d = h.speaker(sender); d != nil {
				h.taught(d, h.module.Chip, maker)
			}
			h.asksWho = true // it makes no mailbox if it was sending then, nor if a request comes between its question and the answer
			if err != nil {  // and this one is to lose it again
				result = "not paired: " + err.Error()
			}
		}
		h.greeted(guest{sender, who, result, now})
	}
}
