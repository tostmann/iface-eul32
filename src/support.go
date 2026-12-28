// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"fmt"
	"maps"
	"net"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// What a user can pass on when something does not work: how the gateway and the devices are, what was heard and sent of late, and the end
// of the log. Whoever reads it is not to learn whose it is, so IDs and names are numbers in it. And nobody is to learn a key from it: of a
// telegram that could carry one only the length is shown.

const (
	mostEntries = 1000 // telegrams: a house with twenty sensors sends about as many in half a day
	mostLines   = 200  // of the log
)

// entry is a telegram that was heard or sent.
type entry struct {
	at     time.Time
	id     uint32 // of whoever sent it, or is to hear it
	sent   bool
	rorg   byte
	data   string
	status byte
	dbm    int
	note   string // what became of it
}

// diary has the last ones. They are in memory only.
type diary struct {
	mu          sync.Mutex
	entries     [mostEntries]*entry
	all         int // so many there have been …
	heard, sent int
	first       time.Time // … since then
}

// write puts a telegram down, and returns its entry for whoever finds out what becomes of it.
func (y *diary) write(r Radio, id uint32, sent bool, at time.Time) *entry {
	e := &entry{at: at, id: id, sent: sent, status: r.Status, dbm: r.strength()}
	e.says(r)
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.all == 0 {
		y.first = at
	}
	y.entries[y.all%mostEntries] = e
	y.all++
	if sent {
		y.sent++
	} else {
		y.heard++
	}
	return e
}

// says is what stands in it. The kinds that are shown carry neither an ID nor a key.
func (e *entry) says(r Radio) {
	switch e.rorg = r.RORG; r.RORG {
	case 0xf6, 0xd5, 0xa5, 0xd2, 0xd4:
		e.data = fmt.Sprintf("% X", r.Payload)
	case 0xd0: // a signal: which one says the first byte. One of them names the device whose reception was measured
		if e.data = fmt.Sprintf("% X", r.Payload); len(r.Payload) > 2 {
			e.data = fmt.Sprintf("%02X (%d bytes)", r.Payload[0], len(r.Payload))
		}
	default:
		e.data = fmt.Sprintf("(%d bytes)", len(r.Payload))
	}
}

// became notes what has become of a telegram, and with r what was in it.
func (y *diary) became(e *entry, what string, r *Radio) {
	y.mu.Lock()
	defer y.mu.Unlock()
	if e.note = what; r != nil {
		e.says(*r)
	}
}

// goes puts down what is handed to the gateway now. A telegram that is encrypted is shown as it was before.
func (y *diary) goes(o *order, packet []byte, at time.Time) (e *entry, note string) {
	var p Parser
	plain := p.Feed(o.packet)
	if len(plain) != 1 {
		return &entry{}, ""
	}
	r, err := plain[0].Radio()
	if err != nil {
		return &entry{}, ""
	}
	id := r.to()
	if id == everybody { // then the ID it goes out with says for whom it is
		id = r.SenderID
	}
	if !bytes.Equal(packet, o.packet) {
		note = "encrypted, "
	}
	return y.write(r, id, true, at), note
}

// tail keeps the end of the log.
type tail struct {
	mu    sync.Mutex
	lines []string
}

func (l *tail) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, strings.TrimSpace(string(p)))
	if n := len(l.lines); n > mostLines {
		l.lines = slices.Clone(l.lines[n-mostLines:])
	}
	return len(p), nil
}

func (l *tail) last() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.lines)
}

var logTail tail

var (
	lookups = regexp.MustCompile(`lookup [^\s:]+`)
	places  = regexp.MustCompile(`(/dev/|tcp://|https?://)[^\s,;"]*[^\s,;":]`)
	hosts   = regexp.MustCompile(`\d{1,3}(\.\d{1,3}){3}:\d+|\[[0-9A-Za-z:.%]+\]:\d+`) // … as the network's errors name them. Without a port it is a version
	numbers = regexp.MustCompile(`(?i)([0-9a-f]{2}[:-]){3,}[0-9a-f]{2}|[0-9a-f]{8,}`)
)

