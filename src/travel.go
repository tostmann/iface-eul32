// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"errors"
	"math"
	"slices"
	"time"
)

// An Eltako blind is not told where to go, but which way and for how long, and it says how long it went. So the addon keeps an
// account of each: where it stood, and its trips since then. For that it has to know how long the blind takes all the way;
// without that it can only be sent up and down.
//
//	it says that it starts               a trip begins
//	it says that it is at an end         that is where it stands, whatever was before
//	it says how long it went             so far it is from where it was
//	it says so though it was sent        its time is over: some say it after each ride, an FSB61NP does. It stands where the time
//	only a part of the way               has brought it
//	it does not say that it starts       when that is overdue, the order goes out again, twice at most, with the time that is
//	                                     left; then it is taken to obey
//	it was going that way already        it has nothing to say then: it is told twice, and is taken to obey. If it stops as if it
//	                                     had not heard that, the order goes out again
//	it does not say how it ended         it is taken to be where it was sent, but nobody is certain then
//	somebody moves it at the device      it is followed, and nobody turns it back
//
// What it says may come late: a FAM14 fetches that from its actuators, one after the other. How late, the addon learns; until then an
// answer is overdue after a second. Each report belongs to the first trip it fits that has none yet. If it fits none, somebody had
// moved the blind before the trips nobody has heard of yet. If the place is not certain, the blind goes to an end before it goes to
// a place in between.
//
// Which kind it is, it shows by itself. Until it has done so twice, nobody can be certain where it is when it says that it is at an
// end so soon. After that its place is certain only if it says at once that it starts, and that its time is over: else somebody may
// have sent it off before the order went out.

const (
	tellsAfter  = 300 * time.Millisecond // so much later a blind says that it starts, or stands
	lateBy      = 12 * time.Second       // … and with a FAM14 it may be ten seconds
	atOnce      = time.Second            // what comes so soon has not waited for a FAM14
	stopsWithin = 2 * time.Second        // after its time is over
	allTheWay   = 3 * time.Minute        // if nobody has said how long it takes
	longestRide = 255 * time.Second
)

// ride is one run of the motor as it is ordered.
type ride struct {
	way   int           // goesUp or goesDown; stands: it is to stop
	lasts time.Duration // 0: somebody at the device has sent it
	whole bool          // to the end
	last  bool          // then the blind is where the user wants it
	sent  time.Time     // when the gateway had sent it, the first time
	again time.Time     // … and the last time
	on    bool          // the device has said that it obeys, or is taken to
}

// least is how long it has gone at least if nobody has stopped it: it may not have heard the first order, and no clock is exact.
func (r *ride) least() time.Duration {
	return r.lasts*29/30 - r.again.Sub(r.sent) - 700*time.Millisecond
}

const ( // how far a movement has come
	atFirst  = iota
	sorted   // it was at an end, so its place is known
	levelled // only the slats are left
)

// trip is one as it was.
type trip struct {
	way     int
	at, end time.Time   // the end is zero while it is under way
	over    time.Time   // then the time is over that an order has set, zero: none has
	more    []time.Time // then it was sent on the same way. Perhaps it had stopped already, and this is two trips
	ran     time.Duration
	heard   time.Time // then the device has said that it began
	again   time.Time // … and once more. Perhaps it had stopped, or it just says so
	unasked bool      // … though no order had wanted that
	undated bool      // it was some time before the next one
	said    bool      // … and how it ended
	vague   bool      // nobody knows which of several orders it has heard first, or since when it has been standing
}

func (r *trip) begun() bool { return !r.heard.IsZero() }

// sending is an order as it went out once.
type sending struct {
	way int
	at  time.Time
}

// account is what is known of a blind that is told times.
type account struct {
	from  place
	sure  bool // it did stand there
	guess bool // … nobody knows, for it may have heard what it was told last, or not
	trips []trip
	told  ride          // the last one that went out
	calls []sending     // which it may still answer
	tours int           // so many times it was sent to a place in between since it was at an end
	habit int           // so many times running it has said that it is at an end when only its time was over; below zero: how long it went
	slow  int           // it says things late: so many have to come at once before that is over, more than there are in one trip
	lag   time.Duration // so long it took to answer at most, of late …
	odd   time.Duration // … and the last time, if it may as well have answered at once, but only when the order had gone out again
}

const (
	callsAll  = 2  // from this habit on it calls each place an end
	callsEnds = -3 // up to this one only an end
)

// says notes what the blind has said when the time of an order was over.
func (a *account) says(atEnd bool) {
	if atEnd {
		a.habit = max(a.habit, 0) + 1
	} else {
		a.habit = min(a.habit, 0) - 1
	}
}

// timely notes how long the blind took to say something, and says whether that was as soon as it happened.
func (a *account) timely(took time.Duration) bool {
	if took > atOnce {
		a.slow = 4
	} else if a.slow > 0 {
		a.slow--
	}
	return a.slow == 0
}

