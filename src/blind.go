// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

// A blind takes a minute for its way, and much may happen meanwhile: the user changes his mind, somebody presses the key at the
// wall, the slats turn after it has arrived. So the addon asks it where it is, every three seconds, until it stands:
//
//	it has arrived                          WORKING ends; a last look a little later finds what the slats did
//	it stands where it stood                the order got lost and goes out again, twice at most
//	it goes away from where it is to go     the same
//	it goes on after STOP                   the same
//	it stands a little way from there       it had obeyed, and somebody has stopped it before the first look
//	it did what it should, and then not     somebody at the device wants it otherwise, and nobody turns it back
//	it stands somewhere else                the same
//	it moves, and nobody has ordered it     the same: it is followed, no more

const (
	firstLook  = 1500 * time.Millisecond // a motor needs a moment to start, and then to go one percent
	nextLook   = 3 * time.Second
	blankLook  = 10 * time.Second       // while it does not know where it is
	lookShare  = 200 * time.Millisecond // so many times this if many are on their way: there are other telegrams, too
	longestRun = 11 * time.Minute       // up and down again; it may take five minutes for one way
	blankRun   = 2 * time.Minute        // … of which nobody knows how far it is
	pauseAtEnd = 30 * time.Second       // where it turns; the motor goes on for a while there, to be sure
	turnsAtEnd = 10 * time.Second       // … but if it was to stop, nobody waits as long as that to see whether it has
	fastestRun = 10 * time.Second       // from one end to the other. Its profile allows 5 s, but hardly any does it in that
	slowestBit = 3 * time.Second        // for one percent, if it takes five minutes for all of them: so long it may seem to stand
)

var haltLooks = []time.Duration{400 * time.Millisecond, 600 * time.Millisecond, 1500 * time.Millisecond, 1700 * time.Millisecond}

const ( // DIRECTION, and the ends at which a way may begin
	stands = iota
	goesUp
	goesDown
	goesSomewhere
)

const ( // DRIVING_MODE
	viaNone = iota
	viaTop
	viaBottom
	viaNearest
)

// place is where a blind stands, 1 is up. NaN: nobody knows, or nobody has asked for it.
type place struct{ level, slats float64 }

var nowhere = place{math.NaN(), math.NaN()}

func (p place) known() bool { return !math.IsNaN(p.level) || !math.IsNaN(p.slats) }

func (p place) like(o place) bool {
	same := func(a, b float64) bool { return alike(a, b) || math.IsNaN(a) && math.IsNaN(b) }
	return same(p.level, o.level) && same(p.slats, o.slats)
}

func (p place) String() string { return fmt.Sprintf("%.2f with its slats at %.2f", p.level, p.slats) }

// heading is where a blind may be on its way to.
type heading struct {
	to    float64
	round int     // 0, or the end it goes to before that
	last  float64 // the last place that agrees with it. NaN: nobody has looked yet, and where it was thought to be may be long ago
}

// next is where it goes now.
func (g heading) next() float64 {
	switch g.round {
	case goesUp:
		return 1
	case goesDown:
		return 0
	}
	return g.to
}

// agree leaves those of the goals that it may still be on its way to, now that it was seen here, and says whether it has come nearer to one
// of them. It is not if it goes away from there or past it, by more than the slack: a blind may give a little where it stops, and may know
// its place only roughly. Since the last look it can have gone so far: it may have been at the end by way of which it goes, and back here.
func agree(goals []heading, now, slack, far float64) (left []heading, nearer bool) {
	keep := func(g heading) {
		switch before, after := g.last-g.next(), now-g.next(); {
		case math.Abs(after)-math.Abs(before) > slack || before*after < 0 && math.Abs(after) > slack:
			return
		case math.IsNaN(g.last):
			g.last = now
		case math.Abs(before)-math.Abs(after) > 0.005:
			g.last, nearer = now, true
		}
		left = append(left, g)
	}
	for _, g := range goals {
		end, last := g.next(), g.last
		if math.IsNaN(last) { // so near, as far as anybody knows
			last = end
		}
		if g.round != 0 && math.Abs(last-end)+math.Abs(now-end) <= far+slack {
			left = slices.DeleteFunc(left, func(x heading) bool { return x.to == g.to && x.round == 0 }) // so it thought before, or it came to that
			keep(heading{to: g.to, last: end})
		}
		keep(g)
	}
	return left, nearer
}

