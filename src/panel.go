// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"
)

// Room panels with a display sleep most of the time, and hear something only right after they have said something. What the user
// orders waits until then and is shown at once; another value says that it waits. The panel has it when its next report says so,
// else it is told once more. Whoever sets something at the panel meanwhile has the last word.
//
// Those of Kieback&Peter want an answer to each telegram within 250 ms, be it that there is nothing new.
// Those of Thermokon fetch theirs from a mailbox, see smartack.go, and want to hear once more what is to stay as it is.
// Devices of both kinds were never here: nobody has seen yet how they take it.

const (
	slotWait   = 250 * time.Millisecond // so long a panel listens
	mostBegged = 3                      // so often it is asked for something it has not told
	slotOver   = time.Second            // whatever comes after that is no answer to an answer
)

// panel is what the addon keeps for one.
type panel struct {
	Wants map[string]*want `json:"wants,omitempty"` // what it is to hear, by the name of the value

	said  map[string]float64 // what it has said last
	last  *message           // what it was told last, …
	at    time.Time          // … and when that was due, …
	went  time.Time          // … and when it went out
	begs  int                // so many times it was asked for something since it was told that
	touch bool               // its telegram says that somebody has operated it, and not what has changed
	mute  string             // why it got no answer, so that the log says it only once
}

// want is a value the user wants, and how many times the panel was told so.
type want struct {
	Value float64 `json:"value"`
	Told  int     `json:"told,omitempty"`

	before []float64 // of earlier orders: it was told these, and has not said yet whether it has them
}

// blindly is how many times a panel is told something that it never speaks of.
const blindly = 2

func newPanel() *panel { return &panel{Wants: map[string]*want{}, said: map[string]float64{}} }

// sleeps says whether devices of this kind can be told something only after they have reported.
func (p *profile) sleeps() bool { return p.first("tell") != nil }

// same says whether two values are one for a panel: it knows only steps, and may round in its own way.
func (d *device) same(key string, a, b float64) bool {
	near := 0.005
	if p := d.Channels[1].find(key); p != nil && p.Type == "FLOAT" {
		near = max(near, (asFloat(p.Max)-asFloat(p.Min))/250)
	}
	return math.Abs(a-b) <= near+1e-9 // half a step is as near as the next one
}

// instruct takes what the user wants of a panel: all of a call, or nothing. With the hub's lock.
func (h *hub) instruct(d *device, orders map[string]float64) error {
	p, now := d.panel, h.clock.Now()
	if d.As == 0 {
		return errors.New("the panel does not know this gateway yet, so it hears nothing: pair it, on the addon's page")
	}
	if d.Channels[1].find("SET_POINT_BASE") != nil {
		if err := d.turn(orders); err != nil {
			return err
		}
	}
	for i := range d.Channels[1].DPs {
		x := &d.Channels[1].DPs[i]
		v, wanted := orders[x.Key]
		if !wanted {
			continue
		}
		w, next := p.Wants[x.Key], &want{Value: v}
		if w != nil {
			if next.before = w.before; w.Told > 0 {
				next.before = append(next.before, w.Value)
			}
		}
		if x.Key == "SET_POINT_SHIFT" {
			next.before = append(next.before, p.along()...)
		}
		if p.Wants[x.Key] = next; len(next.before) == 0 {
			if said, known := p.said[x.Key]; known && d.same(x.Key, v, said) {
				delete(p.Wants, x.Key) // so it is there
			}
		}
		h.report(d, 1, x.Key, d.settle(1, x, v), now)
	}
	h.dial(d, now)
	h.waiting(d)
	h.endsChanged(endsDelay)
	return nil
}

