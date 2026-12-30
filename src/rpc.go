// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What the addon answers: the interface processes' XML-RPC, and eul32.* for its own settings page.

func strArg(p A, index int) string {
	if index < len(p) {
		s, _ := p[index].(string)
		return s
	}
	return ""
}

var methods = []string{"init", "ping", "listDevices", "getDeviceDescription", "getParamsetDescription",
	"getParamset", "putParamset", "getValue", "setValue", "deleteDevice", "getVersion", "getServiceMessages", "getLinks",
	"setInstallMode", "getInstallMode",
	"reportValueUsage", "system.listMethods", "system.multicall", "eul32.status", "eul32.configure",
	"eul32.candidates", "eul32.devices", "eul32.add", "eul32.set", "eul32.remove", "eul32.teach", "eul32.offset", "eul32.room", "eul32.key", "eul32.encrypt", "eul32.base",
	"eul32.replace", "eul32.rename", "eul32.report", "eul32.try", "eul32.tried", "eul32.send", "eul32.reports"}

// injecting lets eul32.inject put telegrams in as if the gateway had heard them.
var injecting = os.Getenv("EUL32_TEST") == "1"

func (h *hub) handle(method string, p A) (any, error) {
	if method == "eul32.inject" && injecting {
		raw, err := hex.DecodeString(strArg(p, 0))
		if err != nil {
			return nil, &Fault{-1, "invalid ESP3 hex"}
		}
		var parser Parser
		packets := parser.Feed(raw)
		for _, pkt := range packets {
			h.processPacket(pkt)
		}
		return len(packets), nil
	}
	return resolve(h.locally(method, p))
}

func (h *hub) locally(method string, p A) (any, error) {
	h.mu.Lock()
	defer h.release()
	return h.do(method, p)
}

// find returns the device and the channel of an address, for the device itself the channel -1.
func (h *hub) find(address string) (*device, int, error) {
	name, ch, isChannel := splitAddress(address)
	for _, d := range h.devices {
		if d.Address == name {
			if !isChannel {
				return d, -1, nil
			}
			if ch < 0 || ch >= len(d.Channels) {
				return nil, 0, &Fault{-2, "unknown channel"}
			}
			return d, ch, nil
		}
	}
	return nil, 0, &Fault{-2, "unknown device"}
}

