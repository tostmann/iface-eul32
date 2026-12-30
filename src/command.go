// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"time"
)

// What the user wants of a device goes out as a telegram, and only the device says what became of it. Until then its old value
// stands, and WORKING says that something is under way. A telegram can get lost, and so can the answer:
//
//	the device reports what was wanted       done
//	it says nothing                          it is asked, four times within three seconds; if it is silent for as long again, it is unreachable
//	it reports the old value                 the order got lost and goes out again, twice at most
//	it reports something in between          it is still on its way, and is asked again
//	it stands somewhere else                 that is how it wants it, for example at the end of its range
//
// Not every device can be asked: for the others see deaf.go, blinds of that kind travel.go, and virtual keys touch.go.

const (
	answerWait  = 400 * time.Millisecond // a device answers a question within 300 ms; after each further one twice as long, something may disturb the air
	movingWait  = time.Second            // between two looks at an output that is on its way
	settingWait = 3 * time.Second        // before a telegram nobody confirms goes out once more: a radiator valve of MAX! takes the air for a second, sometimes twice in a row
	closeAgain  = time.Second            // … and one that closes a water pipe
	older       = 100 * time.Millisecond // what a device says by itself so soon after an order may have been on its way before that
	longestMove = 2 * time.Minute        // after that it stands where it stands
	mostSent    = 3                      // so often an order goes out
	mostAsked   = 4                      // so often in a row a device may leave a question unanswered

	commandPatience  = 10 * time.Second // an order that could not be sent until then fails
	absentPatience   = 3 * time.Second  // … while the gateway is not there
	questionPatience = 30 * time.Second

	forNext       = 10 * time.Second // ON_TIME and RAMP_TIME are for an order that follows at once
	longestTo     = 9                // data bytes of an addressed telegram, the TCM515 takes no more
	longestToAll  = 14               // … and of one to everybody
	notConnected  = "the gateway is not connected"
	settingsFirst = "the telegram for this also carries settings of the device, and nobody knows how they are: save them on the addon's page first"
)

// wish is an order of the user until the device has confirmed it.
type wish struct {
	ch   int
	key  string
	msg  *message
	data func() ([]byte, error) // makes the telegram, each time it goes out: what else stands in it may have changed meanwhile

	want   float64 // what the device should report then; NaN: nothing it reports would tell, so it goes out twice
	before float64 // what it had reported when the order went out, NaN: nothing yet
	seen   float64 // where it stood when somebody looked last
	last   float64 // what it has said to that

	order       *order // the telegram that says what is wanted
	began       time.Time
	first       time.Time     // when the gateway sent the order …
	went        time.Time     // … and when the last time
	takes       time.Duration // so long it is on its way …
	until       time.Time     // … until then, and what it says meanwhile does not count
	sent, asked int
	step        int         // whatever belongs to an earlier one comes too late
	stop        func() bool // ends the timer
	out         bool        // the gateway has sent it
	wary        bool        // it came right after another one: what the device says unasked may belong to that, or to what was before
	accepted    func()      // once, when the gateway has taken the order; with the hub's lock
	move        *movement   // of a blind, see blind.go; want, before, seen and last mean nothing then
	came        bool        // the device has done something, but not said yet what became of the order …
	atOnce      bool        // … and it did that because of the order, so what it says next is newer
	stuck       bool        // a key could not be lifted, and that is tried again
	byHand      bool        // somebody at the device has decided otherwise since the order went out, and it has said so
	by          *demand     // the call that wanted it, for the report; nil: nobody did
}

// about says what an order is about: a later one takes the place of an earlier one about the same thing.
func about(key string) string {
	switch key {
	case "RAMP_STOP", "FAN_AUTO", "FAN_DEFAULT":
		return "LEVEL"
	case "SET_POINT_SHIFT", "SET_POINT_SOURCE":
		return "SET_POINT_TEMPERATURE"
	}
	return key
}

// provenBy says what a device reports when it has done something that has no value of its own.
var provenBy = map[string]struct {
	key string
	is  float64
}{"FOLLOW_PANEL": {"SET_POINT_SOURCE", 0}, "START_TIMER": {"TIMER_MODE", 1}}

func (w *wish) accept() {
	if f := w.accepted; f != nil {
		w.accepted = nil
		f()
	}
}

func alike(a, b float64) bool { return math.Abs(a-b) < 0.005 }

// numeric is a value as a rule has it: of a truth value 0 or 1, of a word its place in the list.
func numeric(v any) float64 {
	if v == true {
		return 1
	}
	return asFloat(v)
}

// busy says whether the output is on its way.
func (w *wish) busy() bool {
	if w.move != nil {
		return !w.move.rests
	}
	return w.key == "STATE" || w.key == "LEVEL" || w.key == "PILOT_WIRE_MODE"
}

// unseen says that nothing the device reports would tell what has become of it.
func (w *wish) unseen() bool { return w.move == nil && math.IsNaN(w.want) }