// turn makes of a set point how far the dial of a panel is to be turned. The middle of the dial stays where it is as long as the
// dial reaches so far.
func (d *device) turn(orders map[string]float64) error {
	t, sets := orders["SET_POINT_TEMPERATURE"]
	shift, shifts := orders["SET_POINT_SHIFT"]
	reach, hasReach := d.wanted("SET_POINT_RANGE", orders)
	base, hasBase := d.wanted("SET_POINT_BASE", orders)
	_, fixed := orders["SET_POINT_BASE"]
	_, limited := orders["SET_POINT_RANGE"]
	if !hasReach {
		reach = 1
	}
	switch {
	case sets && shifts:
		return errors.New("either a set point or how far the dial is turned")
	case sets:
		if !hasBase || !fixed && math.Abs(t-base) > reach {
			b := d.Channels[1].find("SET_POINT_BASE")
			base = max(asFloat(b.Min), min(asFloat(b.Max), math.Round(t)))
			orders["SET_POINT_BASE"] = base
		}
		shift, shifts = t-base, true
		delete(orders, "SET_POINT_TEMPERATURE")
	case !shifts && limited: // the dial may be turned further than it can be from now on
		shift, shifts = d.wanted("SET_POINT_SHIFT", orders)
		shifts = shifts && math.Abs(shift) > reach
		shift = max(-reach, min(reach, shift))
	}
	if !shifts {
		return nil
	}
	if far := math.Ceil(math.Abs(shift) - 0.005); far > reach {
		if far > asFloat(d.Channels[1].find("SET_POINT_RANGE").Max) || limited {
			return fmt.Errorf("the dial does not reach that: %g K from %g °C", math.Abs(shift), base)
		}
		orders["SET_POINT_RANGE"] = far
	}
	orders["SET_POINT_SHIFT"] = shift
	return nil
}

// along is how far the dial of a panel may be turned though nobody has turned it since: it was told a smaller range, and that takes the
// dial along.
func (p *panel) along() (at []float64) {
	w, shift := p.Wants["SET_POINT_RANGE"], p.said["SET_POINT_SHIFT"]
	if w == nil {
		return nil
	}
	told := slices.Clone(w.before)
	if w.Told > 0 {
		told = append(told, w.Value)
	}
	for _, reach := range told {
		if math.Abs(shift) > reach {
			at = append(at, math.Copysign(reach, shift))
		}
	}
	return at
}

// wanted is how a value of a panel will be: as in this call, as ordered before, or as the panel has said.
func (d *device) wanted(key string, orders map[string]float64) (float64, bool) {
	if v, ok := orders[key]; ok {
		return v, true
	}
	if w := d.panel.Wants[key]; w != nil {
		return w.Value, true
	}
	if v, ok := d.panel.said[key]; ok {
		return v, true
	}
	return d.said(1, key)
}

// dial shows the set point of a panel that only says how far its dial is turned, and where the middle is. With the hub's lock.
func (h *hub) dial(d *device, now time.Time) {
	base, has := d.Values[valueKey(1, "SET_POINT_BASE")]
	shift, turned := d.Values[valueKey(1, "SET_POINT_SHIFT")]
	if p := d.Channels[1].find("SET_POINT_TEMPERATURE"); has && turned {
		h.report(d, 1, p.Key, d.settle(1, p, asFloat(base.V)+asFloat(shift.V)), now)
	}
}

// waiting shows whether something the user has ordered has not gone out yet. With the hub's lock.
func (h *hub) waiting(d *device) {
	waits := false
	for _, w := range d.panel.Wants {
		waits = waits || w.Told == 0
	}
	if d.As != 0 && d.Values[valueKey(1, "ORDER_PENDING")].V != waits {
		h.report(d, 1, "ORDER_PENDING", waits, h.clock.Now())
	}
}

