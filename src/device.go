// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	opRead  = 1
	opWrite = 2
	opEvent = 4

	flagVisible = 1
	flagService = 8
	flagSticky  = 16
)

// datapoint is one value of a channel, or one setting.
type datapoint struct {
	Key      string   `json:"-"`
	Label    string   `json:"l"`
	Type     string   `json:"t"`
	Unit     string   `json:"u"`
	Control  string   `json:"c"`
	Decimals int      `json:"d"`
	Words    []string `json:"w"` // of an ENUM; of a BOOL the ones for false and true
	Speed    string   `json:"s"` // "state" and "reading": how soon a change goes to the disk; "event" and "order": nothing is kept
	InDevice bool     `json:"-"` // a setting that has to be sent

	Ops, Flags        int
	Min, Max, Default any
}

type channel struct {
	Type     string
	DPs      []datapoint
	InDevice []string // the settings that stand in the device itself
}

// storedDevice is what the user decided.
type storedDevice struct {
	Sender   uint32         `json:"sender"`          // the number in its address
	Radio    uint32         `json:"radio,omitempty"` // … and the one it sends under, if that is another one: see replace.go
	Profile  string         `json:"profile"`
	Name     string         `json:"name"`            // the last one given here; the user may have given another in openccu-lite
	Named    bool           `json:"named,omitempty"` // it is in the system's metadata
	Repeated int            `json:"channels,omitempty"`
	As       uint32         `json:"as,omitempty"`      // the ID the addon sends to it with: it obeys no other
	Maker    int            `json:"maker,omitempty"`   // the number of its manufacturer, 0: unknown
	Room     string         `json:"room,omitempty"`    // the channel whose thermometer a valve goes by
	Came     string         `json:"came,omitempty"`    // how it came here, see origin.go; "": before 0.1.0-beta.4 nobody noted that
	Learned  string         `json:"learned,omitempty"` // why it should know the ID in As …
	Since    time.Time      `json:"since,omitzero"`    // … and since when, or since when it is here
	Settings map[string]any `json:"settings,omitempty"`
}

type device struct {
	storedDevice
	Address, Model string
	Version        int
	Channels       []channel // 0 is the one for maintenance
	Values         map[string]stamped
	Kept           map[string]stamped // readings from before the system started, see values.go
	Heard          time.Time          // the last telegram, whatever was in it

	p        *profile
	seen     time.Time     // the last telegram since the addon runs
	gap      time.Duration // the longest silence that is usual for it, see monitor.go
	recent   []arrival
	held     map[int]*heldKey
	counters map[string]int64

	next       map[int]modifier         // for the next order, by channel
	wishes     map[string]*wish         // what the user wants and the device has not confirmed
	ends       map[int]*ending          // when an output is to go off, by channel
	inquiries  map[string]*inquiry      // what it can be asked
	doubts     map[string]stamped       // readings that cannot be right …
	pace       map[string]float64       // … and how fast a meter has turned out to be
	unsure     map[string]bool          // what the device itself says it does not know
	accounts   map[int]*account         // of blinds that are told times, by channel
	requests   map[string][]request     // of switches and dimmers that cannot be asked, see deaf.go …
	slow       int                      // … and they say things late: so many have to come at once before that is over
	quick      int                      // how often they came as soon as usual, of late: two for each that did not …
	prompt     bool                     // … so if one comes later, somebody at the device is more likely
	valve      *valve                   // of a radiator valve
	panel      *panel                   // of a room panel that sleeps
	replies    struct{ sent, late int } // to its telegrams since the addon started; one that would come too late does not go out
	lesson     string                   // why it has not learned this gateway
	inverse    bool                     // a blind whose places count the other way round, 100 % is open
	schooledAt time.Time                // when it was sent the teach-in telegram …
	echo       []uint32                 // … and who seems to have answered, if it has no number yet
	touches    []*tap                   // keys the addon is to press, the first one is down
	hand       hand                     // … of a blind that knows only those, see strokes.go
	silent     int                      // so many orders in a row nobody has confirmed
	repeated   time.Time                // when a virtual contact has said once more how it is
	opened     time.Time                // when it was told to learn
	bright     float64                  // the level at which it was on last, 0: not yet
	wentOff    time.Time                // a dimmer: when it has said so. It does that twice
	levels     int                      // a dimmer: 1 it says how bright it is, -1 it says only that it is on, 0 nobody knows yet
	round      time.Duration            // how often it is asked
	cut        bool                     // it counts as unreachable because the gateway is away
	obeyed     time.Time                // it has followed an order, zero: not since the addon started
}

