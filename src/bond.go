// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// What the addon shares with devices that encrypt, and what it makes of their telegrams. A device whose key it knows is heard in no
// other way: whoever sends under its number without that key is somebody else.

const (
	bondsFormat  = 1
	mostBonds    = 20                     // so many senders that are no devices may have a key
	missesAtMost = 3                      // … in a row, then something is wrong
	oddAtMost    = 1                      // a single odd one may be a piece of another: the checksum on the air has eight bits
	searchTakes  = 500 * time.Millisecond // looking for a lost counter costs processor time: once in so long on average …
	searchAhead  = 2 * time.Second        // … and this much of it at once
	searchHolds  = time.Hour              // so long the next telegram may take: many a sensor reports every quarter of an hour, …
	searchNext   = 3                      // … and one or two in between may get lost. More would make it easy for forged ones
	grumbleEvery = time.Minute

	secureRocker = "D2-03-00"
)

// bond is what the addon shares with a device that encrypts.
type bond struct {
	In    lock      `json:"in,omitzero"`     // by which it sends; without a key it does not encrypt
	Since time.Time `json:"since,omitzero"`  // … and when that came
	Label secret    `json:"label,omitempty"` // what somebody has entered: the device's own key, or the one it hides that in while pairing
	Out   lock      `json:"out,omitzero"`    // by which the addon sends to it, see encrypt.go. On disk the counter is ahead
	Told  time.Time `json:"told,omitzero"`   // … and when it was told
	Twice bool      `json:"twice,omitempty"` // two keys were told for it when it was paired, so nothing from it counts

	// The keys are from a backup, or the readings were lost, and nobody knows how far the counters have gone since then: a telegram of
	// that time would count once more, until the device sends something, and the device may expect a higher counter than the addon has.
	OldIn  bool `json:"old_in,omitempty"`
	OldOut bool `json:"old_out,omitempty"`

	stored uint64 // up to here the counters of Out are used, as far as the disk knows
	heard  uint64 // where that one was when the device was heard last

	strange  int    // so many in a row were encrypted, and nobody knows the key
	told     *offer // another key it has told, which counts when the user says so
	parts    chain
	seen     []string // the last ones that were opened: a repeater may send them once more
	possible []spot   // where its counter may be, see further
	searched time.Time
	misses   int // so many in a row could not be opened
	bare     int // so many in a row came under its number that were not encrypted
	grumbled time.Time
}

// spot is where the counter of a device may be.
type spot struct {
	next  uint64
	found time.Time
}

// telling is what a device says of its key while others are paired, too.
type telling struct {
	chain
	key   secret // what it has said …
	took  bool   // … and that counted at once, for it was a new one
	twice bool   // then something else was said
}

type bondsFile struct {
	Format int              `json:"format"`
	Home   string           `json:"home,omitempty"` // the system that has written it
	Keys   map[string]*bond `json:"keys"`           // by sender
}

var (
	errMore  = errors.New("there is more to come")
	errAgain = errors.New("heard already")
)

// locked says whether a device is heard only if it encrypts.
func (b *bond) locked() bool { return b != nil && b.In.Key != nil }

func (h *hub) bondsPath() string { return h.path("keys.json") }

// home names this system, as long as it has its readings: a backup does not bring that name back.
func (h *hub) home() string {
	b, _ := os.ReadFile(filepath.Join(h.state, "home"))
	return string(b)
}

// loadBonds reads the keys. Without them the devices would be heard as if they did not encrypt, so it is a fault if it cannot.
func (h *hub) loadBonds() error {
	var f bondsFile
	if err := readJSON(h.bondsPath(), &f); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	} else if f.Format != bondsFormat {
		return fmt.Errorf("format %d, not %d", f.Format, bondsFormat)
	}
	for name, b := range f.Keys {
		sender, err := parseSender(name)
		if err != nil || b == nil || !b.good() {
			return fmt.Errorf("the key of %s is damaged", name)
		}
		if !h.stored(sender) {
			h.stale = true
			continue
		}
		b.stored, b.heard = b.Out.Next, b.Out.Next
		h.bonds[sender] = b
	}
	if len(h.bonds) > 0 && f.Home != h.home() {
		for _, b := range h.bonds {
			b.OldIn, b.OldOut = b.locked(), b.Out.Key != nil
		}
		log.Printf("the keys of %d devices are from a backup", len(h.bonds))
		if err := h.saveBonds(); err != nil {
			log.Printf("the keys could not be written: %v", err)
		}
	}
	return nil
}

