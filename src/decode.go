// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"fmt"
	"math"
	"strings"
)

// raw reads bits of a telegram, the pieces put together with the highest first. It is false if the telegram ends before.
func raw(data []byte, bits ...field) (uint64, bool) {
	var v uint64
	for _, f := range bits {
		for i := f[0]; i < f[0]+f[1]; i++ {
			if i/8 >= len(data) {
				return 0, false
			}
			v = v<<1 | uint64(data[i/8]>>(7-i%8)&1)
		}
	}
	return v, true
}

// insert is the way back: it writes a raw value into a telegram.
func insert(data []byte, v uint64, bits ...field) {
	for i := len(bits) - 1; i >= 0; i-- {
		for at := bits[i][0] + bits[i][1] - 1; at >= bits[i][0]; at-- {
			data[at/8] = data[at/8]&^(0x80>>(at%8)) | byte(v&1)<<(7-at%8)
			v >>= 1
		}
	}
}

// raw is what stands in the telegram for a value. False: it is none for it.
func (p *part) raw(v float64) (uint64, bool) {
	for _, w := range p.Words {
		if float64(w[0]) == v {
			return uint64(w[1]), true
		}
	}
	if s := p.Scale; s != nil && v >= s[0] && v <= s[1] {
		return uint64(math.Round(s[2] + (v-s[0])*(s[3]-s[2])/(s[1]-s[0]))), true
	}
	return 0, false
}

// payload is the message for a channel. number gives the values that stand in it, the words of a list by their place; what it
// does not know stays as it is, if the device can be told so.
func (m *message) payload(ch int, number func(key string) (float64, bool)) ([]byte, error) {
	data := make([]byte, m.Len)
	for _, x := range m.Fixed {
		insert(data, uint64(x[2]), field{int(x[0]), int(x[1])})
	}
	if m.Output != nil {
		insert(data, uint64(ch-m.Channels[0]), m.Output...)
	}
	for i := range m.Parts {
		p := &m.Parts[i]
		v, ok := number(p.Key)
		r, fits := p.raw(v)
		if !ok && p.Keep != nil {
			r, ok, fits = uint64(*p.Keep), true, true
		}
		if !ok || !fits {
			return nil, fmt.Errorf("the telegram for this also says %s, and the device has not told yet how that is", p.Key)
		}
		insert(data, r, p.Bits...)
	}
	return data, nil
}

func (s span) has(v uint64) bool { return v >= uint64(s[0]) && v <= uint64(s[1]) }

func among(spans []span, v uint64) bool {
	for _, s := range spans {
		if s.has(v) {
			return true
		}
	}
	return false
}

func holds(data []byte, conditions []need) bool {
	for _, c := range conditions {
		if v, ok := raw(data, field{c[0], c[1]}); !ok || !(span{c[2], c[3]}).has(v) {
			return false
		}
	}
	return true
}

// value is the number behind the raw one; of a BOOL 0 or 1, of an ENUM the place in its list. There may be none: many
// profiles have raw values for "not present" and the like.
func (u *rule) value(data []byte, v uint64) (float64, bool) {
	x, ok := float64(v), false
	for _, f := range u.Fixed {
		if x >= f[0] && x <= f[1] {
			x, ok = f[2], true
			break
		}
	}
	for _, l := range u.Linear {
		if !ok && x >= l[0] && x <= l[1] {
			x, ok = l[2]+(x-l[0])*(l[3]-l[2])/max(l[1]-l[0], 1), true
		}
	}
	if ok && u.Factor != nil {
		i, in := raw(data, u.Factor.Bits...)
		if !in || i >= uint64(len(u.Factor.Table)) || u.Factor.Table[i] == 0 {
			return 0, false
		}
		x *= u.Factor.Table[i]
	}
	return x, ok
}

// reading is a value a telegram brings, before the user's corrections. NaN: the device says that it does not know it.
type reading struct {
	Channel int
	Key     string
	Value   float64
}

type press struct {
	Channel int
	Key     string
	Counter int64 // -1 if the device does not count
}

type telegram struct {
	Fits     bool // it has one of the forms of the profile
	Readings []reading
	Presses  []press
	Keys     []int // the channels of the keys that are down now
	HasKeys  bool
}

