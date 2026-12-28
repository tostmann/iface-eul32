// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"errors"
	"log"
	"math"
	"time"
)

// A blind that has learned a rocker switch knows nothing but its keys. The addon presses them: one to set it off, and when it is where
// it is to be, once more to stop it. Where it is the addon calculates, as for a blind that is told times: see travel.go. Nobody says
// whether anybody has heard a key, and the same one sets it off and stops it. So no press goes out twice, and none to stop it while it
// stands. What the keys do depends on the actuator, and the user has to say which kind it is:
//
//	STARTS_AND_STOPS_WITH_A_TAP   Eltako's FSB14 and FSB61 with a direction switch
//	STARTS_WITH_A_LONG_PRESS      a tap stops it. PEHA's 452 FU-EBI(M) JR, functions 1 and 2. If it has slats, it goes as long as a
//	                              short press lasts: function 1, and Eltako's AUTO 3 for the first 0.7 s
//	RUNS_WHILE_PRESSED            PEHA's function 4, Eltako's AUTO 4
//
// The actuator gives the motor power for longer than the blind needs, perhaps for minutes, and as long as that a key would only switch it
// off. If the user says how long that is, it is switched off before the next way.
//
// Whoever moves it at the wall is not heard. The user can have it go to an end first, so that this does not add up.

const ( // KEY_ACTION
	tapStarts = iota
	longStarts
	runsWhileDown
)

const (
	motorRests = 600 * time.Millisecond                // before it sets off again: Eltako's FSB14 waits for half a second before it turns round
	tapAndTap  = shortTouch + betweenKeys + sendMargin // so long it goes at least if it takes two presses
	sendMargin = 50 * time.Millisecond                 // for the gateway to send that the first key is up
	soonAgain  = 30 * time.Millisecond                 // a key is about to come up
	mostShort  = 500 * time.Millisecond                // a press as long as this is still a short one: Eltako's FSB14 goes on by itself after 0.7 s, and of PEHA's nobody knows when
)

// hand is what the addon plays the keys of one blind with. It has one finger.
type hand struct {
	out    *order    // a press that nobody has sent yet, or nobody knows whether anybody has
	key    *keyDown  // the one that is down …
	since  time.Time // … since then …
	until  time.Time // … until then
	drives bool      // … and the blind goes just as long
	rests  time.Time // before that it does not set off again
	way    int       // the way it went last …
	on     time.Time // … and until then its motor has power, though it is at its end by now …
	off    time.Time // … and until then it may have
	vain   bool      // the last press has only switched that off
	maybe  bool      // it goes, or it stands: nobody knows whether the last press went out, or what it did
}

// powered says until when the motor of a blind has power for certain that has set off then, and from when on it has none: never, if
// the user has not said how long that is. The dial at the device is not exact.
func (d *device) powered(ch int, since time.Time) (on, off time.Time) {
	t := d.span(ch, "ACTUATOR_RUN_TIME")
	if t == 0 || d.setting(ch, "KEY_ACTION") == runsWhileDown {
		return on, off
	}
	about := max(2*time.Second, t/10)
	return since.Add(t - about), since.Add(t + about)
}

// mayRest says that a blind under way is at its end by now, and that nobody knows whether its motor still has power: the same key would
// switch that off, or on again. With the hub's lock.
func (d *device) mayRest(ch int, now time.Time) bool {
	u := d.account(ch).under()
	if u == nil {
		return false
	}
	on, _ := d.powered(ch, u.at)
	from, _ := d.sum(ch)
	to, _ := d.after(ch, from, &trip{way: u.way, ran: now.Sub(u.at)})
	return !now.Before(on) && alike(to.level, endOf(u.way))
}

// perhaps notes that a press may have set the blind off, or stopped it. The next one could do the opposite of what it is to do, so that
// waits until the motor has no power any more. With the hub's lock.
func (d *device) perhaps(ch int, since time.Time) {
	if d.setting(ch, "KEY_ACTION") == runsWhileDown { // that stands when the key is up
		return
	}
	_, off := d.powered(ch, since)
	for _, way := range []int{goesUp, goesDown} {
		if end := since.Add(d.longest(ch, way)); end.After(off) {
			off = end
		}
	}
	d.hand.maybe, d.hand.on, d.hand.off = true, time.Time{}, off
}

// delay is how long the blind takes to set off when a key is down.
func (d *device) delay(ch int) time.Duration { return d.span(ch, "START_DELAY") }