func (b *bond) good() bool {
	fits := func(k secret) bool { return k == nil || len(k) == keySize }
	return fits(b.In.Key) && fits(b.Label) && fits(b.Out.Key) && !b.empty() &&
		(b.In.Key == nil || b.In.Level.safe() || b.In.Level == 0) && (b.Out.Key == nil || b.Out.Level.safe())
}

// empty says that nothing is shared with the device any more.
func (b *bond) empty() bool { return b.In.Key == nil && b.Label == nil && b.Out.Key == nil }

// known says whether a device sends under this number, even if this version can do nothing with it. With the hub's lock.
func (h *hub) known(number uint32) bool {
	return h.speaker(number) != nil || slices.ContainsFunc(h.unusable, func(u unusable) bool { return u.radio() == number })
}

// stored says whether there is such a device, or one that has this number only in its name.
func (h *hub) stored(sender uint32) bool {
	return h.devices[sender] != nil || h.known(sender)
}

// bind gives a sender a key. Of those that are no devices the oldest one makes room. With the hub's lock.
func (h *hub) bind(sender uint32, b *bond) {
	if h.bonds[sender] = b; h.stored(sender) {
		return
	}
	strangers, oldest := 0, sender
	for s, x := range h.bonds {
		if s == sender || h.stored(s) {
			continue
		}
		if strangers++; oldest == sender || x.Since.Before(h.bonds[oldest].Since) {
			oldest = s
		}
	}
	if strangers >= mostBonds {
		delete(h.bonds, oldest)
	}
}

// saveBonds writes the keys of the devices. Those of strangers are kept only as long as the addon runs. With the hub's lock.
func (h *hub) saveBonds() error {
	f := bondsFile{Format: bondsFormat, Home: h.home(), Keys: map[string]*bond{}}
	if f.Home == "" {
		f.Home = rand.Text()
		if err := writeAtomic(filepath.Join(h.state, "home"), []byte(f.Home)); err != nil {
			return err
		}
	}
	for sender, b := range h.bonds {
		if h.stored(sender) && b.good() {
			c := *b
			c.Out.Next = b.stored
			f.Keys[senderID(sender)] = &c
		}
	}
	if err := writeJSONAtomic(h.bondsPath(), f); err != nil {
		return err
	}
	h.stale = false
	return nil
}

// rebind changes what is shared with a sender, and stores it if that is a device. With the hub's lock.
func (h *hub) rebind(sender uint32, b *bond) error {
	before := h.bonds[sender]
	if b.empty() {
		delete(h.bonds, sender)
	} else {
		h.bind(sender, b)
		h.saveWithin(stateDelay) // or nobody would know after a power cut how far its counter is
	}
	if h.stored(sender) {
		if err := h.saveBonds(); err != nil {
			if h.bonds[sender] = before; before == nil {
				delete(h.bonds, sender)
			}
			return err
		}
	}
	h.noted()
	return nil
}

// unbind forgets the keys of a device that is gone. If they cannot be removed from the disk now, that has to be done before it is
// added again. With the hub's lock.
func (h *hub) unbind(sender uint32) {
	if h.bonds[sender] == nil {
		return
	}
	delete(h.bonds, sender)
	if err := h.saveBonds(); err != nil {
		h.stale = true
		log.Printf("the keys of %s are still on the disk: %v", senderLabel(sender), err)
	}
}