// add notes a value. Several parts of a device may report the same fault: then the worst counts.
func (t *telegram) add(channel int, key string, v float64) {
	for i := range t.Readings {
		if r := &t.Readings[i]; r.Channel == channel && r.Key == key && strings.HasPrefix(key, "ERROR_") {
			r.Value = max(r.Value, v)
			return
		}
	}
	t.Readings = append(t.Readings, reading{channel, key, v})
}

func (c *telegramCase) fits(r Radio) bool {
	if (r.RORG != 0xd2 || c.Whole) && len(r.Payload) != c.Len { // the others may be shorter: later versions of a profile have added values
		return false
	}
	return (c.Status == nil || int(r.Status)&c.Status[0] == c.Status[1]) && holds(r.Payload, c.When)
}

// decode reads a telegram as one of this profile.
func (p *profile) decode(r Radio) (t telegram) {
	if _, learn := teachIn(r); learn {
		return
	}
	for i := range p.Cases {
		c := &p.Cases[i]
		if r.RORG != p.kind(c.RORG) || !c.fits(r) {
			continue
		}
		t.Fits = true
		t.HasKeys = t.HasKeys || c.Up || c.Held != nil
		for _, h := range c.Held {
			if v, ok := raw(r.Payload, h.Bits...); ok && holds(r.Payload, h.If) {
				for _, k := range h.Keys {
					if (span{k[0], k[1]}).has(v) {
						t.Keys = append(t.Keys, k[2])
					}
				}
			}
		}
		further := 0
		if c.Of != nil {
			n, ok := raw(r.Payload, c.Of.Bits...)
			if further = int(n); further == c.Of.Only {
				further = 0
			}
			if !ok || further >= c.Of.Count { // it ends before that, or it is about one that the device does not have
				continue
			}
		}
		for i := range c.Rules {
			u := &c.Rules[i]
			v, ok := raw(r.Payload, u.Bits...)
			if !ok || !holds(r.Payload, u.If) {
				continue
			}
			if among(u.Broken, v) {
				t.add(0, "ERROR_SENSOR", 1)
				continue
			} else if u.Broken != nil {
				t.add(0, "ERROR_SENSOR", 0)
			}
			channel := u.Channel
			if channel > 0 {
				channel += further
			}
			if u.Press != nil {
				if among(u.Press, v) {
					n := int64(-1)
					if c, ok := raw(r.Payload, u.Counter...); ok && u.Counter != nil {
						n = int64(c)
					}
					t.Presses = append(t.Presses, press{channel, u.Key, n})
				}
				continue
			}
			if x, ok := u.value(r.Payload, v); ok {
				t.add(channel, u.Key, x)
			} else if among(u.Unknown, v) {
				t.add(channel, u.Key, math.NaN())
			}
		}
	}
	return t
}

// introduction is what a device says of itself in a teach-in telegram.
type introduction struct {
	Profile string // "" if it does not say
	Maker   int    // the number of its manufacturer, -1 if it does not say
}

// teachIn reads a teach-in telegram. False: it is none.
func teachIn(r Radio) (introduction, bool) {
	p := r.Payload
	switch {
	case r.RORG == 0xd5 && len(p) == 1 && p[0]&8 == 0:
		return introduction{"D5-00-01", -1}, true
	case r.RORG == 0xa5 && len(p) == 4 && p[3]&8 == 0:
		if p[3]&0x80 == 0 { // the old form
			return introduction{"", -1}, true
		}
		return introduction{fmt.Sprintf("A5-%02X-%02X", p[0]>>2, p[0]&3<<5|p[1]>>3), int(p[1]&7)<<8 | int(p[2])}, true
	case r.RORG == 0xd4 && len(p) == 7 && p[0]&15 == 0 && p[0]>>4&3 != 1: // universal teach-in; 1 is the farewell
		return introduction{fmt.Sprintf("%02X-%02X-%02X", p[6], p[5], p[4]), int(p[3]&7)<<8 | int(p[2])}, true
	}
	return introduction{}, false
}

// guess is a hint for whoever adds the device. The telegrams of keys, handles and detectors look alike.
func guess(r Radio) string {
	if len(r.Payload) != 1 {
		return ""
	}
	switch r.RORG {
	case 0xd5:
		return "D5-00-01"
	case 0xf6:
		switch r.Status & 0x30 {
		case 0x30:
			return "F6-02-01"
		case 0x10:
			return "F6-03-01"
		case 0x20:
			if r.Payload[0]&0xc0 == 0xc0 {
				return "F6-10-00"
			}
		}
	}
	return ""
}
