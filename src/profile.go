// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	_ "embed"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync"
)

// The profiles come as a table, one JSON object per line; the conditions for its use are in NOTICE.md. It also has the kinds of
// devices that no official profile fits. What the letters mean stands beside the fields below. Only the
// profiles in use are unpacked.
//
//go:embed profiles.json
var profilesJSON string

type (
	field [2]int // offset from the highest bit of the first data byte, size
	span  [2]int // raw values from, to
	need  [4]int // a field and the raw values it has to have
)

// point is a datapoint of a profile: its name, and what only this profile knows of it.
type point struct {
	Key   string      `json:"k"`
	As    string      `json:"as"` // the name means something else here
	Range *[2]float64 `json:"r"`
}

// rule turns some bits of a telegram into the value of one datapoint, or into a key press.
type rule struct {
	Channel int          `json:"c"`
	Key     string       `json:"k"`
	Bits    []field      `json:"b"`
	If      []need       `json:"if"`
	Fixed   [][3]float64 `json:"m"` // raw values from, to, and their value
	Linear  [][4]float64 `json:"n"` // raw values from, to, and the values at both ends
	Broken  []span       `json:"x"` // raw values by which a sensor says that it is broken
	Unknown []span       `json:"u"` // … and an actuator that it does not know
	Factor  *struct {
		Bits  []field   `json:"b"`
		Table []float64 `json:"t"` // 0: no such factor
	} `json:"f"`
	Press   []span  `json:"a"`
	Counter []field `json:"q"` // changes with every press
}

// heldRule names the key that is down.
type heldRule struct {
	Bits []field  `json:"b"`
	Keys [][3]int `json:"m"` // raw values from, to, and the channel of the key
	If   []need   `json:"if"`
}

// telegramCase is one of the forms a profile's telegrams have.
type telegramCase struct {
	RORG   byte       `json:"rorg"`  // 0: the usual one of the profile
	Len    int        `json:"len"`   // data bytes
	Whole  bool       `json:"whole"` // it is this long and no longer: its number stands in the last byte
	Status *[2]int    `json:"s"`     // mask and value
	When   []need     `json:"w"`
	Rules  []rule     `json:"r"`
	Held   []heldRule `json:"held"`
	Up     bool       `json:"up"` // no key is down
	Of     *struct {  // it says which of several equal channels it is about
		Bits  []field `json:"b"`
		Count int     `json:"n"`
		Only  int     `json:"one"` // this number means the only one, too
	} `json:"of"`
}

// message is a telegram to the device.
type message struct {
	For      string      `json:"for"`  // to set datapoints, to ask for some, or to save settings in the device; to teach it who sends, or to let it learn more; to reply to a valve, or have it do something once; to tell a panel something, request it, or let it rest
	RORG     byte        `json:"rorg"` // 0: the usual one of the profile
	All      bool        `json:"all"`  // it has no address: all obey it that have learned the sender
	Up       bool        `json:"up"`   // it presses a key, which has to come up again
	Once     bool        `json:"once"` // it presses or lifts one: twice might be the opposite
	Keys     []string    `json:"k"`    // the datapoints and settings it is for
	Channels [2]int      `json:"c"`    // the first and the last channel that has it
	Len      int         `json:"len"`
	Fixed    [][3]uint32 `json:"x"` // offset, size and raw value
	Output   []field     `json:"o"` // which of the channels
	Parts    []part      `json:"p"`
	Takes    int         `json:"takes"`  // seconds until the device has done it, and says so
	Steps    bool        `json:"steps"`  // it may do a little less than was ordered
	Rough    int         `json:"rough"`  // … or stand so many percent beside it
	More     bool        `json:"more"`   // other values change with it
	When     []need      `json:"w"`      // it is an answer only to telegrams that say so
	Asked    []need      `json:"asked"`  // … and to these it is the one the device wants
	Mirror   bool        `json:"mirror"` // what stays as it is has to be said once more
}

