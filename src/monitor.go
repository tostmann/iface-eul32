// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"math"
	"slices"
	"time"
)

// EnOcean devices never say that they are gone, they only fall silent. How long a silence is normal depends on the device:
// a sensor with a solar cell may rest all night. So the addon learns it: the longest silence of a device, half forgotten in a
// week, is its habit, and three times that is too long. It begins with the longest one that is usual for a device of its kind,
// and is never called gone sooner than after that. Only silence while the gateway was there counts.

const (
	watchEvery  = 30 * time.Second
	longestRest = 24 * time.Hour // a longer silence is no habit
	longestWait = 48 * time.Hour
	halfForgot  = 7 * 24 * time.Hour
	warnAfter   = 5 * time.Minute // the gateway is away
)

// usual is the longest silence of a device of this kind while all is well.
func (p *profile) usual() time.Duration {
	if p.Every == 0 {
		return longestRest
	}
	return time.Duration(p.Every) * time.Minute
}

// patience is how long the device may be silent, 0: for ever.
func (d *device) patience() time.Duration {
	switch d.setting(-1, "CYCLIC_INFO_MSG") {
	case cyclicFixed:
		return time.Duration(d.amount(-1, "CYCLIC_TIMEOUT")) * time.Minute
	case cyclicAutomatic:
		if d.valve != nil { // it says how often it reports
			return d.quiet()
		}
		if d.p.answers() { // the addon asks, and once more when there is no answer
			return 2 * max(d.p.usual(), d.round)
		}
		return max(d.p.usual(), min(3*d.gap, longestWait))
	}
	return 0
}

// notice counts a telegram heard now; since is when the gateway came.
func (d *device) notice(now, since time.Time) {
	if !d.seen.IsZero() && !d.seen.Before(since) {
		rest := now.Sub(d.seen)
		d.gap = time.Duration(float64(d.gap) * math.Exp2(-float64(rest)/float64(halfForgot)))
		if rest <= longestRest {
			d.gap = max(d.gap, rest)
		}
	}
	d.seen = now
}

func (h *hub) watch() {
	h.mu.Lock()
	defer h.release()
	if h.closed {
		return
	}
	if !h.begun { // the disk still says that the addon has ended
		h.begun = true
		h.saveWithin(0)
	}
	h.look()
	h.curious()
	h.repeats()
	h.copySoon() // it says how long the addon ran
	h.clock.AfterFunc(watchEvery, h.watch)
}

// repeats says once more what a virtual contact has said last, as real ones do: what listens to it may take it for broken otherwise.
// With the hub's lock.
func (h *hub) repeats() {
	for _, d := range h.sorted() {
		if !slices.Contains(d.p.Own, "REPEAT_EVERY") || h.missing() != nil || d.wishes[valueKey(1, "STATE")] != nil {
			continue
		}
		every, now := time.Duration(d.amount(1, "REPEAT_EVERY"))*time.Minute, h.clock.Now()
		r, known := d.last(valueKey(1, "STATE"))
		if every == 0 || !known || now.Sub(r.T) < every || now.Sub(d.repeated) < every {
			continue
		}
		d.repeated = now
		m := d.p.message("set", 1, "STATE")
		if data, err := m.payload(1, func(string) (float64, bool) { return numeric(d.swapped(1, r.V == true)), true }); err == nil {
			h.transmit(d, m, data, rankQuestion, "", commandPatience, nil)
		}
	}
}

// swapped is what stands in the telegram for on, if the user has said that it is the wrong way round.
func (d *device) swapped(ch int, on bool) bool { return on != (d.setting(ch, "SWAP_KEYS") == true) }

// away notes that the gateway is not there. With the hub's lock.
func (h *hub) away() {
	if h.lost.IsZero() {
		h.lost = h.clock.Now()
	}
}

// outage: without the gateway nobody hears the devices. After some minutes the system tells the administrator. After a quarter
// of an hour nobody knows how the devices are: what they said is only kept, as when the addon was away, and they count as
// unreachable. It is not their fault, so no sticky message stays behind. With the hub's lock.
func (h *hub) outage(now time.Time) {
	if h.lost.IsZero() {
		return
	}
	if now.Sub(h.lost) >= warnAfter && !h.warned && h.config.Endpoint != "" {
		h.warned, h.cleared = true, false
		h.warn(h.lost)
	}
	if now.Sub(h.lost) < stillFresh || h.cut {
		return
	}
	h.cut = true
	for _, d := range h.sorted() {
		if d.speechless() {
			continue
		}
		for name, r := range d.Values {
			switch _, key := splitKey(name); key {
			case "UNREACH", "STICKY_UNREACH", "WORKING", "DIRECTION", "MOTION", "PRESENCE_DETECTION_STATE", "VIBRATION": // these end by themselves
			default:
				d.Kept[name] = r
				delete(d.Values, name)
			}
		}
		if d.patience() > 0 && !d.is("UNREACH") {
			d.cut = true
			h.report(d, 0, "UNREACH", true, now)
		}
	}
	h.noted()
	h.saveWithin(stateDelay)
}

