// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	ifaceName     = "EnOcean"
	addonID       = "iface-eul32"
	maxCandidates = 64
	mostReasons   = 10               // why the gateway is away, in the log each time it is
	stillFresh    = 15 * time.Minute // what was heard so long before a device was added, or the addon started, still counts as its state
)

type Config struct {
	Endpoint string            `json:"endpoint"`
	Native   map[string]string `json:"native,omitempty"`  // the base ID a gateway had before it was given another one, by its own ID
	Reports  bool              `json:"reports,omitempty"` // they may go out by themselves, see send.go …
	Contact  string            `json:"contact,omitempty"` // … and whom to answer then
}

// candidate is a sender that is no device yet.
type candidate struct {
	Sender   uint32
	RORG     byte
	Profile  string // what it said or what it looks like
	Teach    bool   // it introduced itself
	Maker    int    // -1: unknown
	LastSeen time.Time
	Count    int
	Strength int // dBm, 0: unknown
	Packet   string

	last   Radio // the last telegram that was no introduction
	lastAt time.Time
	data   string
	acts   bool // it has sent what Eltako's actuators send when they have done something …
	keys   bool // … or what only a key sends
}

type hub struct {
	mu             sync.Mutex
	clock          clock
	dir            string // settings and devices
	state          string // what may be lost
	memory         string // what outlives the addon, but not the system; "": there is no such place
	config         Config
	devices        map[uint32]*device
	unusable       []unusable
	gone           map[string]*gone // by address
	clients        map[string]*subscriber
	candidates     map[uint32]candidate
	reconfigure    chan<- string
	connected      bool
	connecting     bool      // the endpoint was chosen and has not answered yet
	since          time.Time // the gateway is there
	lost           time.Time // … or away; zero while it is there
	cut            bool      // it has been away for so long that nobody knows how the devices are
	warned         bool      // the system says that it is away
	cleared        bool      // … and surely does not
	transportState string
	reasons        []string // that stand in the log since it was connected, or went away
	outbox         outbox
	module         module
	air            airtime
	lockedUntil    time.Time // the gateway may not send before
	asking         *asked    // the question under way
	questions      []asked   // the others
	round          time.Duration
	doorUntil      time.Time // devices are paired
	guests         []guest
	met            map[uint32]time.Time
	bonds          map[uint32]*bond    // the devices that encrypt, see bond.go
	stale          bool                // … and on disk there are keys of one that is gone
	offers         map[uint32]*telling // the keys being told while devices are paired
	boxes          map[uint32]bool     // the devices that have a mailbox in the gateway, see smartack.go
	promised       map[uint32]bool     // the IDs of the gateway that devices are just being told to obey, see idFor
	applying       time.Time           // so long it lets others apply for one
	asksWho        bool                // … and it has to say who has one
	keeping        bool                // it was told to keep some
	mailless       bool                // it has none
	jobs           []systemJob         // what the system is to be asked for, the first one next
	more           chan struct{}       // there is one more
	news           A                   // events of the telegram at hand
	begun, closed  bool

	saving     sync.Mutex // one writer of the readings at a time; taken before mu
	due        time.Time  // when they are to be written, zero: nothing to do
	stopSaving func() bool
	writes     time.Time // see saveWithin
	unsaved    bool      // something was heard since they were
	copying    bool      // a copy in memory is on its way
	endsDue    time.Time // … and the file with what is to go off
	stopEnds   func() bool
	ends       map[string]deviceValues // what stands in that one
	orders     []byte                  // … and in the one for the backup; with the lock for saving
	copyTook   time.Duration           // how long the last one took

	offset int        // the highest one a device has had, see deaf.go
	down   []*keyDown // keys that are down, see touch.go
	leaves bool       // … and from now on none goes down, for the addon ends

	double  doubled           // another gateway sends with the IDs of this one, see swap.go
	called  map[string]uint32 // the names that devices have had since the start, by their IDs, and the gateway's hosts, 0
	diary   diary             // what was heard and sent of late, see support.go
	demands demands           // … and what was ordered
	noting  *demand           // the call at hand, nil: none that changes something
	attempt *attempt          // the last telegram somebody wanted to try, see try.go
	crash   *crash            // how the addon ended before this start, nil: as it should

	parcel   *parcel     // the last report that was to go to the makers of the addon since the start, see send.go
	sent     sentReports // … and what is kept of those that were taken
	troubles [][2]string // what one that goes by itself will be about: whose trouble it is, and what
}

