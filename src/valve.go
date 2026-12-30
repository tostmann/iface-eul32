// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"
)

// A radiator valve sleeps. Every few minutes it wakes up, says how it is, listens for half a second or a whole one and sleeps again:
// at any other time it hears nothing. So what the user wants of it holds until he wants something else, and every telegram of the
// valve is answered at once with all of that. If an answer gets lost, the next one makes up for it.
//
// The profiles leave open what a valve does with some of the bytes, and the makers' valves differ. What the addon reckons
// with:
//
//	A5-20-01  Kieback&Peter MD15   regulates by itself, with a set point and the temperature of the room
//	          Thermokon SAB05      the same
//	          Thermokon SAB+       gets positions, and is not known to do anything else
//	          Micropelt MVA-002    knows positions only: a set point would open it wide
//	          Micropelt MVA004     regulates by itself; without a sensor in the room it wants 0 for its temperature, and takes
//	                               any other number for one
//	A5-20-04  HORA SmartDrive MX   the addon regulates; the valve does so only when it hears no answers any more
//	A5-20-06  Micropelt MVA009     like the MVA004, and has a dial
//
// Without answers each of these goes on by itself, at about 20 °C or at least half open.

const (
	kieback   = 0x00a
	thermokon = 0x002
	micropelt = 0x049

	listens    = 400 * time.Millisecond // the whole answer has to be there within half a second. So it has in a mailbox, see fetchesAfter
	airing     = 30 * time.Minute       // so long a window counts as open: by then MD15 and SAB05 open again, too
	stillWarm  = time.Hour              // so long a valve stays as it is when nobody knows how warm it is
	frostPlace = 30                     // … then it is open so wide at least, in percent
	frostBegin = 6                      // °C: where it is as cold as that a valve is open, whatever was ordered, …
	frostEnd   = 8                      // … until it is as warm as that. Most valves see to that by themselves
	mountsFor  = 24 * time.Hour         // so long a valve stands open to be mounted, then nobody thinks of it any more
	stuck      = 21 * 24 * time.Hour    // a valve that has stood still for so long is moved
	quietFor   = 130 * time.Minute      // a valve that has missed some answers reports only once an hour
	lookBack   = 30 * time.Minute       // the time from which the controller sees how fast a room warms up …
	lookAhead  = 15 * time.Minute       // … and how far it looks ahead: a radiator is still warm when the valve has closed
	usualShare = 20                     // what a valve needs to keep a room warm, in percent, until the controller knows better
	usualWarm  = 20                     // °C, until somebody wants something else
	leastRest  = 55 * time.Second       // no valve wakes up more often by itself: the MD15 does each minute, if somebody wants that
	onceAgain  = 2 * time.Second        // if nobody answers when somebody has turned the dial, an MVA009 says so once more after a second. If it does not, it has heard the answer
	uneven     = 0.1                    // it may come so much sooner or later than usual, as a share of that
	mostTurned = 5                      // K, so much the dial of an MVA009 turns at a time, and always whole degrees
	beginsWith = 21                     // °C, its set point after a reset, and where its dial starts if it has heard nothing for long
)

const (
	controllerAutomatic = iota
	controllerInValve
	controllerInAddon
)