// The valve in a water pipe closes by itself when its sensor finds water on the floor. It is
// to be opened after that only when somebody has been there. So an order to open goes out once, whatever becomes of it. One to close is
// said three times at once, for half a minute goes by until the valve can be asked, and twice more if it is open then.
func (w *wish) opensWater() bool { return w.msg != nil && w.msg.Takes > 0 && w.want > 0 }
func (w *wish) stopsWater() bool { return w.msg != nil && w.msg.Takes > 0 && w.want == 0 }

// tries is how often an order goes out.
func (w *wish) tries() int {
	switch {
	case w.opensWater():
		return 1
	case w.stopsWater():
		return mostSent + 2
	}
	return mostSent
}

// later is a result that is not there yet: a telegram has to go out first. It is waited for without the hub's lock.
type later func() (any, error)

// resolve waits for what a call still has to wait for, also within system.multicall.
func resolve(v any, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	if w, ok := v.(later); ok {
		return w()
	}
	list, _ := v.(A)
	for i, x := range list {
		one, _ := x.(A)
		if len(one) != 1 {
			continue
		}
		if w, ok := one[0].(later); ok {
			if r, err := w(); err != nil {
				list[i] = asFault(err).within()
			} else {
				list[i] = A{r}
			}
		}
	}
	return v, nil
}

func asFault(err error) *Fault {
	var f *Fault
	if errors.As(err, &f) {
		return f
	}
	return &Fault{-1, err.Error()}
}

// within is how a fault stands in the answer to system.multicall.
func (f *Fault) within() M { return M{"faultCode": f.Code, "faultString": f.Msg} }

// begin sends wishes. The answer to the user waits until the gateway has taken all of them. With the hub's lock.
func (h *hub) begin(d *device, wishes ...*wish) (any, error) {
	if len(wishes) == 0 {
		h.remark("nothing had to be sent")
		return "", nil
	}
	var results []<-chan error
	for _, w := range wishes {
		w.began, w.by = h.clock.Now(), h.noting
		for _, o := range d.wishes {
			if o.ch == w.ch && o.key != w.key && about(o.key) == about(w.key) && w.move == nil {
				h.over(d, o, "another order came") // or its next try would undo this one
			}
		}
		o, err := h.send(d, w)
		if err != nil {
			return nil, asFault(err)
		}
		if old := d.wishes[valueKey(w.ch, w.key)]; old != nil {
			if h.became(old, "another order came"); old.stop != nil {
				old.stop()
			}
			if w.wary = !d.p.alone() && (old.wary || old.out && !alike(old.want, w.want)); w.wary {
				w.before, w.seen = math.NaN(), math.NaN()
			} else if d.p.alone() && old.out && w.move == nil { // there it stands by now, or will in a moment
				w.before, w.seen = old.want, old.want
			}
		}
		d.wishes[valueKey(w.ch, w.key)] = w
		h.working(d, w.ch)
		results = append(results, o.result)
	}
	return later(func() (any, error) {
		var first error
		for _, r := range results {
			if err := <-r; err != nil && first == nil {
				first = asFault(err)
			}
		}
		return "", first
	}), nil
}

// modifier is what a user has said about the next order for a channel.
type modifier struct {
	at       time.Time
	onTime   time.Duration
	rampTime float64 // seconds …
	ramped   bool    // … that he has said
	hours    float64 // for which a set point is to hold
}