// lags learns how long the blind needs to answer: at most since the first order, at least since the last one. If that is as usual since
// the order has gone out again, the first one may have got lost; as late as that twice in a row is no accident.
func (a *account) lags(most, least time.Duration) {
	if most > atOnce && usual(least) && (a.odd == 0 || (most-a.odd).Abs() > tellsAfter) {
		a.odd = most
		return
	}
	a.odd, a.lag = 0, max(most, a.lag*9/10)
}

// usual says that an answer took as long as it does when it has not waited for a FAM14: 0.3 to 0.4 s.
func usual(took time.Duration) bool { return (took - tellsAfter).Abs() <= tellsAfter*2/3 }

// late says that it answers through a FAM14, and not at once.
func (a *account) late() bool { return a.lag > atOnce }

// patience is how long an order has before it goes out again. Nobody has written down what a blind does when it is sent the same way
// once more while it goes, so one that answers late is not asked to do that.
func (a *account) patience(r *ride) time.Duration {
	if r.way == stands {
		return tellsWithin
	}
	return min(max(tellsWithin, a.lag*5/4), lateBy)
}

// account begins with what was shown last. Somebody may have moved the blind since.
func (d *device) account(ch int) *account {
	if d.accounts[ch] == nil {
		d.accounts[ch] = &account{from: d.place(ch)}
	}
	return d.accounts[ch]
}

// unsettled notes that nobody knows whether the blind has heard what it was told last. With the hub's lock.
func (a *account) unsettled() { a.sure, a.guess = false, true }

// under is the trip under way, nil if the blind stands.
func (a *account) under() *trip {
	if n := len(a.trips); n > 0 && a.trips[n-1].end.IsZero() {
		return &a.trips[n-1]
	}
	return nil
}

// before is the place in the account of something that was before the first trip like that, the last one if there is none.
func (a *account) before(like func(r *trip) bool) int {
	if i := slices.IndexFunc(a.trips, func(r trip) bool { return like(&r) }); i >= 0 {
		return i
	}
	return len(a.trips)
}

// answers says when that order went out which the blind means when it says that it starts, and whether that took long. It takes a
// moment to answer, may do so each time, and does it in order. If it means none, that was a moment ago.
func (a *account) answers(way int, now time.Time) (at time.Time, called, slow bool) {
	for i, c := range a.calls {
		if since := now.Sub(c.at); c.way == way && since > tellsAfter/3 && since < lateBy {
			least := since
			for _, again := range a.calls[i+1:] {
				if s := now.Sub(again.at); again.way == way && s > tellsAfter/3 {
					least = s
				}
			}
			a.lags(since, least)
			a.calls = a.calls[i+1:]
			return c.at, true, !a.timely(since)
		}
	}
	return now.Add(-tellsAfter), false, false
}

// missed finds out at the end of a trip that the blind had not heard the first telegram of its order: not only that it starts, but also
// that it stands comes as soon as usual, counted from the second one. If it seems to be the third one, something else is more likely.
func (a *account) missed(r *trip, n *news, now time.Time) {
	k := slices.IndexFunc(a.calls, func(c sending) bool { return c.way == r.way && c.at.After(r.at) })
	if k < 0 || !usual(r.heard.Sub(a.calls[k].at)) || a.late() {
		return
	}
	at, exact := a.calls[k].at, n.exact()/2
	told := a.told.lasts
	if !a.told.whole {
		told = r.over.Sub(at)
	}
	ran := told
	if n.stopped {
		ran = n.ran
	}
	stopped := (at.Sub(r.at)-ran).Abs() <= exact && told-ran > exact // it has heard the first one, and stops for each other
	if since := now.Sub(at.Add(ran)); stopped || ran-told > exact || (since-tellsAfter).Abs() > tellsAfter/2+exact {
		return
	}
	r.at, r.vague, a.calls = at, n.atEnd, a.calls[k+1:] // or only that it had started got lost: then it has gone for longer
	a.odd, a.slow = 0, 0
}

// ignores says that an order the other way went out in the midst of a trip, and the blind has not turned round, not even when it was
// told so once more. So that trip was earlier: it says things late.
func (a *account) ignores(r *trip, exact time.Duration) bool {
	midst, end := false, r.at.Add(r.ran)
	for _, c := range a.calls {
		if c.way == r.way || !c.at.After(r.at) {
			continue
		}
		if c.at.Sub(end).Abs() <= exact {
			return false
		}
		midst = midst || c.at.Before(end.Add(-tellsAfter))
	}
	return midst
}

// owes says that an order that way went out in that time, which the blind has not answered yet.
func (a *account) owes(way int, after, until time.Time) bool {
	return slices.ContainsFunc(a.calls, func(c sending) bool { return c.way == way && c.at.After(after) && !c.at.After(until) })
}

// hides says that this may be how long the blind went since an order that was sent again, and that it had gone before that: so far that
// it matters where it stands. A FAM14 may get only what it has said last.
func (a *account) hides(r *trip, ran time.Duration, now time.Time) bool {
	since := r.at
	if r.over.IsZero() {
		since = since.Add(5 * tellsWithin / 2) // later than all that go out as long as nobody knows how late it is
	} else if r.over.Sub(r.at)-ran <= 700*time.Millisecond {
		return false
	}
	return a.owes(r.way, since, now.Add(-ran))
}