// valve is what the user wants of a radiator valve, and what the addon has to remember of it: the first answer after a restart
// has to be right.
type valve struct {
	Want    float64       `json:"want"`              // the set point …
	Place   float64       `json:"place,omitempty"`   // … or the position, …
	Fixed   bool          `json:"fixed,omitempty"`   // … if that is what the user wants
	Summer  bool          `json:"summer,omitempty"`  // it is to rest
	Open    bool          `json:"open,omitempty"`    // it is being mounted, …
	Shut    time.Time     `json:"shut,omitzero"`     // … until then at most
	Run     bool          `json:"run,omitempty"`     // it is to look for its ends, once
	Asked   bool          `json:"asked,omitempty"`   // somebody has said what he wants, else the valve's own set point counts
	Pending bool          `json:"pending,omitempty"` // the last order has not gone out yet
	Sent    float64       `json:"sent,omitempty"`    // the set point the valve got last, 0: none
	Held    []float64     `json:"held,omitempty"`    // … and what it may still have instead: the one it said last, and if that was from the dial also the one before; 0: it said none
	Bias    float64       `json:"bias,omitempty"`    // what the user's correction had added to the one it got
	Able    bool          `json:"able,omitempty"`    // a valve of Micropelt has shown that it can regulate
	Share   float64       `json:"share"`             // the integral part of the addon's controller, …
	Learned bool          `json:"learned,omitempty"` // … and that has reckoned
	Ran     bool          `json:"ran,omitempty"`     // it was told to look for its ends, and begins with a set point of its own
	Rest    time.Duration `json:"rest,omitempty"`    // how long it sleeps usually
	Heard   time.Time     `json:"heard,omitzero"`    // its last telegram, …
	Beat    time.Time     `json:"beat,omitzero"`     // … and the last one that came by itself
	Stood   float64       `json:"stood,omitempty"`   // the position it was in …
	Since   time.Time     `json:"since,omitzero"`    // … when it moved last

	orders int           // so many there were: an answer that waits may be older than the last one
	gap    time.Duration // how long it slept the last time, …
	odd    time.Duration // … and if that fitted nothing: it may be a new rhythm
	woken  bool          // it came sooner: somebody is at the valve
	turned bool          // its last telegram was from the dial, and the answer to that had a set point
	window bool          // the window was open the last time
	shift  float64       // what the dial has asked for, in K
	cold   bool          // there is danger of frost, in the room or at the valve
	felt   time.Time     // when anybody knew the temperature last
	opened time.Time     // the window
	source string        // the thermometer the controller goes by
	past   []warmth      // … and what it has said within lookBack
	came   time.Time     // when the controller reckoned last
	told   string        // why a telegram was not answered, so that the log says it only once
}

// warmth is a temperature of a room at a time.
type warmth struct {
	at time.Time
	t  float64
}

func newValve() *valve { return &valve{Want: usualWarm, Share: usualShare} }

// replies says whether devices of this kind sleep and have to be answered.
func (p *profile) replies() bool { return p.first("reply") != nil }

// controls says whether valves of this kind can regulate by themselves: then there is an answer without a position.
func (p *profile) controls() bool {
	m := p.message("reply", 1, "SET_POINT_TEMPERATURE")
	return m != nil && !m.carries("VALVE_STATE")
}

// regulates says whether this one does. If the addon does not know its maker, or it may be an MVA-002 or an SAB+, the addon does
// it: every valve knows positions.
func (d *device) regulates() bool {
	if !d.p.controls() {
		return false
	}
	switch d.setting(1, "CONTROLLER") {
	case controllerInValve:
		return true
	case controllerInAddon:
		return false
	}
	switch {
	case d.Profile == "A5-20-06": // Micropelt has made that one for valves that can
		return true
	case d.Maker == micropelt:
		return d.valve.Able
	}
	return d.Maker == kieback
}

// serves says whether the valve knows the bits for service: MD15 and SAB05 do. Micropelt's want zeros there, and look for
// their ends by themselves.
func (d *device) serves() bool {
	return d.p.first("service") == nil && d.p.message("reply", 1, "REFERENCE_RUN") != nil || d.p.first("service") != nil && (d.Maker == kieback || d.Maker == thermokon)
}

// minds says whether the valve takes its own thermometer if it is told no temperature.
func (d *device) minds() bool { return d.Maker == micropelt || d.Profile == "A5-20-06" }

// quiet is how long a valve may be silent before it counts as gone.
func (d *device) quiet() time.Duration {
	rest := time.Duration(0)
	if every, ok := d.setting(1, "RADIO_INTERVAL").(int); ok {
		rest = []time.Duration{0, 0, 0, 0, 0, 0, time.Hour, 2 * time.Hour}[every]
	}
	if d.valve.Summer {
		rest = 9 * time.Hour // HORA; Micropelt's report every 8 hours then, Thermokon's every hour
	}
	return max(3*rest, quietFor)
}

// last is the newest value of a datapoint, also if it is only kept.
func (d *device) last(name string) (stamped, bool) {
	r, ok := d.Values[name]
	if !ok {
		r, ok = d.Kept[name]
	}
	return r, ok
}

// thermometer finds the channel the user has chosen for the temperature of the room. With the hub's lock.
func (h *hub) thermometer(d *device) (*device, string) {
	address, ch, _ := splitAddress(d.Room)
	for _, o := range h.devices {
		if o.Address == address && ch > 0 && ch < len(o.Channels) {
			return o, o.measures(ch)
		}
	}
	return nil, ""
}

// measures is the value by which a channel tells the temperature of a room, "" if it does not.
func (d *device) measures(ch int) string {
	for _, key := range []string{"TEMPERATURE", "ACTUAL_TEMPERATURE"} {
		if d.valve == nil && d.Channels[ch].find(key) != nil {
			return valueKey(ch, key)
		}
	}
	return ""
}