// tapped says whether its blinds know nothing but keys.
func (p *profile) tapped() bool {
	m := p.message("set", 1, "STOP")
	return p.alone() && m != nil && m.Up
}

// holds says how long the key is down that sets the blind off, and whether it goes just as long.
func (d *device) holds(ch int, r *ride) (time.Duration, bool) {
	switch d.setting(ch, "KEY_ACTION") {
	case runsWhileDown:
		return d.delay(ch) + r.lasts, true
	case longStarts:
		return d.span(ch, "LONG_PRESS_TIME"), false
	}
	return shortTouch, false
}

// slatted says whether it has slats.
func (d *device) slatted(ch int) bool { return d.Channels[ch].find("LEVEL_2") != nil }

// short is how long a press can last that is certainly a short one. Whoever has entered a long one that is longer than it has to be has
// not said anything about that.
func (d *device) short(ch int) time.Duration { return min(d.span(ch, "LONG_PRESS_TIME")/2, mostShort) }

// reach says how long a blind goes at least, and that it can go as long as it likes only from then on: with one press it sets off, and
// with another one it stops. Below that there is what a short press can do, as long as that is certainly a short one.
func (d *device) reach(ch int) (least, briefly, freely time.Duration) {
	least = d.unit(ch)
	if !d.p.tapped() {
		return least, 0, least
	}
	switch d.setting(ch, "KEY_ACTION") {
	case tapStarts:
		freely = tapAndTap
	case longStarts:
		long := d.span(ch, "LONG_PRESS_TIME")
		if freely = long + betweenKeys + sendMargin; d.slatted(ch) {
			briefly = d.short(ch) - 2*sendMargin - d.delay(ch)
		}
	}
	if freely = max(least, freely-d.delay(ch)); briefly < least {
		return freely, 0, freely
	}
	return least, briefly, freely
}

// possible is how long the blind goes if it is to go so long, 0: nothing it can do would bring it nearer.
func (d *device) possible(ch int, t time.Duration) time.Duration {
	switch least, briefly, freely := d.reach(ch); {
	case t < least/2:
		return 0
	case t < least:
		return least
	case t <= briefly || t >= freely:
		return t
	case t < (briefly+freely)/2:
		return briefly
	default:
		return freely
	}
}

// done is the answer to an order for which nothing has to go out, or not yet.
func done() *order {
	o := &order{result: make(chan error, 1)}
	o.result <- nil
	return o
}

// stroke makes the next press for a blind that knows only keys, if one is due. With the hub's lock.
func (h *hub) stroke(d *device, w *wish) (*order, error) {
	f, r, u, now := &d.hand, &w.move.ride, d.account(w.ch).under(), h.clock.Now()
	if f.out != nil && h.outbox.take(f.out) { // nobody has heard it, and by now something else is wanted
		f.out.stop()
		f.out.result <- nil
		f.out = nil
	}
	unsure := u != nil && !r.on && (u.vague || f.key != nil && f.key.maybe) // it may stand, so it does not go on, but sets off again
	stop := u != nil && (u.way != r.way || r.on && !r.whole || unsure)
	switch {
	case f.out != nil: // what that does has to be known first
		h.after(d, w, soonAgain, h.goOn)
	case u == nil && r.way == stands && f.maybe && now.Before(f.off) && f.key == nil: // whoever wants it to stop sees it go
		return h.strike(d, w, f.way, true)
	case u == nil && r.way == stands:
		h.after(d, w, 0, h.arrives)
	case u != nil && !stop && (f.key == nil || f.key.stop()): // it goes there already
		r.sent, r.again, r.on = u.at, u.at, true
		if f.key != nil { // it stays down for longer
			hold, drives := d.holds(w.ch, r)
			f.until, f.drives = f.since.Add(hold), drives
			h.liftIn(f.key, max(0, f.until.Sub(now)))
		}
		h.goes(d, w.ch, r.way, u.at, false)
		h.awaits(d, w)
	case f.key != nil && stop && (f.drives || d.stillShort(w.ch, now.Add(sendMargin))): // it stands when the key is up
		if f.drives = true; f.key.stop() {
			h.liftNow(f.key)
		}
		h.after(d, w, onceMore, h.stuck)
	case f.key != nil: // that has to come up first
		if err := h.missing(); err != nil && now.Sub(f.until) > absentPatience {
			return nil, err
		}
		h.after(d, w, max(soonAgain, f.until.Sub(now)+betweenKeys), h.goOn)
	case stop && f.vain && !w.move.halt: // that press has only switched its motor off, so there is nothing to stop. Whoever wants it to stop sees it go
		h.stops(d, w.ch, u.at.Add(d.longest(w.ch, u.way)))
		h.copySoon()
		return h.stroke(d, w)
	case stop && !w.move.halt && d.mayRest(w.ch, now): // so nobody presses anything until it certainly rests
		if h.restsAtItsEnd(d, w.ch); !r.on {
			return h.stroke(d, w)
		}
		h.after(d, w, 0, h.arrives) // nobody could stop it in time
	case stop:
		return h.strike(d, w, u.way, true)
	case now.Before(f.rests):
		h.after(d, w, f.rests.Sub(now), h.goOn)
	case now.Before(f.on) && !(r.whole && r.way == f.way): // … else that key does no harm, and helps if somebody has moved it at the wall
		return h.strike(d, w, f.way, true)
	case !now.Before(f.on) && now.Before(f.off): // nobody knows whether that would switch it off, or on
		h.after(d, w, f.off.Sub(now), h.goOn)
	default:
		return h.strike(d, w, r.way, false)
	}
	return done(), nil
}