// during is the trip that way of which the blind has said that it began, and which was under way at that time; nil if there is none.
func (a *account) during(way int, at time.Time) *trip {
	for i := len(a.trips) - 1; i >= 0; i-- {
		r := &a.trips[i]
		if r.way == way && r.begun() && (r.end.IsZero() || !r.at.After(at) && r.at.Add(r.ran).After(at)) {
			return r
		}
	}
	return nil
}

// past gives up what is missing of the trips before that one: it reports in order, so that got lost.
func (a *account) past(i int) {
	for j := range a.trips[:i] {
		if r := &a.trips[j]; !r.said {
			r.said, r.vague = true, true
		}
	}
}

func endOf(way int) float64 { return float64(goesDown - way) }

func wayTo(level float64) int { return goesDown - int(math.Round(level)) } // … the nearest end

func (d *device) span(ch int, key string) time.Duration {
	return time.Duration(d.amount(ch, key) * float64(time.Second))
}

// takes is how long the blind needs all the way, 0: nobody has said. The slats turn first.
func (d *device) takes(ch, way int) time.Duration {
	if d.turned(ch, way) == goesDown {
		return d.span(ch, "REFERENCE_RUNNING_TIME_TOP_BOTTOM")
	}
	return d.span(ch, "REFERENCE_RUNNING_TIME_BOTTOM_TOP")
}

// unit is the step in which it takes its time. Older ones of Eltako know whole seconds only, and so do the central commands.
func (d *device) unit(ch int) time.Duration {
	if d.setting(ch, "RUN_TIME_IN_TENTHS") == false || d.p.message("set", ch, "LEVEL").room("RUN_FOR") == 8 {
		return time.Second
	}
	return time.Second / 10
}

// after is where a trip ends, and whether it went all the way. In the middle stands for somewhere, if nobody knows how long it takes.
func (d *device) after(ch int, from place, r *trip) (to place, whole bool) {
	all, turn, end := d.takes(ch, r.way), d.span(ch, "SLATS_TIME"), endOf(r.way)
	switch {
	case all == 0 && r.ran < allTheWay-time.Second:
		return place{0.5, end}, false
	case all == 0 || r.ran >= all:
		return place{end, end}, true
	}
	share := func(at float64, t, of time.Duration) float64 {
		if r.way == goesUp {
			return min(1, at+float64(t)/float64(of))
		}
		return max(0, at-float64(t)/float64(of))
	}
	if turning := time.Duration(math.Abs(end-from.slats) * float64(turn)); turn == 0 || r.ran >= turning {
		if turn == 0 {
			turning = 0
		}
		return place{share(from.level, r.ran-turning, max(all-turn, 1)), end}, false
	}
	return place{from.level, share(from.slats, r.ran, turn)}, false
}

// mute says that nobody will ever hear from it what it does.
func (d *device) mute() bool { return d.Heard.IsZero() }

// longest is the time after which it must be at its end.
func (d *device) longest(ch, way int) time.Duration {
	if all := d.takes(ch, way); all > 0 {
		return min((all*11/10 + time.Second).Truncate(d.unit(ch)), longestRide)
	}
	return allTheWay
}

// step is where the blind stands after a trip, and whether that is certain.
func (d *device) step(ch int, r *trip, at place, sure bool) (place, bool) {
	if r.end.IsZero() {
		return at, sure
	}
	to, whole := d.after(ch, at, r)
	return to, (whole || sure && d.takes(ch, r.way) > 0) && (r.said || d.mute()) && !r.vague
}

// sum is where the blind stands after all its trips; if it is on its way, where it was.
func (d *device) sum(ch int) (place, bool) {
	a := d.account(ch)
	at, sure := a.from, a.sure
	for i := range a.trips {
		at, sure = d.step(ch, &a.trips[i], at, sure)
	}
	return at, sure
}

// tooSoon says that the blind cannot be at its end so soon after that trip began, even if somebody has got its times wrong.
func (d *device) tooSoon(ch, i int, since time.Duration) bool {
	a, r := d.account(ch), &d.account(ch).trips[i]
	at, sure := a.from, a.sure
	for j := range a.trips[:i] {
		at, sure = d.step(ch, &a.trips[j], at, sure)
	}
	return sure && float64(since) < math.Abs(endOf(r.way)-at.level)*float64(d.takes(ch, r.way))/2
}

// forgo puts trips on account of which nobody will say any more.
func (d *device) forgo(ch int, now time.Time) {
	for a := d.account(ch); len(a.trips) > 0; a.trips = a.trips[1:] {
		r := &a.trips[0]
		if r.end.IsZero() || !r.said && !d.mute() && now.Sub(r.end) < lateBy {
			return
		}
		a.from, a.sure = d.step(ch, r, a.from, a.sure)
	}
}