// felt is the temperature a valve goes by.
type felt struct {
	t      float64
	source string // where it comes from, "": nobody knows it
	own    bool   // it is the valve's own thermometer
	old    bool   // … and now the valve said something else: that its battery is weak, for one
	silent bool   // the sensor in the room should have said something

	at    float64 // what the valve itself measures …
	knows bool    // … if it does
}

// feel looks for it: the sensor the user has chosen, else what a program writes, else the valve's own. With the hub's lock.
func (h *hub) feel(d *device, now time.Time) (f felt) {
	limit := time.Duration(d.amount(1, "ROOM_TEMPERATURE_TIMEOUT")) * time.Minute
	knew := func(at time.Time) {
		if v := d.valve; at.After(v.felt) {
			v.felt = at
		}
	}
	try := func(r stamped, known bool, source string) {
		if known {
			knew(r.T)
		}
		switch {
		case known && now.Sub(r.T) < limit:
			f.t, f.source = asFloat(r.V), source
		case h.connected && now.Sub(h.since) >= limit: // it had the time to say something
			f.silent = true
		}
	}
	if d.Room != "" {
		o, name := h.thermometer(d)
		if r := (stamped{}); o != nil {
			r, known := o.last(name)
			try(r, known, d.Room)
		} else {
			try(r, false, d.Room)
		}
	} else if r, known := d.last(valueKey(1, "ROOM_TEMPERATURE")); known {
		try(r, known, "program")
	}
	if r, known := d.Values[valueKey(1, "INTERNAL_TEMPERATURE")]; known && !d.is("ERROR_SENSOR") {
		knew(r.T)
		if f.at, f.knows = asFloat(r.V)+d.amount(1, "TEMPERATURE_OFFSET"), now.Sub(r.T) < stillWarm; f.source == "" && f.knows {
			f.t, f.source, f.own, f.old = f.at, "valve", true, r.T.Before(now)
		}
	}
	return f
}

// chilled says whether something may freeze. A sensor may be in another room, or beside a lamp, but the pipe is where the valve is:
// so it counts what either of them says.
func (d *device) chilled(f felt) bool {
	limit := float64(frostBegin)
	if d.valve.cold {
		limit = frostEnd
	}
	return d.freezes() || f.source != "" && f.t < limit || f.knows && f.at < limit
}

// freezes says whether the valve has reported danger of frost instead of a temperature. The SmartDrive MX does so
// below 10 °C.
func (d *device) freezes() bool {
	name := valueKey(0, "ERROR_VALVE")
	p, at := d.datapoint(name), d.Values[name].V
	return p != nil && at == slices.Index(p.Words, "FROST_PROTECTION")
}

// warm shows the temperature the valve goes by, and whether the sensor in the room is missing. With the hub's lock.
func (h *hub) warm(d *device, now time.Time) felt {
	f := h.feel(d, now)
	if name := valueKey(1, "ACTUAL_TEMPERATURE"); f.source != "" {
		p := d.datapoint(name)
		h.report(d, 1, p.Key, math.Round(10*max(asFloat(p.Min), min(asFloat(p.Max), f.t)))/10, now)
		delete(d.unsure, name)
	} else {
		if !d.valve.Heard.IsZero() { // else it may still say it
			d.unsure[name] = true
		}
		delete(d.Values, name)
		delete(d.Kept, name)
	}
	if d.Values[valueKey(0, "ERROR_ROOM_SENSOR")].V != f.silent {
		h.report(d, 0, "ERROR_ROOM_SENSOR", f.silent, now)
	}
	h.stand(d, now)
	return f
}

// warmed tells the valves that go by this channel. With the hub's lock.
func (h *hub) warmed(o *device, ch int, now time.Time) {
	if o.valve != nil || o.measures(ch) == "" {
		return
	}
	address := fmt.Sprintf("%s:%d", o.Address, ch)
	for _, d := range h.devices {
		if d.valve != nil && d.Room == address {
			h.warm(d, now)
		}
	}
}

// chooseRoom has a valve go by the thermometer of another device, or with "" by its own. With the hub's lock.
func (h *hub) chooseRoom(d *device, address string) error {
	before := d.Room
	if d.valve == nil {
		return errors.New("this is no valve")
	}
	if d.Room = address; address != "" {
		if o, name := h.thermometer(d); o == nil || name == "" {
			d.Room = before
			return fmt.Errorf("%s does not measure the temperature of a room", address)
		}
	}
	if err := h.saveDevices(); err != nil {
		d.Room = before
		return err
	}
	for _, values := range []map[string]stamped{d.Values, d.Kept} { // what a program has written no longer counts
		delete(values, valueKey(1, "ROOM_TEMPERATURE"))
	}
	h.noted()
	h.warm(d, h.clock.Now())
	return nil
}

