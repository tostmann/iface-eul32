// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"time"
)

// A device keeps its name for good, and that is the number in its address: programs, rooms and the names in openccu-lite hang on it.
// The number under which it sends is another matter:
//
//	it broke, and another one does its work now    that one was paired like any other, and takes its place
//	it had none, for it had never said anything    until somebody switches its reports on
//	somebody has mistyped it                       nobody has heard it yet
//
// What the user has decided stays with the name: the settings, the thermometer of a valve, what it is to do. What the addon has learned
// of a device goes with the number.

// echoes is how long after a teach-in telegram a stranger may be the one that was taught: PEHA's say at once that they have learned
// somebody, but to everybody.
const (
	echoes   = 2 * time.Second
	mostEcho = 3
)

// radio is the number it sends under.
func (s *storedDevice) radio() uint32 {
	if s.Radio != 0 {
		return s.Radio
	}
	return s.Sender
}

// speaker is the device that sends under a number, nil: a stranger. With the hub's lock.
func (h *hub) speaker(number uint32) *device {
	if d := h.devices[number]; d != nil && d.radio() == number {
		return d
	}
	for _, d := range h.devices {
		if d.radio() == number {
			return d
		}
	}
	return nil
}

// occupied says why a new device cannot be called by a number, nil: it can. With the hub's lock.
func (h *hub) occupied(number uint32) error {
	switch d, called := h.speaker(number), h.devices[number]; {
	case d != nil && d == called:
		return errors.New("device already exists")
	case d != nil:
		return fmt.Errorf("%s sends as %s", d.Name, senderLabel(number))
	case called != nil:
		return fmt.Errorf("%s had this number before it was exchanged, and is still called so in openccu-lite: remove it first, or let this one take its place again", called.Name)
	}
	return nil
}

// nameless says that a device was added without a number, and has not been heard yet.
func (d *device) nameless() bool {
	return d.p.alone() && len(d.p.Cases) > 0 && d.Radio == 0 && d.Sender >= firstBase && d.Heard.IsZero()
}

// responds says whether a telegram is what an actuator says to a teach-in telegram, variation 3.
func responds(r Radio) bool {
	return r.RORG == 0xa5 && len(r.Payload) == 4 && r.Payload[3]&0x98 == 0x90
}

// comesOut looks whether a stranger is a device that had no number so far. It is, if it answers the teach-in telegram, and speaks to the
// ID that nobody else was taught. If it does only one of the two the user is asked: it may be a neighbour, and that ID stands in every
// telegram that goes to the device. With the hub's lock.
func (h *hub) comesOut(r Radio, now time.Time) *device {
	for _, d := range h.sorted() {
		if !d.nameless() || !responds(r) && !d.p.decode(r).Fits {
			continue
		}
		just, meant := now.Sub(d.schooledAt) < echoes, r.to() == d.As && d.As != 0
		if just && meant {
			if err := h.sendsAs(d, r.SenderID); err != nil {
				log.Printf("%s sends as %s: %v", d.Address, senderLabel(r.SenderID), err)
				return nil
			}
			return d
		}
		if (just || meant) && len(d.echo) < mostEcho && !slices.Contains(d.echo, r.SenderID) {
			d.echo = append(d.echo, r.SenderID)
		}
	}
	return nil
}

// sendsAs notes that a device nobody has heard yet sends under this number. With the hub's lock.
func (h *hub) sendsAs(d *device, number uint32) error {
	before, old, b := d.Radio, d.radio(), h.bonds[d.radio()]
	if d.Radio = number; number == d.Sender {
		d.Radio = 0
	}
	var err error
	told := h.bonds[number]
	if b != nil { // what goes to it is encrypted, and stays so. The key stands under both numbers until it is certain which one counts
		c := *b
		if told != nil {
			c.In, c.Since, c.Label = told.In, told.Since, told.Label
		}
		h.bonds[number] = &c
	}
	if h.bonds[number] != nil {
		err = h.saveBonds()
	}
	if err == nil {
		err = h.saveDevices()
	}
	if err != nil {
		if d.Radio = before; b != nil {
			if delete(h.bonds, number); told != nil {
				h.bonds[number] = told
			}
		}
		return err
	}
	if b != nil {
		h.unbind(old)
	}
	d.echo = nil
	log.Printf("%s sends as %s", d.Address, senderLabel(number))
	h.heardAs(d, number)
	return nil
}

// heardAs gives a device what the stranger with its number has sent lately. With the hub's lock.
func (h *hub) heardAs(d *device, number uint32) {
	now := h.clock.Now()
	d.seen = now
	if c, ok := h.candidates[number]; ok {
		if c.Strength != 0 {
			h.report(d, 0, "RSSI_DEVICE", c.Strength, c.LastSeen)
		}
		if d.Heard = c.LastSeen; !c.lastAt.IsZero() && now.Sub(c.lastAt) < stillFresh {
			h.take(d, c.last, c.lastAt, false)
		}
		delete(h.candidates, number)
	}
	h.noted()
	h.saveWithin(stateDelay)
}