// arrival is a telegram heard just now, to tell its repetitions.
type arrival struct {
	what string
	hops byte
	at   time.Time
}

func (k point) datapoint() datapoint {
	p := dictionary.Points[k.Key]
	if k.As != "" {
		p = dictionary.Variants[k.As]
	}
	p.Key, p.Ops, p.Flags = k.Key, opRead|opEvent, flagVisible
	switch p.Type {
	case "BOOL":
		p.Min, p.Max, p.Default = false, true, false
	case "ACTION":
		p.Min, p.Max, p.Default, p.Ops = false, true, false, opEvent
	case "ENUM":
		p.Min, p.Max, p.Default = 0, len(p.Words)-1, 0
	case "FLOAT":
		p.Min, p.Max, p.Default = k.Range[0], k.Range[1], max(k.Range[0], min(k.Range[1], 0))
	case "INTEGER":
		p.Min, p.Max, p.Default = int(k.Range[0]), int(k.Range[1]), int(max(k.Range[0], min(k.Range[1], 0)))
	}
	if p.Speed == "order" {
		p.Ops = opWrite
	}
	return p
}

// maintenance is channel 0. openccu-lite makes messages for the user of what stands there.
func (p *profile) maintenance() channel {
	c := channel{Type: "MAINTENANCE"}
	for _, k := range append([]point{{Key: "UNREACH"}, {Key: "STICKY_UNREACH"}, {Key: "RSSI_DEVICE", Range: &[2]float64{-128, 0}}}, p.Maint...) {
		d := k.datapoint()
		if d.Type == "BOOL" || strings.HasPrefix(d.Key, "ERROR") {
			d.Flags |= flagService
		}
		if d.Key == "STICKY_UNREACH" {
			d.Flags |= flagSticky
			d.Ops |= opWrite
		}
		c.DPs = append(c.DPs, d)
	}
	return c
}

func senderID(sender uint32) string { return fmt.Sprintf("%08X", sender) }

func senderAddress(sender uint32) string { return "EO" + senderID(sender) }

func senderLabel(sender uint32) string {
	s := senderID(sender)
	return strings.Join([]string{s[0:2], s[2:4], s[4:6], s[6:8]}, ":")
}

// plainName is what a device is called that nobody has given a name.
func (p *profile) plainName(sender uint32) string {
	title, _, _ := strings.Cut(p.Title, ":")
	return title + " " + senderLabel(sender)
}