// part is a value on its way into a telegram.
type part struct {
	Key   string      `json:"k"`
	Bits  []field     `json:"b"`
	Words [][2]int    `json:"m"`    // value and raw value
	Scale *[4]float64 `json:"n"`    // values from, to, and the raw values at both ends
	Keep  *int        `json:"keep"` // the raw value for "as it is"
}

type profile struct {
	ID, Title, Note string
	Every           int // minutes in which a device of this kind normally reports, 0: only when something happens
	Channels        []struct {
		Type     string   `json:"t"`
		Name     string   `json:"n"` // of a key
		Points   []point  `json:"d"`
		InDevice []string `json:"s"` // settings that stand in the device
	} `json:"ch"`
	Maint []point  `json:"m"`
	Own   []string // settings of the addon that only some kinds have, see settings.go
	Cases []telegramCase
	Grow  int // so many channels like the first may show up while it runs
	Send  []message
}

// dictionary says what the datapoints are, by name; variants are the names that mean different things.
var dictionary = func() (d struct {
	Points, Variants map[string]datapoint
	Settings         map[string]struct { // the ones that stand in a device
		datapoint
		Range [3]any `json:"r"`     // from, to, and the usual one
		Along bool   `json:"along"` // it does not stand there: every answer to a valve carries it
	}
	LeftOut map[string][]string `json:"left_out"` // profiles this version does not offer, by the reason
}) {
	first, _, _ := strings.Cut(profilesJSON, "\n")
	if err := json.Unmarshal([]byte(first), &d); err != nil {
		panic(err)
	}
	return d
}()

const profileStart = `{"id":"`

var profileLines = func() map[string]string {
	lines := map[string]string{}
	for line := range strings.Lines(profilesJSON) {
		if s, ok := strings.CutPrefix(line, profileStart); ok {
			lines[s[:strings.IndexByte(s, '"')]] = line
		}
	}
	return lines
}()

var unpacked sync.Map

// findProfile returns a profile by its number, nil if this version does not offer it.
func findProfile(id string) *profile {
	if p, ok := unpacked.Load(id); ok {
		return p.(*profile)
	}
	line, ok := profileLines[id]
	if !ok {
		return nil
	}
	p := &profile{}
	if err := json.Unmarshal([]byte(line), p); err != nil {
		panic(err)
	}
	unpacked.Store(id, p)
	return p
}

// whyNot says why a profile is not offered.
func whyNot(id string) string {
	for reason, ids := range dictionary.LeftOut {
		for _, x := range ids {
			if x == id {
				return reason
			}
		}
	}
	return "this version does not know that profile"
}

// rorg is the kind of telegram a profile is usually made of.
func (p *profile) rorg() byte {
	switch p.ID[:2] {
	case "D5":
		return 0xd5
	case "A5":
		return 0xa5
	case "D2":
		return 0xd2
	}
	return 0xf6
}

// kind is the one a case or a message is made of, if it says so.
func (p *profile) kind(own byte) byte {
	if own != 0 {
		return own
	}
	return p.rorg()
}

func (p *profile) has(key string) bool {
	for _, x := range p.Maint {
		if x.Key == key {
			return true
		}
	}
	return false
}

// tells says whether the telegrams themselves carry this value.
func (p *profile) tells(key string) bool {
	for _, c := range p.Cases {
		for _, r := range c.Rules {
			if r.Key == key {
				return true
			}
		}
	}
	return false
}

// message finds the telegram of one kind that is for a datapoint of a channel, nil if there is none.
func (p *profile) message(what string, ch int, key string) *message {
	for i := range p.Send {
		if m := &p.Send[i]; m.For == what && m.has(ch) && slices.Contains(m.Keys, key) {
			return m
		}
	}
	return nil
}

// first finds the message of a kind that is not for one datapoint, nil if there is none.
func (p *profile) first(what string) *message {
	for i := range p.Send {
		if p.Send[i].For == what {
			return &p.Send[i]
		}
	}
	return nil
}

// sends says whether the addon can send something to a device of this kind.
func (p *profile) sends() bool { return len(p.Send) > 0 }