// aliases are what the devices are called in the report.
type aliases struct {
	by      map[uint32]string
	names   []string // of the devices and of the gateway's hosts, also those of before, the longest one first …
	devices map[string]string
	others  int
}

// alias says how an ID is called. Of a stranger the first byte stays: it tells a device from a gateway.
func (a *aliases) alias(id uint32) string {
	if a.by[id] == "" {
		a.others++
		a.by[id] = fmt.Sprintf("?%d(%02X)", a.others, id>>24)
	}
	return a.by[id]
}

// masked is a text of the addon without IDs, names and addresses.
func (a *aliases) masked(s string) string {
	s = hosts.ReplaceAllString(places.ReplaceAllString(lookups.ReplaceAllString(s, "lookup …"), "${1}…"), "…")
	for _, name := range a.names {
		s = strings.ReplaceAll(s, name, a.devices[name])
	}
	return numbers.ReplaceAllStringFunc(s, func(x string) string {
		var id uint32
		if hex := strings.NewReplacer(":", "", "-", "").Replace(x); len(hex) == 8 {
			fmt.Sscanf(hex, "%x", &id)
			return a.alias(id)
		}
		return "…"
	})
}

// call notes what the devices and the gateway's host are called now: the log may speak of them when they are gone. With the hub's lock.
func (h *hub) call() {
	for _, d := range h.devices {
		h.called[d.Name] = d.Sender
	}
	if host, _, err := net.SplitHostPort(strings.TrimPrefix(h.config.Endpoint, "tcp://")); err == nil {
		h.called[host] = 0
	}
}

func (h *hub) aliases(devices []*device) *aliases {
	a := &aliases{by: map[uint32]string{}, devices: map[string]string{}}
	for i := range uint32(allOffsets) {
		if h.module.Base != 0 {
			a.by[h.module.Base+i] = "gateway"
		}
	}
	if h.module.Chip != 0 {
		a.by[h.module.Chip] = "gateway"
	}
	for i, d := range devices {
		me := fmt.Sprintf("#%d", i+1)
		if d.p.apart() && d.As != 0 { // nobody else is told something with this ID
			a.by[d.As] = me
		}
		a.by[d.Sender], a.by[d.radio()] = me, me
	}
	for _, name := range slices.Sorted(maps.Keys(h.called)) {
		if len(name) < 3 { // WC and the like say nothing of anybody
			continue
		}
		if a.devices[name] = "…"; h.called[name] != 0 {
			a.devices[name] = a.alias(h.called[name])
		}
	}
	a.names = slices.SortedStableFunc(slices.Values(slices.Sorted(maps.Keys(a.devices))), func(x, y string) int { return len(y) - len(x) })
	return a
}

// system says on which openccu-lite this is.
func system() string {
	b, _ := os.ReadFile("/VERSION")
	is := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if key, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			is[key] = v
		}
	}
	if is["LITE"] == "" {
		return "unknown system"
	}
	return fmt.Sprintf("openccu-lite %s (%s)", is["LITE"], is["PLATFORM"])
}