// goes notes that the motor goes that way since then. With the hub's lock.
func (h *hub) goes(d *device, ch, way int, since time.Time, said bool) {
	d.forgo(ch, h.clock.Now())
	a := d.account(ch)
	if r := a.under(); r != nil {
		if r.way == way {
			if since.After(r.at) && !slices.ContainsFunc(r.more, since.Equal) {
				r.more = append(r.more, since)
			}
			if said && !r.begun() {
				r.heard = h.clock.Now()
			}
			return
		}
		r.end, r.ran = since, max(0, since.Sub(r.at)) // it has turned round, and has not said where
	}
	r := trip{way: way, at: since}
	if said {
		r.heard = h.clock.Now()
	}
	if o := &a.told; o.way == way && !o.whole && since.After(o.sent.Add(-tellsAfter)) && since.Before(o.again.Add(time.Second)) {
		r.over = o.sent.Add(o.lasts)
	}
	a.trips = append(a.trips, r)
}

// stops notes that the motor has been standing since then, as far as anybody can tell. With the hub's lock.
func (h *hub) stops(d *device, ch int, since time.Time) {
	if r := d.account(ch).under(); r != nil {
		r.end, r.ran = h.clock.Now(), max(0, since.Sub(r.at))
	}
	h.shows(d, ch)
}

// shows tells where the blind stands, if it does. With the hub's lock.
func (h *hub) shows(d *device, ch int) {
	if a := d.account(ch); a.under() == nil {
		at, sure := d.sum(ch)
		a.guess = a.guess && !sure
		h.settled(d, reading{ch, "LEVEL", at.level}, h.clock.Now())
		h.settled(d, reading{ch, "LEVEL_2", at.slats}, h.clock.Now())
	}
}

// plan chooses the next ride. False: the blind is where it is to be. With the hub's lock.
func (h *hub) plan(d *device, ch int, m *movement) bool {
	a, to, unit := d.account(ch), m.to, d.unit(ch)
	at, sure := d.sum(ch)
	between, turn := to.level > 0.005 && to.level < 0.995, d.span(ch, "SLATS_TIME")
	whole := func(way int, last bool) {
		m.ride = ride{way: way, lasts: d.longest(ch, way), whole: true, last: last}
		a.tours = 0
	}
	part := func(from, to float64, all time.Duration) bool {
		m.ride = ride{way: goesUp, last: true}
		if to < from {
			m.ride.way = goesDown
		}
		if all == 0 {
			all = d.takes(ch, m.ride.way) - turn
		}
		m.ride.lasts = time.Duration(math.Abs(to-from) * float64(all))
		return d.possible(ch, m.ride.lasts) > 0
	}
	most := d.amount(ch, "REFERENCE_RUN_COUNTER")
	if m.halt {
		m.ride = ride{last: true}
		return true
	}
	if !math.IsNaN(to.level) && !between && m.stage < levelled {
		whole(wayTo(to.level), math.IsNaN(to.slats) || alike(to.slats, to.level))
		m.stage = levelled
	} else if between && m.stage < sorted && (m.way != 0 || !sure || most > 0 && float64(a.tours) >= most) {
		if m.way == 0 {
			m.way = wayTo(to.level)
		}
		whole(m.way, false)
		m.stage = sorted
	} else if a.under() != nil { // where it is exactly, it says when it stands
		m.ride = ride{}
	} else if between && m.stage < levelled && !alike(at.level, to.level) && part(at.level, to.level, 0) { // it is told in steps of 0.01
		if turn > 0 { // they turn first
			m.ride.lasts += time.Duration(math.Abs(endOf(m.ride.way)-at.slats) * float64(turn))
		}
		m.ride.last = math.IsNaN(to.slats) || alike(to.slats, endOf(m.ride.way))
		m.stage = levelled
		a.tours++
	} else if math.IsNaN(to.slats) || !part(at.slats, to.slats, turn) {
		return false
	}
	if !m.ride.whole && m.ride.way != stands {
		m.ride.lasts = d.possible(ch, m.ride.lasts)
	}
	if m.ride.lasts = max(unit, m.ride.lasts.Round(unit)); m.ride.way != stands {
		m.direction = m.ride.way
	}
	return true
}

// timeLeft is how much of its time a ride still has, if it began when it was ordered first.
func (h *hub) timeLeft(r *ride) time.Duration {
	if r.sent.IsZero() || r.whole {
		return r.lasts
	}
	return r.lasts - h.clock.Now().Sub(r.sent)
}