const devicesFormat = 2

type devicesFile struct {
	Format  int               `json:"format"`
	Devices []json.RawMessage `json:"devices"`
	Gone    map[string]*gone  `json:"gone,omitempty"`
	Offset  int               `json:"offset,omitempty"`
}

// unusable is a stored device this version can do nothing with: a later one made it, or the file was damaged. It stays in the
// file as it is, until somebody removes it.
type unusable struct {
	storedDevice
	raw json.RawMessage
	why string
}

// newHub reads what is stored: settings and devices in dir, the last readings in memory or in state.
func newHub(dir, state, memory string, clock clock) (*hub, error) {
	h := &hub{clock: clock, dir: dir, state: state, memory: memory, devices: map[uint32]*device{}, gone: map[string]*gone{}, clients: map[string]*subscriber{},
		candidates: map[uint32]candidate{}, transportState: "not configured", outbox: outbox{news: make(chan struct{}, 1), spoke: map[uint32]time.Time{}}, round: askEvery,
		lost: clock.Now(), met: map[uint32]time.Time{}, bonds: map[uint32]*bond{}, offers: map[uint32]*telling{}, boxes: map[uint32]bool{}, promised: map[uint32]bool{}, more: make(chan struct{}, 1), called: map[string]uint32{}}
	if err := readJSON(h.path("config.json"), &h.config); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var f devicesFile
	if err := readJSON(h.path("devices.json"), &f); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read devices: %w", err)
	} else if err == nil && f.Format != devicesFormat {
		return nil, fmt.Errorf("read devices: format %d, not %d", f.Format, devicesFormat)
	}
	for _, raw := range f.Devices {
		var s storedDevice
		var d *device
		err := json.Unmarshal(raw, &s)
		if err == nil {
			d, err = makeDevice(s)
		}
		if err != nil {
			log.Printf("stored device %s cannot be used: %v", senderLabel(s.Sender), err)
			h.unusable = append(h.unusable, unusable{s, raw, err.Error()})
			continue
		}
		h.devices[s.Sender] = d
	}
	for address, g := range f.Gone {
		if g != nil {
			h.gone[address] = g
		}
	}
	h.offset = max(0, min(f.Offset, allOffsets-1))
	if err := h.loadBonds(); err != nil {
		return nil, fmt.Errorf("read keys: %w", err)
	}
	h.loadValues()
	if err := readJSON(h.sentPath(), &h.sent); err != nil && !os.IsNotExist(err) {
		log.Printf("which reports were sent cannot be read: %v", err)
	}
	h.call()
	return h, nil
}

func (h *hub) path(name string) string { return filepath.Join(h.dir, name) }

// release ends what mu protected: the clients get to know what happened.
func (h *hub) release() {
	for _, c := range h.clients {
		c.events(h.whole(c, h.news))
	}
	h.news = nil
	h.mu.Unlock()
}

func (h *hub) sorted() []*device {
	out := []*device{}
	for _, sender := range slices.Sorted(maps.Keys(h.devices)) {
		out = append(out, h.devices[sender])
	}
	return out
}

func (h *hub) saveConfig() error {
	h.call()
	return writeJSONAtomic(h.path("config.json"), h.config)
}

func (h *hub) saveDevices() error {
	h.call()
	f := devicesFile{Format: devicesFormat, Devices: []json.RawMessage{}, Gone: h.gone, Offset: h.offset}
	for _, d := range h.sorted() {
		b, err := json.Marshal(d.storedDevice)
		if err != nil {
			return err
		}
		f.Devices = append(f.Devices, b)
	}
	for _, u := range h.unusable {
		f.Devices = append(f.Devices, u.raw)
	}
	return writeJSONAtomic(h.path("devices.json"), f)
}

