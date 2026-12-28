// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"time"
)

// A device obeys the ID it has learned: the gateway's base ID, or one of the 127 after it. Another gateway has another base ID,
// so after a swap nobody obeys any more, and some actuators can only be taught by opening the wall. But the base ID can be
// written: then the new gateway sends as the old one did. What there is to it:
//
//	it lasts, also without power           so it happens only when the user wants it
//	some modules allow it ten times        so only an ID will do that a device here obeys, or the gateway's own one
//	it is not the module's own ID          whoever was paired by Smart Acknowledge has learned that one, and has to be paired again
//	two gateways with the same one         nobody can prevent that here, but the page says so

const (
	setBaseID = 0x07

	returnNoBase   = 0x90 // an ID that cannot be a base ID
	returnNoChange = 0x91 // it was changed ten times

	endless = 0xff  // it may be changed as often as anybody likes
	untold  = 0x100 // it does not say how often
)

func baseOf(id uint32) uint32 { return id &^ (allOffsets - 1) }

const (
	echoAfter  = 3 * time.Second // a repeater repeats at once, but the gateway may take a while until it has sent something
	doubleOnce = time.Hour       // so long after the last telegram another gateway may still be there
)

// doubled is what came with an ID of this gateway and did not go out here. A single one may be a damaged telegram.
type doubled struct {
	id    uint32
	at    time.Time
	times int
}

// heardItself takes a telegram that came with one of the gateway's own IDs. With the module's own ID it also sends by itself, to
// devices with a mailbox, so that one says nothing. With the hub's lock.
func (h *hub) heardItself(id uint32, now time.Time) {
	if !h.module.sends(id) || h.outbox.since(id, now) < echoAfter {
		return
	}
	if now.Sub(h.double.at) > doubleOnce {
		h.double.times = 0
	}
	if h.double = (doubled{id, now, h.double.times + 1}); h.double.times == 2 {
		log.Printf("another gateway sends as %s, too: something came with that ID that did not go out here", senderLabel(id))
	}
}

// doubles is another gateway with the same IDs, empty if there is none. With the hub's lock.
func (h *hub) doubles() M {
	if h.double.times < 2 || h.clock.Now().Sub(h.double.at) > doubleOnce {
		return M{}
	}
	return M{"sender": senderLabel(h.double.id), "heard": stamp(h.double.at)}
}

// formerly is another gateway that devices here obey.
type formerly struct {
	Base    uint32
	Devices int
	Heard   time.Time // when it was heard last, zero: not since the addon was started
}

// formers lists them, the one with the most devices first. With the hub's lock.
func (h *hub) formers() []formerly {
	if h.module.Base == 0 {
		return nil
	}
	found := map[uint32]formerly{}
	for _, d := range h.devices {
		if d.p.sends() && d.As >= firstBase && !h.module.sends(d.As) {
			f := found[baseOf(d.As)]
			f.Base, f.Devices = baseOf(d.As), f.Devices+1
			found[f.Base] = f
		}
	}
	heard := func(id uint32, at time.Time) {
		if f, ok := found[baseOf(id)]; ok && at.After(f.Heard) {
			f.Heard = at
			found[f.Base] = f
		}
	}
	for id, c := range h.candidates {
		heard(id, c.LastSeen)
	}
	for _, d := range h.devices { // one that never sends has the ID as its name that the gateway sends to it with
		heard(d.radio(), d.Heard)
	}
	return slices.SortedFunc(maps.Values(found), func(a, b formerly) int {
		if a.Devices != b.Devices {
			return b.Devices - a.Devices
		}
		return int(int64(a.Base) - int64(b.Base))
	})
}

// followers counts the devices that obey this gateway as it sends now. With the hub's lock.
func (h *hub) followers() (n int) {
	for _, d := range h.devices {
		if d.p.sends() && h.module.sends(d.As) {
			n++
		}
	}
	return n
}

// native is the base ID that this gateway had before the addon gave it another one, 0 if it has it still. With the hub's lock.
func (h *hub) native() uint32 {
	if id, err := parseSender(h.config.Native[senderID(h.module.Chip)]); err == nil && h.module.Base != 0 && id != h.module.Base {
		return id
	}
	return 0
}