// stillShort says whether the press that has just set a blind off is no long one yet: if it ends now, the blind stands.
func (d *device) stillShort(ch int, now time.Time) bool {
	return d.setting(ch, "KEY_ACTION") == longStarts && now.Sub(d.hand.since) <= d.short(ch)
}

// strike lets the key for a way go down: to set the blind off, or to stop it. With the hub's lock.
func (h *hub) strike(d *device, w *wish, way int, stop bool) (*order, error) {
	data, err := w.msg.payload(w.ch, func(string) (float64, bool) { return float64(way), true })
	if err != nil {
		return nil, err
	}
	rank, hold, drives := rankStop, shortTouch, false
	if !stop {
		rank = rankCommand
		hold, drives = d.holds(w.ch, &w.move.ride)
	}
	w.step++
	step := w.step
	o, err := h.transmit(d, w.msg, data, rank, "", commandPatience, func(err error) {
		h.mu.Lock()
		defer h.release()
		d.hand.out = nil
		mine := d.current(w) && w.step == step
		if err != nil && !errors.Is(err, errUnsure) {
			if mine {
				h.unheeded(d, w, err)
			}
			return
		}
		h.struck(d, w, way, stop, hold, drives, mine, err)
	})
	if err != nil {
		return nil, err
	}
	d.hand.out = o
	return o, nil
}

// struck goes on when a key is down, or may be. With the hub's lock.
func (h *hub) struck(d *device, w *wish, way int, stop bool, hold time.Duration, drives, mine bool, err error) {
	a, now := d.account(w.ch), h.clock.Now()
	h.keyIsDown(d, w.ch, now, hold, drives)
	switch {
	case stop:
		d.hand.rests, d.hand.on, d.hand.off = now.Add(motorRests), time.Time{}, time.Time{}
		rested := d.mayRest(w.ch, now)
		if h.stops(d, w.ch, now); err != nil || d.hand.maybe || d.hand.vain { // or it goes on
			d.hand.vain = false
			a.unsettled()
			d.perhaps(w.ch, now)
		} else if rested { // or that has switched its motor on again, at its end
			d.perhaps(w.ch, now)
		}
		if mine {
			h.standsNow(d, w)
		}
	case err != nil: // it goes, or it stands
		d.forgo(w.ch, now)
		d.hand.way = way
		d.perhaps(w.ch, now.Add(d.delay(w.ch)))
		if a.unsettled(); mine {
			h.failed(d, w, err.Error())
		}
	default:
		off := now.Add(d.delay(w.ch))
		if d.hand.vain, d.hand.maybe = now.Before(d.hand.on), false; d.hand.vain {
			d.hand.rests = now.Add(motorRests)
		}
		d.hand.way, d.hand.on, d.hand.off = way, time.Time{}, time.Time{}
		h.goes(d, w.ch, way, off, false)
		if !mine { // that wish looks after it itself
			return
		}
		r := &w.move.ride
		r.sent, r.again, r.on = off, off, true
		h.working(d, w.ch)
		h.awaits(d, w)
	}
}

// awaits waits for the end of a ride. With the hub's lock.
func (h *hub) awaits(d *device, w *wish) {
	r := &w.move.ride
	h.after(d, w, max(0, r.lasts-h.clock.Now().Sub(r.sent)), h.rideOver)
}

// stuck: a key should be up by now, and it is not. With the hub's lock.
func (h *hub) stuck(d *device, w *wish) { h.unheeded(d, w, errors.New(notConnected)) }