// back: the gateway is there again. With the hub's lock.
func (h *hub) back() {
	h.lost, h.cut = time.Time{}, false
	for _, d := range h.sorted() {
		for ch, a := range d.accounts { // somebody may have moved it meanwhile
			if d.p.tapped() { // … nobody ever hears that
				continue
			}
			d.forgo(ch, h.clock.Now())
			a.sure = false
		}
		h.overdue(d)
		if d.cut {
			d.cut = false
			h.report(d, 0, "UNREACH", false, h.clock.Now())
		}
	}
	if !h.cleared { // the message may be there since the last run
		h.warned, h.cleared = false, true
		h.unwarn()
	}
}

// unreachable says so of a device. With the hub's lock.
func (h *hub) unreachable(d *device) {
	for _, key := range []string{"UNREACH", "STICKY_UNREACH"} {
		if !d.is(key) {
			h.report(d, 0, key, true, h.clock.Now())
		}
	}
}

// look finds what did not happen: devices that fell silent, and motion nobody took back. With the hub's lock.
func (h *hub) look() {
	now := h.clock.Now()
	h.outage(now)
	for _, d := range h.sorted() {
		if wait := d.patience(); wait > 0 && h.connected && !d.is("UNREACH") {
			from := h.since
			if d.seen.After(from) {
				from = d.seen
			}
			if now.Sub(from) >= wait {
				h.unreachable(d)
			}
		}
		for i := range d.Channels {
			for _, key := range []string{"MOTION", "PRESENCE_DETECTION_STATE", "VIBRATION"} {
				r := d.Values[valueKey(i, key)]
				if r.V != true {
					continue
				}
				if wait := time.Duration(d.amount(i, "MOTION_TIMEOUT")) * time.Minute; wait > 0 && now.Sub(r.T) >= wait {
					h.report(d, i, key, false, now)
				}
			}
		}
	}
}

// is says whether a state of the maintenance channel holds.
func (d *device) is(key string) bool { return d.Values[valueKey(0, key)].V == true }

// complaints are the states of the maintenance channels the user should know of. openccu-lite learns them from events only,
// so whoever subscribes gets them once more.
func (h *hub) complaints() A {
	out := A{}
	for _, d := range h.sorted() {
		for _, p := range d.Channels[0].DPs {
			if v := d.Values[valueKey(0, p.Key)].V; p.Flags&flagService != 0 && v != nil && v != false && v != 0 {
				out = append(out, A{d.Address + ":0", p.Key, v})
			}
		}
	}
	return out
}

// battery judges the battery of a device that only tells its voltage or level. With the hub's lock.
func (h *hub) battery(d *device, at time.Time) {
	if full, known := d.Values[valueKey(1, "ENERGY_STORED")]; d.valve != nil && d.minds() {
		if low := full.V == false; known && d.Values[valueKey(0, "LOW_BAT")].V != low {
			h.report(d, 0, "LOW_BAT", low, at)
		}
		return
	}
	if d.p.tells("LOW_BAT") || d.datapoint(valueKey(0, "LOW_BAT")) == nil {
		return
	}
	level, known := d.Values[valueKey(0, "OPERATING_VOLTAGE")]
	if !known {
		level, known = d.Values[valueKey(0, "BATTERY_LEVEL")]
	}
	limit := d.amount(-1, "LOW_BAT_LIMIT")
	low := known && limit > 0 && asFloat(level.V) <= limit
	if before, was := d.Values[valueKey(0, "LOW_BAT")]; known && limit > 0 && !was || was && before.V != low {
		h.report(d, 0, "LOW_BAT", low, at)
	}
}

// moisture adds what follows from temperature and humidity: Magnus formula over water, made for −45 to 60 °C. Beyond it the
// result is rougher, 4 % too much water at 120 °C, but it belongs to the reading; the last one kept would not. 0 % stands for
// everything below half a percent.
func (h *hub) moisture(d *device, ch int, at time.Time) {
	if d.Channels[ch].find("DEW_POINT") == nil {
		return
	}
	t, okT := d.Values[valueKey(ch, "TEMPERATURE")]
	if !okT {
		t, okT = d.Values[valueKey(ch, "ACTUAL_TEMPERATURE")]
	}
	rh, okRH := d.Values[valueKey(ch, "HUMIDITY")]
	celsius, percent := asFloat(t.V), asFloat(rh.V)
	if !okT || !okRH {
		return
	}
	x := 17.62 * celsius / (243.12 + celsius)
	y := math.Log(max(percent, 0.5)/100) + x
	h.settled(d, reading{ch, "DEW_POINT", 243.12 * y / (17.62 - y)}, at)
	h.settled(d, reading{ch, "ABS_HUMIDITY", 216.7 * percent / 100 * 6.112 * math.Exp(x) / (273.15 + celsius)}, at)
}