// write takes values from the user: all of a call, or none if one of them cannot be. With the hub's lock.
func (h *hub) write(d *device, ch int, values M) (any, error) {
	now := h.clock.Now()
	for key := range values {
		if ch < 0 || d.Channels[ch].find(key) == nil {
			return nil, &Fault{-5, key + ": unknown parameter"}
		}
	}
	if ch < 0 {
		return "", nil
	}
	next, modified, seen := d.next[ch], false, false
	if now.Sub(next.at) > forNext {
		next = modifier{}
	}
	orders := map[string]float64{}
	for i := range d.Channels[ch].DPs {
		p := &d.Channels[ch].DPs[i]
		v, given := values[p.Key]
		if !given {
			continue
		}
		if p.Ops&opWrite == 0 {
			return nil, &Fault{-6, p.Key + " is read-only"}
		}
		x, err := p.accept(v)
		if err != nil {
			return nil, &Fault{-1, err.Error()}
		}
		switch {
		case p.Key == "STICKY_UNREACH":
			if x != false {
				return nil, &Fault{-1, p.Key + " can only be reset"}
			}
			seen = true
		case p.Key == "ON_TIME":
			next.at, next.onTime, modified = now, time.Duration(asFloat(x)*float64(time.Second)), true
		case p.Key == "RAMP_TIME":
			next.at, next.rampTime, next.ramped, modified = now, asFloat(x), true, true
		case p.Key == "OVERRIDE_TIME":
			next.at, next.hours, modified = now, asFloat(x), true
		case p.Type == "ACTION" && x != true:
			return nil, &Fault{-1, p.Key + " can only be set"}
		default:
			orders[p.Key] = numeric(x)
		}
	}
	if d.valve != nil && len(orders) > 0 {
		if err := h.order(d, orders); err != nil {
			return nil, asFault(err)
		}
		h.remark("it counts from its next report on")
		return "", nil
	}
	if d.panel != nil && len(orders) > 0 {
		if err := h.instruct(d, orders); err != nil {
			return nil, asFault(err)
		}
		h.remark("it is told that when it reports next")
		return "", nil
	}
	if v, ok := orders["SET_POINT_SHIFT"]; ok && math.Round(v*10) == 0 && d.p.message("set", ch, "FOLLOW_PANEL") != nil {
		delete(orders, "SET_POINT_SHIFT") // a shift of nothing it would also report while it follows no panel at all
		orders["FOLLOW_PANEL"] = 1
	}
	var wishes []*wish
	move, err := h.steer(d, ch, orders)
	if err != nil {
		return nil, asFault(err)
	}
	if v := orders["LEVEL"]; v > 0 { // a little light is not none
		orders["LEVEL"] = max(0.01, math.Round(v*100)/100)
	}
	for _, p := range d.Channels[ch].DPs { // in the order of the channel, not of the call
		if _, wanted := orders[p.Key]; wanted && d.p.virtual() {
			if len(orders) > 1 {
				return nil, &Fault{-1, "one press at a time"}
			}
			done, err := h.touch(d, ch, p.Key)
			if err != nil {
				return nil, asFault(err)
			}
			return done, nil
		} else if wanted {
			w, err := h.wishFor(d, ch, p.Key, orders, next)
			if err != nil {
				return nil, asFault(err)
			}
			wishes = append(wishes, w)
		}
	}
	if move != nil { // the last: it may have been locked until now
		wishes = append(wishes, move)
	}
	if seen {
		h.report(d, ch, "STICKY_UNREACH", false, now)
	}
	if modified {
		d.next[ch] = next
	}
	if len(wishes) > 0 {
		delete(d.next, ch)
	}
	return h.begin(d, wishes...)
}

// wishFor makes the telegram for what the user wants of one datapoint; orders is all of the call. With the hub's lock.
func (h *hub) wishFor(d *device, ch int, key string, orders map[string]float64, how modifier) (*wish, error) {
	v, m := orders[key], d.p.message("set", ch, key)
	if m == nil {
		m = d.p.message("save", ch, key)
	}
	w := &wish{ch: ch, key: key, msg: m, want: v, before: math.NaN(), last: math.NaN()}
	if p := d.datapoint(valueKey(ch, key)); p.Type == "ACTION" || p.Ops&opRead == 0 {
		w.want = math.NaN()
		if x, ok := provenBy[key]; ok && d.p.message("ask", ch, x.key) != nil {
			w.key, w.want = x.key, x.is
		}
	}
	if r, ok := d.Values[valueKey(ch, w.key)]; ok {
		w.before = numeric(r.V)
	}
	w.seen = w.before
	w.takes = time.Duration(m.Takes) * time.Second
	timer, takes := d.ramp(ch, how.rampTime)
	seconds := how.rampTime // for a dimmer that is told them, and knows no timers
	if m.carries("RAMP_FOR") {
		if !how.ramped {
			seconds = d.amount(ch, "RAMP_TIME_USUAL")
		}
		seconds = math.Round(seconds)
		takes = time.Duration(seconds) * time.Second
	}
	if key == "LEVEL" {
		if w.takes = takes; !math.IsNaN(w.before) { // the time is for the way from 0 to 100 %
			w.takes = time.Duration(float64(takes) * math.Abs(v-w.before))
		}
	}
	usual := M{}
	for _, s := range d.settings(ch) {
		if s.InDevice && m.carries(s.Key) && !d.known(ch, s.Key) && !d.p.keeps(ch, s.Key) {
			if d.Channels[ch].Type != "POWERMETER" {
				return nil, errors.New(settingsFirst)
			}
			usual[s.Key] = s.Default // when a meter reports is the addon's business
		}
	}
	w.data = func() ([]byte, error) {
		return m.payload(ch, func(name string) (float64, bool) {
			switch {
			case name == key && key == "STATE" && d.setting(ch, "SWAP_KEYS") == true:
				return 1 - v, true
			case name == key:
				return v, true
			case name == "RAMP":
				return float64(timer), true
			case name == "RAMP_FOR":
				return seconds, true
			case name == "SWITCH_FOR": // with a lock it would be the time of that
				locks, _ := d.said(ch, "INHIBIT")
				if v, ok := orders["INHIBIT"]; ok {
					locks = v
				}
				lasts := how.onTime.Seconds()
				return lasts, v > 0 && lasts > 0 && m.fits(name, lasts) && locks == 0 && d.setting(ch, "TIMER_IN_DEVICE") == true
			case name == "OVERRIDE_TIME":
				return how.hours, how.hours > 0
			case name == "SHIFT_WAY": // up or down …
				return numeric(v < 0), true
			case name == "SHIFT_BY": // … and how far
				return math.Abs(v), true
			case usual[name] != nil:
				return numeric(usual[name]), true
			case d.known(ch, name):
				return numeric(d.setting(ch, name)), true
			}
			if v, ok := orders[name]; ok { // the same call wants that, too
				return v, true
			}
			return d.said(ch, name) // what the telegram also says: that it stays as it is
		})
	}
	switch {
	case key == "STATE" || key == "LEVEL":
		w.accepted = func() {
			if v > 0 && how.onTime > 0 {
				h.endLater(d, ch, h.clock.Now().Add(how.onTime), w)
			} else if v > 0 { // switched off it is when the device says so
				h.noEnd(d, ch, true)
			}
		}
	case key == "RESET_COUNTER":
		w.accepted = func() {
			d.doubts[valueKey(ch, "ENERGY_COUNTER")] = stamped{T: h.clock.Now()} // it is right then that it falls
			h.stands(d, ch, usual)
		}
	}
	_, err := w.data()
	return w, err
}