// deferred takes a value the panel reports, and says whether it is not to be shown: the user wants another one, and the panel has
// not heard of that yet. With the hub's lock.
func (h *hub) deferred(d *device, x reading) bool {
	p := d.panel
	before, known := p.said[x.Key]
	p.said[x.Key] = x.Value
	w := p.Wants[x.Key]
	if w == nil {
		return false
	}
	ours := d.told(x)
	w.before = nil
	switch {
	case d.same(x.Key, x.Value, w.Value): // it has
	case known && !ours && !d.same(x.Key, x.Value, before), p.touch && w.Told > 0: // somebody at the panel wants something else
	case w.Told < mostSent:
		return true
	default:
		log.Printf("%s:1 %s: the panel was told %d times, but it stays as it is", d.Address, x.Key, w.Told)
	}
	delete(p.Wants, x.Key)
	h.endsChanged(endsDelay)
	return false
}

// told says whether a value may come from what the panel was told before.
func (d *device) told(x reading) bool {
	w := d.panel.Wants[x.Key]
	return w != nil && (w.Told > 0 && d.same(x.Key, x.Value, w.Value) || slices.ContainsFunc(w.before, func(v float64) bool { return d.same(x.Key, x.Value, v) }))
}

// installed are the values nobody sets at the panel itself: they show whether it has got what it was told.
var installed = []string{"SHOWS_SET_POINT", "SET_POINT_BASE", "SET_POINT_RANGE"}

// touched says whether somebody has operated the panel and nothing shows what for. Then it may have done what it was told, and
// somebody has put it back at once.
func (d *device) touched(t telegram) bool {
	return slices.Contains(t.Readings, reading{1, "USER_ACTIVITY", 1}) && !slices.ContainsFunc(t.Readings, func(x reading) bool {
		if w := d.panel.Wants[x.Key]; w != nil && w.Told > 0 && slices.Contains(installed, x.Key) {
			return !d.same(x.Key, x.Value, w.Value) // the whole telegram got lost
		}
		before, known := d.panel.said[x.Key]
		return known && d.p.message("tell", 1, x.Key) != nil && !d.same(x.Key, x.Value, before) && !d.told(x)
	})
}

// attend goes on when a panel has said something: now it listens. With the hub's lock.
func (h *hub) attend(d *device, t telegram, data []byte, now time.Time) {
	p := d.panel
	for key, w := range p.Wants {
		enough := 1
		if d.p.message("request", 1, key) != nil && p.begs < mostBegged {
			continue // it is asked how that is
		} else if !d.p.tells(key) {
			enough = blindly
		}
		if t.Fits && w.Told >= enough && !t.says(key) { // it has no place in its reports
			p.said[key] = w.Value
			delete(p.Wants, key)
			h.endsChanged(endsDelay)
		}
	}
	h.waiting(d)
	if d.As == 0 {
		return
	}
	patience := slotWait
	if d.As == h.module.Chip { // it comes for its answer
		patience = fetchesAfter
	}
	if h.answersWith(d, patience) {
		return
	}
	rest := d.p.first("rest")
	silence, _ := rest.bytes()
	echo := rest != nil && bytes.Equal(data, silence) && now.Sub(p.at) < slotOver // it says that it has heard the last one
	answer, asked := h.answerFor(d, t, data, echo)
	content, err := []byte(nil), error(nil)
	if answer != nil {
		if content, err = h.contentFor(d, answer, asked); err != nil && rest == nil {
			h.wordless(d, err)
			return
		} else if err != nil { // it has not said yet how it is set, but it gets an answer
			answer = nil
		}
	}
	if answer == nil {
		if rest == nil || !holds(data, rest.When) || echo && p.last == rest {
			return
		}
		answer, content = rest, silence
	}
	wants := map[string]*want{}
	for _, key := range answer.Keys {
		if w := p.Wants[key]; w != nil && answer.For == "tell" {
			wants[key] = w
		}
	}
	p.last, p.at = answer, now
	if _, err := h.transmit(d, answer, content, rankAnswer, d.Address+":answer", patience, func(err error) {
		h.mu.Lock()
		defer h.release()
		h.delivered(d, answer, wants, err)
	}); err != nil {
		h.wordless(d, err)
	}
}