// keyIsDown has a key come up that went down then, after so long. With the hub's lock.
func (h *hub) keyIsDown(d *device, ch int, since time.Time, hold time.Duration, drives bool) {
	k := &keyDown{d: d}
	k.up = func() { h.isLoose(d, ch, k) }
	h.down = append(h.down, k)
	d.hand.key, d.hand.since, d.hand.until, d.hand.drives = k, since, since.Add(hold), drives
	h.copySoon()
	h.liftIn(k, max(0, d.hand.until.Sub(h.clock.Now())))
}

// isLoose goes on when a key of the blind is up again. With the hub's lock.
func (h *hub) isLoose(d *device, ch int, k *keyDown) {
	f, now := &d.hand, h.clock.Now()
	if f.key != k {
		return
	}
	f.key = nil
	if f.drives {
		f.rests = now.Add(motorRests)
	}
	a, w := d.account(ch), d.wishes[valueKey(ch, "LEVEL")]
	if h.devices[d.Sender] != d || a.under() == nil {
		return
	}
	h.mayStand(d, ch, k)
	starts, short := d.setting(ch, "KEY_ACTION") == longStarts, d.stillShort(ch, now)
	if !short && (!f.drives || starts) { // it goes on by itself …
		if starts && now.Sub(f.since) < d.span(ch, "LONG_PRESS_TIME") { // … or it stands: that was no short press any more, and no long one yet
			a.under().vague = true
			a.unsettled()
		}
		if f.drives && w != nil { // the gateway has taken too long
			f.drives = false
			h.goOn(d, w)
		}
		return
	}
	f.rests = now.Add(motorRests)
	h.stops(d, ch, now)
	h.copySoon()
	if w != nil {
		h.standsNow(d, w)
	}
}

// mayStand notes that nobody knows how long a blind went if the key may have come up before the gateway said so. With the hub's lock.
func (h *hub) mayStand(d *device, ch int, k *keyDown) {
	a := d.account(ch)
	if u := a.under(); k != nil && k.maybe && u != nil && (d.hand.drives || d.stillShort(ch, h.clock.Now())) {
		u.vague = true
		a.unsettled()
	}
}

// standsNow goes on with a wish when the blind has been stopped: that was the end of its way, or it was to stand before the next one.
// With the hub's lock.
func (h *hub) standsNow(d *device, w *wish) {
	if w.move.ride.on {
		h.arrives(d, w)
		return
	}
	h.goOn(d, w)
}

// goOn makes the next press of a wish by itself. With the hub's lock.
func (h *hub) goOn(d *device, w *wish) {
	if _, err := h.stroke(d, w); err != nil {
		h.unheeded(d, w, err)
	}
}

// unheeded goes on when a press could not be sent: a blind that stands does so for longer, one that was to stop goes on. That is tried
// again until it must be at its end. With the hub's lock.
func (h *hub) unheeded(d *device, w *wish, err error) {
	a, now := d.account(w.ch), h.clock.Now()
	u := a.under()
	if u == nil {
		h.failed(d, w, err.Error())
		return
	}
	if now.Sub(u.at) >= d.longest(w.ch, u.way) {
		h.atItsEnd(d, w)
		return
	}
	if !w.move.stray {
		w.move.stray = true
		log.Printf("%s:%d goes on, for nobody can stop it: %v", d.Address, w.ch, err)
	}
	h.after(d, w, onceMore, h.goOn)
}

// rideOver: the time of a ride is over. With the hub's lock.
func (h *hub) rideOver(d *device, w *wish) {
	if !w.move.ride.whole {
		h.goOn(d, w)
		return
	}
	h.atItsEnd(d, w)
}

// atItsEnd: the blind has stopped by itself, and nobody has switched its motor off. With the hub's lock.
func (h *hub) atItsEnd(d *device, w *wish) {
	h.restsAtItsEnd(d, w.ch)
	h.arrives(d, w)
}

// restsAtItsEnd notes that the blind is at its end, and until when its motor may have power. If nobody has said how long that is, it is
// taken to have none any more as soon as the blind must be there. With the hub's lock.
func (h *hub) restsAtItsEnd(d *device, ch int) {
	if u := d.account(ch).under(); u != nil {
		h.mayStand(d, ch, d.hand.key)
		end := u.at.Add(d.longest(ch, u.way))
		if !d.hand.vain {
			if d.hand.on, d.hand.off = d.powered(ch, u.at); d.hand.off.IsZero() {
				d.hand.off = end.Add(motorRests)
			}
			if u.vague { // or it has been standing since then
				d.hand.on = time.Time{}
			}
		}
		if now := h.clock.Now(); now.After(end) {
			end = now
		}
		h.stops(d, ch, end)
	}
	h.copySoon()
}