func (h *hub) allDescriptions() A {
	out := A{}
	for _, d := range h.sorted() {
		for _, description := range d.describe() {
			out = append(out, description)
		}
	}
	return out
}

func (h *hub) tell(d *device, ch int, key string, v any) {
	h.news = append(h.news, A{fmt.Sprintf("%s:%d", d.Address, ch), key, v})
}

// report takes a value of the time at, and tells the clients.
func (h *hub) report(d *device, ch int, key string, v any, at time.Time) {
	name := valueKey(ch, key)
	if old, ok := d.Values[name]; !ok || old.V != v {
		h.noted()
		if d.datapoint(name).Speed == "state" {
			h.saveWithin(stateDelay)
		} else {
			h.saveWithin(readingDelay)
		}
	}
	d.Values[name] = stamped{V: v, T: at}
	delete(d.Kept, name)
	h.tell(d, ch, key, v)
}

// settled is report for a number from a telegram. The number is kept beside the value: the user may change the corrections.
func (h *hub) settled(d *device, x reading, at time.Time) {
	name := valueKey(x.Channel, x.Key)
	p := d.datapoint(name)
	if p == nil {
		return
	}
	if math.IsNaN(x.Value) { // what it has said before no longer holds
		d.unsure[name] = true
		delete(d.Values, name)
		delete(d.Kept, name)
		h.noted()
		return
	}
	delete(d.unsure, name)
	h.report(d, x.Channel, x.Key, d.settle(x.Channel, p, x.Value), at)
	s := d.Values[name]
	s.N = x.Value
	d.Values[name] = s
	if x.Key == "LEVEL" && x.Value > 0 {
		d.bright = x.Value
	}
}

// again says whether this is a telegram heard just now, once more: a second gateway or a repeater sent it on.
func (d *device) again(r Radio, now time.Time) bool {
	what, hops := fmt.Sprintf("%02X:%X:%X", r.RORG, r.Status>>4, r.Payload), r.Status&15
	d.recent = slices.DeleteFunc(d.recent, func(a arrival) bool { return now.Sub(a.at) >= 250*time.Millisecond })
	for i, a := range d.recent {
		// from the device itself it is another one if something else came in between: a contact that opened, closed and opened, or a
		// panel that has heard something meanwhile
		if a.what == what && (hops > a.hops || i == len(d.recent)-1 && now.Sub(a.at) < 100*time.Millisecond && (d.panel == nil || !d.panel.went.After(a.at))) {
			return true
		}
	}
	d.recent = append(d.recent, arrival{what, hops, now})
	return false
}

func (h *hub) processPacket(pkt Packet) {
	r, err := pkt.Radio()
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.release()
	now := h.clock.Now()
	e := h.diary.write(r, r.SenderID, false, now)
	if h.module.has(r.SenderID) { // a repeater sent the addon's own telegram back, …
		h.diary.became(e, "came back", nil)
		h.heardItself(r.SenderID, now) // … or it is not its own
		return
	}
	r, sealed, err := h.unseal(r, now)
	if err != nil {
		h.diary.became(e, "does not count: "+err.Error(), nil)
		return
	}
	if sealed {
		h.diary.became(e, "was encrypted", &r)
	}
	d := h.speaker(r.SenderID)
	if d == nil {
		d = h.comesOut(r, now)
	}
	if d == nil {
		raw, _ := RadioPacket(r.RORG, r.Payload, r.SenderID, r.Status, r.Optional)
		h.remember(r, raw, now)
	}
	if h.introduce(r, sealed) || d == nil {
		return
	}
	if !sealed && d.again(r, now) { // … and one that was encrypted counts only once anyway
		h.diary.became(e, "the same once more", nil)
		return
	}
	r = d.asKnown(r)
	d.Heard, d.silent = now, 0
	if b := h.bonds[d.radio()]; b != nil {
		b.heard = b.Out.Next
	}
	h.noted()
	if sealed { // or its old telegrams would count once more after a power cut
		h.saveWithin(stateDelay)
	}
	d.notice(now, h.since)
	if d.cut = false; d.is("UNREACH") {
		h.report(d, 0, "UNREACH", false, now)
	}
	if dbm := r.strength(); dbm != 0 && d.Values[valueKey(0, "RSSI_DEVICE")].V != dbm {
		h.report(d, 0, "RSSI_DEVICE", dbm, now)
	}
	h.schooled(d, r)
	h.take(d, r, now, true)
}

