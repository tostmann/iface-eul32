// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The last readings outlive a restart of the addon. EnOcean devices never say that they are gone, so a reading is only as
// good as its time, and openccu-lite takes every value the addon offers as read just now. Therefore:
//
//   - The addon was away for a moment, for an update or after a crash: the readings are served like before.
//   - It was away for longer, or the system was started again: nobody knows what it has missed. The readings are kept for
//     the settings page, with their time, and served again when the device has been heard. Until then openccu-lite shows
//     the value it remembers itself, unconfirmed and with its true time.
//
// They are stored twice. A copy in memory has at once what was heard, and says how long the addon ran; it outlives the
// addon, but not the system. The disk is spared and gets a new measurement late, so it never says what holds now.
//
// When an output is to go off again is written at once, and into a file of its own: after a power failure the light must not
// stay on. That file is small, and rarely written. What a radiator valve is to do stands there, too: it sleeps, and asks when it
// likes. What somebody wants of it stands with the settings once more, for the system backup: on a new card, a house where nobody is
// must not be heated.
//
// What the addon itself found out, that a device is unreachable, stays true until the device is heard again.
//
// If the system has ended without notice, the disk may not have what was ordered last. Of a blind that never says anything nobody will
// ever hear that, so where it stands is only a guess then.

const (
	copyDelay    = 100 * time.Millisecond // until the copy in memory has what was heard
	copyShare    = 20                     // … or this many times what the last copy took: many devices keep no processor busy
	copyPause    = 2 * time.Second        // … but no longer than this
	stateDelay   = 5 * time.Second        // until a changed contact is on disk
	readingDelay = 30 * time.Minute       // until a changed measurement is; they change with nearly every telegram
	writeEvery   = 10 * time.Minute       // no more writes than this in the long run, for the sake of the flash
	writesAhead  = 5                      // … and so many more after a quiet time
	endsDelay    = 100 * time.Millisecond // until the disk has when an output is to go off, …
	endsWithin   = 10 * time.Minute       // … or, if what it has is wrong by no more than that, or for an output that is off already
	endsRetry    = 10 * time.Second
)

// stamped is a value, the time of its telegram, and the number that stood there before the user's corrections.
type stamped struct {
	V any       `json:"v"`
	T time.Time `json:"t"`
	N float64   `json:"n,omitempty"`
}

const valuesFormat = 2

type valuesFile struct {
	Format  int                     `json:"format"`
	BootID  string                  `json:"boot_id"`
	Time    time.Time               `json:"time"`            // the addon ran at least until then
	Uptime  time.Duration           `json:"uptime"`          // … the same, since the start of the system
	Ended   bool                    `json:"ended,omitempty"` // that was its end, and nothing has happened after this
	Devices map[string]deviceValues `json:"devices"`         // by sender
}

type deviceValues struct {
	Profile string             `json:"profile"`
	Radio   uint32             `json:"radio,omitempty"`
	Heard   time.Time          `json:"heard,omitzero"`
	Gap     time.Duration      `json:"gap,omitempty"`
	Values  map[string]stamped `json:"values,omitempty"`
	Kept    map[string]stamped `json:"kept,omitempty"`  // old ones
	Ends    map[int]time.Time  `json:"ends,omitempty"`  // when outputs are to go off, by channel; on disk the file of their own counts
	Valve   *valve             `json:"valve,omitempty"` // … and what a valve is to do, …
	Panel   *panel             `json:"panel,omitempty"` // … or a room panel
	Cut     bool               `json:"cut,omitempty"`   // unreachable because the gateway was away
	Down    bool               `json:"down,omitempty"`  // a key it obeys is down
	Ride    *ridden            `json:"ride,omitempty"`  // … or it went somewhere because of one
	Guess   bool               `json:"guess,omitempty"` // nobody knows where it stands
	Inverse bool               `json:"inverse,omitempty"`
	Lock    *counted           `json:"lock,omitempty"` // how far the counter is with which it encrypts
}

// of says whether this is of the device that is there now. Another one may have taken its place, and this was not written since.
func (s deviceValues) of(d *device) bool { return s.Profile == d.Profile && s.Radio == d.Radio }

// bootID names this start of the system. "" matches nothing.
var bootID = func() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b))
}