// told is the report. With the hub's lock.
func (h *hub) told() string {
	now, devices := h.clock.Now(), h.sorted()
	a := h.aliases(devices)
	var b strings.Builder
	line := func(format string, x ...any) { fmt.Fprintf(&b, format+"\n", x...) }
	ago := func(t time.Time) string {
		if t.IsZero() {
			return "never"
		}
		return now.Sub(t).Round(time.Second).String() + " ago"
	}
	yes := func(is bool) string {
		if is {
			return "yes"
		}
		return "no"
	}

	y := &h.diary
	y.mu.Lock()
	entries := []entry{}
	for i := max(0, y.all-mostEntries); i < y.all; i++ {
		entries = append(entries, *y.entries[i%mostEntries])
	}
	heard, sent, first := y.heard, y.sent, y.first
	y.mu.Unlock()

	line("iface-eul32 %s, %s/%s, %s", version, runtime.GOOS, runtime.GOARCH, system())
	line("Written %s", now.Format("2006-01-02 15:04:05 -0700"))
	line("It shows what the devices did and when, so read it before you pass it on. IDs and names are numbers: #1 is the first device, ?1 somebody who is no device here, with the first byte of the ID.")
	line("\nGATEWAY")
	kind := "a serial port"
	if strings.HasPrefix(h.config.Endpoint, "tcp://") {
		kind = "TCP"
	} else if h.config.Endpoint == "" {
		kind = "none chosen"
	}
	line("%s: %s", kind, a.masked(h.transportState))
	if h.connected {
		line("%s, connected %s", h.module.Name, ago(h.since))
	} else {
		line("away %s", ago(h.lost))
	}
	line("can send: %s, base ID of its own: %s, mailboxes: %s, devices whose keys it has itself: %d", yes(h.missing() == nil), yes(h.native() == 0), yes(!h.mailless), h.module.Keys)
	if used := h.airUsed(); used >= 0 {
		line("time on the air: %d %% of what is allowed within an hour", used)
	} else if h.air.Known {
		line("time on the air: it says %d %%, and that can be what is used or what is left", h.air.Share)
	}
	if heard+sent == 0 {
		line("no telegram yet")
	} else {
		line("telegrams since %s: %d heard, %d sent", first.Format("2006-01-02 15:04:05"), heard, sent)
	}

	line("\nDEVICES")
	for i, d := range devices {
		line("#%d %s %s", i+1, d.Profile, d.p.Title)
		number := "without an ID"
		if !d.nameless() {
			number = fmt.Sprintf("ID %02X…", d.radio()>>24)
		}
		line("   %s, manufacturer %d, heard %s, may be silent for %s", number, d.Maker, ago(d.Heard), d.patience().Round(time.Second))
		line("   unreachable: %s, was so and nobody has confirmed it: %s", yes(d.is("UNREACH")), yes(d.is("STICKY_UNREACH")))
		if d.As != 0 {
			obeys := "another gateway"
			switch {
			case h.module.sends(d.As):
				obeys = fmt.Sprintf("the gateway's base ID + %d", d.As-h.module.Base)
			case d.As == h.module.Chip:
				obeys = "the gateway's own ID"
			}
			line("   obeys %s", obeys)
		}
		if k := h.bonds[d.radio()]; k != nil {
			line("   encrypts: %s, is sent encrypted telegrams: %s", yes(k.locked()), yes(k.Out.Key != nil))
		}
		for _, name := range slices.Sorted(maps.Keys(d.Values)) {
			if p := d.datapoint(name); p != nil && !strings.HasSuffix(name, "UNREACH") {
				line("   %s = %s, %s", name, p.text(d.Values[name].V), ago(d.Values[name].T))
			}
		}
		for _, name := range slices.Sorted(maps.Keys(d.Kept)) {
			line("   %s was %v, %s", name, d.Kept[name].V, ago(d.Kept[name].T))
		}
		for _, name := range slices.Sorted(maps.Keys(d.Settings)) {
			line("   set: %s = %v", name, d.Settings[name])
		}
		if d.Room != "" {
			line("   goes by the thermometer of %s", a.masked(d.Room))
		}
		for _, name := range slices.Sorted(maps.Keys(d.wishes)) {
			w := d.wishes[name]
			line("   wanted: %s = %v, ordered %s, sent %d times, asked %d times since", name, w.want, ago(w.began), w.sent, w.asked)
		}
		if s := h.advice(d); s != "" {
			line("   the page says: %s", a.masked(s))
		}
	}
	for _, u := range h.unusable {
		line("a device with the profile %s cannot be used: %s", u.Profile, a.masked(u.why))
	}

	line("\nTELEGRAMS, < heard, > sent")
	for _, e := range entries {
		way, dbm := "<", ""
		if e.sent {
			way = ">"
		} else if e.dbm != 0 {
			dbm = fmt.Sprintf("%d dBm ", e.dbm)
		}
		line("%s %s %-8s %02X %s [%02X] %s%s", e.at.Format("01-02 15:04:05.000"), way, a.alias(e.id), e.rorg, e.data, e.status, dbm, a.masked(e.note))
	}

	line("\nLOG")
	for _, s := range logTail.last() {
		line("%s", a.masked(s))
	}
	return b.String()
}