// take is what a telegram does to its device. The keys of an old one are no news.
func (h *hub) take(d *device, r Radio, at time.Time, fresh bool) {
	if r.RORG == 0xf6 && len(r.Payload) == 1 && r.Payload[0]&0x10 != 0 && d.setting(1, "SWAP_REPORTS") == true {
		r.Payload = []byte{r.Payload[0] ^ 0x20} // the other key of the same rocker
	}
	t := d.p.decode(r)
	if t.Fits && r.RORG == 0xa5 && d.p.message("end", 1, "LEVEL") != nil {
		d.inverse = r.Payload[3]&0x40 != 0
	}
	d.prompt = d.quick > 1 // as it was before this one
	blind := d.blindIn(t.Readings)
	was := d.place(blind)
	if d.panel != nil {
		d.panel.touch = d.touched(t)
	}
	for _, x := range t.Readings {
		h.reach(d, x.Channel)
		asked := fresh && h.answered(d, x)
		if d.other(x) || d.panel != nil && h.deferred(d, x) {
			continue
		}
		if blind > 0 && x.Key == "DIRECTION" || h.learned(d, x) || fresh && h.doubtful(d, x, at) {
			continue
		}
		if fresh && d.p.timed() && x.Key == "LEVEL" && x.Channel == blind { // see travelled
			continue
		}
		if fresh && x.Key == "STATE" && d.Channels[x.Channel].Type == "DIMMER" {
			h.lit(d, x.Channel)
			continue
		}
		if x.Key == "LEVEL" && x.Value > 0 {
			d.levels = 1
		}
		if fresh && d.outdated(x, at) {
			continue
		}
		h.settled(d, x, at)
		if fresh && !asked {
			h.handled(d, x)
		}
		if fresh {
			h.confirm(d, x)
		}
	}
	h.derive(d, t.Readings, at)
	if d.valve != nil && t.Fits {
		if fresh {
			h.awake(d, t.Readings, at)
		} else {
			h.warm(d, at)
		}
	}
	if d.panel != nil && fresh {
		h.attend(d, t, r.Payload, at)
	}
	if !fresh {
		return
	}
	if blind > 0 {
		h.observe(d, blind, was, t.Readings)
	}
	for _, x := range t.Presses {
		name := valueKey(x.Channel, x.Key)
		if last, ok := d.counters[name]; x.Counter < 0 || !ok || last != x.Counter {
			h.tell(d, x.Channel, x.Key, true)
		}
		d.counters[name] = x.Counter
	}
	if t.HasKeys {
		h.keys(d, t.Keys)
	}
}

// learned takes a setting the device tells: so it stands there, whatever the addon thought.
func (h *hub) learned(d *device, x reading) bool {
	name := valueKey(x.Channel, x.Key)
	s := d.stored(name)
	if s == nil {
		return false
	}
	var v any = x.Value
	if s.Type == "BOOL" {
		v = x.Value != 0
	}
	if v, err := s.accept(v); err == nil {
		h.stands(d, x.Channel, M{x.Key: v})
	}
	return true
}

// derive adds what follows from new readings.
func (h *hub) derive(d *device, readings []reading, at time.Time) {
	damp := map[int]bool{}
	for _, x := range readings {
		if slices.Contains([]string{"TEMPERATURE", "ACTUAL_TEMPERATURE", "HUMIDITY"}, x.Key) && !damp[x.Channel] {
			damp[x.Channel] = true
			h.moisture(d, x.Channel, at)
		}
		if x.Key == "TEMPERATURE" || x.Key == "ACTUAL_TEMPERATURE" {
			h.warmed(d, x.Channel, at)
		}
		if x.Key == "SET_POINT_SHIFT" && d.panel != nil {
			h.dial(d, at)
		}
	}
	h.battery(d, at)
}