// sendOff makes the wish for a blind that is told times, nil if it stands there already and nothing would change that. With the hub's lock.
func (h *hub) sendOff(d *device, ch int, m *movement) (*wish, error) {
	d.forgo(ch, h.clock.Now())
	if old := d.wishes[valueKey(ch, "LEVEL")]; old != nil && !old.move.ride.sent.IsZero() { // it has had no time to say that it obeys
		h.obeys(d, old)
	}
	if at, _ := d.sum(ch); m.to.level > 0.005 && m.to.level < 0.995 && (d.takes(ch, goesUp) == 0 || d.takes(ch, goesDown) == 0) {
		return nil, errors.New("to stop it in between, the addon has to know how long it takes all the way up and down: enter that on its page first")
	} else if math.IsNaN(m.to.level) && !m.halt && math.IsNaN(at.slats) {
		return nil, errors.New("nobody knows how its slats stand: send it up or down first")
	}
	m.rests = m.halt && d.account(ch).under() == nil
	if !h.plan(d, ch, m) {
		if d.wishes[valueKey(ch, "LEVEL")] == nil {
			h.shows(d, ch)
			return nil, nil
		}
		m.ride = ride{} // an earlier order was to send it somewhere else in a moment: now it is to stand
	}
	w := &wish{ch: ch, key: "LEVEL", msg: d.p.message("set", ch, "LEVEL"), want: math.NaN(), move: m}
	if d.p.tapped() {
		return w, nil
	}
	w.data = func() ([]byte, error) {
		msg := w.msg
		if end := d.p.message("end", ch, "LEVEL"); end != nil && m.ride.whole { // it stops by itself there
			msg = end
		}
		return msg.payload(ch, func(name string) (float64, bool) {
			switch name {
			case "RUN_FOR":
				if m.ride.way == stands {
					return 255, msg.room(name) > 8 // it does not count then
				}
				return max(1, math.Round(float64(h.timeLeft(&m.ride))/float64(d.unit(ch)))), true
			case "WAY":
				return float64(m.ride.way), true
			case "RUN_TIME_IN_TENTHS":
				return numeric(d.setting(ch, name)), true
			}
			return d.said(ch, name)
		})
	}
	_, err := w.data()
	return w, err
}

// called notes that an order went out: the blind will answer to it, whatever has become of the wish meanwhile. It gives back the
// trip that way that is under way, if there is one. With the hub's lock.
func (d *device) called(ch int, r *ride, now time.Time) *trip {
	if r.again = now; r.sent.IsZero() {
		r.sent = now
	}
	if r.way == stands {
		return nil
	}
	a := d.account(ch)
	a.calls = slices.DeleteFunc(a.calls, func(c sending) bool { return now.Sub(c.at) >= lateBy })
	a.told, a.calls = *r, append(a.calls, sending{r.way, now})
	u := a.under()
	if u == nil || u.way != r.way {
		return nil
	}
	if u.more = append(u.more, now); !r.whole {
		u.over = r.sent.Add(r.lasts)
	}
	return u
}

// departed goes on when the gateway has sent an order to such a blind. With the hub's lock.
func (h *hub) departed(d *device, w *wish) {
	r, silent := &w.move.ride, d.Heard.IsZero() // it never says anything
	if u := d.called(w.ch, r, h.clock.Now()); u != nil {
		silent = silent || u.begun() // or has nothing to say, for it is going
	}
	switch {
	case silent && w.sent == 1 && (r.whole || r.way == stands || r.lasts > 2*onceMore):
		h.obeys(d, w) // so it is told twice
		h.after(d, w, onceMore, h.sendAgain)
	case silent || r.on:
		h.starts(d, w)
	default:
		h.after(d, w, d.account(w.ch).patience(r), h.silentStart)
	}
}

// silentStart: the blind has not said that it obeys. With the hub's lock.
func (h *hub) silentStart(d *device, w *wish) {
	r := &w.move.ride
	rests := r.way == stands && d.account(w.ch).under() == nil // then it has nothing to say
	if w.sent < mostSent && !(rests && w.sent > 1) && (r.way == stands || h.timeLeft(r) >= d.unit(w.ch)) {
		h.sendAgain(d, w)
		return
	}
	if !rests {
		h.unconfirmed(d, w)
	}
	h.starts(d, w)
}

// obeys takes a ride as begun. With the hub's lock.
func (h *hub) obeys(d *device, w *wish) {
	r := &w.move.ride
	if r.on = true; r.way != stands {
		h.goes(d, w.ch, r.way, r.sent, false)
	} else {
		h.stops(d, w.ch, r.sent)
	}
}

// starts goes on with a ride that has begun. With the hub's lock.
func (h *hub) starts(d *device, w *wish) {
	r := &w.move.ride
	if h.obeys(d, w); r.way == stands {
		h.arrives(d, w)
		return
	}
	wait := r.lasts
	if wait == 0 {
		if wait = d.takes(w.ch, r.way) * 11 / 10; wait == 0 {
			wait = allTheWay
		}
	}
	if wait -= h.clock.Now().Sub(r.sent); !d.Heard.IsZero() { // it says so when it has stopped, but perhaps late
		wait += max(stopsWithin, d.account(w.ch).patience(r))
	}
	h.working(d, w.ch)
	h.after(d, w, max(0, wait), h.silentEnd)
}