// unseal takes a telegram out of its envelope, if it is in one. True: it was, and it is from the device itself. An error: it does not
// count, whatever is in it. With the hub's lock.
func (h *hub) unseal(r Radio, now time.Time) (Radio, bool, error) {
	b := h.bonds[r.SenderID]
	switch r.RORG {
	case rorgOpened:
		return r, false, errors.New("anybody could have sent this")
	case rorgSecretTI:
		h.tells(r, now)
		if h.speaker(r.SenderID) != nil {
			return r, false, errMore
		}
		r.Payload = nil // there is a key in it
		return r, false, nil
	case rorgSecure, rorgSecureR, rorgChained:
		if b.locked() {
			break
		}
		if h.speaker(r.SenderID) == nil {
			return r, false, nil
		}
		if b == nil {
			b = &bond{}
			h.bonds[r.SenderID] = b
		}
		b.strange++
		return r, false, errors.New("nobody knows its key")
	default:
		if b.locked() {
			if b.bare++; b.bare > oddAtMost && now.Sub(b.grumbled) >= grumbleEvery {
				b.grumbled = now
				log.Printf("%s has a key, but something came under its number that was not encrypted. It does not count", senderLabel(r.SenderID))
			}
			return r, false, errors.New("not encrypted")
		}
		if b != nil {
			if b.strange = 0; b.empty() && b.told == nil { // it does not encrypt any more
				delete(h.bonds, r.SenderID)
			}
		}
		return r, false, nil
	}
	if b.Twice {
		return r, false, errors.New("two keys were told under its number")
	}
	in, err := b.open(r, now)
	switch {
	case err == nil:
		b.misses, b.bare, b.told = 0, 0, nil // it goes on as before, so whatever has been told meanwhile was not from the device
		if b.OldIn {
			if b.OldIn = false; h.stored(r.SenderID) {
				if err := h.saveBonds(); err != nil {
					log.Printf("the keys could not be written: %v", err)
				}
			}
		}
	case err != errMore && err != errAgain:
		if b.misses++; b.misses >= missesAtMost && now.Sub(b.grumbled) >= grumbleEvery {
			b.grumbled = now
			log.Printf("%s: %d telegrams in a row do not count: %v", senderLabel(r.SenderID), b.misses, err)
		}
	}
	return in, err == nil, err
}

// open gives the telegram that is in a secure one.
func (b *bond) open(r Radio, now time.Time) (Radio, error) {
	rorg, data := r.RORG, r.Payload
	if rorg == rorgChained {
		if data = b.parts.chained(data, now); data == nil {
			return r, errMore
		}
		rorg = rorgSecureR
	}
	what := string(append([]byte{rorg}, data...))
	if slices.Contains(b.seen, what) {
		return r, errAgain
	}
	inside, err := b.look(rorg, data, now)
	if err != nil {
		return r, err
	}
	b.seen = append(b.seen, what)
	b.seen = b.seen[max(0, len(b.seen)-4):]
	r.Status &= 0x0f        // how often it was repeated; the rest says nothing here
	if rorg == rorgSecure { // a rocker, and it sends four bits: D2-03-00
		if r.RORG = 0xd2; len(inside) == 1 {
			inside[0] &= 0x0f
		}
		r.Payload = inside
		return r, nil
	}
	if r.RORG, r.Payload = inside[0], inside[1:]; len(r.Payload) == 0 || r.RORG >= rorgSecure && r.RORG <= rorgSecretTI {
		return r, errors.New("there is nothing in it")
	}
	if r.RORG == 0xf6 && r.Payload[0] != 0 { // it had a status of its own, and nobody has told that
		r.Status |= 0x30
	} else if r.RORG == 0xf6 {
		r.Status |= 0x20
	}
	return r, nil
}

// levels are the ways of encrypting in which the counter stands in the telegram, so that a key is all that has to be known.
var levels = []level{0xf3, 0xeb, 0xab, 0xb3, 0xd3, 0xcb}

// telegramlike says whether something decrypted can be a telegram: its kind, and as many bytes as that has.
func telegramlike(rorg byte, inside []byte) bool {
	n := len(inside) - 1
	if rorg == rorgSecure {
		return n == 0
	}
	switch inside[0] {
	case 0xf6, 0xd5:
		return n == 1
	case 0xa5:
		return n == 4
	case 0xd4:
		return n == 7
	case 0xd2, 0xd1:
		return n >= 1
	}
	return false
}