// act does what a call wants. With the hub's lock.
func (h *hub) act(method string, p A) (any, error) {
	address := strArg(p, 0)
	fail := func(err error) (any, error) {
		if f, ok := err.(*Fault); ok {
			return nil, f
		}
		return nil, &Fault{-1, err.Error()}
	}
	switch method {
	case "system.listMethods":
		return methods, nil
	case "system.multicall":
		out := A{}
		var calls A
		if len(p) > 0 {
			calls, _ = p[0].(A)
		}
		for _, item := range calls {
			m, _ := item.(M)
			name, _ := m["methodName"].(string)
			args, _ := m["params"].(A)
			if name == "system.multicall" {
				out = append(out, M{"faultCode": -1, "faultString": "recursive system.multicall"})
				continue
			}
			v, err := h.do(name, args)
			if f, ok := err.(*Fault); ok {
				out = append(out, f.within())
			} else {
				out = append(out, A{v})
			}
		}
		return out, nil
	case "init":
		if err := h.initSubscriber(address, strArg(p, 1)); err != nil {
			return fail(err)
		}
		return "", nil
	case "ping":
		h.news = append(h.news, A{"CENTRAL", "PONG", address})
		return true, nil
	case "getVersion":
		return version, nil
	case "getServiceMessages":
		return h.complaints(), nil
	case "getLinks":
		return A{}, nil
	case "reportValueUsage":
		return true, nil
	case "listDevices":
		return h.allDescriptions(), nil
	case "getDeviceDescription":
		d, ch, err := h.find(address)
		if err != nil {
			return nil, err
		}
		return d.describe()[ch+1], nil
	case "getParamsetDescription", "getParamset", "putParamset":
		d, ch, err := h.find(address)
		if err != nil {
			return nil, err
		}
		switch set := strArg(p, 1); {
		case set == "MASTER" && method == "getParamsetDescription":
			return descriptions(d.settings(ch)), nil
		case set == "MASTER" && method == "getParamset":
			out := M{}
			for _, s := range d.settings(ch) {
				out[s.Key] = d.setting(ch, s.Key)
			}
			return out, nil
		case set == "VALUES" && ch >= 0 && method == "getParamsetDescription":
			return descriptions(d.Channels[ch].DPs), nil
		case set == "VALUES" && ch >= 0 && method == "getParamset":
			out := M{}
			for _, x := range d.Channels[ch].DPs {
				if v, ok := d.Values[valueKey(ch, x.Key)]; ok && x.Ops&opRead != 0 {
					out[x.Key] = v.V
				}
			}
			return out, nil
		case set == "MASTER" || set == "VALUES" && ch >= 0:
			var values M
			if len(p) > 2 {
				values, _ = p[2].(M)
			}
			if set == "MASTER" {
				return h.set(d, map[int]M{ch: values})
			}
			return h.write(d, ch, values)
		}
		return nil, &Fault{-3, "unknown paramset"}
	case "getValue", "setValue":
		d, ch, err := h.find(address)
		if err != nil {
			return nil, err
		}
		key := strArg(p, 1)
		if method == "setValue" {
			var v any
			if len(p) > 2 {
				v = p[2]
			}
			return h.write(d, ch, M{key: v})
		}
		if x := d.datapoint(valueKey(ch, key)); x == nil || x.Ops&opRead == 0 {
			return nil, &Fault{-5, "unknown parameter"}
		}
		if v, ok := d.Values[valueKey(ch, key)]; ok {
			return v.V, nil
		}
		if d.unsure[valueKey(ch, key)] {
			return nil, &Fault{-1, "the device itself does not know it"}
		}
		return nil, &Fault{-1, "no value received yet"}
	case "deleteDevice":
		d, ch, err := h.find(address)
		if err == nil && ch >= 0 {
			err = &Fault{-2, "only a whole device can be deleted"}
		}
		if err == nil {
			err = h.removeDevice(d.Sender)
		}
		if err != nil {
			return fail(err)
		}
		return "", nil
	case "setInstallMode": // on or off, and for how many seconds
		wait := pairingTime
		if len(p) > 1 {
			if n, ok := p[1].(int); ok && n > 0 {
				wait = time.Duration(min(n, 3600)) * time.Second
			}
		}
		if len(p) == 0 || p[0] != true && p[0] != false {
			return nil, &Fault{-1, "on or off?"}
		}
		if p[0] == false {
			wait = 0
		}
		h.openDoor(wait)
		return "", nil
	case "getInstallMode":
		return h.left(), nil
	case "eul32.status":
		return M{"version": version, "interface": ifaceName, "endpoint": h.config.Endpoint,
			"connected": h.connected, "connecting": h.connecting, "transport": h.transportState, "devices": len(h.devices),
			"candidates": len(h.candidates), "module": h.module.Name, "base": h.module.label(), "keys": h.module.Keys, "mailboxes": !h.mailless, "airtime": h.airUsed(), "pairing": h.left(), "guests": h.invited(),
			"swap": h.swapped(), "double": h.doubles(), "report": h.posted()}, nil
	case "eul32.configure":
		endpoint, before := strArg(p, 0), h.config.Endpoint
		if err := checkEndpoint(endpoint); err != nil {
			return fail(err)
		}
		h.config.Endpoint = endpoint
		if err := h.saveConfig(); err != nil {
			h.config.Endpoint = before
			return fail(err)
		}
		h.connected, h.connecting, h.transportState = false, endpoint != "", "connecting"
		h.away()
		h.module, h.air, h.lockedUntil = module{}, airtime{}, time.Time{} // another one may be there
		if endpoint == "" {
			h.transportState = "not configured"
		}
		if h.reconfigure != nil {
			select {
			case h.reconfigure <- h.config.Endpoint:
			default:
			}
		}
		return M{"endpoint": h.config.Endpoint}, nil
	case "eul32.report":
		return h.told(nil), nil
	case "eul32.send": // the report to the makers of the addon: with which device something is wrong, "" with none, what, its maker and model, and whom to answer
		l := &letter{what: strArg(p, 1), model: strArg(p, 2), contact: strArg(p, 3)}
		if address != "" {
			d, _, err := h.find(address)
			if err != nil {
				return nil, err
			}
			l.about = d
		}
		number, err := h.passOn(l)
		if err != nil {
			return fail(err)
		}
		return number, nil
	case "eul32.reports": // whether they go out by themselves when something goes wrong, and whom to answer then
		if len(p) == 0 || p[0] != true && p[0] != false {
			return nil, &Fault{-1, "on or off?"}
		}
		if err := h.allow(p[0] == true, strArg(p, 1)); err != nil {
			return fail(err)
		}
		return "", nil
	case "eul32.candidates":
		return h.strangers(), nil
	case "eul32.devices":
		return h.listed(), nil
	case "eul32.set": // several channels at once, "-1" is the device itself
		d, _, err := h.find(address)
		if err != nil {
			return nil, err
		}
		var form M
		if len(p) > 1 {
			form, _ = p[1].(M)
		}
		changes := map[int]M{}
		for channel, v := range form {
			ch, err := strconv.Atoi(channel)
			values, ok := v.(M)
			if err != nil || !ok || ch < -1 || ch >= len(d.Channels) {
				return nil, &Fault{-2, channel + ": unknown channel"}
			}
			changes[ch] = values
		}
		return h.set(d, changes)
	case "eul32.rename": // names by channel, "-1" is the device itself
		d, _, err := h.find(address)
		if err != nil {
			return nil, err
		}
		var form M
		if len(p) > 1 {
			form, _ = p[1].(M)
		}
		names := map[int]string{}
		for channel, v := range form {
			ch, err := strconv.Atoi(channel)
			name, ok := v.(string)
			if err != nil || !ok || ch < -1 || ch == 0 || ch >= len(d.Channels) {
				return nil, &Fault{-2, channel + ": unknown channel"}
			}
			names[ch] = strings.TrimSpace(name)
		}
		v, err := h.rename(d, names)
		if err != nil {
			return fail(err)
		}
		return v, nil
	case "eul32.teach": // the telegram by which a device learns whom to obey; or "learn", to let it learn others
		d, _, err := h.find(address)
		if err != nil {
			return nil, err
		}
		what := "teach"
		if strArg(p, 1) == "learn" {
			what = "learn"
		}
		v, err := h.teach(d, what)
		if err != nil {
			return fail(err)
		}
		return v, nil
	case "eul32.try": // a telegram that somebody has named, like A5 01 00 00 09
		d, _, err := h.find(address)
		if err != nil {
			return nil, err
		}
		v, err := h.try(d, strArg(p, 1))
		if err != nil {
			return fail(err)
		}
		return v, nil
	case "eul32.tried":
		return h.tried(), nil
	case "eul32.encrypt": // tells it a key and encrypts what goes to it, or does not any more
		d, _, err := h.find(address)
		if err != nil {
			return nil, err
		}
		on, ok := false, false
		if len(p) > 1 {
			on, ok = p[1].(bool)
		}
		if !ok {
			return nil, &Fault{-1, "an address, and whether what goes to it is encrypted"}
		}
		v, err := h.encrypt(d, on)
		if err != nil {
			return fail(err)
		}
		return v, nil
	case "eul32.base": // the gateway takes the base ID of the one it replaces, or its own one again
		base, err := parseSender(strArg(p, 0))
		if err != nil {
			return fail(err)
		}
		answer, err := h.become(base)
		if err != nil {
			return fail(err)
		}
		return answer, nil
	case "eul32.offset": // whom it has learned to obey already: this gateway's own ID plus so much
		d, _, err := h.find(address)
		if err != nil {
			return nil, err
		}
		n, ok := 0, false
		if len(p) > 1 {
			n, ok = p[1].(int)
		}
		switch {
		case !d.p.sends():
			err = errors.New("nothing is sent to this device")
		case !ok || n < 0 || n >= allOffsets:
			err = fmt.Errorf("0 to %d", allOffsets-1)
		default:
			if err = h.sendAs(d, n); err == nil {
				h.learns(d, learnedEntered)
			}
		}
		if err != nil {
			return fail(err)
		}
		return "", nil
	case "eul32.room": // the thermometer a valve goes by, a channel of another device; "": its own
		d, _, err := h.find(address)
		if err == nil {
			err = h.chooseRoom(d, strArg(p, 1))
		}
		if err != nil {
			return fail(err)
		}
		return "", nil
	case "eul32.replace": // another device does its work from now on: one that is here as well, or a stranger
		d, _, err := h.find(address)
		if err == nil {
			err = h.replace(d, strArg(p, 1))
		}
		if err != nil {
			return fail(err)
		}
		return "", nil
	case "eul32.key": // "use" the one it has told, "forget" the one that counts, or the one from its label
		sender, err := parseSender(address)
		if err == nil && (sender == 0 || h.module.has(sender)) {
			err = errors.New("no device sends as that")
		}
		if err == nil {
			err = h.key(sender, strArg(p, 1))
		}
		if err != nil {
			return fail(err)
		}
		return "", nil
	case "eul32.add", "eul32.remove":
		sender, err := parseSender(address)
		if p := findProfile(strings.ToUpper(strings.TrimSpace(strArg(p, 1)))); address == "" && method == "eul32.add" && p != nil && p.alone() {
			sender, err = 0, nil // it never says who it is
		}
		if err == nil && method == "eul32.add" {
			if err = h.addDevice(sender, strArg(p, 1), strArg(p, 2), cameByHand); err == nil && sender != 0 {
				h.askFor(h.devices[sender], -1)
			}
		} else if err == nil {
			err = h.removeDevice(sender)
		}
		if err != nil {
			return fail(err)
		}
		return "", nil
	}
	return nil, &Fault{-32601, method + ": unknown method"}
}