// keeps says whether somebody keeps the set point: not if the user wants a position, and not while nobody knows how warm it is.
func (d *device) keeps() bool {
	return !d.valve.Fixed && !d.unsure[valueKey(1, "ACTUAL_TEMPERATURE")]
}

// stand shows what the addon keeps for a valve. One that does not know the gateway gets no answers, so there is nothing to show.
// With the hub's lock.
func (h *hub) stand(d *device, now time.Time) {
	if d.panel != nil {
		h.waiting(d)
	}
	if d.valve == nil || d.As == 0 {
		return
	}
	v := d.valve
	for _, x := range []struct {
		key   string
		value any
	}{{"SET_POINT_TEMPERATURE", v.Want}, {"REGULATING", d.keeps()}, {"SUMMER_MODE", v.Summer}, {"MOUNTING", v.Open}, {"ORDER_PENDING", v.Pending}} {
		if name := valueKey(1, x.key); d.datapoint(name) != nil && d.Values[name].V != x.value {
			h.report(d, 1, x.key, x.value, now)
		}
	}
}

// ordered notes that a valve is to hear something new. With the hub's lock.
func (h *hub) ordered(d *device) {
	if d.valve.orders++; d.As != 0 {
		d.valve.Pending = true
		h.stand(d, h.clock.Now())
		h.endsChanged(endsDelay)
	}
}

// order takes what the user wants of a valve: all of a call, or nothing. With the hub's lock.
func (h *hub) order(d *device, wanted map[string]float64) error {
	v, before := *d.valve, d.valve.Want
	set, sets := wanted["SET_POINT_TEMPERATURE"]
	place, places := wanted["VALVE_STATE"]
	open, mounts := wanted["MOUNTING"]
	summer, seasons := wanted["SUMMER_MODE"]
	room, rooms := wanted["ROOM_TEMPERATURE"]
	_, runs := wanted["REFERENCE_RUN"]
	now := h.clock.Now()
	switch {
	case len(wanted) == 0:
		return nil
	case d.As == 0:
		return errors.New("the valve does not know this gateway yet, so it gets no answers: pair it, on the addon's page")
	case sets && places:
		return errors.New("either a set point or a position")
	case runs && !d.serves() && d.Maker == micropelt:
		return errors.New("this valve looks for its ends by itself, and cannot be told to")
	case runs && !d.serves():
		return errors.New("only valves of Kieback&Peter and Thermokon get this order: others may take it for something else")
	case rooms && d.Room != "":
		return errors.New("the temperature of this room comes from a sensor: it was chosen on the addon's page")
	}
	if sets {
		v.Want, v.Fixed = d.allowed(set), false
	}
	if places {
		v.Place, v.Fixed = place, true
	}
	if seasons {
		v.Run = v.Run || v.Summer && summer == 0 && !d.p.controls() // it stood open all the time
		v.Summer = summer != 0
	}
	if mounts {
		v.Run = v.Run || v.Open && open == 0 && d.serves() // it has to look for its ends after that
		if v.Open, v.Shut = open != 0, (time.Time{}); v.Open {
			v.Shut = now.Add(mountsFor)
		}
	}
	v.Run = v.Run || runs
	if rooms {
		h.report(d, 1, "ROOM_TEMPERATURE", room, now)
		h.warm(d, now)
	}
	if sets || places || mounts || seasons || runs {
		v.Asked = v.Asked || sets
		*d.valve = v
		h.ordered(d)
	}
	if sets && v.Want == before { // whoever has ordered it waits for that
		h.tell(d, 1, "SET_POINT_TEMPERATURE", v.Want)
	}
	if r, known := d.Values[valueKey(1, "VALVE_STATE")]; places && known { // it stands where it stands until it has heard of it
		h.tell(d, 1, "VALVE_STATE", r.V)
	}
	return nil
}

// allowed is the set point a valve can have next to the wanted one: those with a dial know steps of half a degree.
func (d *device) allowed(t float64) float64 {
	p := d.Channels[1].find("SET_POINT_TEMPERATURE")
	if d.p.tells(p.Key) {
		t = math.Round(2*t) / 2
	}
	return max(asFloat(p.Min), min(asFloat(p.Max), t))
}