// reach gives a device the channel a telegram speaks of. A meter shows only while running how many it has.
func (h *hub) reach(d *device, ch int) {
	have := len(d.Channels)
	if ch < have || ch > d.p.Grow {
		return
	}
	for len(d.Channels) <= ch {
		d.Channels = append(d.Channels, d.Channels[1])
	}
	d.Repeated = ch
	if err := h.saveDevices(); err != nil {
		log.Printf("save devices: %v", err)
	}
	h.announce(d)
	h.nameChannels(d, have)
}

// remember notes a sender that is no device yet. Strangers are many, and anybody can be on the air: the oldest go first, and
// those that introduced themselves last.
func (h *hub) remember(r Radio, packet []byte, now time.Time) {
	c, known := h.candidates[r.SenderID]
	if !known {
		c = candidate{Sender: r.SenderID, Maker: -1}
		if len(h.candidates) >= maxCandidates {
			var out *candidate
			for _, o := range h.candidates {
				if out == nil || out.Teach && !o.Teach || out.Teach == o.Teach && o.LastSeen.Before(out.LastSeen) {
					out = &o
				}
			}
			delete(h.candidates, out.Sender)
		}
	}
	c.LastSeen, c.Packet = now, hex.EncodeToString(packet)
	c.Count++
	if dbm := r.strength(); dbm != 0 {
		c.Strength = dbm
	}
	if who, ok := teachIn(r); ok && responds(r) { // that names the kind of whoever has asked
	} else if ok {
		if who.Profile != "" || c.Profile == "" {
			c.Profile = who.Profile
		}
		c.Teach, c.Maker = true, who.Maker
	} else {
		// what it said of itself counts more than what it looks like, unless it sends something else now
		if looks := guess(r); !c.Teach && looks != "" || c.Profile != "" && !strings.HasPrefix(c.Profile, fmt.Sprintf("%02X-", r.RORG)) {
			c.Profile, c.Teach, c.Maker = looks, false, -1
		}
		c.last, c.lastAt, c.data = r, now, c.Packet
	}
	if r.RORG == 0xf6 && len(r.Payload) == 1 {
		if slices.Contains([]byte{0x70, 0x50, 1, 2}, r.Payload[0]) {
			c.acts = true
		} else {
			c.keys = true
		}
	}
	c.RORG = r.RORG
	h.candidates[r.SenderID] = c
}

func parseSender(s string) (uint32, error) {
	s = strings.TrimPrefix(strings.ToUpper(s), "EO")
	s = strings.ReplaceAll(s, ":", "")
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 4 {
		return 0, fmt.Errorf("a sender ID has 8 hex digits, like 01:02:03:04")
	}
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]), nil
}

// addDevice takes a device. Something that never sends has no ID to be known by: it gets the one the addon sends to it with, and
// sender is 0 then. came says how it got here. With the hub's lock.
func (h *hub) addDevice(sender uint32, profile, name, came string) error {
	if err := h.occupied(sender); err != nil {
		return err
	}
	if h.module.has(sender) {
		return fmt.Errorf("the gateway itself sends as %s", senderLabel(sender))
	}
	if err := checkName(name); err != nil {
		return err
	}
	s := storedDevice{Sender: sender, Profile: strings.ToUpper(strings.TrimSpace(profile)), Name: name, Came: came, Since: h.clock.Now()}
	highest := h.offset
	if p := findProfile(s.Profile); sender == 0 && p != nil && p.alone() {
		if err := h.missing(); err != nil {
			return err
		}
		free, err := h.offsetFor(nil, -1)
		if err != nil {
			return err
		}
		sender = h.module.Base + uint32(free)
		s.Sender, s.As, s.Learned, h.offset = sender, sender, learnedNothing, max(h.offset, free)
	}
	if c := h.candidates[sender]; c.Maker > 0 {
		s.Maker = c.Maker
	}
	d, err := makeDevice(s)
	if err != nil {
		return err
	}
	before := h.unusable
	h.devices[sender] = d
	h.unusable = slices.DeleteFunc(slices.Clone(before), func(u unusable) bool { return u.Sender == sender })
	if h.bonds[sender] != nil || h.stale { // first the key: without it the device would be heard as if it did not encrypt
		err = h.saveBonds()
	}
	if err == nil {
		err = h.saveDevices()
	}
	if err != nil {
		delete(h.devices, sender)
		h.unusable, h.offset = before, highest
		return err
	}
	h.announce(d)
	h.name(d)
	h.heardAs(d, sender) // what it sent a moment ago is its state, it may not send again for an hour
	return nil
}