// movement is what the wish for a blind has instead of a value.
type movement struct {
	to      place
	halt    bool      // it is to stand, wherever it is
	watched bool      // somebody moves it at the device
	way     int       // 0, or the end it is to go to first
	goals   []heading // where it may have been on its way to before: it goes on to there if it has not heard the order
	own     []heading // where the order sends it, none: it was seen to do something else
	rested  bool      // nothing was under way when the order went out, as far as anybody knows
	caught  bool      // a STOP has gone out before, and nobody has looked since: maybe it stands because of that
	rolls   bool      // it was just seen to come to where it was sent before: it may go on by one percent
	went    bool      // it was seen on its way since the order went out …
	proved  bool      // … and to none of the goals, so it has heard the order: whatever else it does then, somebody at the device wants it. Or it stands, and does not only seem to

	from, seen place         // where it was when the order went out, and at the last look
	at         time.Time     // when that was
	bit        time.Duration // it goes at least a hundredth within that time
	rough      float64       // so far from there it may stand, as good as it knows
	looks      int           // since then
	still      int           // … so many of them in a row have found it standing
	since      time.Time     // … at least since then
	offBy      time.Time     // until then it may stand only because it has not set off yet after the order before, or turns round
	obeyed     bool          // it was seen doing what was ordered
	rests      bool          // it has done what it should
	direction  int

	ride   ride // of one that is told times, see travel.go
	stage  int
	mended bool
	stray  bool // it goes on though it was to stop, and that stands in the log
}

// ended says for the report how a movement ended; sure: the blind itself has said where it stands.
func (m *movement) ended(sure bool) string {
	switch {
	case m.halt && sure:
		return "it stands"
	case m.halt:
		return "it should stand"
	case sure:
		return "it is there"
	}
	return "it should be there"
}

// hasSetOff says that it stands where it can have got to since the order went out, on its way and not too far. Then it has obeyed, and is
// there, or somebody has stopped it before the first look, or sent it on to the end. Whoever has moved it before the order, and the order
// got lost, would rarely have left it just there. That only its slats stand otherwise says nothing: many a hand turns just those.
func (m *movement) hasSetOff(now place, since time.Duration) bool {
	at, far := m.from.level, float64(since)/float64(fastestRun)+m.rough
	on := func(to float64) bool {
		gone, past := math.Abs(now.level-at), m.beside(to)
		if to > at && alike(now.level, 1) || to < at && alike(now.level, 0) {
			past = 1
		}
		return gone > 0.005 && gone <= far && now.level >= min(at, to-past) && now.level <= max(at, to+past)
	}
	if m.way != 0 {
		end := 0.0
		if m.way == goesUp {
			end = 1
		}
		if on(end) {
			return true
		}
		if alike(now.level, at) { // or it has never left
			return false
		}
		at, far = end, far-math.Abs(end-at) // it has been there already
	}
	return on(m.to.level)
}

// moved says that it no longer is where it was when the order went out, as far as that was known. If only its slats stand otherwise, and
// nobody has ordered that, it says nothing.
func (m *movement) moved(now place) bool {
	return !alike(now.level, m.from.level) || !math.IsNaN(m.to.slats) && !alike(now.slats, m.from.slats)
}

// rolled says that it has gone no farther than that since then.
func (m *movement) rolled(now place) bool { return m.rolls && math.Abs(now.level-m.from.level) < 0.015 }

// tilt is the angle of the slats in a telegram that always says one, from -180 degrees, fully shut, to 180, in steps of 2.
// If nobody has ordered one they are to be flat; only the ends have a telegram without an angle.
func (m *movement) tilt() float64 {
	slats := m.to.slats
	if math.IsNaN(slats) {
		slats = 0.5
	}
	return 2 * math.Round(slats*180-90)
}

func (m *movement) arrived(now place) bool {
	there := func(want, is float64) bool { return math.IsNaN(want) || m.near(want, is) }
	return m.to.known() && there(m.to.level, now.level) && there(m.to.slats, now.slats)
}

// beside is how far from there it may say that it stands: one percent, for some go by the time, or as well as it knows its place. The ends
// it knows for certain.
func (m *movement) beside(want float64) float64 {
	if want > 0.005 && want < 0.995 {
		return max(m.rough, 0.015)
	}
	return 0
}