// other says whether a value means something else than the profile says, so that it is not shown as it is.
func (d *device) other(x reading) bool {
	switch {
	case d.valve == nil:
	case x.Key == "LOW_BAT":
		return d.Maker == micropelt // the MVA-002 has no battery and always says "low"
	case x.Key == "SET_POINT_TEMPERATURE":
		return d.As != 0 // the addon keeps it
	}
	return false
}

// dialled takes the set point a valve reports, and says whether somebody has turned the dial. It has the one of the last answer,
// or, if that got lost, the one it had before; any other one is from the dial. The one before leaves a doubt, for somebody may
// have turned it right back; but that makes the valve report at once, whatever its rhythm. With the hub's lock.
func (h *hub) dialled(d *device, told float64) bool {
	v := d.valve
	near := func(t float64) bool { return math.Abs(told-t) < 0.25 }
	switch {
	case v.Sent == 0 && !v.Asked: // the first thing it says: so it is
	case near(v.Sent), // it has heard that
		v.Ran,                           // it begins with a set point of its own
		v.Sent == 0 && len(v.Held) == 0, // it has not heard of the order yet
		!d.turns(told),
		!v.woken && slices.ContainsFunc(v.Held, near):
		h.holds(d, told, v.woken) // at an odd time that may be from the dial all the same
		return false
	}
	v.Asked = true
	h.holds(d, told, true)
	if want := d.allowed(told + v.Bias); want != v.Want {
		v.Want = want
		h.ordered(d)
	}
	return true
}

// turns says whether the dial can have got the valve to the set point it reports. Of the MVA009 it is known what that does; where the
// dial cannot be the reason the valve has not heard of the last order, or somebody has reset it.
func (d *device) turns(told float64) bool {
	v := d.valve
	near := func(t float64) bool { return math.Abs(told-t) < 0.25 }
	from := func(t float64) bool {
		by := math.Abs(told - t)
		return by < mostTurned+0.25 && math.Abs(by-math.Round(by)) < 0.25
	}
	switch old := slices.ContainsFunc(v.Held, near); {
	case !d.p.tells("SET_POINT_SHIFT"): // a SmartDrive
		return true
	case d.is("ERROR_RADIO"): // it has been alone for long, and still has what it had, or begins with its own one
		return !old && !near(beginsWith) && (from(beginsWith) || from(v.Sent) || slices.ContainsFunc(v.Held, from))
	case old:
		return from(v.Sent)
	case near(beginsWith):
		return from(v.Sent) || slices.ContainsFunc(v.Held, from)
	}
	return true
}

// holds notes the set point a valve has. One from the dial of an MVA009 counts there when the answer says so:
// until then it may go back to what it had before. At a SmartDrive MX it counts at once.
// With the hub's lock.
func (h *hub) holds(d *device, told float64, dial bool) {
	v, held := d.valve, []float64{told}
	if dial && !v.silent() && d.Profile != "A5-20-04" {
		held = slices.Clip(v.Held)
		for _, t := range []float64{v.Sent, told} { // it may have heard the last order, though it has not said so yet
			if t != 0 && !slices.Contains(held, t) {
				held = append(held, t)
			}
		}
	}
	if !slices.Equal(held, v.Held) {
		v.Held = held
		h.endsChanged(endsDelay)
	}
}

// silent says that there was no set point in its last telegram: whatever it says next is from the dial.
func (v *valve) silent() bool { return len(v.Held) == 1 && v.Held[0] == 0 }