// ramp chooses one of the timers in the device for a time to dim: the nearest one. If nobody knows how they are set, the first.
// No time at all is no timer.
func (d *device) ramp(ch int, seconds float64) (timer int, takes time.Duration) {
	if seconds <= 0 {
		return 0, 0
	}
	timer, best := 1, math.Inf(1)
	for i := 1; i <= 3; i++ {
		name := fmt.Sprintf("RAMP_TIME_%d", i)
		if t := d.amount(ch, name); d.known(ch, name) && t > 0 && math.Abs(t-seconds) < best {
			timer, best, takes = i, math.Abs(t-seconds), time.Duration(t*float64(time.Second))
		}
	}
	return timer, takes
}

// savingFor makes the telegram that stores settings in a device. It always carries a whole group: the ones the user has not chosen
// are as they were stored last, or as usual. With the hub's lock.
func (h *hub) savingFor(d *device, ch int, m *message, chosen M) (*wish, error) {
	all := M{}
	w := &wish{ch: ch, key: m.Parts[0].Key, msg: m, want: math.NaN(), accepted: func() { h.stands(d, ch, all) }}
	w.data = func() ([]byte, error) {
		return m.payload(ch, func(key string) (float64, bool) {
			if !slices.ContainsFunc(d.settings(ch), func(p datapoint) bool { return p.Key == key }) { // a datapoint in between
				return d.said(ch, key)
			}
			v, ok := chosen[key]
			if !ok {
				if v = d.setting(ch, key); !d.known(ch, key) && d.p.keeps(ch, key) {
					return 0, false
				}
			}
			all[key] = v
			return numeric(v), true
		})
	}
	_, err := w.data()
	return w, err
}

// stands notes settings that are in the device now. With the hub's lock.
func (h *hub) stands(d *device, ch int, settings M) {
	news := false
	for key, v := range settings {
		news = news || !d.known(ch, key) || d.setting(ch, key) != v
		d.Settings[settingName(ch, key)] = v
	}
	if news {
		if err := h.saveDevices(); err != nil {
			log.Printf("save devices: %v", err)
		}
	}
}

// said is how the device is, as far as anybody knows: what it was just ordered to do, or has said last, also if that is only kept.
func (d *device) said(ch int, key string) (float64, bool) {
	name := valueKey(ch, key)
	if w := d.wishes[name]; w != nil && !math.IsNaN(w.want) {
		return w.want, true
	}
	r, ok := d.Values[name]
	if !ok {
		r, ok = d.Kept[name]
	}
	return numeric(r.V), ok
}

// sayingFor gives a telegram what it also says: how the device is.
func (d *device) sayingFor(ch int) func(key string) (float64, bool) {
	return func(key string) (float64, bool) { return d.said(ch, key) }
}

// known says whether somebody has stored this setting in the device or has asked for it.
func (d *device) known(ch int, key string) bool {
	_, ok := d.Settings[settingName(ch, key)]
	return ok
}

func (h *hub) send(d *device, w *wish) (*order, error) {
	if w.move != nil && d.p.tapped() {
		return h.stroke(d, w)
	}
	data, err := w.data()
	if err != nil {
		return nil, err
	}
	if open := d.unlocked(w, data); open != nil {
		if _, err := h.transmit(d, w.msg, open, rankCommand, "", commandPatience, nil); err != nil {
			return nil, err
		}
	}
	w.sent++
	w.asked = 0
	return h.dispatch(d, w, w.msg, data)
}

// unlocked is what has to go first to a switch that is locked and stays so: during that it takes no other command.
// So this unlocks it and switches it, and the telegram after that locks it again. nil: nothing.
func (d *device) unlocked(w *wish, data []byte) []byte {
	if d.Profile != "CENTRAL-SWITCH" || w.key != "STATE" {
		return nil
	}
	i := slices.IndexFunc(w.msg.Parts, func(p part) bool { return p.Key == "INHIBIT" })
	if locks, _ := d.said(w.ch, "INHIBIT"); i < 0 || locks != 1 {
		return nil
	}
	open := slices.Clone(data)
	if insert(open, 0, w.msg.Parts[i].Bits...); bytes.Equal(open, data) { // that unlocks it anyway
		return nil
	}
	return open
}