// silentEnd: the ride must be over. With the hub's lock.
func (h *hub) silentEnd(d *device, w *wish) {
	r := &w.move.ride
	until := r.sent.Add(r.lasts)
	if r.lasts == 0 {
		until = r.sent.Add(allTheWay)
	}
	h.stops(d, w.ch, until)
	h.arrives(d, w)
}

// arrives goes on after a ride: with the next one, or it was the last. If an order got lost, the blind may stand somewhere else
// then: the rest follows, once. With the hub's lock.
func (h *hub) arrives(d *device, w *wish) {
	m := w.move
	at, sure := d.sum(w.ch)
	least, _, _ := d.reach(w.ch)
	half := func(all time.Duration) float64 { return 0.6 * float64(least) / float64(max(all, 1)) } // it cannot do better than half a step
	off, tilted := math.Abs(at.level-m.to.level) > max(0.02, half(d.takes(w.ch, m.ride.way))), math.Abs(at.slats-m.to.slats) > max(0.1, half(d.span(w.ch, "SLATS_TIME")))
	if trips := d.account(w.ch).trips; m.ride.whole && !m.mended && !sure && d.mute() && len(trips) > 0 && trips[len(trips)-1].vague {
		m.stage, m.mended, m.ride.last = atFirst, true, false // nobody knows whether it has got there
	} else if m.ride.last && !m.ride.whole && (off || tilted) && !m.mended {
		if sure {
			m.stage, m.mended, m.ride.last = sorted, true, false
			if !off {
				m.stage = levelled
			}
		} else if n := len(trips); n > 0 && (trips[n-1].said || d.mute()) && trips[n-1].vague { // it has gone for less time, or before that, too
			m.stage, m.mended, m.ride.last = atFirst, true, false
		}
	}
	if m.ride.last || !h.plan(d, w.ch, m) {
		if sure && d.Heard.After(w.began) {
			h.follows(d)
		}
		h.over(d, w, m.ended(sure))
		return
	}
	w.sent = 0
	h.sendAgain(d, w)
	h.working(d, w.ch)
}

// news is what such a blind says of its motor.
type news struct {
	way      int     // that it goes that way, if none of the others is true
	atEnd    bool    // that it is at an end, or only that its time is over
	level    float64 // … at that end
	stopped  bool    // that it has gone so long
	ran      time.Duration
	roughly  bool // … in whole seconds
	doubtful bool // it says that it is at an end, and may mean something else
}

func newsOf(list []reading) (n news) {
	for _, x := range list {
		switch x.Key {
		case "DIRECTION", "RAN_TO":
			n.way = int(x.Value)
		case "LEVEL":
			n.way, n.level, n.atEnd = wayTo(x.Value), x.Value, true
		case "RAN", "RAN_SECONDS":
			n.ran, n.stopped, n.roughly = time.Duration(x.Value*float64(time.Second)), true, x.Key == "RAN_SECONDS"
		}
	}
	return n
}

// exact is how exactly anybody knows when the blind has stopped.
func (n *news) exact() time.Duration {
	if n.roughly {
		return tellsAfter + time.Second/2
	}
	return tellsAfter
}

// means finds out what the blind means if it says that it is at an end though it was sent only a part of the way: that the time of the
// trip i is over, and it stands where that has brought it. With -1 nobody knows of a trip. True: it says so the moment that time was over.
func (d *device) means(ch, i int, n *news, now time.Time) bool {
	a, all := d.account(ch), d.takes(ch, n.way)
	o, honest := &a.told, a.habit <= callsEnds
	over := o.sent.Add(o.lasts)
	n.doubtful = n.atEnd && o.way == n.way && !o.whole && !now.Before(over) && now.Sub(over) < lateBy
	if i < 0 {
		return false
	}
	r := &a.trips[i]
	since, due := now.Sub(r.at), r.over.Sub(r.at)
	punctual := now.Add(-tellsAfter).Sub(r.over).Abs() <= tellsAfter
	there := !punctual && o.whole && o.way == n.way && now.Sub(o.sent) >= all*9/10 // it was sent on, to the end
	partly := due > 0 && !there && since >= due*9/10 && since < due+lateBy
	switch {
	case n.stopped:
		if partly && r.begun() && (n.ran-due).Abs() < 150*time.Millisecond {
			a.says(false)
		}
		if r.vague = r.vague || !r.again.IsZero() && a.misses(r, n, now); n.roughly && (n.ran-due).Abs() <= time.Second/2 {
			n.ran = due
		}
	case partly && r.begun() && since < all*9/10:
		a.says(true)
	}
	switch slow := n.atEnd && partly && !a.timely(now.Sub(r.over)); {
	case !n.atEnd:
	case honest: // then it went on before anybody knew of that, unless it is another device than before
		n.doubtful = n.doubtful || partly || d.tooSoon(ch, i, since)
	case partly:
		n.atEnd, n.stopped, n.ran = false, true, due
		r.vague = r.vague || a.habit < callsAll || !r.begun() || slow || a.late() // or it is at the end, or it began before the order
	case d.tooSoon(ch, i, since): // the same, of an order nobody knows about
		n.atEnd, n.stopped, n.ran, r.vague = false, true, max(0, since-tellsAfter), true
	default:
		if a.slow > 0 {
			since -= lateBy
		}
		// or it was sent on, all the way, and has had the time for that; but it may only be late with the end of the part before
		reached := o.whole && o.way == n.way && now.Sub(o.again) >= all && now.Sub(r.over) >= lateBy
		n.doubtful = since < all && !reached
	}
	return punctual
}