// awake goes on when a valve has reported: now it listens. With the hub's lock.
func (h *hub) awake(d *device, readings []reading, now time.Time) {
	v, said, dial := d.valve, false, false
	if v.turned && now.Sub(v.Heard) > onceAgain { // it has not said it once more, so it has heard the answer
		v.Held = []float64{v.Sent}
	}
	rest, beat := v.Rest, v.Beat
	v.rhythm(now, d.setting(1, "RADIO_INTERVAL") == 0)
	for _, x := range readings {
		if x.Key == "WINDOW_OPEN" && (x.Value != 0) != v.window { // it reports that at once, too
			v.window, v.woken = !v.window, false
		}
	}
	for _, x := range readings {
		switch {
		case x.Key == "LOW_BAT" && d.Maker == micropelt && x.Value == 0 && !v.Able: // the MVA004 says there once more how full its storage is
			v.Able = true
			h.endsChanged(endsDelay)
		case x.Key == "SET_POINT_TEMPERATURE" && d.As != 0:
			said, dial, v.shift = true, h.dialled(d, x.Value), 0
		case x.Key == "SET_POINT_SHIFT" && d.As != 0:
			if x.Value != 0 && (x.Value != v.shift || v.woken && v.gap > onceAgain) {
				v.Want, v.Asked, dial = d.allowed(v.Want+x.Value), true, true
				h.ordered(d)
			}
			v.shift = x.Value
		case x.Key == "VALVE_STATE" && (v.Since.IsZero() || math.Abs(x.Value-v.Stood) >= 20 || v.Ran):
			v.Stood, v.Since = x.Value, now
		}
	}
	if v.turned = dial; dial && !beat.IsZero() { // however well the time fitted
		v.Rest, v.Beat = rest, beat
	}
	if v.Ran {
		v.Ran = false
		h.endsChanged(endsDelay)
	}
	if !said && !v.silent() {
		v.Held = []float64{0}
		h.endsChanged(endsDelay)
	}
	f := h.warm(d, now)
	if v.cold = d.chilled(f); d.As == 0 {
		return
	}
	switch since := now.Sub(v.Since); {
	case v.Open && !now.Before(v.Shut):
		log.Printf("%s has stood open for a day to be mounted: that is over", d.Address)
		v.Open, v.Run = false, v.Run || d.serves()
		h.ordered(d)
	case since >= stuck && !v.Open && !v.Summer && d.Profile == "A5-20-04" && now.Hour() >= 10 && now.Hour() < 17: // the others do that by themselves, and now nobody sleeps
		v.Run = true
	}
	if h.answersWith(d, listens) {
		return
	}
	h.answer(d, f, now)
}

// rhythm notes when a valve reports, and whether somebody has woken it: then it comes sooner than by itself. How evenly it does
// that nobody says of a valve; EnOcean's own modules, such as the STM 550, add a small random offset each time. One that is
// late has slept longer, or a telegram got lost; that says nothing about somebody at the dial. If the addon is wrong there, he sees
// it, but nobody sees that an order is gone. The MVA009 changes its rhythm: from 10 to 5 or 2 minutes when its pipe gets warm.
func (v *valve) rhythm(now time.Time, changes bool) {
	gap, since, odd := now.Sub(v.Heard), now.Sub(v.Beat), v.odd
	near := func(is, to time.Duration) bool { return math.Abs(is.Seconds()/max(1, to.Seconds())-1) <= uneven }
	quicker := func(is time.Duration) bool {
		return changes && (near(is, v.Rest/2) || near(is, v.Rest*2/5) || near(is, v.Rest/5))
	}
	due := func(is time.Duration) bool { // by its rhythm, though some of its telegrams may have got lost
		times := max(1, math.Round(is.Seconds()/max(1, v.Rest.Seconds())))
		return near(is, v.Rest*time.Duration(times))
	}
	v.woken, v.odd = false, 0
	switch {
	case v.Heard.IsZero():
		gap = 0
	case gap < leastRest: // somebody is at it, or it says the same once more after a second, for it has heard no answer
		v.woken = v.gap > onceAgain || !due(since) && !quicker(since) // if it has said so, and its time has come, it has not heard the other answer either
	case near(gap, v.Rest):
		v.Rest = (3*v.Rest + gap) / 4
	case near(since, v.Rest): // it goes on where it was before somebody woke it
		if near(gap, odd) { // or it reports twice as often: then this comes once more
			v.odd = gap
		}
	case v.Rest == 0 || near(gap, odd) || quicker(gap):
		v.Rest = gap
	case quicker(since): // … just when somebody has woken it
		v.Rest = since
	default:
		v.odd, v.woken = gap, gap < v.Rest && !due(since)
	}
	if v.gap, v.Heard = gap, now; !v.woken {
		v.Beat = now
	}
}