// dispatch sends a telegram that belongs to a wish. With the hub's lock.
func (h *hub) dispatch(d *device, w *wish, m *message, data []byte) (*order, error) {
	w.step++
	step, rank, key := w.step, rankCommand, about(w.key) // whatever waits to say something else about the same thing goes no more
	var r *ride
	if w.move != nil && d.p.timed() {
		r = &ride{}
		*r = w.move.ride
	}
	switch {
	case m.For == "ask":
		key += "?"
	case w.move != nil && w.move.halt:
		rank = rankStop
	}
	o, wait, err := h.packed(d, m, data, commandPatience)
	if err != nil {
		return nil, err
	}
	if m.For != "ask" {
		w.order = o
	}
	o.rank, o.name = rank, d.Address+":"+valueKey(w.ch, key)
	opens := m.For != "ask" && w.opensWater()
	if r != nil || opens { // twice as long would be too far
		o.once, o.minded = true, true
	}
	o.then = func(err error) {
		h.mu.Lock()
		defer h.release()
		if opens && errors.Is(err, errUnsure) { // if it has not heard that, it says so when it is asked
			err = nil
		}
		if r != nil && errors.Is(err, errUnsure) { // it may go. If it says nothing it is sent again, as if the order had got lost
			if err = nil; d.mute() {
				d.account(w.ch).unsettled()
			}
		}
		if h.taken(d, w, step, r, err); m.Up && (err == nil || errors.Is(err, errUnsure)) {
			h.lift(d, shortTouch, nil)
		}
	}
	return o, h.post(o, wait)
}

// transmit puts a telegram to the device into the outbox. With the hub's lock.
func (h *hub) transmit(d *device, m *message, data []byte, rank int, name string, wait time.Duration, then func(error)) (*order, error) {
	o, wait, err := h.packed(d, m, data, wait)
	if err != nil {
		return nil, err
	}
	o.rank, o.name, o.then = rank, name, then
	return o, h.post(o, wait)
}

// packed makes a telegram to the device ready for the outbox, and says how long it may wait there: less if the gateway is away. With
// the hub's lock.
func (h *hub) packed(d *device, m *message, data []byte, wait time.Duration) (*order, time.Duration, error) {
	if err := h.locked(); err != nil {
		return nil, 0, err
	}
	if h.bonds[d.radio()].locked() && !d.p.alone() {
		return nil, 0, errors.New("the device encrypts, and this version can only listen to such devices")
	}
	switch err := h.missing(); {
	case h.leaves && m.Up:
		return nil, 0, errLeaves
	case d.As == 0 && m.For != "teach" && d.p.first("teach") != nil:
		return nil, 0, errors.New("the device does not know this gateway yet: send it the teach-in telegram, on the addon's page")
	case err != nil && d.As == 0:
		return nil, 0, err
	case err != nil: // it may be back any moment, or is just saying who it is
		wait = min(wait, absentPatience)
	case d.As == 0: // it was not paired here: maybe it knows the gateway
		if err := h.sendAs(d, -1); err != nil {
			return nil, 0, err
		}
	case !h.module.has(d.As):
		way := "pair the device once more"
		if d.As >= firstBase && h.module.Changes != 0 {
			way += ", or let this gateway take over the ID, on the addon's page"
		}
		return nil, 0, fmt.Errorf("the device obeys %s, but this gateway sends as %s: %s", senderLabel(d.As), senderLabel(h.module.Base), way)
	}
	to := d.radio()
	if m.All {
		to = everybody
	}
	o, err := orderTo(to, d.As, d.p.kind(m.RORG), data)
	if err != nil {
		return nil, 0, err
	}
	o.once, o.press = m.Up || m.Once || m.For == "teach" || m.For == "learn", m.Up
	if d.p.alone() {
		o.seal = func() ([]byte, error) { return h.veiled(d, o.packet, d.p.kind(m.RORG), data) }
	}
	return o, wait, nil
}

const everybody = 0xffffffff

// orderTo makes a telegram that is addressed to one device, or to everybody.
func orderTo(to, from uint32, rorg byte, data []byte) (*order, error) {
	if len(data) > longestToAll || len(data) > longestTo && to != everybody {
		return nil, fmt.Errorf("%d bytes are too many for one telegram", len(data))
	}
	status := byte(0)
	if rorg == 0xf6 {
		status = rockerStatus(data[0])
	}
	packet, err := RadioPacket(rorg, data, from, status, []byte{3, byte(to >> 24), byte(to >> 16), byte(to >> 8), byte(to), 0xff, 0})
	return &order{packet: packet, from: from}, err
}