// prepareState makes the directory of what may be lost. The system backup leaves it out: readings from the day of a backup
// must not come back with it.
func prepareState(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".nobackup"), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

func readValues(path string) (f valuesFile, err error) {
	if err = readJSON(path, &f); err == nil && f.Format != valuesFormat {
		err = fmt.Errorf("format %d, not %d", f.Format, valuesFormat)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Printf("the last readings cannot be read: %v", err)
	}
	return f, err
}

// write leaves out the spaces: nobody but the addon reads the file, and it is written all the time.
func (f valuesFile) write(path string) error {
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return writeAtomic(path, b)
}

// sinceFile is how long ago a file was written. True: nobody has started the system meanwhile, so it is certain.
func (h *hub) sinceFile(f valuesFile) (time.Duration, bool) {
	away := h.clock.Uptime() - f.Uptime                     // not by the time of day: it may have been corrected meanwhile
	if f.BootID == "" || f.BootID != bootID() || away < 0 { // the time of day is all there is
		return max(0, h.clock.Now().Sub(f.Time)), false
	}
	return away, f.Uptime > 0
}

func (h *hub) loadValues() {
	counted := map[*bond]bool{}
	defer func() { h.uncounted(counted) }()
	ends, _ := readValues(h.endsPath())
	h.ends = ends.Devices
	f, err := readValues(h.copyPath())
	if err == nil && (ends.BootID != f.BootID || ends.Uptime < f.Uptime) { // the copy is the newer one
		ends = f
	}
	defer h.loadEnds(ends)
	away, certain := h.sinceFile(f)
	current := err == nil && certain && away < stillFresh
	if err != nil {
		if f, err = readValues(h.valuesPath()); err != nil {
			return
		}
	}
	missed := !certain && !f.Ended
	for _, d := range h.devices {
		s, ok := f.Devices[senderID(d.Sender)]
		if b := h.bonds[d.radio()]; s.Radio == d.Radio {
			counted[b] = b.goOn(s.Lock)
		}
		if !ok || !s.of(d) {
			continue
		}
		if d.Heard, d.inverse = s.Heard, s.Inverse; s.Gap > 0 {
			d.gap = min(s.Gap, longestRest)
		}
		take := func(from, to map[string]stamped) {
			for key, r := range from {
				if p := d.datapoint(key); p != nil && p.Ops&opRead != 0 && p.Key != "WORKING" && p.Key != "DIRECTION" {
					if v, err := p.accept(r.V); err == nil {
						if strings.HasSuffix(key, ".UNREACH") || strings.HasSuffix(key, ".STICKY_UNREACH") {
							d.Values[key] = stamped{V: v, T: r.T}
						} else {
							to[key] = stamped{v, r.T, r.N}
						}
					}
				}
			}
		}
		take(s.Kept, d.Kept)
		if current || d.speechless() {
			take(s.Values, d.Values)
		} else {
			take(s.Values, d.Kept)
		}
		guess := d.p.timed() && d.speechless() && (missed || s.Guess)
		if d.cut = s.Cut && d.is("UNREACH"); d.p.tapped() {
			if s.Ride != nil && guess {
				s.Ride.Loose = true
			}
			h.ridesOn(d, s.Ride, s.Down, f.Time, away, certain)
		} else if s.Down && certain { // the addon had ended before the key was up again
			h.lift(d, 0, nil)
		}
		if guess {
			d.account(1).unsettled()
		}
	}
}