// answer tells a valve all the user wants of it. With the hub's lock.
func (h *hub) answer(d *device, f felt, now time.Time) {
	v := d.valve
	r, _ := d.last(valueKey(1, "VALVE_STATE"))
	stands := asFloat(r.V)
	key, what, place, reckoned := "VALVE_STATE", "reply", stands, false
	summer := v.Summer && !v.cold
	switch {
	case v.Open:
		place = 100
		if d.p.message("service", 1, "MOUNTING") != nil && d.serves() {
			what, key = "service", "MOUNTING"
		}
	case v.Run && d.p.first("service") != nil:
		what, key = "service", "REFERENCE_RUN"
	case v.cold && (v.Fixed || !d.regulates()): // no set point is as low as that
		place = 100
	case v.Fixed:
		place = v.Place
	case summer && d.Profile == "A5-20-06": // with a set point it would just stay as it is
		place = 0
	case f.source == "" || f.old && !d.regulates():
		if v.felt.IsZero() { // nobody has ever known it, and somebody needs the time to choose a sensor
			v.felt = now
		}
		if now.Sub(v.felt) >= stillWarm {
			if place = max(stands, frostPlace); v.Learned { // what it usually takes says more than where it just stands
				place = max(v.Share, frostPlace)
			}
		}
	case d.regulates():
		key = "SET_POINT_TEMPERATURE"
	case !summer:
		place, reckoned = v.regulate(d, f, h.aim(d, now), stands, now), true
	}
	if v.source = f.source; !reckoned {
		v.past, v.came = nil, time.Time{}
	}
	m := d.p.message(what, 1, key)
	sent, bias := 0.0, 0.0
	if key == "SET_POINT_TEMPERATURE" && f.own && d.minds() { // it goes by its own thermometer, and nobody can tell it that this one is wrong
		bias = d.amount(1, "TEMPERATURE_OFFSET")
	}
	data, err := m.payload(1, func(name string) (float64, bool) {
		switch name {
		case "SET_POINT_TEMPERATURE":
			sent = h.aim(d, now) - bias
			for _, p := range m.Parts {
				if p.Key == name {
					sent = p.fit(sent)
				}
			}
			return sent, true
		case "VALVE_STATE":
			return math.Round(place), true
		case "ROOM":
			return max(0.3, min(39.8, f.t)), f.source != "" && !(f.own && d.minds()) // 0 and 40 °C may stand for no sensor
		case "SUMMER_MODE":
			return numeric(summer), true
		case "REFERENCE_RUN":
			return numeric(v.Run), true
		case "SERVICE":
			switch {
			case v.Open:
				return 1, true
			case v.Run:
				return 2, true
			}
			return 0, true
		case "WAKE_UP_CYCLE":
			if summer {
				return 8, true
			}
		}
		return numeric(d.setting(1, name)), true
	})
	if err == nil {
		orders, run := v.orders, v.Run && !v.Open
		_, err = h.transmit(d, m, data, rankAnswer, d.Address+":answer", listens, func(err error) { // later it sleeps, or finds the answer the next time
			h.mu.Lock()
			defer h.release()
			h.replied(d, err, orders, run, sent, bias)
		})
	}
	if err != nil {
		h.unanswerable(d, err)
	}
}

// replied notes what became of an answer. With the hub's lock.
func (h *hub) replied(d *device, err error, orders int, run bool, sent, bias float64) {
	v := d.valve
	if err != nil {
		h.unanswerable(d, err)
		return
	}
	d.replies.sent++
	v.told, v.turned = "", v.turned && sent != 0
	if sent != 0 && (v.Sent != sent || v.Bias != bias) {
		v.Sent, v.Bias = sent, bias
		h.endsChanged(endsDelay)
	}
	if run {
		v.Run, v.Ran = false, true
		h.endsChanged(endsDelay)
	}
	if v.Pending && v.orders == orders {
		v.Pending = false
		h.stand(d, h.clock.Now())
		h.endsChanged(endsDelay)
	}
}

// unanswerable says in the log why a valve gets no answer. It will ask again in a few minutes, and nobody wants to read it each time.
func (h *hub) unanswerable(d *device, err error) {
	d.replies.late++
	if d.valve.turned = false; d.valve.told != err.Error() {
		d.valve.told = err.Error()
		log.Printf("%s gets no answer: %v", d.Address, err)
	}
}

// aim is the set point that counts now: a lower one while a window is open, if the user wants that. With the hub's lock.
func (h *hub) aim(d *device, now time.Time) float64 {
	v := d.valve
	if d.Values[valueKey(1, "WINDOW_OPEN")].V != true {
		v.opened = time.Time{}
		return v.Want
	}
	if v.opened.IsZero() {
		v.opened = now
	}
	if low := d.amount(1, "WINDOW_OPEN_TEMPERATURE"); low > 0 && now.Sub(v.opened) < airing {
		return min(v.Want, max(low, asFloat(d.Channels[1].find("SET_POINT_TEMPERATURE").Min)))
	}
	return v.Want
}