// rockerStatus: it is a switch with two rockers, and whether a key is down.
func rockerStatus(data byte) byte {
	if data != 0 {
		return 0x30
	}
	return 0x20
}

// current says whether the wish still counts. With the hub's lock.
func (d *device) current(w *wish) bool { return d.wishes[valueKey(w.ch, w.key)] == w }

// drop forgets a wish, for somebody at the device has decided otherwise. With the hub's lock.
func (h *hub) drop(d *device, w *wish) { h.over(d, w, "somebody at the device has decided otherwise") }

// over ends a wish, if it still counts, and says for the report what has become of it. With the hub's lock.
func (h *hub) over(d *device, w *wish, how string) {
	if w == nil || !d.current(w) {
		return
	}
	h.became(w, how)
	if delete(d.wishes, valueKey(w.ch, w.key)); w.stop != nil {
		w.stop()
	}
	h.working(d, w.ch)
}

// working tells whether an output of the channel is on its way, and of a blind where to. With the hub's lock.
func (h *hub) working(d *device, ch int) {
	busy, direction := false, stands
	for _, w := range d.wishes {
		if w.ch == ch && w.busy() {
			if busy = true; w.move != nil {
				direction = w.move.direction
			}
		}
	}
	tell := func(key string, v any) {
		if d.Channels[ch].find(key) != nil && d.Values[valueKey(ch, key)].V != v {
			h.report(d, ch, key, v, h.clock.Now())
		}
	}
	if busy { // the arrow is there when the movement begins, and goes after it
		tell("DIRECTION", d.turned(ch, direction))
	}
	tell("WORKING", busy)
	if !busy {
		tell("DIRECTION", stands)
	}
}

// failed ends a wish that came to nothing. The clients may already show what was ordered, so they learn once more what holds.
// With the hub's lock.
func (h *hub) failed(d *device, w *wish, why string) {
	if !w.stuck {
		log.Printf("%s:%d %s: %s", d.Address, w.ch, w.key, why)
		if h.missing() == nil && h.locked() == nil { // else it is not about the device
			h.trouble(d.Address, fmt.Sprintf("%s:%d %s: %s", d.Address, w.ch, w.key, why))
		}
	}
	if w.msg != nil && w.msg.Once && w.want == 0 { // what runs as long as that key is down must not do so for ever
		w.stuck = true
		h.after(d, w, liftAgain, h.sendAgain)
		return
	}
	for _, key := range []string{w.key, "LEVEL_2"} {
		if r, ok := d.Values[valueKey(w.ch, key)]; ok && (key == w.key || w.move != nil) {
			h.tell(d, w.ch, key, r.V)
		}
	}
	h.over(d, w, why)
}

// taken goes on when the gateway has taken a telegram of the wish, or could not. The device may have been faster: then the wish
// has gone on, or it is over; r is the ride that was ordered. With the hub's lock.
func (h *hub) taken(d *device, w *wish, step int, r *ride, err error) {
	if r != nil && err == nil && (!d.current(w) || w.step != step) {
		d.called(w.ch, r, h.clock.Now())
	}
	switch {
	case !d.current(w):
	case err != nil:
		h.failed(d, w, err.Error())
	default:
		w.out = true
		if w.accept(); w.asked == 0 { // it was the order, not a question
			if w.went = h.clock.Now(); w.first.IsZero() {
				w.first = w.went
			}
			w.until = w.went.Add(w.takes)
			d.request(w)
		}
		if w.step == step {
			wait := answerWait << max(0, w.asked-1)
			switch {
			case w.unseen() && w.sent < 2:
				wait = settingWait
			case w.unseen(): // the device has its time to store it, and is asked then
				wait = time.Second
			case w.stopsWater() && w.sent < mostSent:
				wait = closeAgain << (w.sent - 1)
			case w.move != nil && d.p.timed():
				h.departed(d, w)
				return
			case d.p.message("ask", w.ch, w.key) == nil:
				h.listen(d, w)
				return
			case w.move != nil && w.asked == 0:
				wait = h.lookAfter(w)
			}
			h.after(d, w, wait, h.follow)
		}
	}
}

// after lets a wish go on after a while, unless something else becomes of it. With the hub's lock.
func (h *hub) after(d *device, w *wish, wait time.Duration, then func(*device, *wish)) {
	if w.stop != nil {
		w.stop()
	}
	w.step++
	step := w.step
	w.stop = h.clock.AfterFunc(wait, func() {
		h.mu.Lock()
		defer h.release()
		if !h.closed && d.current(w) && w.step == step {
			then(d, w)
		}
	})
}