// swapped is what the page has to know about that. With the hub's lock.
func (h *hub) swapped() M {
	others, native := A{}, ""
	for _, f := range h.formers() {
		others = append(others, M{"base": senderLabel(f.Base), "devices": f.Devices, "heard": stamp(f.Heard)})
	}
	if id := h.native(); id != 0 {
		native = senderLabel(id)
	}
	return M{"others": others, "followers": h.followers(), "native": native, "changes": h.module.Changes}
}

// obeysAnother says what to do with a device that has learned another gateway: how to teach it, and what is easier than that. With
// the hub's lock.
func (h *hub) obeysAnother(d *device, how string) string {
	who := "It"
	if d.p.alone() && d.p.first("teach") == nil { // it only imitates a rocker switch
		who = "What has learned it"
	}
	is := fmt.Sprintf("%s obeys the gateway ID %s, but this one sends as %s. ", who, senderLabel(d.As), senderLabel(h.module.Base))
	if h.module.Changes == 0 {
		return is + strings.ToUpper(how[:1]) + how[1:]
	}
	return is + "If this gateway replaces that one, let it take over the ID, at the top of this page. Otherwise " + how
}

// become has the gateway send with another base ID from now on. With the hub's lock.
func (h *hub) become(base uint32) (any, error) {
	if err := h.missing(); err != nil {
		return nil, err
	}
	switch known := slices.ContainsFunc(h.formers(), func(f formerly) bool { return f.Base == base }); {
	case base == h.module.Base:
		return nil, errors.New("the gateway sends with that ID already")
	case !known && (base == 0 || base != h.native()):
		return nil, errors.New("no device here obeys that ID")
	case h.module.Changes == 0:
		return nil, errNoChange
	}
	if chip := senderID(h.module.Chip); h.module.Chip != 0 && h.config.Native[chip] == "" {
		before := h.config.Native
		h.config.Native = maps.Clone(before)
		if h.config.Native == nil {
			h.config.Native = map[string]string{}
		}
		h.config.Native[chip] = senderID(h.module.Base)
		if err := h.saveConfig(); err != nil {
			h.config.Native = before
			return nil, errors.New("the addon cannot store its settings")
		}
	}
	packet, err := EncodePacket(packetCommand, binary.BigEndian.AppendUint32([]byte{setBaseID}, base), nil)
	if err != nil {
		return nil, err
	}
	log.Printf("gateway: it is to send as %s from now on, not as %s", senderLabel(base), senderLabel(h.module.Base))
	o := &order{rank: rankQuestion, name: "base", packet: packet, base: base} // what waits to be sent goes out before
	if err := h.post(o, commandPatience); err != nil {
		return nil, err
	}
	return later(func() (any, error) {
		if err := <-o.result; err != nil {
			return nil, asFault(err)
		}
		return "", nil
	}), nil
}

var errNoChange = errors.New("this gateway does not let its base ID be changed any more: that is possible ten times only")

// renumber writes the base ID. What counts is only what the module says of itself after that: hello asks it.
func (h *hub) renumber(ctx context.Context, l *link, o *order, hello func(time.Duration) error) error {
	code := returnOK
	switch a, _, err := l.ask(ctx, o.packet); {
	case err == nil:
		code = int(a.Data[0])
	case !errors.Is(err, errSilent):
		o.finish(errUnsure)
		return err
	}
	if err := hello(greetFor); err != nil {
		o.finish(errUnsure)
		return err
	}
	h.mu.Lock()
	is := h.module.Base
	h.mu.Unlock()
	switch {
	case is == o.base:
		o.finish(nil)
	case is == 0:
		o.finish(errSilent)
	case code == returnNoChange:
		o.finish(errNoChange)
	case code == returnUnknown:
		o.finish(errors.New("this gateway does not let its base ID be changed"))
	case code == returnNoBase:
		o.finish(errors.New("the gateway does not take that base ID"))
	default:
		o.finish(fmt.Errorf("the gateway still sends as %s (code %02X)", senderLabel(is), code))
	}
	return nil
}