// regulate is the addon's own controller: how wide the valve is to be open. It opens by the distance to the set point, as it will
// be a while from now, and by a part that grows as long as there is one. What becomes of it in rooms of several kinds is
// reckoned in TestControllerInRooms.
func (v *valve) regulate(d *device, f felt, want, stands float64, now time.Time) float64 {
	if v.source != f.source { // another thermometer
		v.past, v.came = nil, time.Time{}
	}
	v.past = slices.DeleteFunc(append(v.past, warmth{now, f.t}), func(w warmth) bool { return now.Sub(w.at) > lookBack })
	slope := 0.0 // K in lookAhead
	if first := v.past[0]; now.Sub(first.at) >= lookBack*3/10 {
		slope = (f.t - first.t) * float64(lookAhead) / float64(now.Sub(first.at))
	}
	gain := 100 / d.amount(1, "PROPORTIONAL_BAND")
	p := gain * (want - f.t - slope)
	if t := d.amount(1, "INTEGRAL_TIME"); t > 0 && !v.came.IsZero() {
		more := gain * (want - f.t) * min(now.Sub(v.came), time.Hour).Minutes() / t
		if u := p + v.Share; !(u >= 100 && more > 0 || u <= 0 && more < 0) { // it cannot do more
			v.Share = max(0, min(100, v.Share+more))
		}
	}
	v.came, v.Learned = now, true
	place := max(0, min(100, math.Round(p+v.Share)))
	if math.Abs(place-stands) < d.amount(1, "VALVE_LEAST_MOVE") && place > 0 && place < 100 {
		return stands
	}
	return place
}

// rests says what a valve does with the heating in summer. MD15-CFL-HE and SAB05 close; of the MD15 on the mains, the SAB+ and the
// MVA004 it is only known that they save energy, and nobody can tell them apart from here.
func (d *device) rests() string {
	switch {
	case d.Profile == "A5-20-06":
		return "is closed"
	case d.Profile == "A5-20-04", d.Maker == micropelt && !d.valve.Able:
		return "is wide open"
	}
	return "saves energy, and its manual says whether it closes for that"
}

// fit is the value that really stands in a telegram for the wanted one.
func (p *part) fit(v float64) float64 {
	s := p.Scale
	r, ok := p.raw(max(s[0], min(s[1], v)))
	if !ok {
		return v
	}
	return s[0] + (float64(r)-s[2])*(s[1]-s[0])/(s[3]-s[2])
}

// remarks says what the user should know of a valve, "" if there is nothing. With the hub's lock.
func (h *hub) remarks(d *device) string {
	v, out := d.valve, []string{}
	switch {
	case d.As == 0:
		return "It does not know this gateway yet, so it gets no answers. Start pairing, then press its teach-in key as its manual says."
	case d.is("ERROR_RADIO"):
		out = append(out, "It says that it does not hear the answers. Until it does, it keeps a temperature of its own. Bring the gateway closer, or pair it once more.")
	}
	switch {
	case d.is("ERROR_ROOM_SENSOR"):
		out = append(out, "The sensor in the room is silent.")
	case !v.Fixed && !d.keeps():
		why := "It has no thermometer"
		switch {
		case d.is("LOW_BAT") && d.Maker != micropelt:
			why = "Its battery is weak, and it no longer says how warm it is"
		case d.Channels[1].find("INTERNAL_TEMPERATURE") != nil:
			why = "It does not say how warm it is"
		}
		out = append(out, why+fmt.Sprintf(", so nobody can regulate: for an hour it stays where it stands, then it is open by %d %% at least. Choose a sensor in the room below, or let a program write ROOM_TEMPERATURE.", frostPlace))
	}
	if v.told != "" {
		out = append(out, "Its last telegram got no answer in time: "+v.told+".")
	}
	if v.Summer {
		out = append(out, "Summer: it "+d.rests()+". It reports only every one to nine hours, and hears of an order no sooner. Operating it by hand wakes it.")
	}
	if v.cold && (v.Fixed || v.Summer || !d.regulates()) {
		if d.freezes() {
			out = append(out, "It says that there is danger of frost: until that is over, it heats, whatever was ordered.")
		} else {
			out = append(out, fmt.Sprintf("It is colder than %d °C there: until it is %d °C, the valve heats, whatever was ordered.", frostBegin, frostEnd))
		}
	}
	if v.Open {
		out = append(out, "It stands open to be mounted, for a day at most. Set MOUNTING to off when that is done.")
	}
	if v.Pending {
		when := "when it reports next"
		if left := v.Rest - h.clock.Now().Sub(v.Heard); v.Rest > 0 && left > 0 {
			when = fmt.Sprintf("when it reports next, in about %.0f min", math.Ceil(left.Minutes()))
		}
		out = append(out, "It gets the last order "+when+".")
	}
	return strings.Join(out, " ")
}