// alone says whether it obeys everybody who has the ID it has learned: its telegrams have no address. Most of them cannot be asked.
func (p *profile) alone() bool { return p.sends() && p.Send[0].All }

// apart says whether each device needs an ID of its own to obey. Of the valves nobody knows whether they look at the address
// when two of them listen at the same time.
func (p *profile) apart() bool { return p.alone() || p.replies() }

// timed says whether its blinds are told a way and a time, for they know no places.
func (p *profile) timed() bool { return p.alone() && p.message("ask", 1, "LEVEL") == nil }

// virtual says whether the user presses the keys himself of a rocker switch the addon plays.
func (p *profile) virtual() bool { return p.sends() && p.message("set", 1, "PRESS_SHORT") != nil }

func (m *message) has(ch int) bool { return ch >= m.Channels[0] && ch <= m.Channels[1] }

// fitting is the value a device will have when this one is stored in it: it knows only steps.
func (p *profile) fitting(ch int, s *datapoint, v any) any {
	m := p.message("save", ch, s.Key)
	for i := range p.Send {
		if n := &p.Send[i]; m == nil && n.For == "save" && n.has(ch) && n.carries(s.Key) {
			m = n
		}
	}
	if m == nil || s.Type != "FLOAT" && s.Type != "INTEGER" {
		return v
	}
	x := m.Parts[slices.IndexFunc(m.Parts, func(x part) bool { return x.Key == s.Key })]
	if slices.ContainsFunc(x.Words, func(w [2]int) bool { return float64(w[0]) == asFloat(v) }) {
		return v // it stands beside the scale: "as usual"
	}
	r, _ := x.raw(asFloat(v))
	step := (x.Scale[1] - x.Scale[0]) / (x.Scale[3] - x.Scale[2])
	unit := math.Pow10(s.Decimals)
	f := math.Round((x.Scale[0]+(float64(r)-x.Scale[2])*step)*unit) / unit
	if s.Type == "INTEGER" {
		return int(f)
	}
	return f
}

// carries says whether this setting stands in the telegram.
func (m *message) carries(key string) bool {
	return slices.ContainsFunc(m.Parts, func(p part) bool { return p.Key == key })
}

// keeps says whether the telegram can say that this stays as it is.
func (m *message) keeps(key string) bool {
	return slices.ContainsFunc(m.Parts, func(p part) bool { return p.Key == key && p.Keep != nil })
}

// fits says whether the telegram can say this.
func (m *message) fits(key string, v float64) bool {
	return slices.ContainsFunc(m.Parts, func(p part) bool { _, ok := p.raw(v); return p.Key == key && ok })
}

// room is how many bits the telegram has for this value.
func (m *message) room(key string) (bits int) {
	for _, p := range m.Parts {
		for _, b := range p.Bits {
			if p.Key == key {
				bits += b[1]
			}
		}
	}
	return bits
}

// asItIs is what stands there in place of this setting as long as nobody has chosen one.
func (m *message) asItIs(key string) int {
	for _, p := range m.Parts {
		if p.Key == key && p.Keep != nil {
			return *p.Keep
		}
	}
	return 0
}

// keeps says whether a device leaves this setting as it is if nobody says how it is to be.
func (p *profile) keeps(ch int, key string) bool {
	return slices.ContainsFunc(p.Send, func(m message) bool {
		return m.For == "save" && m.has(ch) && slices.ContainsFunc(m.Parts, func(x part) bool { return x.Key == key && x.Keep != nil })
	})
}

// writable says whether a user can order this datapoint.
func (p *profile) writable(ch int, key string) bool {
	return slices.ContainsFunc([]string{"set", "save", "reply", "service", "tell"}, func(what string) bool { return p.message(what, ch, key) != nil })
}

// answers says whether a device of this kind can be asked.
func (p *profile) answers() bool {
	return slices.ContainsFunc(p.Send, func(m message) bool { return m.For == "ask" })
}

// keys says whether the device reports which of its keys are held.
func (p *profile) keys() bool {
	for _, c := range p.Cases {
		if c.Held != nil {
			return true
		}
	}
	return false
}