// misses says whether a blind that has said twice that it starts tells only how long it went the second time: then nobody has
// heard that it had stopped before.
func (a *account) misses(r *trip, n *news, now time.Time) bool {
	long := r.over.Sub(r.at)
	if !r.end.IsZero() {
		long = r.ran
	} else if a.slow == 0 {
		long = now.Add(-tellsAfter).Sub(r.at)
	}
	return long-n.ran > 700*time.Millisecond
}

// apart finds out whether the trip i was more than one: the blind may have stopped, and gone on the same way when it was sent on, or
// when somebody at the device wanted it to. It says which of them the report is about, and whether it has gone on after that.
func (a *account) apart(i int, n *news, now time.Time) (which int, on bool) {
	r := &a.trips[i]
	off := func(since time.Time) time.Duration { return (now.Sub(since) - n.ran).Abs() }
	second := off(r.again) < off(r.heard) && (off(r.again) <= max(time.Second, a.lag) || r.at.Add(n.ran).Before(r.again.Add(-lateBy)))
	if a.slow > 0 && r.unasked { // it says all of it late, but in order: so the end of the first one got lost
		second = true
	}
	if !r.again.IsZero() && second { // it counts from there
		next := trip{way: r.way, at: r.again.Add(-tellsAfter), more: r.more, end: r.end, heard: r.again}
		if r.end = next.at; !r.over.IsZero() && r.over.Before(r.end) { // it had stopped by itself
			r.end = r.over
		}
		r.ran, r.said, r.vague, r.more, r.again = max(0, r.end.Sub(r.at)), true, true, nil, time.Time{}
		i++
		a.trips = slices.Insert(a.trips, i, next)
		r = &a.trips[i]
	}
	k := slices.IndexFunc(r.more, func(t time.Time) bool { return r.at.Add(n.ran).Before(t.Add(n.exact())) })
	if k < 0 {
		return i, false
	}
	next := trip{way: r.way, at: r.more[k], more: r.more[k+1:], over: r.over, end: r.end, ran: max(0, r.ran-r.more[k].Sub(r.at))}
	r.end, r.more, r.again = next.at, nil, time.Time{}
	a.trips = slices.Insert(a.trips, i+1, next)
	return i, true
}

// unsaid is the first trip that way of which nobody has heard how it ended, -1: there is none.
func (a *account) unsaid(way int) int {
	return slices.IndexFunc(a.trips, func(r trip) bool { return r.way == way && !r.said })
}