// near says that it may stand there.
func (m *movement) near(want, is float64) bool {
	return alike(want, is) || math.Abs(want-is) <= m.beside(want)
}

// elsewhere says that it may stand where it was going before.
func (m *movement) elsewhere(now place) bool {
	return slices.ContainsFunc(m.goals, func(g heading) bool { return m.near(g.to, now.level) })
}

// turning says that it may stand at an end because it is about to turn round there.
func (m *movement) turning(now place) bool {
	return slices.ContainsFunc(m.goals, func(g heading) bool { return g.round != 0 && m.near(g.next(), now.level) })
}

// setsOff notes where the order sends it that goes out now, for the first time or once more.
func (m *movement) setsOff() {
	if m.own = nil; !math.IsNaN(m.to.level) {
		m.own = []heading{{m.to.level, m.way, math.NaN()}}
	}
}

// goesOn strikes out the goals it cannot be on its way to, so long after the last look and after the order, and says whether it has come
// nearer to one of the others. If none of them is left it has heard the order.
func (m *movement) goesOn(now place, looked, ordered time.Duration) bool {
	slack := 0.015 + m.rough
	left, nearer := agree(m.goals, now.level, slack, farthest(looked))
	m.proved = m.proved || len(m.goals) > 0 && len(left) == 0
	m.goals = left
	m.own, _ = agree(m.own, now.level, slack, farthest(min(looked, ordered)))
	return nearer
}

// farthest is how far a blind can have gone within that time. None goes all the way in less than half the time of the fastest that this
// add-on reckons with.
func farthest(time time.Duration) float64 { return 2 * float64(time) / float64(fastestRun) }

// towards is where it may be on its way to when the next order goes out: to where it was sent, unless it is there, or on to where it was
// going before. If it goes another way, or on by more than one percent, somebody at the device has sent it to that end, or stops it before.
// One that was to stand, or that somebody has moved there, may only seem to: it is slow, or nobody has looked long enough.
func (m *movement) towards() []heading {
	var to []heading
	if !m.proved {
		to = slices.Clone(m.goals)
	}
	if !m.rests {
		for _, own := range m.own { // once, however often somebody orders that
			to = append(slices.DeleteFunc(to, func(g heading) bool { return g.to == own.to && g.round == own.round }), own)
		}
	}
	done := m.rests && (m.to.known() || m.proved)
	if end, goes := m.end(); goes && !done && !alike(end, m.seen.level) && !m.ahead(to, m.seen, max(m.rough, 0.015)) {
		to = append(to, heading{to: end, last: m.seen.level})
	}
	return to
}

// end is the one it goes to, if it is known which way it goes.
func (m *movement) end() (level float64, goes bool) {
	return numeric(m.direction == goesUp), m.direction == goesUp || m.direction == goesDown
}

// ahead says whether one of the goals lies the way it goes, or so little behind.
func (m *movement) ahead(goals []heading, now place, behind float64) bool {
	end, _ := m.end()
	return slices.ContainsFunc(goals, func(g heading) bool { return math.Abs(g.next()-end) <= math.Abs(now.level-end)+behind })
}

// nearer is by how much it has come nearer to where it is to go, since the last look. NaN: there is no saying.
func (m *movement) nearer(now place) float64 {
	if m.way != 0 {
		return math.NaN()
	}
	return math.Abs(m.seen.level-m.to.level) - math.Abs(now.level-m.to.level)
}

// place is where the device has said that it stands, before the user's corrections.
func (d *device) place(ch int) place {
	at := func(key string) float64 {
		if r, ok := d.Values[valueKey(ch, key)]; ok {
			return r.N
		}
		return math.NaN()
	}
	return place{at("LEVEL"), at("LEVEL_2")}
}

// blindIn is the channel of the blind that readings are about, 0 if they are not about one.
func (d *device) blindIn(list []reading) int {
	for _, x := range list {
		if x.Channel < len(d.Channels) && d.Channels[x.Channel].Type == "BLIND" {
			return x.Channel
		}
	}
	return 0
}