// ridden is a way that was not over when the values were saved, or its motor was still on.
type ridden struct {
	Way   int       `json:"way"`
	At    time.Time `json:"at,omitzero"`    // it set off then, never: it is at its end …
	Until time.Time `json:"until,omitzero"` // … and is to be stopped then, never: it goes to its end
	On    time.Time `json:"on,omitzero"`
	Off   time.Time `json:"off,omitzero"`
	Vain  bool      `json:"vain,omitempty"`
	Maybe bool      `json:"maybe,omitempty"`
	Loose bool      `json:"loose,omitempty"` // it goes as long as a key is down, and that may have come up
}

// riding is the way of a blind that knows only keys, nil if it stands and its motor is off. With the hub's lock.
func (d *device) riding(now time.Time) *ridden {
	if !d.p.tapped() {
		return nil
	}
	f, u, w := &d.hand, d.account(1).under(), d.wishes[valueKey(1, "LEVEL")]
	if u == nil {
		if now.Before(f.off) {
			return &ridden{Way: f.way, On: f.on, Off: f.off, Maybe: f.maybe}
		}
		return nil
	}
	x := &ridden{Way: u.way, At: u.at, Vain: f.vain, Loose: f.drives && f.key != nil && f.key.maybe}
	if w != nil && !w.move.ride.on { // it was just to stop
		x.Until = now
	} else if w != nil && !w.move.ride.whole {
		x.Until = w.move.ride.sent.Add(w.move.ride.lasts)
	}
	return x
}

// ridesOn goes on with a way that was not over when the addon ended, nil: there is none, and with a key that was down. Nobody has
// stopped the blind meanwhile. The file was saved at that time, and so long ago. With the hub's lock.
func (h *hub) ridesOn(d *device, x *ridden, down bool, saved time.Time, away time.Duration, certain bool) {
	f, a, now := &d.hand, d.account(1), h.clock.Now()
	up := func() { // nobody has let the key come up
		if down && certain {
			h.keyIsDown(d, 1, now, 0, true)
		}
	}
	if x == nil || x.Way != goesUp && x.Way != goesDown { // a file may hold anything
		up()
		return
	}
	f.way, f.vain = x.Way, x.Vain
	if !certain { // all that is known of its motor is when it has no power any more
		defer func() { f.on = time.Time{} }()
		away = 0
	}
	then := func(t time.Time) time.Time {
		if t.IsZero() { // that was never, and still is
			return t
		}
		return now.Add(t.Sub(saved) - away)
	}
	if x.At.IsZero() {
		f.on, f.off, f.maybe = then(x.On), then(x.Off), x.Maybe
		up()
		return
	}
	last := func(key string) float64 {
		if r, ok := d.last(valueKey(1, key)); ok {
			return r.N
		}
		return math.NaN()
	}
	since := then(x.At)
	r := ride{way: x.Way, last: true, on: true, whole: x.Until.IsZero(), lasts: x.Until.Sub(x.At), sent: since, again: since}
	most := d.longest(1, x.Way)
	if r.whole {
		r.lasts = most
	}
	if a.from = (place{last("LEVEL"), last("LEVEL_2")}); math.IsNaN(a.from.level) {
		a.from.level = 1 - endOf(x.Way) // it may have to go all the way
	}
	if x.Loose {
		a.unsettled()
	}
	if !certain || now.Sub(since) >= most { // it has got to its end by now
		if a.trips = []trip{{way: x.Way, at: since, end: now, ran: most, vague: x.Loose}}; !x.Vain {
			f.on, f.off = d.powered(1, since)
		}
		up()
		h.shows(d, 1)
		return
	}
	if a.trips = []trip{{way: x.Way, at: since, vague: x.Loose}}; down {
		hold, drives := d.holds(1, &r)
		h.keyIsDown(d, 1, since.Add(-d.delay(1)), hold, drives)
	}
	w := &wish{ch: 1, key: "LEVEL", msg: d.p.message("set", 1, "LEVEL"), want: math.NaN(), began: now, move: &movement{to: nowhere, direction: x.Way, ride: r}}
	d.wishes[valueKey(1, "LEVEL")] = w
	h.working(d, 1)
	h.awaits(d, w)
}