// obeys is the ID a device knows the gateway by, "" if nothing is sent to it, it knows none, or nobody can choose another: one that
// uses Smart Acknowledge.
func (d *device) obeys() string {
	if !d.p.sends() || d.As < firstBase {
		return ""
	}
	return senderLabel(d.As)
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

// strangers are the senders that are no devices yet, the last one heard first.
func (h *hub) strangers() A {
	list := make([]candidate, 0, len(h.candidates))
	for _, c := range h.candidates {
		list = append(list, c)
	}
	slices.SortFunc(list, func(a, b candidate) int { return b.LastSeen.Compare(a.LastSeen) })
	out := A{}
	for _, c := range list {
		m := M{"sender": senderLabel(c.Sender), "address": senderAddress(c.Sender), "acts": c.acts && !c.keys,
			"rorg": int(c.RORG), "profile": c.Profile, "teach": c.Teach, "maker": c.Maker, "last_seen": stamp(c.LastSeen),
			"count": c.Count, "dbm": c.Strength, "packet": c.Packet, "data": c.data}
		if d := h.devices[c.Sender]; d != nil {
			m["was"] = d.Name
		}
		if s := h.bonds[c.Sender].secured(); s != nil {
			m["secured"] = s
		}
		out = append(out, m)
	}
	return out
}

// advice says what to do about a device that does not obey, "" if there is nothing to say.
func (h *hub) advice(d *device) string {
	teach, b := d.p.first("teach") != nil, h.bonds[d.radio()]
	if s := b.advice(); s != "" {
		return s
	}
	number := ""
	if d.nameless() {
		number = " If it does report something, enter its ID, under Its ID."
	}
	switch encrypted := b != nil && b.Out.Key != nil; {
	case b.locked() && d.p.sends() && !d.p.alone():
		return "It encrypts what it sends. This version listens to such devices, but cannot send them anything."
	case encrypted && h.module.Base != 0 && !h.module.sends(d.As):
		return h.obeysAnother(d, "set it to learn an encrypted sensor once more, then tell it the key, under Encryption.")
	case encrypted && b.OldOut && (d.is("UNREACH") || d.Heard.IsZero()):
		return "The key by which it is told what to do is from a backup, so it may expect another counter. Set it to learn an encrypted sensor, then tell it the key once more, under Encryption."
	case encrypted && !d.Heard.IsZero() && b.unheard() > mostUnheard:
		return fmt.Sprintf("It has not answered to the last %d encrypted telegrams. If it had no power, it does not know the counter any more: set it to learn an encrypted sensor, then tell it the key once more, under Encryption.", b.unheard())
	case d.valve != nil && (d.As == 0 || h.module.Base == 0 || h.module.has(d.As)):
		return h.remarks(d)
	case d.panel != nil && (d.As == 0 || h.module.Base == 0 || h.module.has(d.As)):
		return h.hint(d)
	case d.lesson != "":
		return d.lesson
	case teach && d.As == 0:
		return "It does not know this gateway yet. Set it to learn, as its manual says, then send it the teach-in telegram."
	case teach && h.module.Base != 0 && !h.module.sends(d.As):
		return h.obeysAnother(d, "set it to learn once more, then send it the teach-in telegram.")
	case d.p.alone() && h.module.Base != 0 && !h.module.sends(d.As):
		return h.obeysAnother(d, "set that device to learn once more, then send it something from here.")
	case h.module.Base != 0 && d.As >= firstBase && !h.module.has(d.As):
		return h.obeysAnother(d, "pair it once more.")
	case h.module.Base != 0 && d.As != 0 && !h.module.has(d.As): // it knows a gateway by its own ID, and that one stays
		return fmt.Sprintf("It obeys the gateway %s, but this one is %s. Pair it once more.", senderLabel(d.As), senderLabel(h.module.Chip))
	case d.p.timed() && d.is("UNREACH") && !d.cut:
		return "It did not say that it has done what it was told last. What stands here is what it was told."
	case d.p.timed() && d.Channels[1].Type == "BLIND" && (d.takes(1, goesUp) == 0 || d.takes(1, goesDown) == 0):
		return "Enter how long it takes all the way up and down. Until then it can only be sent to the ends, and 50 % stands for somewhere in between."
	case d.accounts[1] != nil && d.accounts[1].guess:
		return "Where it stands is only a guess: a telegram was tried here, or the gateway went away just when something was sent, or the system stopped without notice, and nobody knows what the blind has done then. Once it has been all the way up or down this is over."
	case d.p.timed() && d.Heard.IsZero() && strings.HasPrefix(d.Profile, "ELTAKO-"):
		return "It has never sent anything. What stands here is what it was told. Eltako supplies actuators such as the FSR61NP and the FSR71NP with their confirmation telegrams switched off; the manual tells how to switch them on at the device." + number
	case d.p.timed() && d.Heard.IsZero() && len(d.p.Cases) > 0 && !d.p.virtual():
		return "It has never sent anything. What stands here is what it was told." + number
	case teach && d.p.answers() && d.is("UNREACH") && !d.cut:
		return "It does not answer. If it has power and is not too far away, it may not have learned this gateway: set it to learn, as its manual says, then send it the teach-in telegram once more."
	case d.p.answers() && d.is("UNREACH") && !d.cut:
		return "It does not answer. If it has power and is not too far away, it may not know this gateway: start pairing, then press its teach-in key."
	}
	for name := range d.unsure {
		if strings.HasSuffix(name, ".LEVEL") && d.p.timed() {
			return "Nobody knows where it stands. Send it all the way up or down once."
		} else if strings.HasSuffix(name, ".LEVEL") {
			return "It says that it does not know where it stands. Send it all the way up or down; if that does not help, its manual tells how to calibrate it."
		}
	}
	return d.doubted()
}

// listed is what the settings page shows of the devices: also the readings that are only kept.
func (h *hub) listed() A {
	list := h.sorted()
	slices.SortStableFunc(list, func(a, b *device) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	out := A{}
	for _, d := range list {
		values, settings := A{}, A{}
		for i, c := range d.Channels {
			for _, p := range c.DPs {
				r, fresh := d.Values[valueKey(i, p.Key)]
				if !fresh {
					var ok bool
					if r, ok = d.Kept[valueKey(i, p.Key)]; !ok {
						continue
					}
				}
				values = append(values, M{"channel": i, "key": p.Key, "label": p.Label, "value": r.V, "text": p.text(r.V), "unit": p.Unit, "at": stamp(r.T), "kept": !fresh})
			}
		}
		for i := -1; i < len(d.Channels); i++ {
			for _, p := range d.settings(i) {
				words := p.Words
				if words == nil {
					words = []string{}
				}
				settings = append(settings, M{"channel": i, "key": p.Key, "label": p.Label, "type": p.Type, "unit": p.Unit,
					"min": p.Min, "max": p.Max, "usual": p.text(p.Default), "value": d.setting(i, p.Key), "words": words,
					"in_device": p.InDevice, "known": p.InDevice && d.known(i, p.Key), "keeps": p.InDevice && d.p.keeps(i, p.Key)})
			}
		}
		silence := ""
		if wait := d.patience(); wait > 0 {
			silence = fmt.Sprintf("%.0f min", wait.Minutes())
			if wait >= 3*time.Hour {
				silence = fmt.Sprintf("%.0f h", wait.Hours())
			}
		}
		rooms := A{}
		if d.valve != nil {
			rooms = h.thermometers()
		}
		m := M{"address": d.Address, "sender": senderLabel(d.radio()), "name": d.Name, "profile": d.Profile, "title": d.p.Title,
			"room": d.Room, "rooms": rooms, "measures": d.Channels[min(1, len(d.Channels)-1)].find("INTERNAL_TEMPERATURE") != nil,
			"heard": stamp(d.Heard), "unreachable": d.is("UNREACH"), "patience": silence, "asked": d.p.answers(), "advice": h.advice(d), "values": values, "settings": settings,
			"obeys": d.obeys(), "foreign": h.module.Base != 0 && !h.module.sends(d.As), "knows": h.obeysIt(d), "try": d.p.sends(), "teach": d.p.first("teach") != nil, "learn": d.p.first("learn") != nil && d.As != 0}
		echo := A{}
		for _, number := range d.echo {
			echo = append(echo, senderLabel(number))
		}
		m["number"] = M{"says": len(d.p.Cases) > 0, "none": d.nameless(), "former": senderLabel(d.Sender), "changed": d.Radio != 0, "paired": d.p.sends() && !d.p.alone(), "echo": echo}
		if d.valve != nil || d.panel != nil {
			m["replies"] = M{"sent": d.replies.sent, "late": d.replies.late}
		}
		b := h.bonds[d.radio()]
		if s := b.secured(); s != nil {
			m["secured"] = s
		}
		if m["can_encrypt"] = d.p.alone(); b != nil && b.Out.Key != nil {
			m["encrypted"] = stamp(b.Told)
		}
		channels := A{}
		for i := 1; i < len(d.Channels); i++ {
			channels = append(channels, M{"type": d.Channels[i].Type, "sign": d.sign(i), "ending": d.ending(i)})
		}
		m["channels"], m["plain"] = channels, d.Name == d.p.plainName(d.Sender)
		out = append(out, m)
	}
	for _, u := range h.unusable {
		out = append(out, M{"address": senderAddress(u.Sender), "sender": senderLabel(u.radio()), "name": u.Name, "profile": u.Profile, "why": u.why})
	}
	return out
}

// thermometers are the channels a valve can go by.
func (h *hub) thermometers() A {
	out := A{}
	for _, d := range h.sorted() {
		channels := []int{}
		for ch := 1; ch < len(d.Channels); ch++ {
			if d.measures(ch) != "" {
				channels = append(channels, ch)
			}
		}
		for _, ch := range channels {
			name := d.Name
			if len(channels) > 1 {
				name = fmt.Sprintf("%s, channel %d", name, ch)
			}
			out = append(out, M{"address": fmt.Sprintf("%s:%d", d.Address, ch), "name": name})
		}
	}
	return out
}