// loadEnds goes on with what was to go off, and with what the valves are to do.
func (h *hub) loadEnds(f valuesFile) {
	away, certain := h.sinceFile(f)
	orders, err := readValues(h.ordersPath())
	if err == nil {
		h.orders, _ = os.ReadFile(h.ordersPath())
	}
	for _, d := range h.devices {
		s := f.Devices[senderID(d.Sender)]
		for ch, at := range s.Ends {
			if s.of(d) && d.datapoint(valueKey(ch, "ON_TIME")) != nil {
				h.endLater(d, ch, h.clock.Now().Add(max(0, at.Sub(f.Time)-away)), nil)
			}
		}
		if v := s.Valve; d.valve != nil {
			if v == nil || !s.of(d) { // nobody here knows, so this may be a new system
				s = orders.Devices[senderID(d.Sender)]
				v = s.Valve
			}
			if d.As != 0 && h.orders == nil {
				h.endsChanged(endsDelay)
			}
			if v != nil && s.Profile == d.Profile {
				v.Want, v.Place, v.Share = d.allowed(v.Want), max(0, min(100, v.Place)), max(0, min(100, v.Share)) // a file may hold anything
				if v.Open {
					v.Shut = h.clock.Now().Add(min(mountsFor, v.Shut.Sub(f.Time)-away))
				}
				if off := h.clock.Now().Sub(f.Time) - away; certain && !v.Beat.IsZero() && !v.Heard.Before(v.Beat) && !v.Heard.After(f.Time) {
					v.Heard, v.Beat = v.Heard.Add(off), v.Beat.Add(off) // the time of day may have been corrected meanwhile
				} else {
					v.Heard, v.Beat = time.Time{}, time.Time{}
				}
				d.valve = v
			}
			if r, _ := d.last(valueKey(1, "REGULATING")); r.V == false && !d.valve.Fixed { // nobody knew how warm it was
				d.unsure[valueKey(1, "ACTUAL_TEMPERATURE")] = true
			}
			h.stand(d, h.clock.Now())
		}
		if d.panel != nil && s.Panel != nil && s.of(d) {
			for key, w := range s.Panel.Wants {
				if p := d.Channels[1].find(key); p != nil && w != nil && d.p.message("tell", 1, key) != nil { // a file may hold anything
					d.panel.Wants[key] = &want{Value: w.Value, Told: max(0, w.Told)}
				}
			}
			h.waiting(d)
		}
	}
}

func (h *hub) endsPath() string { return filepath.Join(h.state, "ends.json") }

// ordersPath is where the system backup finds what somebody wants of the valves.
func (h *hub) ordersPath() string { return h.path("valves.json") }

// endsChanged has the ends written, after this time at the latest. With the hub's lock.
func (h *hub) endsChanged(after time.Duration) {
	h.noted()
	due := h.clock.Now().Add(after)
	if h.closed || !h.endsDue.IsZero() && !due.Before(h.endsDue) {
		return
	}
	if h.stopEnds != nil {
		h.stopEnds()
	}
	h.endsDue, h.stopEnds = due, h.clock.AfterFunc(after, h.saveEnds)
}

// endOnDisk is when an output would go off if the power failed now. Zero: it would stay on. With the hub's lock.
func (h *hub) endOnDisk(d *device, ch int) time.Time { return h.ends[senderID(d.Sender)].Ends[ch] }

func (h *hub) saveEnds() {
	h.saving.Lock()
	defer h.saving.Unlock()
	h.mu.Lock()
	f, orders := h.allValues(), valuesFile{Format: valuesFormat, Devices: map[string]deviceValues{}}
	for sender, s := range f.Devices {
		if f.Devices[sender] = (deviceValues{Profile: s.Profile, Radio: s.Radio, Ends: s.Ends, Valve: s.Valve, Panel: s.Panel}); len(s.Ends) == 0 && s.Valve == nil && s.Panel == nil {
			delete(f.Devices, sender)
		}
		if v := s.Valve; v != nil {
			orders.Devices[sender] = deviceValues{Profile: s.Profile, Valve: &valve{Want: v.Want, Place: v.Place, Fixed: v.Fixed, Summer: v.Summer, Asked: v.Asked, Able: v.Able, Share: usualShare}}
		}
	}
	h.endsDue, h.ends = time.Time{}, f.Devices
	h.mu.Unlock()
	err := f.write(h.endsPath())
	if b, _ := json.Marshal(orders); err == nil && !bytes.Equal(b, h.orders) && (len(orders.Devices) > 0 || h.orders != nil) { // that is seldom
		if err = writeAtomic(h.ordersPath(), b); err == nil {
			h.orders = b
		}
	}
	if err != nil {
		log.Printf("when something is to go off was not written: %v", err)
		h.mu.Lock()
		h.endsChanged(endsRetry)
		h.mu.Unlock()
	}
}

func (h *hub) valuesPath() string { return filepath.Join(h.state, "values.json") }

// copyPath is where the copy in memory is, "": nowhere.
func (h *hub) copyPath() string {
	if h.memory == "" {
		return ""
	}
	return filepath.Join(h.memory, "values.json")
}