func makeDevice(s storedDevice) (*device, error) {
	if s.Sender == 0 || s.Sender == 0xffffffff {
		return nil, fmt.Errorf("%s is not the ID of a device", senderLabel(s.Sender))
	}
	p := findProfile(s.Profile)
	if p == nil {
		return nil, fmt.Errorf("%s: %s", s.Profile, whyNot(s.Profile))
	}
	if s.Name == "" {
		s.Name = p.plainName(s.Sender)
	}
	d := &device{storedDevice: s, p: p, Address: senderAddress(s.Sender), Model: "EO-" + p.ID,
		gap:    p.usual(), // until it has a habit of its own
		Values: map[string]stamped{}, Kept: map[string]stamped{}, held: map[int]*heldKey{}, counters: map[string]int64{},
		next: map[int]modifier{}, wishes: map[string]*wish{}, ends: map[int]*ending{}, inquiries: map[string]*inquiry{}, doubts: map[string]stamped{}, pace: map[string]float64{}, unsure: map[string]bool{}, accounts: map[int]*account{}, requests: map[string][]request{}, slow: 3}
	if p.replies() {
		d.valve = newValve()
	}
	if p.sleeps() {
		d.panel = newPanel()
	}
	d.Channels = []channel{p.maintenance()}
	for i, c := range p.Channels {
		one := channel{Type: c.Type, InDevice: c.InDevice}
		for _, k := range c.Points {
			x := k.datapoint()
			if p.writable(i+1, x.Key) {
				x.Ops |= opWrite
			}
			one.DPs = append(one.DPs, x)
		}
		d.Channels = append(d.Channels, one)
	}
	if p.Grow > 0 {
		d.Repeated = max(1, min(d.Repeated, p.Grow))
		for len(d.Channels) <= d.Repeated {
			d.Channels = append(d.Channels, d.Channels[1])
		}
	}
	d.Version = d.checksum()
	d.Values[valueKey(0, "UNREACH")], d.Values[valueKey(0, "STICKY_UNREACH")] = stamped{V: false}, stamped{V: false}
	for i := range d.Channels {
		if d.Channels[i].find("WORKING") != nil {
			d.Values[valueKey(i, "WORKING")] = stamped{V: false}
		}
		if d.Channels[i].find("DIRECTION") != nil {
			d.Values[valueKey(i, "DIRECTION")] = stamped{V: stands}
		}
	}
	given := d.Settings
	d.Settings = map[string]any{}
	for name, v := range given { // a file may hold anything
		ch, key := -1, name
		if a, b, ok := strings.Cut(name, "."); ok {
			n, err := strconv.Atoi(a)
			if ch, key = n, b; err != nil || n < 0 || n >= len(d.Channels) {
				continue
			}
		}
		for _, s := range d.settings(ch) {
			if v, err := s.accept(v); s.Key == key && err == nil {
				d.Settings[name] = v
			}
		}
	}
	return d, nil
}

// checksum is the VERSION of the descriptions. openccu-lite keeps them under it and asks again when it is another one.
func (d *device) checksum() int {
	all := M{"": descriptions(d.settings(-1))}
	for i, c := range d.Channels {
		all[c.Type] = A{descriptions(c.DPs), descriptions(d.settings(i))}
	}
	b, _ := json.Marshal(all)
	h := fnv.New32a()
	h.Write(b)
	return int(h.Sum32()&0x7ffffffe) + 1
}

func valueKey(channel int, key string) string { return strconv.Itoa(channel) + "." + key }

func splitKey(name string) (int, string) {
	a, b, _ := strings.Cut(name, ".")
	n, err := strconv.Atoi(a)
	if err != nil {
		return -1, b
	}
	return n, b
}

func (c *channel) find(key string) *datapoint {
	for i := range c.DPs {
		if c.DPs[i].Key == key {
			return &c.DPs[i]
		}
	}
	return nil
}

// datapoint finds the one a value key names, nil if there is none.
func (d *device) datapoint(name string) *datapoint {
	if n, key := splitKey(name); n >= 0 && n < len(d.Channels) {
		return d.Channels[n].find(key)
	}
	return nil
}

// stored finds the setting in the device that a value key names, nil if there is none.
func (d *device) stored(name string) *datapoint {
	if n, key := splitKey(name); n > 0 && n < len(d.Channels) && slices.Contains(d.Channels[n].InDevice, key) {
		for _, s := range d.settings(n) {
			if s.Key == key {
				return &s
			}
		}
	}
	return nil
}