// answerFor chooses what a panel is to hear after this telegram, nil: there is nothing. asked: it wants to know how all is.
func (h *hub) answerFor(d *device, t telegram, data []byte, echo bool) (m *message, asked bool) {
	p := d.panel
	for i := range d.p.Send {
		m := &d.p.Send[i]
		if m.For != "tell" || !holds(data, m.When) {
			continue
		}
		if m.Asked != nil && holds(data, m.Asked) {
			return m, true
		}
		for _, key := range m.Keys {
			// it has just heard what it was told; and what it can be asked for is told again only if it says that it is not so
			if w := p.Wants[key]; w != nil && (w.Told == 0 || !echo && (t.says(key) || d.p.message("request", 1, key) == nil)) {
				return m, false
			}
		}
	}
	for i := range d.p.Send {
		m := &d.p.Send[i]
		if m.For != "request" || !holds(data, m.When) || p.begs >= mostBegged {
			continue
		}
		for _, key := range m.Keys {
			_, known := d.wanted(key, nil)
			if w := p.Wants[key]; !known || w != nil && w.Told > 0 && !t.says(key) {
				return m, false
			}
		}
	}
	return nil, false
}

// contentFor makes the telegram. What is to stay as it is stands there as such, or as the panel has said it last.
func (h *hub) contentFor(d *device, m *message, all bool) ([]byte, error) {
	p := d.panel
	return m.payload(1, func(key string) (float64, bool) {
		if w := p.Wants[key]; w != nil {
			return w.Value, true
		}
		if key == "SHIFT_SHARE" {
			shift, turned := d.wanted("SET_POINT_SHIFT", nil)
			reach, has := d.wanted("SET_POINT_RANGE", nil)
			return max(-1, min(1, shift/max(1, reach))), turned && has
		}
		if !m.Mirror && !all && m.leaves(key) {
			return 0, false
		}
		return d.wanted(key, nil)
	})
}

// delivered notes what became of an answer. With the hub's lock.
func (h *hub) delivered(d *device, m *message, wants map[string]*want, err error) {
	if err != nil {
		h.wordless(d, err)
		return
	}
	p := d.panel
	d.replies.sent++
	if p.mute, p.went = "", h.clock.Now(); m.For == "request" {
		p.begs++
	}
	for key, w := range wants {
		if p.Wants[key] == w {
			w.Told++
			h.endsChanged(endsDelay)
		}
		if d.p.message("request", 1, key) != nil {
			p.begs = 0
		}
	}
	h.waiting(d)
}

// wordless says in the log why a panel gets no answer, once.
func (h *hub) wordless(d *device, err error) {
	d.replies.late++
	if d.panel.mute != err.Error() {
		d.panel.mute = err.Error()
		log.Printf("%s gets no answer: %v", d.Address, err)
	}
}

// hint says what the user should know of a panel, "" if there is nothing. With the hub's lock.
func (h *hub) hint(d *device) string {
	if d.As == 0 {
		return "It does not know this gateway yet, so it cannot be told anything. Start pairing, then press its teach-in key as its manual says."
	}
	out := []string{}
	if d.panel.mute != "" {
		out = append(out, "Its last telegram got no answer in time: "+d.panel.mute+".")
	}
	if d.Values[valueKey(1, "ORDER_PENDING")].V == true {
		out = append(out, "It gets the last order when it reports next.")
	}
	return strings.Join(out, " ")
}

// says tells whether a telegram speaks of a value of the first channel.
func (t telegram) says(key string) bool {
	return slices.ContainsFunc(t.Readings, func(x reading) bool { return x.Channel == 1 && x.Key == key })
}

// bytes is a message that carries nothing but itself; none has none.
func (m *message) bytes() ([]byte, error) {
	if m == nil {
		return nil, nil
	}
	return m.payload(1, nil)
}

// leaves says whether the message can say of a value that it stays as it is.
func (m *message) leaves(key string) bool {
	return slices.ContainsFunc(m.Parts, func(p part) bool { return p.Key == key && p.Keep != nil })
}