// noted: there is something new to save. With the hub's lock.
func (h *hub) noted() {
	h.unsaved = true
	h.copySoon()
}

// copySoon asks for the copy in memory. With the hub's lock.
func (h *hub) copySoon() {
	if h.memory != "" && !h.copying && !h.closed {
		h.copying = true
		h.clock.AfterFunc(max(copyDelay, min(copyShare*h.copyTook, copyPause)), h.copyValues)
	}
}

// saveWithin asks for the readings to be written, after d or as soon as another write is allowed. With the hub's lock.
func (h *hub) saveWithin(d time.Duration) {
	now := h.clock.Now()
	due := now.Add(d)
	if allowed := h.writes.Add(-writesAhead * writeEvery); due.Before(allowed) {
		due = allowed
	}
	if h.closed || !h.due.IsZero() && !due.Before(h.due) {
		return
	}
	if h.stopSaving != nil {
		h.stopSaving()
	}
	h.due, h.stopSaving = due, h.clock.AfterFunc(due.Sub(now), h.saveValues)
}

// allValues is what is to be saved. With the hub's lock.
func (h *hub) allValues() valuesFile {
	f := valuesFile{Format: valuesFormat, BootID: bootID(), Time: h.clock.Now(), Uptime: h.clock.Uptime(), Ended: h.closed, Devices: map[string]deviceValues{}}
	for _, d := range h.devices {
		s := deviceValues{Profile: d.Profile, Radio: d.Radio, Heard: d.Heard, Gap: d.gap, Values: map[string]stamped{}, Kept: map[string]stamped{}, Ends: map[int]time.Time{}, Cut: d.cut, Down: h.isDown(d), Ride: d.riding(h.clock.Now()), Guess: d.accounts[1] != nil && d.accounts[1].guess, Inverse: d.inverse, Lock: h.bonds[d.radio()].counted()}
		for key, r := range d.Values {
			if !r.T.IsZero() { // not the ones that nothing has touched yet
				s.Values[key] = r
			}
		}
		for key, r := range d.Kept {
			s.Kept[key] = r
		}
		for ch, e := range d.ends {
			s.Ends[ch] = e.at
		}
		if d.valve != nil && d.As != 0 {
			v := *d.valve
			s.Valve = &v
		}
		if d.panel != nil && len(d.panel.Wants) > 0 {
			s.Panel = &panel{Wants: map[string]*want{}}
			for key, w := range d.panel.Wants { // written without the hub's lock
				s.Panel.Wants[key] = &want{Value: w.Value, Told: w.Told}
			}
		}
		if !s.Heard.IsZero() || len(s.Values)+len(s.Ends) > 0 || s.Valve != nil || s.Panel != nil || s.Down || s.Ride != nil || s.Lock != nil {
			f.Devices[senderID(d.Sender)] = s
		}
	}
	return f
}

// copyValues writes the readings into memory.
func (h *hub) copyValues() {
	h.saving.Lock()
	defer h.saving.Unlock()
	h.mu.Lock()
	h.copying = false
	if h.memory == "" {
		h.mu.Unlock()
		return
	}
	began := h.clock.Now()
	path, f := h.copyPath(), h.allValues()
	h.mu.Unlock()
	err := f.write(path)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.copyTook = h.clock.Now().Sub(began)
	if err != nil {
		log.Printf("no copy of the last readings in memory: %v", err)
		os.Remove(path) // rather none than an old one
		h.memory = ""
	}
}

// saveValues writes the readings. The disk is not touched under the hub's lock: telegrams go on while it is slow.
func (h *hub) saveValues() {
	h.copyValues()
	h.saving.Lock()
	defer h.saving.Unlock()
	h.mu.Lock()
	h.due, h.unsaved = time.Time{}, false
	if now := h.clock.Now(); h.writes.Before(now) {
		h.writes = now
	}
	h.writes = h.writes.Add(writeEvery)
	f := h.allValues()
	h.mu.Unlock()
	if err := f.write(h.valuesPath()); err != nil {
		log.Printf("the last readings were not written: %v", err)
		h.mu.Lock()
		h.unsaved = true
		h.saveWithin(readingDelay)
		h.mu.Unlock()
	}
}
