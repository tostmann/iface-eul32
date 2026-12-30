// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"time"
)

// Some actuators cannot be asked, and obey whoever has the ID they have learned: so each one has an ID of the gateway for
// itself. Most of them say by themselves what they did, others never say anything:
//
//	it has never said anything             it gets the order twice, and is taken to have obeyed
//	it stands so already                   the same: it only tells of changes
//	it says what was wanted                done
//	it says nothing                        the order goes out again, twice at most; then it is taken to have obeyed, or the
//	                                       next order from openccu-lite would be the same one again. Twice in a row, and the
//	                                       device counts as unreachable
//	it says something else after that      so it is
//	a dimmer says that it is on            the order has arrived; how bright it is it says when it has got there
//	it says no more than that              then it has nothing to say either when it is on already and gets brighter: it is
//	                                       told twice, and is taken to have obeyed

const (
	soonest     = tellsAfter * 9 / 10
	tellsWithin = time.Second      // a switch says after 0.3 to 0.4 s what it did
	onceMore    = time.Second      // what never says anything is told twice
	dimsWithin  = 3 * time.Second  // a dimmer does so a second after it has got there; after each further order twice as long
	saysTwice   = 5 * time.Second  // … and that it is off twice, the second time when it has got there
	dimsAtMost  = 20 * time.Second // … after it has said that it is on
	allOffsets  = 128              // IDs a gateway can send with
)

// sendAs decides with which of its IDs the gateway speaks to a device: its own one plus an offset, -1 for the one that suits.
// With the hub's lock.
func (h *hub) sendAs(d *device, offset int) error {
	if err := h.missing(); err != nil {
		return err
	}
	if offset < 0 && !d.p.apart() {
		offset = 0 // they hear their own address
	}
	free, err := h.offsetFor(d, offset)
	if err != nil {
		return err
	}
	as, highest, why, since := d.As, h.offset, d.Learned, d.Since
	if d.As = h.module.Base + uint32(free); d.p.apart() {
		h.offset = max(h.offset, free)
	}
	d.Learned, d.Since = learnedNothing, h.clock.Now()
	if h.saveDevices() != nil {
		d.As, h.offset, d.Learned, d.Since = as, highest, why, since
		return errors.New("the addon cannot store its settings")
	}
	h.stand(d, h.clock.Now())
	return nil
}

// offsetFor looks whether a device may have this offset, or finds one: first those that nobody ever had, for a device that was
// removed here may still listen. With the hub's lock.
func (h *hub) offsetFor(d *device, wanted int) (int, error) {
	taken := map[int]string{}
	for _, o := range h.devices {
		if o != d && o.p.apart() && o.As >= firstBase { // the others know the gateway by the module's own ID
			taken[int(o.As%allOffsets)] = o.Name
		}
	}
	for as := range h.promised {
		taken[int(as%allOffsets)] = "a device that is being paired"
	}
	if wanted >= 0 {
		if name, is := taken[wanted]; is && d.p.apart() { // it would hear what the other one is told
			return 0, fmt.Errorf("%s obeys that ID already", name)
		}
		return wanted, nil
	}
	for i := range 2 * allOffsets {
		n := i % allOffsets
		_, is := taken[n]
		_, called := h.devices[h.module.Base+uint32(n)] // one that never sends has it as its name
		if n > 0 && !is && !called && (n > h.offset || i > allOffsets) {
			return n, nil
		}
	}
	return 0, errors.New("the gateway has only 127 IDs for such devices, and all are taken")
}

// adopt gives a device one of this gateway's IDs to obey: the first time, or if there was another gateway before. With the hub's lock.
func (h *hub) adopt(d *device) error {
	if h.module.sends(d.As) {
		return nil
	}
	offset := -1
	if d.As != 0 {
		offset = int(d.As % allOffsets)
	}
	return h.sendAs(d, offset)
}