// look decrypts, and finds out what nobody has told: how a device encrypts whose key was entered, and where the counter is of one
// that does not send it.
func (b *bond) look(rorg byte, data []byte, now time.Time) ([]byte, error) {
	if b.In.Level == 0 {
		// The signature does not say where the data end and the counter begins, so it may be right for two ways. Only one of them makes
		// sense, or the next telegram has to tell.
		var found lock
		var inside []byte
		for _, l := range levels {
			try := lock{Key: b.In.Key, Level: l}
			if x, err := try.open(rorg, data); err == nil && telegramlike(rorg, x) {
				if inside != nil {
					return nil, errMore
				}
				found, inside = try, x
			}
		}
		if inside == nil {
			return nil, errSecureWrong
		}
		b.In = found
		return inside, nil
	}
	inside, err := b.In.open(rorg, data)
	if err != errSecureWrong {
		if err == nil {
			b.possible = nil
		}
		return inside, err
	}
	b.possible = slices.DeleteFunc(b.possible, func(p spot) bool { return now.Sub(p.found) > searchHolds })
	for _, p := range b.possible {
		try := lock{b.In.Key, b.In.Level, p.next}
		if inside, err := try.within(searchNext, rorg, data); err == nil {
			b.In, b.possible = try, nil
			return inside, nil
		}
	}
	if earliest := now.Add(-searchAhead); b.searched.Before(earliest) {
		b.searched = earliest
	}
	if b.searched.Before(now) {
		b.searched = b.searched.Add(searchTakes)
		for _, n := range b.In.further(rorg, data) { // a forged one in between must not spoil it
			b.possible = append(b.possible, spot{n + 1, now})
		}
		b.possible = b.possible[max(0, len(b.possible)-8):]
	}
	return nil, errSecureWrong
}

// tells takes what a device says of its key while pairing is on. With the hub's lock.
func (h *hub) tells(r Radio, now time.Time) {
	c := h.offers[r.SenderID]
	switch {
	case !h.pairing():
		return
	case c == nil && len(h.offers) >= mostBonds:
		return
	case c == nil:
		c = &telling{}
		h.offers[r.SenderID] = c
	}
	o := c.offered(r.Payload, now)
	if o == nil {
		return
	}
	d, b, profile, result := h.speaker(r.SenderID), h.bonds[r.SenderID], "", ""
	if o.rocker {
		profile = secureRocker
	}
	if o.shared {
		if b == nil || b.Label == nil {
			h.greeted(guest{r.SenderID, profile, "it hides its key: enter the one on its label below, then let it tell its own once more", now})
			return
		}
		o.unveil(b.Label)
	}
	if c.twice = c.twice || c.key != nil && !bytes.Equal(c.key, o.Key); c.twice {
		h.disputed(r.SenderID, c.took, now)
		return
	}
	c.key = o.Key
	switch same := b.locked() && !b.Twice && bytes.Equal(b.In.Key, o.Key) && (b.In.Level == o.Level || b.In.Level == 0); {
	case !o.Level.safe():
		result = fmt.Sprintf("not paired: it encrypts in a way that this version does not know or that keeps nobody out (security level %02X)", byte(o.Level))
	case same && b.In.Level != 0 && b.In.Next == o.Next: // the same telegram once more
		return
	case same && b.In.Level != 0 && !b.In.later(o.Next):
		result = "it has told the key that is known, but with a counter that was used before. If it has lost its counter, forget its key and pair it once more"
	case same && b.In.Level != 0 && d != nil && !b.In.finds(o.Next):
		// Nothing in such a telegram is signed. If the key in it is hidden, whoever has recorded it can change the counter without knowing any
		// key, and then the device itself would not be heard any more.
		b.told = o
		result = "it has told the key that is known, and a counter far ahead of the last one. If that was you, let that count, below at the device"
	case same:
		if b.misses = 0; b.In.Level == 0 || d == nil {
			b.In.Level, b.In.Next, b.possible = o.Level, o.Next, nil
		} // else its next telegram says how far it is
		if result = "it has told its key once more"; d != nil {
			result = "paired once more"
		}
		h.noted()
	case d != nil && !(b != nil && b.Twice):
		if b == nil {
			b = &bond{}
			h.bonds[r.SenderID] = b
		}
		if b.told = o; !b.locked() { // whatever becomes of that key: it encrypts
			b.strange = oddAtMost + 1
		}
		result = "it is here already, and has told a new key. If that was you, let the new key count, below at the device"
	default:
		label := secret(nil)
		if b != nil {
			label = b.Label
		}
		if err := h.rebind(r.SenderID, &bond{In: o.lock, Since: now, Label: label}); err != nil {
			result = "not paired: " + err.Error()
			break
		}
		c.took = true
		result = "it has told its key. If it does not say what it is by itself, let it send something and add it below"
		if d != nil {
			result = "paired once more"
		} else if o.rocker {
			result = "paired"
			if err := h.addDevice(r.SenderID, secureRocker, "", cameByPairing); err != nil {
				result = "not paired: " + err.Error()
			}
		}
	}
	h.greeted(guest{r.SenderID, profile, result, now})
}