// motorIn is what the device says of its motor, NaN if it does not.
func motorIn(list []reading) float64 {
	for _, x := range list {
		if x.Key == "DIRECTION" && x.Value != goesSomewhere {
			return x.Value
		}
	}
	return math.NaN()
}

// turned is a direction as the user sees it, or the device: one may be the other way round.
func (d *device) turned(ch, direction int) int {
	if d.setting(ch, "INVERT") == true && (direction == goesUp || direction == goesDown) {
		return goesUp + goesDown - direction
	}
	return direction
}

// locked says whether the blind obeys nobody now.
func (d *device) locked(ch int) bool {
	for _, key := range []string{"INHIBIT", "ALARM"} {
		if d.Values[valueKey(ch, key)].V == true && d.wishes[valueKey(ch, key)] == nil && !d.p.alone() { // that kind still obeys this gateway
			return true
		}
	}
	return false
}

// steer makes one wish of what a call wants of a blind, and takes that out of the orders. What an earlier one still has to do
// goes on: the slats turn after the new way, or the way goes on with new slats. With the hub's lock.
func (h *hub) steer(d *device, ch int, orders map[string]float64) (*wish, error) {
	if d.Channels[ch].Type != "BLIND" {
		return nil, nil
	}
	ordered := func(key string) float64 {
		v, ok := orders[key]
		if delete(orders, key); !ok {
			return math.NaN()
		}
		if v = math.Round(v*100) / 100; d.setting(ch, "INVERT") == true {
			v = 1 - v
		}
		return v
	}
	now := d.place(ch)
	old := d.wishes[valueKey(ch, "LEVEL")]
	m := &movement{to: place{ordered("LEVEL"), ordered("LEVEL_2")}, halt: !math.IsNaN(ordered("STOP")), from: now, seen: now, bit: slowestBit, rested: old == nil}
	if _, locks := orders["INHIBIT"]; locks && !m.to.known() && d.p.timed() && d.account(ch).under() != nil { // that stops it
		m.halt = true
	}
	if m.halt && m.to.known() {
		return nil, errors.New("STOP and a position at the same time")
	} else if !m.halt && !m.to.known() {
		return nil, nil
	}
	between := m.to.level > 0.005 && m.to.level < 0.995
	there := m.near(m.to.level, now.level) // not all the way for one percent: many a program orders the same again and again
	if d.p.timed() {                       // but where this one stands is only reckoned, and gets right again at an end
		there = alike(m.to.level, now.level)
	}
	if between && (old != nil || !there) {
		switch d.setting(ch, "DRIVING_MODE") {
		case viaTop:
			m.way = d.turned(ch, goesUp)
		case viaBottom:
			m.way = d.turned(ch, goesDown)
		case viaNearest:
			if m.way = goesDown; m.to.level >= 0.5 {
				m.way = goesUp
			}
		}
	}
	key := "STOP"
	if old != nil {
		m.direction, m.at, m.bit, m.goals = old.move.direction, old.move.at, old.move.bit, old.move.towards()
		if m.offBy = old.move.offBy; !old.move.went && old.went.Add(firstLook).After(m.offBy) {
			m.offBy = old.went.Add(firstLook)
		}
		m.caught = old.move.caught || old.move.halt && !old.move.rests
		m.rolls = old.move.rests && old.move.since.Equal(old.move.at) || old.move.rolls && alike(old.move.seen.level, old.move.from.level)
	}
	if !m.halt {
		key = "LEVEL"
		if old != nil && !old.move.rests {
			if math.IsNaN(m.to.level) {
				m.to.level = old.move.to.level
			}
			if math.IsNaN(m.to.slats) {
				m.to.slats = old.move.to.slats
			}
		}
		if math.IsNaN(m.to.slats) && d.setting(ch, "ADJUST_SLATS") == true {
			m.to.slats = now.slats
		}
		switch to := m.to.level; {
		case m.way != 0:
			m.direction = m.way
		case to > now.level || alike(to, 1):
			m.direction = goesUp
		case to < now.level || alike(to, 0):
			m.direction = goesDown
		default:
			m.direction = goesSomewhere
		}
	}
	if d.p.timed() {
		return h.sendOff(d, ch, m)
	}
	w := &wish{ch: ch, key: "LEVEL", msg: d.p.message("set", ch, key), want: math.NaN(), move: m}
	if w.msg.Rough > 0 {
		m.rough = float64(w.msg.Rough)/100 + 0.005
	}
	if end := d.p.message("end", ch, key); end != nil && !between && math.IsNaN(m.to.slats) {
		w.msg = end
	}
	if !m.halt && math.IsNaN(m.to.level) && !w.msg.keeps(key) { // only the slats: it goes to where it is
		m.to.level = now.level
	}
	m.setsOff()
	w.data = func() ([]byte, error) {
		return w.msg.payload(ch, func(name string) (float64, bool) {
			switch name {
			case "LEVEL":
				if d.inverse && w.msg.For == "set" { // the ends have commands of their own
					return 1 - m.to.level, !math.IsNaN(m.to.level)
				}
				return m.to.level, !math.IsNaN(m.to.level)
			case "LEVEL_2":
				return m.to.slats, !math.IsNaN(m.to.slats)
			case "WAY":
				return float64(m.way), true
			case "TILT_WAY":
				return numeric(m.tilt() < 0), true
			case "TILT_BY":
				return math.Abs(m.tilt()), true
			}
			return d.said(ch, name)
		})
	}
	_, err := w.data()
	return w, err
}