func (h *hub) removeDevice(sender uint32) error {
	d, before, address, channels := h.devices[sender], h.unusable, senderAddress(sender), 0
	rooms := map[*device]string{}
	for _, o := range h.devices {
		if name, _, _ := splitAddress(o.Room); name == address { // its thermometer is gone with it
			rooms[o], o.Room = o.Room, ""
		}
	}
	h.unusable = slices.DeleteFunc(slices.Clone(before), func(u unusable) bool { return u.Sender == sender })
	if d == nil && len(h.unusable) == len(before) {
		return fmt.Errorf("unknown device")
	}
	if d != nil {
		channels = len(d.Channels)
	}
	earlier := h.gone[address] // it was here before, and somebody has not been told yet
	if earlier != nil {
		channels = max(channels, earlier.Channels)
	}
	delete(h.devices, sender)
	h.gone[address] = &gone{Channels: channels}
	if err := h.saveDevices(); err != nil {
		if h.unusable = before; d != nil {
			h.devices[sender] = d
		}
		if delete(h.gone, address); earlier != nil {
			h.gone[address] = earlier
		}
		for o, room := range rooms {
			o.Room = room
		}
		return err
	}
	for _, c := range h.clients {
		h.farewell(c, address)
	}
	if d != nil {
		h.leave(d)
	}
	number := sender
	if d != nil {
		number = d.radio()
	}
	if !h.known(number) { // or it has only got another name
		h.unbind(number)
	}
	if d == nil {
		return nil
	}
	h.forget(d)
	h.outbox.wake() // it may have a mailbox
	for o := range rooms {
		h.warm(o, h.clock.Now())
	}
	h.noted()
	h.saveWithin(stateDelay)
	return nil
}

// set changes settings by channel, those of the device itself with -1: all of them or none. What is known already is shown
// with the new corrections at once. Settings that stand in the device go there, and count when the gateway has taken them.
func (h *hub) set(d *device, changes map[int]M) (any, error) {
	before := maps.Clone(d.Settings)
	toSend := map[int]M{}
	for ch, values := range changes {
		list := d.settings(ch)
		for key, v := range values {
			i := slices.IndexFunc(list, func(p datapoint) bool { return p.Key == key })
			if i < 0 {
				d.Settings = before
				return nil, &Fault{-5, key + ": unknown setting"}
			}
			if v == "" && d.p.keeps(ch, key) { // nobody knows it, and it stays as it is
				continue
			}
			x, err := list[i].accept(v)
			if err != nil {
				d.Settings = before
				return nil, &Fault{-1, err.Error()}
			}
			if list[i].InDevice {
				if x = d.p.fitting(ch, &list[i], x); !d.known(ch, key) || d.setting(ch, key) != x {
					if toSend[ch] == nil {
						toSend[ch] = M{}
					}
					toSend[ch][key] = x
				}
				continue
			}
			if d.Settings[settingName(ch, key)] = x; x == list[i].Default {
				delete(d.Settings, settingName(ch, key))
			}
		}
	}
	for ch, chosen := range toSend {
		if err := d.inOrder(ch, chosen); err != nil {
			d.Settings = before
			return nil, err
		}
	}
	var wishes []*wish
	for i := range d.p.Send {
		m := &d.p.Send[i]
		for ch, chosen := range toSend {
			if m.For != "save" || !m.has(ch) || !slices.ContainsFunc(m.Parts, func(p part) bool { return chosen[p.Key] != nil }) {
				continue
			}
			w, err := h.savingFor(d, ch, m, chosen)
			if err != nil {
				d.Settings = before
				return nil, &Fault{-1, err.Error()}
			}
			wishes = append(wishes, w)
		}
	}
	if maps.Equal(before, d.Settings) {
		return h.begin(d, wishes...)
	}
	if err := h.saveDevices(); err != nil {
		d.Settings = before
		return nil, &Fault{-1, err.Error()}
	}
	h.corrected(d)
	if d.valve != nil {
		h.ordered(d)
	}
	return h.begin(d, wishes...)
}