// teach sends the telegram by which a device learns whom it is to obey, or the one that lets it learn more. It goes out once:
// some devices forget a sender they learn a second time. With the hub's lock.
func (h *hub) teach(d *device, what string) (any, error) {
	m := d.p.first(what)
	if m == nil {
		return nil, errors.New("there is no such telegram for this device")
	}
	if err := h.missing(); err != nil {
		return nil, err
	}
	if now := h.clock.Now(); what == "learn" {
		if now.Sub(d.opened) < 3*time.Second { // three within two seconds, and it forgets the gateway
			return nil, errors.New("it was told so a moment ago: wait a few seconds")
		}
		d.opened = now
	}
	if what == "teach" {
		if err := h.adopt(d); err != nil {
			return nil, err
		}
		if m.RORG == 0xd4 { // that one has an answer
			d.lesson = "It has not answered the teach-in telegram. Set it to learn as its manual says, then send it once more."
		}
	}
	data, err := m.payload(m.Channels[0], nil)
	if err != nil {
		return nil, err
	}
	if what == "teach" && slices.Contains(d.p.Own, "SHORT_TEACH_IN") && d.setting(1, "SHORT_TEACH_IN") == true {
		data = []byte{byte(d.p.first("set").Fixed[0][2]), 0, 0, 0} // variation 1, with the number of the command
	}
	o, err := h.transmit(d, m, data, rankCommand, "", commandPatience, func(err error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if err == nil && what == "teach" {
			d.schooledAt, d.echo = h.clock.Now(), nil
			if d.Learned != learnedSaid && h.devices[d.Sender] == d {
				h.learns(d, learnedTold)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return later(func() (any, error) {
		if err := <-o.result; err != nil {
			return nil, asFault(err)
		}
		return "", nil
	}), nil
}

// schooled takes what a device says to the telegram of teach, the universal one or one of the others. With the
// hub's lock.
func (h *hub) schooled(d *device, r Radio) {
	var code byte
	switch {
	case d.p.first("teach") == nil:
		return
	case r.RORG == 0xd4 && len(r.Payload) == 7 && r.Payload[0]&15 == 1:
		code = r.Payload[0] >> 4 & 3
	case responds(r) && r.Payload[3]&0x40 == 0:
		code = teachUnknown
	case responds(r) && r.Payload[3]&0x20 != 0:
		code = teachYes
	case responds(r):
		code = teachNo
	default:
		return
	}
	switch code {
	case teachNo:
		d.lesson = "It did not learn this gateway. Its manual says how to set it to learn, and how many gateways it can know."
	case teachYes:
		d.lesson = ""
		log.Printf("%s has learned this gateway", d.Address)
		h.learns(d, learnedSaid)
		return
	case teachGone:
		d.lesson = "It knew this gateway already, and has forgotten it now. Send it the teach-in telegram once more."
		h.learns(d, learnedGone)
	case teachUnknown:
		d.lesson = "It says that it is of another kind than " + d.Profile + "."
	}
	log.Printf("%s: %s", d.Address, d.lesson)
}

// speechless says that a device has never said anything, and that nobody asks it: what was ordered last is as true as it was before then,
// however long nobody could hear it.
func (d *device) speechless() bool { return d.Heard.IsZero() && d.p.alone() && d.p.Every == 0 }

// listen goes on when an order is out and the device cannot be asked. With the hub's lock.
func (h *hub) listen(d *device, w *wish) {
	wait := tellsWithin
	silent := d.Heard.IsZero() || d.levels < 0 && w.staysOn()
	if silent || !d.p.tells(w.key) || w.key == "INHIBIT" { // a blind tells that only when it stops
		h.settled(d, reading{w.ch, w.key, w.want}, h.clock.Now())
		if silent && w.sent > 1 {
			h.done(d, w)
			return
		}
	} else if w.key == "LEVEL" && d.levels >= 0 {
		wait = dimsWithin<<(w.sent-1) + w.takes
	}
	h.after(d, w, wait, h.unheard)
}

// unheard looks what is known when a device has not said that it has done what was wanted. With the hub's lock.
func (h *hub) unheard(d *device, w *wish) {
	r, known := d.Values[valueKey(w.ch, w.key)]
	stands, spoke := known && alike(numeric(r.V), w.want), known && r.T.After(w.went) // what came before may be older than the order
	press := w.msg.Up || w.msg.Once                                                   // another one may be the opposite
	once := press && d.Heard.IsZero()
	switch {
	case stands && (w.sent > 1 || once):
		h.done(d, w)
	case w.came && !spoke && (w.atOnce || w.sent > 1):
		d.levels = -1
		h.settled(d, reading{w.ch, w.key, w.want}, h.clock.Now())
		h.done(d, w)
	case w.sent < mostSent && !press:
		h.sendAgain(d, w)
	case spoke:
		h.failed(d, w, fmt.Sprintf("%v was ordered, it stands at %v", w.want, r.V))
	default:
		h.settled(d, reading{w.ch, w.key, w.want}, h.clock.Now())
		if d.levels > 0 || !w.staysOn() { // or it may have nothing to say
			h.unconfirmed(d, w)
		}
		if e := d.ends[w.ch]; w.want == 0 && e != nil && e.pause <= firstRetry { // when its time is up it is tried once more
			h.over(d, w, "it has not said so, and is told again")
			return
		}
		h.done(d, w)
	}
}

// overruled says that somebody at the device has decided otherwise since the order: what was before it the device would have said by now.
// With the hub's lock.
func (h *hub) overruled(d *device, w *wish, takes time.Duration) bool {
	if takes += tellsAfter * 5 / 3; !d.prompt {
		takes += lateBy
	}
	return d.p.alone() && w.move == nil && !w.first.IsZero() && h.clock.Now().Sub(w.first) > takes
}

// staysOn says that a dimmer was on and is to be brighter or darker: not all of them have something to say then.
func (w *wish) staysOn() bool { return w.key == "LEVEL" && w.move == nil && w.before > 0 && w.want > 0 }

// done ends a wish as if the device had said so. With the hub's lock.
func (h *hub) done(d *device, w *wish) {
	h.over(d, w, "taken as done, it has not said so")
	h.confirm(d, reading{w.ch, w.key, w.want})
}

// unconfirmed counts the orders in a row that nobody has confirmed. What the device says may still be on its way. With the hub's
// lock.
func (h *hub) unconfirmed(d *device, w *wish) {
	h.clock.AfterFunc(lateBy, func() {
		h.mu.Lock()
		defer h.release()
		if h.closed || h.devices[d.Sender] != d || d.Heard.After(w.began) {
			return
		}
		if d.silent++; d.silent > 1 {
			h.unreachable(d)
			h.trouble(d.Address, d.Address+": two orders in a row without a confirmation")
		}
	})
}

// request is an order that is out and that the device has not answered. It answers one after the other, behind a FAM14 up to ten
// seconds later, and not at all when there was nothing to do.
type request struct {
	want  float64
	first time.Time // when the gateway has sent it …
	last  time.Time // … and when once more
	lit   bool      // a dimmer has said since that it is on
}

// open are the requests it may still answer.
func (d *device) open(name string, now time.Time) []request {
	within := atOnce
	if d.isLate() {
		within = lateBy
	}
	return slices.DeleteFunc(slices.Clone(d.requests[name]), func(q request) bool { return now.Sub(q.last) >= within })
}

// request keeps an order that has just gone out.
func (d *device) request(w *wish) {
	if w.move != nil || !d.p.alone() {
		return
	}
	name := valueKey(w.ch, w.key)
	all := slices.DeleteFunc(slices.Clone(d.requests[name]), func(q request) bool { return w.went.Sub(q.last) >= lateBy })
	n := len(all)
	switch r, known := d.Values[name]; {
	case n > 0 && alike(all[n-1].want, w.want):
		all[n-1].last = w.went
	case n > 0 || !known || !alike(numeric(r.V), w.want): // or it would have nothing to say
		all = append(all, request{want: w.want, first: w.went, last: w.went})
	}
	d.requests[name] = all
}

// answers says that this is the answer to that request, and learns from it how late the device says things. Once may be by
// chance: the order got lost, and somebody at the device wanted the same.
func (d *device) answers(q request, now time.Time) {
	since, again := now.Sub(q.first), now.Sub(q.last)
	switch {
	case usual(since):
		d.quick = min(4, d.quick+1)
	case !usual(again):
		d.quick = max(0, d.quick-2)
	}
	switch {
	case since <= atOnce:
		d.slow = max(0, d.slow-1)
	case usual(again): // the first one got lost
	case again <= atOnce: // that may be so here, too
		d.slow = min(4, d.slow+1)
	default:
		d.slow = min(4, d.slow+2)
	}
}

func (d *device) isLate() bool { return d.slow > 2 }

// outdated says that a report is the answer to an order before the last one. So it says nothing about how the device stands now.
func (d *device) outdated(x reading, now time.Time) bool {
	name := valueKey(x.Channel, x.Key)
	all := d.requests[name]
	i := slices.IndexFunc(all, func(q request) bool { return now.Sub(q.last) < lateBy && alike(q.want, x.Value) })
	if x.Key == "LEVEL" && x.Value == 0 {
		if now.Sub(d.wentOff) >= saysTwice {
			d.wentOff = now
		} else if i > 0 { // the order before that is not answered yet, so this is about the time before both
			return true
		}
	}
	if i < 0 {
		if x.Key == "LEVEL" && x.Value == 0 { // somebody has switched it off, and that was after all it has said so far
			d.requests[name] = slices.DeleteFunc(slices.Clone(all), func(q request) bool { return q.lit })
		}
		return false
	}
	open, bright := d.open(name, now), x.Key == "LEVEL" && x.Value > 0 // how bright it is it says when it has got there
	if !bright {
		d.answers(all[i], now)
	} else if i < len(all)-1 && d.prompt && now.Sub(all[len(all)-1].last) > dimsWithin+tellsAfter*5/3 {
		return false // by now it would have said that before: somebody at the device wants the same
	}
	d.requests[name] = all[i+1:]
	return i < len(all)-1 && (bright || len(open) > 1)
}

// lit takes the news that a dimmer is on. How bright, it says when it has got there; until then it is as bright as it was last.
// With the hub's lock.
func (h *hub) lit(d *device, ch int) {
	name := valueKey(ch, "LEVEL")
	now := h.clock.Now()
	d.wentOff = time.Time{}
	on, off := func(q request) bool { return q.want > 0 }, func(q request) bool { return q.want == 0 }
	all, open, w := slices.Clone(d.requests[name]), d.open(name, now), d.wishes[name]
	others := slices.ContainsFunc(all[:max(0, len(all)-1)], func(q request) bool { return on(q) && now.Sub(q.last) < lateBy })
	if w != nil && w.want > 0 && !others && (w.first.IsZero() || now.Sub(w.first) < soonest) {
		return // no device answers as fast as that: somebody has switched it on just before the order
	}
	if i := slices.IndexFunc(all, func(q request) bool { return on(q) && !q.lit }); i >= 0 {
		d.answers(all[i], now)
		all[i].lit = true
		d.requests[name] = all
	}
	if i := slices.IndexFunc(open, on); i >= 0 && slices.ContainsFunc(open[i:], off) {
		return // it has been told to go off since
	}
	if w != nil && w.want == 0 && h.overruled(d, w, 0) {
		h.drop(d, w)
		w = nil
	}
	switch {
	case w != nil && w.want > 0:
		d.bright = w.want
		if w.came, w.atOnce = true, !others && (!d.isLate() || w.sent == 1 && now.Sub(w.went) <= atOnce); w.atOnce || w.sent > 1 {
			wait := dimsAtMost
			if d.levels < 0 {
				wait = 0
			}
			h.after(d, w, wait, h.unheard)
		}
	case w == nil && asFloat(d.Values[name].V) == 0:
		level := d.bright
		if n := len(all); n > 0 && on(all[n-1]) && now.Sub(all[n-1].last) < lateBy { // the answer to an order nobody waits for any more
			level = all[n-1].want
		}
		if level == 0 {
			level = 1
		}
		h.settled(d, reading{ch, "LEVEL", level}, h.clock.Now())
	}
}