// travelled takes what such a blind says of its motor. With the hub's lock.
func (h *hub) travelled(d *device, ch int, list []reading) {
	n, now := newsOf(list), h.clock.Now()
	d.forgo(ch, now)
	if !n.atEnd && !n.stopped {
		if n.way != stands {
			h.departs(d, ch, n.way)
		}
		return
	}
	a, w := d.account(ch), d.wishes[valueKey(ch, "LEVEL")]
	i := a.unsaid(n.way)
	if w != nil && i < 0 {
		r := &w.move.ride
		since := now.Sub(r.sent)
		if r.way == n.way && !r.on && !r.whole && !r.sent.IsZero() && (n.atEnd && since >= r.lasts*9/10 || n.stopped && n.ran <= since) { // nobody has heard that it began
			h.obeys(d, w)
			i = a.unsaid(n.way)
		}
	}
	if i >= 0 && n.stopped && !a.trips[i].begun() && a.trips[i].at.Add(n.ran+tellsAfter).After(now.Add(n.exact())) {
		i = -1 // it went for longer than since that order, so this is about a trip before it that nobody has heard begin
	}
	known := i >= 0
	if known {
		a.missed(&a.trips[i], &n, now)
	}
	punctual := d.means(ch, i, &n, now)
	for n.atEnd && i >= 0 && i+1 < len(a.trips) && a.trips[i+1].way == n.way { // it was sent on that way, and is still there
		i++
	}
	earlier := known && !a.trips[i].end.IsZero() // it is not about what is under way now
	deaf := false                                // it has gone on as if nobody had sent it on
	owed := false                                // it has stopped, and will go on: some do so for an order they have heard already
	if n.atEnd {
		if u := a.under(); i < 0 && (u == nil || now.Sub(u.at) >= lateBy) {
			if i = len(a.trips) - 1; u != nil && w != nil { // somebody has turned it round, and nobody has heard that
				h.drop(d, w)
				w = nil
			}
		}
		a.from, a.sure, a.trips = place{n.level, n.level}, !n.doubtful, a.trips[i+1:]
	} else {
		if i < 0 { // nobody has heard it start
			earlier = w != nil && n.ran > now.Sub(w.move.ride.sent)+time.Second
			i = a.before(func(r *trip) bool { return !r.said })
			a.trips = slices.Insert(a.trips, i, trip{way: n.way, at: now, end: now})
		}
		a.past(i)
		i, on := a.apart(i, &n, now)
		if on && w != nil && a.trips[i+1].end.IsZero() && w.move.ride.way == n.way && w.move.ride.on { // it has to say that it starts, then
			w.move.ride.on = false
			h.after(d, w, tellsWithin, h.silentStart)
		}
		r := &a.trips[i]
		deaf = !on && len(r.more) > 0 && (punctual || r.at.Add(n.ran).Sub(r.over).Abs() <= n.exact())
		if (a.late() || a.odd > 0) && a.hides(r, n.ran, now) {
			r.vague = true
		}
		if r.ran, r.said = n.ran, true; r.end.IsZero() {
			r.end = now
		}
		undated := r.undated || r.begun() && r.heard.Sub(r.at) <= atOnce && (a.slow > 0 || a.ignores(r, n.exact())) // it says things late, and nobody had ordered that
		if until := r.at.Add(max(0, n.ran-tellsAfter)); known && !undated {                                         // it reports in order, so it will answer none of before
			a.calls = slices.DeleteFunc(a.calls, func(c sending) bool { return !c.at.After(until) })
			owed = a.owes(n.way, r.at.Add(n.ran-tellsAfter/2), now)
		}
	}
	if h.shows(d, ch); w == nil || a.under() != nil || w.move.ride.sent.IsZero() {
		return
	}
	if at := &w.move.ride; earlier && !(n.atEnd && !n.doubtful && at.whole && at.way == n.way) { // else it is where it is to go
		return
	}
	switch r := &w.move.ride; {
	case deaf && r.whole && r.way == n.way:
		r.on, r.sent, w.sent = false, time.Time{}, 0
		h.sendAgain(d, w)
	case r.on && r.way == n.way && owed: // it goes on when it hears that
	case r.on && r.way == n.way && n.stopped && n.ran < r.least(): // somebody at the device has stopped it
		h.drop(d, w)
	case r.way == n.way && (r.on || n.atEnd) || r.way == stands: // or it has not heard the order yet
		r.on = true
		h.arrives(d, w)
	}
}

// departs: the blind says that it goes that way. With the hub's lock.
func (h *hub) departs(d *device, ch, way int) {
	a, w, now := d.account(ch), d.wishes[valueKey(ch, "LEVEL")], h.clock.Now()
	at, called, slow := a.answers(way, now)
	ours := called && w != nil && w.move.ride.way == way && !w.move.ride.sent.IsZero() && !at.Before(w.move.ride.sent)
	since := now.Add(-tellsAfter)
	if slow { // else it says so 0.3 to 0.4 s after it started, whoever wanted that
		since = at
	}
	if r := a.during(way, at); r != nil { // it had stopped, and nobody has heard that; or it just says so once more
		r.again, r.unasked = now, r.unasked || !called
		r.more = slices.DeleteFunc(r.more, func(t time.Time) bool { return !t.After(at) })
		if ours {
			h.starts(d, w)
		}
		if called {
			return
		}
	} else {
		i := a.before(func(r *trip) bool { return !r.begun() && !r.said && now.Sub(r.at) < lateBy })
		a.past(i)
		if i < len(a.trips) && a.trips[i].way == way { // it is about that one
			if a.trips[i].heard = now; ours && !w.move.ride.on && i == len(a.trips)-1 {
				h.starts(d, w)
			}
			return
		} else if i < len(a.trips) && !ours { // that was before
			a.trips = slices.Insert(a.trips, i, trip{way: way, at: a.trips[i].at, end: a.trips[i].at, heard: now, undated: true})
			return
		}
		if u := a.under(); u != nil && u.way == way { // it had not started then: it has not heard that order at all
			u.end, u.ran = since, 0
		}
		if ours { // the first order may have got lost: it goes for less time then
			h.goes(d, ch, way, at, true)
			a.under().vague = a.late() && at.After(w.move.ride.sent)
			h.starts(d, w)
			return
		}
		h.goes(d, ch, way, since, true)
	}
	if w != nil && !w.move.watched && !w.move.ride.on && (w.move.ride.sent.IsZero() || now.Sub(w.move.ride.sent) < lateBy) { // it was before the order
		return
	}
	if w != nil { // somebody at the device wants it otherwise
		if r := &w.move.ride; !w.move.watched && !r.on && !r.sent.IsZero() {
			a.sure = false // it may have obeyed before that, and nobody has heard it
		}
		h.drop(d, w)
	}
	w = &wish{ch: ch, key: "LEVEL", want: math.NaN(), began: now, move: &movement{to: nowhere, watched: true, direction: way,
		ride: ride{way: way, last: true, sent: since}}}
	d.wishes[valueKey(ch, "LEVEL")] = w
	h.starts(d, w)
}