// lookAfter is how long it takes until the addon looks where the blind is. With the hub's lock.
func (h *hub) lookAfter(w *wish) time.Duration {
	m, wait, moving := w.move, nextLook, 0
	switch {
	case m.halt && m.looks < len(haltLooks):
		wait = haltLooks[m.looks]
	case m.looks == 0 || m.still > 0 && !m.rests:
		wait = firstLook
	}
	if !m.halt && m.looks > 0 && !m.seen.known() {
		wait = blankLook
	}
	for _, d := range h.devices {
		for _, w := range d.wishes {
			if w.move != nil {
				moving++
			}
		}
	}
	return max(wait, time.Duration(moving)*lookShare)
}

// observe decides how a movement goes on after the device has said where the blind stands; was is what it had said before, and
// list all it says now. With the hub's lock.
func (h *hub) observe(d *device, ch int, was place, list []reading) {
	if d.p.timed() {
		h.travelled(d, ch, list)
		return
	}
	motor := motorIn(list)
	now, at, runs := d.place(ch), h.clock.Now(), motor == goesUp || motor == goesDown
	w := d.wishes[valueKey(ch, "LEVEL")]
	if w == nil {
		if runs || was.known() && now.known() && !now.like(was) {
			w = &wish{ch: ch, key: "LEVEL", want: math.NaN(), began: at, move: &movement{to: nowhere, watched: true, from: was, seen: now, at: at, rests: !runs, bit: slowestBit}}
			w.move.heads(was, now, motor)
			d.wishes[valueKey(ch, "LEVEL")] = w
			h.working(d, ch)
			h.after(d, w, h.lookAfter(w), h.inquire)
		}
		return
	}
	m := w.move
	arrived, exactly := m.arrived(now), (math.IsNaN(m.to.level) || alike(m.to.level, now.level)) && (math.IsNaN(m.to.slats) || alike(m.to.slats, now.slats))
	if arrived && !exactly {
		// Or it has not heard the order. Then it was near before, or it has gone to where an earlier one has sent it: on its way there it may
		// have come nearer, too. Or it waits at the end by way of which it goes.
		arrived = (m.way == 0 || !alike(now.level, endOf(m.way))) && (w.sent == mostSent || !m.elsewhere(now) && (m.obeyed || m.moved(now)))
	}
	if w.asked == 0 && !arrived && !(m.watched && (runs || !now.like(m.seen))) { // it may be the answer to a question before the order, or say nothing new
		return
	}
	w.asked = 0
	if m.looks++; m.looks == 1 && !m.from.known() { // it is the first that is known of it
		m.from, m.seen = now, now
	}
	m.heads(m.seen, now, motor)
	moves, nearer := (runs || !now.like(m.seen)) && motor != stands, m.nearer(now)
	there := arrived && (!moves || exactly && !runs && m.way == 0)       // else it may only pass by
	if more := math.Abs(now.level-m.seen.level)*100 - 1; m.at.IsZero() { // how old that place is nobody knows
		m.at = w.went
	} else if more > 0.5 { // it says it in whole hundredths, so it may have gone almost one less
		m.bit = min(m.bit, time.Duration(float64(at.Sub(m.at))/more))
	}
	if m.still++; moves && !there {
		m.still = 0
	} else if m.still == 1 {
		if m.since = m.at; moves { // it has just come there, or passes by
			m.since = at
		}
	}
	goesOn := m.goesOn(now, at.Sub(m.at), at.Sub(w.went))
	m.at = at
	strays := m.still == 0 && m.looks > 1 && (m.halt || m.rests && !arrived || nearer < -0.005 && !m.near(m.to.level, now.level) || m.way != 0 && len(m.own) == 0)
	m.rests = there || (m.halt || m.watched) && m.still > 0
	turns := !m.rested && alike(now.level, m.seen.level) // only its slats, and that may still be because of what was under way before
	m.went = m.went || !m.rolled(now) && (!turns && (runs || m.looks > 1 && m.still == 0) || m.looks == 1 && !m.caught && m.hasSetOff(now, at.Sub(w.went)))
	m.caught = false
	stood := m.bit // so long it has to stand before it has stopped, and does not only seem to because it is slow …
	if m.turning(now) {
		stood = turnsAtEnd // … or because it is about to turn round there
	}
	since := m.since
	if m.offBy.After(since) {
		since = m.offBy
	}
	m.proved = m.proved || m.rests && at.Sub(since) >= stood
	lost := strays && !m.proved && (goesOn || m.elsewhere(now) || m.halt && (len(m.goals) == 0 || runs && m.ahead(m.goals, now, -0.005)))
	if strays { // if the order got lost it only came past there, on its way to where it was going before, or seemed to stand because it is slow
		m.obeyed = m.obeyed && !lost
	}
	if strays && m.obeyed && !(m.halt && alike(now.level, m.seen.level)) { // so somebody has sent it there since. As long as only its slats turn there is no saying where it goes
		*m = movement{to: nowhere, watched: true, from: now, at: at, looks: m.looks, direction: m.direction, bit: m.bit}
		h.became(w, "somebody at the device has decided otherwise")
		w.by = nil
		w.began = at
	}
	m.obeyed = m.obeyed || m.rests || nearer > 0.005
	m.seen = now
	blank := !math.IsNaN(m.to.level) && math.IsNaN(now.level) && math.IsNaN(motor)
	switch {
	case !m.watched && d.locked(ch):
		h.failed(d, w, "it is locked")
		return
	case m.rests && m.still > 1 && (m.proved || !m.halt && len(m.goals) == 0):
		if m.went && !m.watched {
			h.follows(d)
		}
		h.over(d, w, m.ended(true))
		return
	case at.Sub(w.began) > longestRun || blank && at.Sub(w.began) > blankRun:
		h.failed(d, w, "nobody knows where it stands")
		return
	case m.still > 1 && !m.rests && !blank:
		ends := alike(now.level, 0) || alike(now.level, 1)
		waits := ends && at.Sub(m.since) < pauseAtEnd                               // it may be about to turn round there
		lost = !m.went || !m.proved && m.elsewhere(now)                             // it stands where it stood, or somebody has moved it before the order and nobody has heard of that
		if lost && waits && w.sent > 1 && m.way != 0 && wayTo(now.level) == m.way { // each order may have it wait there once more
			lost = false
		}
		if lost && w.sent == mostSent || !lost && !waits {
			h.failed(d, w, fmt.Sprintf("it was sent to %v, it stands at %v", m.to, now))
			return
		}
	}
	h.working(d, ch)
	if lost && w.sent < mostSent {
		if m.halt && len(m.goals) == 0 { // nobody knew that it was on its way
			m.goals = m.towards()
		}
		m.from, m.looks, m.still, m.went, m.rolls = now, 0, 0, false, false
		m.setsOff()
		h.sendAgain(d, w)
		return
	}
	h.after(d, w, h.lookAfter(w), h.inquire)
}

// heads notes which way it goes, by what the device says or by where it was before.
func (m *movement) heads(before, now place, motor float64) {
	switch d := now.level - before.level; {
	case motor == goesUp || motor == goesDown:
		m.direction = int(motor)
	case d > 0.005:
		m.direction = goesUp
	case d < -0.005:
		m.direction = goesDown
	case m.direction == stands:
		m.direction = goesSomewhere
	}
}