// corrected shows what is known of a device with its settings as they are now. With the hub's lock.
func (h *hub) corrected(d *device) {
	for i := range d.Channels {
		for _, p := range d.Channels[i].DPs {
			s, ok := d.Values[valueKey(i, p.Key)]
			if !ok || !d.p.tells(p.Key) || p.Key == "ERROR_SENSOR" || p.Key == "DIRECTION" || d.settle(i, &p, s.N) == s.V {
				continue
			}
			h.settled(d, reading{i, p.Key, s.N}, s.T)
			h.derive(d, []reading{{i, p.Key, 0}}, s.T)
		}
	}
	h.battery(d, h.clock.Now())
	if d.valve != nil {
		h.warm(d, h.clock.Now())
	}
	if d.patience() == 0 && d.is("UNREACH") {
		h.report(d, 0, "UNREACH", false, h.clock.Now())
	}
}

func (h *hub) transportStatus(connected bool, text string) {
	h.mu.Lock()
	defer h.release()
	if connected && !h.connected {
		h.since = h.clock.Now()
		h.back()
	}
	if !connected {
		h.away()
		h.module, h.air, h.lockedUntil = module{}, airtime{}, time.Time{}
	}
	if h.connected != connected || h.connecting {
		h.reasons = nil
	}
	if !slices.Contains(h.reasons, text) && len(h.reasons) < mostReasons { // not every try, also when two reasons take turns
		h.reasons = append(h.reasons, text)
		log.Printf("gateway: %s", text)
	}
	h.connected, h.connecting, h.transportState = connected, false, text
}

func (h *hub) endpoint() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.config.Endpoint
}

// superviseTransport keeps the chosen endpoint open until ctx ends. When it returns, no telegram is under way any more.
func superviseTransport(ctx context.Context, h *hub, requests <-chan string) {
	for ctx.Err() == nil {
		endpoint := h.endpoint()
		if endpoint == "" {
			select {
			case <-ctx.Done():
				return
			case <-requests:
				continue
			}
		}
		transportCtx, cancel := context.WithCancel(ctx)
		frames := make(chan Packet, 64)
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.runTransport(transportCtx, endpoint, frames, func(connected bool, text string) {
				if h.endpoint() == endpoint { // else another one was chosen just now
					h.transportStatus(connected, text)
				}
			})
		}()
		consumerDone := make(chan struct{})
		go func() {
			defer close(consumerDone)
			for {
				select {
				case pkt := <-frames:
					h.processPacket(pkt)
				case <-transportCtx.Done():
					return
				}
			}
		}()
		select {
		case <-ctx.Done():
		case <-requests:
		}
		cancel()
		<-done
		<-consumerDone
	}
}

// close ends everything that would still happen by itself, and writes what is new.
func (h *hub) close() {
	h.mu.Lock()
	h.closed = true
	for _, c := range h.clients {
		c.stop()
	}
	for _, d := range h.devices {
		d.dropKeys()
	}
	if h.stopSaving != nil {
		h.stopSaving()
	}
	if h.stopEnds != nil {
		h.stopEnds()
	}
	ends := !h.endsDue.IsZero()
	for _, d := range h.devices { // what the controller of a valve has learned is written now
		ends = ends || d.valve != nil && d.As != 0
	}
	h.countExactly()
	h.mu.Unlock()
	h.saveValues() // the next start is to know that this was the end
	if ends {
		h.saveEnds()
	}
}