// follow looks what has become of a wish, some time after a telegram to the device. With the hub's lock.
func (h *hub) follow(d *device, w *wish) {
	now := h.clock.Now()
	switch {
	case w.unseen():
		if w.sent < 2 {
			h.sendAgain(d, w)
		} else {
			h.over(d, w, "nothing it reports tells whether it has done that")
			h.askFor(d, w.ch)
		}
	case w.stopsWater() && w.sent < mostSent && w.asked == 0:
		h.sendAgain(d, w)
	case now.Before(w.until): // it has its time to get there
		h.after(d, w, w.until.Sub(now), h.follow)
	case w.asked < mostAsked:
		h.inquire(d, w)
	default:
		if h.doubt(d, w.ch); w.move != nil && w.move.watched { // nobody has ordered anything
			h.drop(d, w)
			return
		}
		h.failed(d, w, "the device does not answer")
		h.unreachable(d)
	}
}

// weigh decides how a wish goes on after the device has said where it stands. With the hub's lock.
func (h *hub) weigh(d *device, w *wish) {
	if math.IsNaN(w.before) {
		w.before, w.seen = w.last, w.last
	}
	moved, done := !alike(w.last, w.seen), alike(w.last, w.want)
	w.seen, w.asked = w.last, 0
	switch {
	case done && w.key == "SET_POINT_TEMPERATURE" && d.p.message("ask", w.ch, "SET_POINT_SOURCE") != nil:
		// The panel in the room may want the same just now. Whether it has heard the order it says in another answer
		from, _ := d.said(w.ch, "SET_POINT_SOURCE")
		delete(d.wishes, valueKey(w.ch, w.key))
		w.key, w.want, w.before, w.seen = "SET_POINT_SOURCE", 1, from, from
		d.wishes[valueKey(w.ch, w.key)] = w
		h.inquire(d, w)
	case done:
		w.accept()
		if !alike(w.before, w.want) { // else it may stand there without having heard anything
			h.follows(d)
		}
		h.over(d, w, "done")
		for _, q := range d.questions() { // what else has changed with it, and was not said since
			if w.msg.More && q.ch == w.ch && !slices.Contains(q.m.Keys, w.key) && !d.Values[valueKey(q.ch, q.m.Keys[0])].T.After(w.went) {
				h.ask(q)
			}
		}
	case moved && h.clock.Now().Sub(w.began) < longestMove:
		h.after(d, w, movingWait, h.inquire)
	case w.msg.Steps && w.last < w.want && w.sent > 1: // it knows only some speeds, and has taken the next lower one: it has said so twice
		w.accept()
		h.tell(d, w.ch, w.key, d.Values[valueKey(w.ch, w.key)].V)
		h.over(d, w, "done as far as it can, it has only steps")
	case w.sent < w.tries() && !w.byHand: // also if it stands where nobody had known it to be: somebody may have been there before, or it still did what an earlier order had wanted
		h.sendAgain(d, w)
	default:
		if w.byHand && w.want == 0 { // it was to be off, whatever had been ordered before that; so nobody waits for the end of an earlier time any more
			h.noEnd(d, w.ch, true)
		}
		h.failed(d, w, fmt.Sprintf("%v was ordered, it stands at %v", w.want, w.last))
	}
}

func (h *hub) sendAgain(d *device, w *wish) {
	if _, err := h.send(d, w); err != nil {
		h.failed(d, w, err.Error())
	}
}

// inquire asks the device where it stands. With the hub's lock.
func (h *hub) inquire(d *device, w *wish) {
	w.asked++
	m := d.p.message("ask", w.ch, w.key)
	data, err := m.payload(w.ch, d.sayingFor(w.ch))
	if err == nil {
		_, err = h.dispatch(d, w, m, data)
	}
	if err != nil {
		h.failed(d, w, err.Error())
	}
}

// handled notes that somebody at a switch or a dimmer has decided otherwise after the order went out. By itself it tells only what has
// been changed there, or that it has obeyed. What it says right after the order may be older than that, and if it
// says the same as before, it may not have heard the order. With the hub's lock.
func (h *hub) handled(d *device, x reading) {
	w := d.wishes[valueKey(x.Channel, x.Key)]
	if w == nil || w.asked > 0 || w.wary || math.IsNaN(w.before) || h.outbox.waits(w.order) {
		return
	}
	if t := d.Channels[x.Channel].Type; t != "SWITCH" && t != "DIMMER" || x.Key != "STATE" && x.Key != "LEVEL" {
		return
	}
	if !alike(x.Value, w.want) && !alike(x.Value, w.before) && h.clock.Now().Sub(w.went) > older {
		w.byHand = true
	}
}

