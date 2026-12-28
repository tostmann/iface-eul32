// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"fmt"
	"math"
	"slices"
	"time"
)

// Some devices can be asked. The addon does so when it may have missed something: after a time without the gateway, and when
// what it knows is a quarter of an hour old. One question is under way at a time, for all devices together: while the gateway
// sends it hears nothing.

const (
	askEvery   = 15 * time.Minute
	askPause   = 10 * time.Minute        // a gateway that comes and goes does not make the addon ask each time
	askTries   = 2                       // so often a question is asked in a row
	airOfOne   = 4300 * time.Microsecond // a question on the air: three times 1.44 ms
	airAllowed = 36 * time.Second        // in an hour, for all the gateway sends
	airToAsk   = 0.08                    // the share of it that the questions may take
)

// question is something a device can tell.
type question struct {
	d  *device
	m  *message
	ch int
}

// asked is a question that waits, or the one under way.
type asked struct {
	question
	times int
	stop  func() bool
}

// inquiry is what is known about a question that is asked again and again.
type inquiry struct {
	last   time.Time // when it was asked
	told   time.Time // … and when it was answered, even if the answer was that the device does not know
	silent int       // so many times in a row there was no answer
	glides int       // … and so many times a dimmer was found at another level: then it is asked again …
	soon   bool      // … before its turn
	open   bool      // it did not answer, so nobody knows how it is
}

func (q question) name() string { return valueKey(q.ch, q.m.Keys[0]) }

// questions are all that can be asked of a device.
func (d *device) questions() (out []question) {
	for i := range d.p.Send {
		m := &d.p.Send[i]
		for ch := m.Channels[0]; ch <= m.Channels[1] && m.For == "ask"; ch++ {
			out = append(out, question{d, m, ch})
		}
	}
	return out
}

// askFor asks for all that a channel can tell, or with -1 the whole device. With the hub's lock.
func (h *hub) askFor(d *device, ch int) {
	for _, q := range d.questions() {
		if ch < 0 || q.ch == ch {
			h.ask(q)
		}
	}
}

// ask puts a question to the ones that wait. With the hub's lock.
func (h *hub) ask(q question) {
	if h.asking != nil && h.asking.question == q || slices.ContainsFunc(h.questions, func(a asked) bool { return a.question == q }) {
		return
	}
	q.d.inquiry(q).last = h.clock.Now()
	h.questions = append(h.questions, asked{question: q})
	h.askNext()
}

func (h *hub) askNext() {
	if !h.connected || h.module.Base == 0 { // this is not the time to ask anybody
		h.questions = nil
	}
	for h.asking == nil && len(h.questions) > 0 {
		a := h.questions[0]
		h.questions = h.questions[1:]
		if h.devices[a.d.Sender] != a.d {
			continue
		}
		data, err := a.m.payload(a.ch, a.d.sayingFor(a.ch))
		if err == nil {
			_, err = h.transmit(a.d, a.m, data, rankQuestion, "", questionPatience, func(err error) { h.posed(&a, err) })
		}
		if err == nil {
			h.asking = &a
		}
	}
}

// posed goes on when the gateway has sent the question, or could not.
func (h *hub) posed(a *asked, err error) {
	h.mu.Lock()
	defer h.release()
	switch {
	case h.asking != a:
	case err != nil:
		h.asking = nil
		h.askNext()
	default:
		a.stop = h.clock.AfterFunc(answerWait, func() { h.unanswered(a) })
	}
}

func (h *hub) unanswered(a *asked) {
	h.mu.Lock()
	defer h.release()
	if h.asking != a {
		return
	}
	h.asking = nil
	if a.times++; a.times < askTries {
		h.questions = append(h.questions, *a) // behind the others: whatever disturbed it may be over then
	} else { // it is asked again soon, and less and less often after that
		i := a.d.inquiry(a.question)
		i.silent++
		i.open = true
	}
	h.askNext()
}

// answered notes that a device has told something, and says whether it was asked for that. With the hub's lock.
func (h *hub) answered(d *device, x reading) bool {
	if i := d.inquiries[valueKey(x.Channel, x.Key)]; i != nil {
		i.silent, i.told, i.open = 0, h.clock.Now(), false
	}
	if a := h.asking; a != nil && a.d == d && a.ch == x.Channel && slices.Contains(a.m.Keys, x.Key) && a.stop != nil {
		a.stop()
		h.asking = nil
		h.glides(a.question, x)
		h.askNext()
		return true
	}
	return false
}

// glides asks a dimmer once more that is not as bright as it was, though nobody here has ordered that: it may be on its way. With the
// hub's lock.
func (h *hub) glides(q question, x reading) {
	i := q.d.inquiry(q)
	if old, known := q.d.last(q.name()); x.Key != "LEVEL" || q.d.Channels[q.ch].Type != "DIMMER" || q.d.wishes[q.name()] != nil || !known || alike(old.N, x.Value) {
		i.glides = 0
		return
	}
	if !i.soon {
		i.soon = true
		h.clock.AfterFunc(movingWait<<min(i.glides, 10), func() {
			h.mu.Lock()
			defer h.release()
			if i.soon = false; !h.closed && h.devices[q.d.Sender] == q.d {
				h.ask(q)
			}
		})
	}
	i.glides++
}