// replace has another device do the work of this one: one that is here as well, by its address or by the number it sends under, or a
// stranger. With the hub's lock.
func (h *hub) replace(d *device, by string) error {
	number, err := parseSender(by)
	if err != nil {
		return err
	}
	n := h.devices[number]
	if n == nil {
		n = h.speaker(number)
	}
	if n != nil && n != d {
		return h.takesOver(d, n)
	}
	c := h.candidates[number]
	switch {
	case number == d.radio():
		return fmt.Errorf("it sends as %s already", senderLabel(number))
	case h.known(number) || h.stored(number) && number != d.Sender:
		return fmt.Errorf("%s is a device that this version cannot use", senderLabel(number))
	case len(d.p.Cases) == 0:
		return errors.New("nothing is heard from such a device, so there is no number to change")
	case number == 0 || number == everybody:
		return fmt.Errorf("%s is not the ID of a device", senderLabel(number))
	case number != d.Sender && h.module.has(number):
		return fmt.Errorf("the gateway itself sends as %s", senderLabel(number))
	case c.Teach && c.Profile != "" && c.Profile != d.Profile:
		return fmt.Errorf("%s says that it is %s, and not %s", senderLabel(number), c.Profile, d.Profile)
	case number != d.Sender && d.p.sends() && !d.p.alone():
		return errors.New("pair the new one first, like any other device. Then it can take the place of this one")
	case d.p.alone() && d.Heard.IsZero():
		return h.sendsAs(d, number)
	}
	if b := h.bonds[d.radio()]; b != nil && b.Out.Key != nil {
		return errors.New("what goes to it is encrypted, and the new one does not know the key: end that first, under Encryption")
	}
	s := d.storedDevice
	s.Radio, s.Maker = number, max(0, c.Maker)
	if number == s.Sender {
		s.Radio = 0
	}
	if s.Came, s.Since = cameByHand, h.clock.Now(); s.As != 0 {
		s.Learned = learnedNothing
	}
	if !d.p.alone() && (number != s.Sender || s.As != h.module.Base) { // it was never paired; or nobody knows any more which ID it had learned
		s.As, s.Learned = 0, ""
	}
	fresh, err := makeDevice(s)
	if err != nil {
		return err
	}
	h.devices[d.Sender] = fresh
	if err := h.saveDevices(); err != nil {
		h.devices[d.Sender] = d
		return err
	}
	h.succeeds(d, fresh)
	h.heardAs(fresh, number)
	return nil
}

// takesOver has a device that is here as well take the place of this one, and removes it as one of its own. With the hub's lock.
func (h *hub) takesOver(d, n *device) error {
	if n.Profile != d.Profile {
		return fmt.Errorf("%s is %s, and this one is %s: only one of the same kind can take its place", n.Name, n.Profile, d.Profile)
	}
	alone, err := makeDevice(n.storedDevice) // it goes in the place of the one that gets another name, which lives on with all it knows
	if err != nil {
		return err
	}
	before, rooms := n.storedDevice, map[*device]string{}
	s := d.storedDevice
	if s.Radio = n.radio(); s.Radio == s.Sender {
		s.Radio = 0
	}
	s.As, s.Maker, s.Repeated = n.As, n.Maker, max(d.Repeated, n.Repeated)
	s.Came, s.Learned, s.Since = n.Came, n.Learned, n.Since
	if name, _, _ := splitAddress(s.Room); name == n.Address {
		s.Room = ""
	}
	for _, o := range h.devices {
		if name, ch, _ := splitAddress(o.Room); name == n.Address && o != n && o != d { // who goes by its thermometer goes on
			rooms[o], o.Room = o.Room, fmt.Sprintf("%s:%d", d.Address, ch)
		}
	}
	n.storedDevice, n.Address = s, d.Address
	h.devices[alone.Sender], h.devices[d.Sender] = alone, n
	if err := h.removeDevice(alone.Sender); err != nil {
		n.storedDevice, n.Address = before, alone.Address
		h.devices[alone.Sender], h.devices[d.Sender] = n, d
		for o, room := range rooms {
			o.Room = room
		}
		return err
	}
	for i := len(n.Channels); i <= n.Repeated && n.p.Grow > 0; i++ {
		n.Channels = append(n.Channels, n.Channels[1])
	}
	h.succeeds(d, n)
	h.corrected(n)
	h.restore(n)
	return nil
}

// succeeds ends what was under way with the old one, and gives the new one what the user wanted of that. With the hub's lock.
func (h *hub) succeeds(d, n *device) {
	log.Printf("%s: %s takes the place of %s", d.Address, senderLabel(n.radio()), senderLabel(d.radio()))
	h.leave(d)
	if h.speaker(d.radio()) == nil {
		h.unbind(d.radio())
	}
	if v := n.valve; v != nil {
		v.Want, v.Place, v.Fixed, v.Summer, v.Asked = d.valve.Want, d.valve.Place, d.valve.Fixed, d.valve.Summer, d.valve.Asked
		h.ordered(n)
	}
	if n.panel != nil {
		for key, w := range d.panel.Wants {
			n.panel.Wants[key] = &want{Value: w.Value}
		}
		h.waiting(n)
	}
	if len(n.Channels) > len(d.Channels) {
		h.announce(n)
		h.nameChannels(n, len(d.Channels))
	}
	for _, c := range h.clients { // they know how the old one was
		maps.DeleteFunc(c.knows, func(channel string, _ bool) bool { return strings.HasPrefix(channel, n.Address+":") })
	}
	for i := range n.Channels {
		for _, p := range n.Channels[i].DPs { // the first value brings all others, see whole
			if r, ok := n.Values[valueKey(i, p.Key)]; ok && p.Ops&opRead != 0 {
				h.tell(n, i, p.Key, r.V)
				break
			}
		}
	}
	h.noted()
	h.saveWithin(stateDelay)
	h.endsChanged(endsDelay)
}