// disputed: somebody has told another key under the number of a device that is being paired. Nobody knows which of the two is its own,
// so neither counts. One from before does, and one that the user has chosen. With the hub's lock.
func (h *hub) disputed(sender uint32, took bool, now time.Time) {
	if b := h.bonds[sender]; b != nil {
		if b.told = nil; took && h.speaker(sender) == nil {
			h.rebind(sender, &bond{Label: b.Label})
		} else if took && !b.Twice {
			c := *b
			c.Twice = true
			if err := h.rebind(sender, &c); err != nil {
				b.Twice = true
			}
		}
	}
	h.greeted(guest{sender, "", "two different keys were told under its number, so neither counts: somebody else may be sending, too. Pair it once more when this pairing is over", now})
}

// key does what the user wants with the key of a device: "use" the one it has told, "forget" the one that counts, or take the one
// that somebody has read off its label. With the hub's lock.
func (h *hub) key(sender uint32, what string) error {
	b, before := bond{}, h.bonds[sender]
	if before != nil { // what goes to it is another matter
		b = bond{Out: before.Out, Told: before.Told, stored: before.stored, heard: before.heard}
	}
	switch what {
	case "use":
		if before == nil || before.told == nil {
			return errors.New("it has told no other key")
		}
		b.In, b.Since, b.Label = before.told.lock, h.clock.Now(), before.Label
	case "forget":
		if before == nil {
			return errors.New("there is no key")
		}
	default:
		k, err := parseKey(what)
		if err != nil {
			return err
		}
		b.In, b.Since, b.Label = lock{Key: k}, h.clock.Now(), k
	}
	return h.rebind(sender, &b)
}

// ahead says that the device has told no other key than the known one, but a counter far ahead of it.
func (b *bond) ahead() bool { return b.told != nil && b.locked() && bytes.Equal(b.told.Key, b.In.Key) }

// secured is what may be told of a key: never the key itself. Nil: there is nothing to tell.
func (b *bond) secured() M {
	if b == nil || !b.locked() && b.strange <= oddAtMost && b.told == nil {
		return nil
	}
	out := M{"known": b.locked(), "told": b.told != nil, "ahead": b.ahead(), "misses": b.misses}
	if b.locked() {
		if out["since"] = stamp(b.Since); b.In.Level != 0 {
			out["level"] = fmt.Sprintf("%02X", byte(b.In.Level))
		}
	}
	return out
}