// settle makes the value a datapoint shows of the number in the telegram: first the user's corrections, then its own form.
func (d *device) settle(channel int, p *datapoint, v float64) any {
	switch p.Key {
	case "TEMPERATURE", "ACTUAL_TEMPERATURE":
		v += d.amount(channel, "TEMPERATURE_OFFSET")
	case "HUMIDITY":
		v += d.amount(channel, "HUMIDITY_OFFSET")
	case "SET_POINT":
		from, to := d.amount(channel, "SET_POINT_MIN"), d.amount(channel, "SET_POINT_MAX")
		v = from + v/100*(to-from)
	case "STATE", "LEVEL", "LEVEL_2":
		if d.setting(channel, "INVERT") == true {
			v = 1 - v
		}
	}
	switch p.Type {
	case "BOOL":
		return v != 0
	case "ENUM":
		return int(v)
	}
	v = max(asFloat(p.Min), min(asFloat(p.Max), v))
	if p.Type == "INTEGER" {
		return int(math.Round(v))
	}
	unit := math.Pow10(p.Decimals)
	return math.Round(v*unit) / unit
}

// text is a value for people.
func (p *datapoint) text(v any) string {
	unit := p.Unit
	if unit != "" {
		unit = " " + unit
	}
	switch v := v.(type) {
	case bool:
		if len(p.Words) == 2 {
			if v {
				return p.Words[1]
			}
			return p.Words[0]
		}
	case int:
		if p.Type == "ENUM" && v >= 0 && v < len(p.Words) {
			return strings.ToLower(strings.ReplaceAll(p.Words[v], "_", " "))
		}
		return strconv.Itoa(v) + unit
	case float64:
		if p.Unit == "100%" {
			return strconv.FormatFloat(v*100, 'f', 0, 64) + " %"
		}
		return strconv.FormatFloat(v, 'f', p.Decimals, 64) + unit
	}
	return ""
}

func (p *datapoint) description(index int) M {
	m := M{"ID": p.Key, "TYPE": p.Type, "OPERATIONS": p.Ops, "FLAGS": p.Flags,
		"MIN": p.Min, "MAX": p.Max, "DEFAULT": p.Default, "UNIT": p.Unit, "TAB_ORDER": index}
	if p.Control != "" {
		m["CONTROL"] = p.Control
	}
	if p.Type == "ENUM" {
		m["VALUE_LIST"] = p.Words
	}
	return m
}

func descriptions(list []datapoint) M {
	out := M{}
	for i := range list {
		out[list[i].Key] = list[i].description(i)
	}
	return out
}

// describe is the device and its channels for listDevices.
func (d *device) describe() []M {
	children := make([]string, len(d.Channels))
	for i := range d.Channels {
		children[i] = fmt.Sprintf("%s:%d", d.Address, i)
	}
	out := []M{{"ADDRESS": d.Address, "TYPE": d.Model, "PARENT": "", "CHILDREN": children,
		"FIRMWARE": "1.0", "VERSION": d.Version, "FLAGS": 1, "PARAMSETS": []string{"MASTER"},
		"INTERFACE": ifaceName, "ROAMING": 0, "RX_MODE": 1, "UPDATABLE": 0}}
	for i, c := range d.Channels {
		flags := 1
		if i == 0 {
			flags = 3
		}
		out = append(out, M{"ADDRESS": children[i], "TYPE": c.Type, "PARENT": d.Address,
			"PARENT_TYPE": d.Model, "INDEX": i, "VERSION": d.Version, "FLAGS": flags,
			"PARAMSETS": []string{"MASTER", "VALUES"}, "DIRECTION": 0,
			"LINK_SOURCE_ROLES": "", "LINK_TARGET_ROLES": "", "AES_ACTIVE": 0})
	}
	return out
}

func splitAddress(address string) (string, int, bool) {
	dev, ch, ok := strings.Cut(address, ":")
	if !ok {
		return dev, 0, false
	}
	n, err := strconv.ParseUint(ch, 10, 8)
	if err != nil {
		return dev, -1, true
	}
	return dev, int(n), true
}