// confirm compares what a device reports with what is wanted of it. As long as the order waits to be sent nothing counts, and until the
// device was asked about it only a yes: anything else may be the answer to an earlier question. With the hub's lock.
func (h *hub) confirm(d *device, x reading) {
	w := d.wishes[valueKey(x.Channel, x.Key)]
	if w != nil && w.came && !alike(x.Value, w.want) { // it had obeyed, and then somebody at the device wanted something else
		if w.atOnce {
			h.drop(d, w)
		} else { // or that was before the order, and what it did then is still to come. It does not mean that its time is over, either
			h.after(d, w, w.went.Add(lateBy).Sub(h.clock.Now()), h.drop)
		}
	} else if w != nil && w.move == nil && !h.outbox.waits(w.order) && (!h.clock.Now().Before(w.until) || (w.msg.Takes > 0 || d.p.alone()) && alike(x.Value, w.want)) && (w.asked > 0 || !w.wary && alike(x.Value, w.want)) {
		w.last = x.Value
		h.weigh(d, w)
	} else if w != nil && !alike(x.Value, w.want) {
		takes := time.Duration(0)
		if x.Key == "LEVEL" && (x.Value > 0 || w.before == 0) { // a dimmer says how bright it is when it has got there, and that it is off twice
			takes = dimsWithin + w.takes
		}
		if h.overruled(d, w, takes) {
			h.drop(d, w)
		}
	}
	if off := x.Value == 0; (x.Key == "STATE" || x.Key == "LEVEL") && d.wishes[valueKey(x.Channel, x.Key)] == nil && (off && !h.opening(d, x) || d.ends[x.Channel] == nil) {
		h.noEnd(d, x.Channel, x.Value != 0) // it is off, before its time was over or then, or somebody has switched it on for good
	}
}

// opening says whether something that says it is off may be on its way all the same, by an order from before the addon started or the
// gateway came: a water valve takes up to half a minute. With the hub's lock.
func (h *hub) opening(d *device, x reading) bool {
	m := d.p.message("set", x.Channel, x.Key)
	return m != nil && h.clock.Now().Sub(h.since) < time.Duration(m.Takes)*time.Second
}

// ending is the end of an ON_TIME. It is stored: the light must go out also if the addon was away then.
type ending struct {
	by    *wish // the order it belongs to
	at    time.Time
	stop  func() bool
	pause time.Duration
}

const (
	firstRetry   = 10 * time.Second
	longestRetry = 5 * time.Minute
)

// endLater switches the output off at that time. With the hub's lock.
func (h *hub) endLater(d *device, ch int, at time.Time, by *wish) {
	if e := d.ends[ch]; e != nil {
		e.stop()
	}
	e := &ending{by: by, at: at}
	d.ends[ch] = e
	h.tryAfter(max(0, at.Sub(h.clock.Now())), d, ch, e)
	if wrong := at.Sub(h.endOnDisk(d, ch)); wrong.Abs() < endsWithin { // a light with a motion sensor is switched on all the time
		h.endsChanged(endsWithin)
	} else {
		h.endsChanged(endsDelay)
	}
}

func (h *hub) tryAfter(wait time.Duration, d *device, ch int, e *ending) {
	e.stop = h.clock.AfterFunc(wait, func() { h.timeUp(d, ch, e) })
}

// overdue tries at once what should have ended while the gateway was away. With the hub's lock.
func (h *hub) overdue(d *device) {
	for ch, e := range d.ends {
		if !e.at.After(h.clock.Now()) {
			e.stop()
			e.pause = 0
			h.tryAfter(0, d, ch, e)
		}
	}
}

// noEnd takes the end of an ON_TIME back. If the output is to stay on, the disk must not have it for much longer: after a power
// failure it would go off. With the hub's lock.
func (h *hub) noEnd(d *device, ch int, on bool) {
	e := d.ends[ch]
	if e != nil {
		e.stop()
		delete(d.ends, ch)
	}
	if on && !h.endOnDisk(d, ch).IsZero() {
		h.endsChanged(endsDelay)
	} else if e != nil {
		h.endsChanged(endsWithin)
	}
}

// timeUp switches off, and tries again until the device says that it is off.
func (h *hub) timeUp(d *device, ch int, e *ending) {
	h.mu.Lock()
	defer h.release()
	if h.closed || d.ends[ch] != e {
		return
	}
	e.pause = max(firstRetry, min(2*e.pause, longestRetry))
	h.tryAfter(e.pause, d, ch, e)
	key := "STATE"
	if d.Channels[ch].find(key) == nil {
		key = "LEVEL"
	}
	if w := d.wishes[valueKey(ch, key)]; w != nil && w != e.by && w.want > 0 { // somebody is just switching it on; if that fails, this is tried again
		return
	}
	w, err := h.wishFor(d, ch, key, map[string]float64{key: 0}, modifier{})
	if err == nil {
		_, err = h.begin(d, w)
	}
	if err != nil {
		log.Printf("%s:%d is on for longer than ordered: %v", d.Address, ch, err)
	}
}

// leave ends all that would still happen for a device. With the hub's lock.
func (h *hub) leave(d *device) {
	d.dropKeys()
	for len(d.touches) > 1 { // the first one is down already, and comes up again
		last := len(d.touches) - 1
		d.touches[last].done <- errors.New("the device was removed")
		d.touches = d.touches[:last]
	}
	for name, w := range d.wishes {
		h.became(w, "the device was removed")
		if delete(d.wishes, name); w.stop != nil {
			w.stop()
		}
	}
	for ch := range d.ends {
		h.noEnd(d, ch, true)
	}
}