// advice says what to do about a device that encrypts, "" if all is well.
func (b *bond) advice() string {
	switch {
	case b == nil:
		return ""
	case b.Twice:
		return "Two different keys were told under its number while it was paired. One of them may be somebody else's, so nothing it sends counts. Start pairing, then let it tell its key once more."
	case b.ahead():
		return "It has told its key once more, and a counter far ahead of the last one. If it was you who made it do that, let the new counter count, under Encryption. If not, somebody may have sent what he had recorded."
	case b.told != nil:
		return "It has told a new key. If it was you who made it do that, let the new key count, under Encryption."
	case !b.locked() && b.strange > oddAtMost:
		return "It encrypts what it sends, and its key is not known. Start pairing, then let it tell its key."
	case !b.locked():
		return ""
	case b.misses >= missesAtMost && b.In.Level == 0:
		return "What it sends does not fit the key that was entered."
	case b.misses >= missesAtMost:
		return "What came last under its number does not fit its key and its counter. Somebody else may have sent it. If the device itself does nothing any more, start pairing, then let it tell its key."
	case b.bare > oddAtMost:
		return "What came last under its number was not encrypted, so it does not count. If the device was told not to encrypt any more, forget its key, under Encryption."
	case b.OldIn:
		return "Its key is from a backup, or the last readings were lost. Until it sends something, a telegram somebody has recorded since then would count. Let it send something now."
	case b.In.Level == 0:
		return "Its key was entered, but nobody knows how far its counter is. Until it sends something, any telegram somebody has ever recorded of it would count. Let it send something now."
	}
	return ""
}

// plainRocker is how a rocker says without encryption what it says with it: data and status by the four bits it encrypts, those of
// D2-03-00.
var plainRocker = [16][2]byte{5: {0x17, 0x30}, 6: {0x70, 0x20}, 7: {0x37, 0x30}, 8: {0x10, 0x20}, 9: {0x15, 0x30}, 10: {0x35, 0x30},
	11: {0x50, 0x30}, 12: {0x70, 0x30}, 13: {0x10, 0x30}, 14: {0x30, 0x30}, 15: {0, 0x20}}

// asKnown gives an encrypted telegram the form its device had before it encrypted: a rocker can be switched to that and back.
func (d *device) asKnown(r Radio) Radio {
	if r.RORG == 0xd2 && len(r.Payload) == 1 && strings.HasPrefix(d.Profile, "F6-") {
		x := plainRocker[r.Payload[0]&15]
		r.RORG, r.Payload, r.Status = 0xf6, []byte{x[0]}, r.Status&15|x[1]
	}
	return r
}

// counted is how far the counters of a device are. It is written with the readings, much more often than the keys.
type counted struct {
	Since time.Time `json:"since,omitzero"` // of the key it belongs to
	Next  uint64    `json:"next,omitempty"`
	Level level     `json:"level,omitempty"`
	Told  time.Time `json:"told,omitzero"` // of the key by which the addon sends
	Sent  uint64    `json:"sent,omitempty"`
}

func (b *bond) counted() *counted {
	c := counted{}
	if b.locked() && b.In.Level != 0 {
		c.Since, c.Next, c.Level = b.Since, b.In.Next, b.In.Level
	}
	if b != nil && b.Out.Key != nil {
		c.Told, c.Sent = b.Told, b.Out.Next
	}
	if c == (counted{}) {
		return nil
	}
	return &c
}

// goOn takes up the counters where they were, and says whether it was known how far the device was. The file with the keys may be the
// older one of the two, from a backup.
func (b *bond) goOn(c *counted) bool {
	if c != nil && b != nil && b.Out.Key != nil && c.Told.Equal(b.Told) && c.Sent > b.Out.Next {
		b.Out.Next, b.heard = c.Sent, c.Sent
	}
	if c == nil || !b.locked() || !c.Since.Equal(b.Since) || !c.Level.safe() {
		return false
	}
	if b.In.Level == 0 {
		b.In.Level, b.In.Next = c.Level, c.Next
	} else if b.In.Level == c.Level && b.In.later(c.Next) {
		b.In.Next = c.Next
	}
	return true
}

// uncounted marks the keys of which nobody knows how far the device was: the disk has lost the readings, or another version has written
// them. What the device has sent since it was paired would count once more.
func (h *hub) uncounted(counted map[*bond]bool) {
	n := 0
	for _, b := range h.bonds {
		if b.locked() && b.In.Level != 0 && !b.OldIn && !counted[b] {
			b.OldIn = true
			n++
		}
	}
	if n == 0 {
		return
	}
	log.Printf("nobody knows how far the counters of %d devices are", n)
	if err := h.saveBonds(); err != nil {
		log.Printf("the keys could not be written: %v", err)
	}
}