// doubt has a channel asked again in a minute, and less and less often after that, until it answers. With the hub's lock.
func (h *hub) doubt(d *device, ch int) {
	for _, q := range d.questions() {
		if q.ch == ch {
			i := d.inquiry(q)
			i.last, i.open = h.clock.Now(), true
		}
	}
}

func (d *device) inquiry(q question) *inquiry {
	if d.inquiries[q.name()] == nil {
		d.inquiries[q.name()] = &inquiry{}
	}
	return d.inquiries[q.name()]
}

// curious asks for what is old, or may have changed while the gateway was away. With the hub's lock.
func (h *hub) curious() {
	if h.module.Base == 0 {
		return
	}
	now, due := h.clock.Now(), []question{}
	all := 0
	for _, d := range h.sorted() {
		if d.As != 0 && !h.module.has(d.As) { // it would not listen; as soon as it does, it is asked what was missed
			continue
		}
		for _, q := range d.questions() {
			i, at := d.inquiry(q), time.Time{}
			if d.datapoint(q.name()) != nil {
				all++
				if at = d.Values[q.name()].T; i.told.After(at) {
					at = i.told
				}
			} else if d.known(q.ch, q.m.Keys[0]) { // settings in the device do not change by themselves
				continue
			}
			missed := at.Before(h.since) && i.last.Before(h.since) && now.Sub(i.last) >= askPause
			old := (i.open || now.Sub(at) >= h.round) && now.Sub(i.last) >= min(h.round, time.Minute<<min(i.silent, 10))
			if missed || old {
				due = append(due, q)
			}
		}
	}
	h.round = max(askEvery, time.Duration(float64(all)*float64(airOfOne)/airToAsk/float64(airAllowed)*float64(time.Hour)))
	for _, q := range due {
		q.d.round = h.round
		h.ask(q)
	}
}

const mostPower = 20000 // W; no output switches more

// flows says how much goes through a meter in an hour at most, and by how much it may be ahead of that without a doubt, in the unit of
// its datapoint. A house can draw 43 kW from fuses of 63 A.
var flows = map[string]struct{ most, ahead float64 }{
	"ENERGY_COUNTER": {100000, 1000}, // Wh
	"GAS_VOLUME":     {100, 1},       // m³
	"WATER_VOLUME":   {100, 1},
	"CHARGE_COUNTER": {1000, 10},       // Ah
	"RAIN_COUNTER":   {500, 10},        // mm
	"COUNTER":        {0, math.Inf(1)}, // of whatever that is
}

// doubtful says whether the reading of a meter cannot be right: it has fallen, or risen faster than anything can flow. A damaged
// telegram may look like that. A device that can be asked is asked at once, and what it says twice is so. From others the next telegram
// tells: if that follows from the doubtful one, it is so. With the hub's lock.
func (h *hub) doubtful(d *device, x reading, at time.Time) bool {
	m, name := d.p.message("ask", x.Channel, x.Key), valueKey(x.Channel, x.Key)
	doubt, again := d.doubts[name]
	if flow, meter := flows[x.Key]; meter {
		old, known := d.Values[name]
		if !known {
			old, known = d.Kept[name]
		}
		most := max(flow.most, d.pace[name])
		if m != nil {
			most = mostPower
		}
		follows := func(before stamped, most float64) bool {
			rise := x.Value - before.N
			return rise >= 0 && rise <= flow.ahead+most*max(0, at.Sub(before.T).Hours())
		}
		// a meter for a whole factory is faster, and that shows when it goes on like this
		pace := 2 * (doubt.N - old.N) / max(1.0/3600, doubt.T.Sub(old.T).Hours())
		switch delete(d.doubts, name); {
		case !known || follows(old, most) || again && follows(doubt, most):
			return false
		case again && m == nil && follows(doubt, pace):
			d.pace[name] = pace
			return false
		}
	} else if x.Key != "POWER" || m == nil || x.Value <= mostPower || again {
		delete(d.doubts, name)
		return false
	}
	if d.doubts[name] = (stamped{N: x.Value, T: at}); m != nil {
		h.ask(question{d, m, x.Channel})
	}
	return true
}

// doubted says which reading waits for the next telegram to confirm it, "" if there is none. With the hub's lock.
func (d *device) doubted() string {
	for i := range d.Channels {
		for _, p := range d.Channels[i].DPs {
			name := valueKey(i, p.Key)
			doubt, ok := d.doubts[name]
			if old := d.Values[name]; ok && old.V != nil && d.p.message("ask", i, p.Key) == nil {
				return fmt.Sprintf("It says %s, and before that it was %s. Unless that telegram was damaged, the next one says so as well. Then it counts.", p.text(d.settle(i, &p, doubt.N)), p.text(old.V))
			}
		}
	}
	return ""
}
