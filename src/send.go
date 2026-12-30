// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

// The report can go to the makers of the addon: when somebody presses the button for that, or by itself when something has gone wrong, if
// the user has allowed that. That is off until he does. Nothing else ever goes there, and nothing comes back but the number of the report.

const (
	itselfPer   = 24 * time.Hour // one by itself within that time
	mostWords   = 2000           // characters in a field of the form
	reportsKept = 90             // days until they are deleted there, as the page says
	mostAbout   = 200
	largest     = 480 << 10 // bytes of a report; the other side takes half a megabyte
)

// The tests have an address of their own, and less time.
var (
	reportsTo    = "https://install.busware.de/api/iface-eul32/report"
	settles      = 3 * time.Minute                                             // what comes of it should stand in the report, too
	parcelAgain  = []time.Duration{10 * time.Minute, time.Hour, 6 * time.Hour} // one that goes by itself is tried again
	parcelClient = &http.Client{Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

func init() {
	if to := os.Getenv("EUL32_REPORTS"); to != "" && injecting {
		reportsTo, settles = to, 5*time.Second
	}
}

// letter is what goes with a report that is sent.
type letter struct {
	number               string
	why                  string // it goes by itself, "": somebody has pressed the button …
	what, model, contact string // … and has entered this
	about                *device
}

func (l *letter) lines(a *aliases) []string {
	if l.why != "" {
		return []string{"", "NUMBER " + l.number + ", sent by itself: " + a.masked(l.why), "Whom to answer:", quoted(l.contact)}
	}
	about := ""
	if l.about != nil {
		about = " with " + a.alias(l.about.Sender)
	}
	return []string{"", "NUMBER " + l.number + ", sent by the user", "What is wrong" + about + ":", quoted(l.what), "Maker and model:", quoted(l.model), "Whom to answer:", quoted(l.contact)}
}

// parcel is a report on its way.
type parcel struct {
	number string
	itself bool     // nobody has pressed the button
	about  []string // whose trouble it is then
	body   string
	busy   bool // it is being sent just now
	tries  int
	next   time.Time // when it is tried again, zero: it is not
	fail   string    // why it was not taken
}

// sentReports is what is kept of those that were taken.
type sentReports struct {
	Number string    `json:"number"`
	At     time.Time `json:"at"`
	Itself time.Time `json:"itself,omitzero"` // the last one that went by itself …
	About  []string  `json:"about,omitempty"` // … and what those were about: nobody wants to read it again until that has worked once more
}

func (h *hub) sentPath() string { return filepath.Join(h.state, "reports.json") }

func (h *hub) saveSent() {
	if err := writeJSONAtomic(h.sentPath(), h.sent); err != nil {
		log.Printf("save what was sent: %v", err)
	}
}

// newNumber is what a report is called. It says nothing about where it comes from; what can be mistaken for something else is left out.
func newNumber() string {
	const signs = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	out := []byte{}
	for len(out) < 9 {
		b := []byte{0}
		if rand.Read(b); len(out) == 4 {
			out = append(out, '-')
		} else if int(b[0]) < len(signs)*8 { // or some would come more often
			out = append(out, signs[int(b[0])%len(signs)])
		}
	}
	return string(out)
}

// quoted is what somebody has entered, line by line, so that none can be taken for one of the report.
func quoted(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' || r == unicode.ReplacementChar || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(strings.ReplaceAll(s, "\r\n", "\n"), ""))
	if r := []rune(strings.TrimSpace(s)); len(r) > 0 {
		return "| " + strings.ReplaceAll(string(r[:min(len(r), mostWords)]), "\n", "\n| ")
	}
	return "| "
}

// passOn has the report go out with a letter, and says its number. With the hub's lock.
func (h *hub) passOn(l *letter, about ...string) (string, error) {
	if h.parcel != nil && h.parcel.busy {
		return "", errors.New("one is on its way already")
	}
	l.number = newNumber()
	p := &parcel{number: l.number, itself: l.why != "", about: about, body: h.told(l)}
	if len(p.body) > largest {
		half := largest/2 - 100
		p.body = strings.ToValidUTF8(p.body[:half], "") + "\n… it was too long, so the middle is missing …\n" + strings.ToValidUTF8(p.body[len(p.body)-half:], "")
	}
	h.ship(p)
	return p.number, nil
}

// ship sends a report. With the hub's lock.
func (h *hub) ship(p *parcel) {
	h.parcel, p.busy, p.next, p.fail = p, true, time.Time{}, ""
	go func() {
		err := p.post()
		h.mu.Lock()
		defer h.release()
		now := h.clock.Now()
		if p.busy = false; err == nil {
			h.sent.Number, h.sent.At = p.number, now
			h.sent.About = append(h.sent.About, p.about...)
			h.sent.About = h.sent.About[max(0, len(h.sent.About)-mostAbout):]
			h.saveSent()
			log.Printf("report %s was sent", p.number)
			return
		}
		p.fail = inWords(err)
		log.Printf("report %s was not sent: %v", p.number, err)
		if !p.itself || p.tries >= len(parcelAgain) {
			return
		}
		wait := parcelAgain[p.tries]
		p.tries++
		p.next = now.Add(wait)
		h.clock.AfterFunc(wait, func() {
			h.mu.Lock()
			defer h.release()
			if !h.closed && h.parcel == p { // else there is a newer one, or nobody wants it any more
				h.ship(p)
			}
		})
	}()
}

// post hands a report over. It is taken only when its number comes back.
func (p *parcel) post() error {
	rq, err := http.NewRequest(http.MethodPost, reportsTo, strings.NewReader(p.body))
	if err != nil {
		return err
	}
	rq.Header.Set("Content-Type", "text/plain; charset=utf-8")
	rq.Header.Set("User-Agent", addonID+"/"+version)
	rq.Header.Set("X-Report", p.number)
	rs, err := parcelClient.Do(rq)
	if u := (*url.Error)(nil); errors.As(err, &u) { // the address stands in the program
		err = u.Err
	}
	if err != nil {
		return err
	}
	defer rs.Body.Close()
	said, _ := io.ReadAll(io.LimitReader(rs.Body, 100))
	switch {
	case rs.StatusCode == http.StatusTooManyRequests:
		return errors.New("too many reports are coming in there, try it again tomorrow")
	case rs.StatusCode/100 != 2:
		return fmt.Errorf("the server says %s", rs.Status)
	case strings.TrimSpace(string(said)) != p.number:
		return errors.New("the server has not said that it has taken it")
	}
	return nil
}

// inWords says for the settings page why a report did not get there. The log has it as the system puts it.
func inWords(err error) string {
	there := reportsTo
	if u, err := url.Parse(reportsTo); err == nil {
		there = u.Hostname()
	}
	var name *net.DNSError
	var way *net.OpError
	var late net.Error
	var seal *tls.CertificateVerificationError
	switch {
	case errors.As(err, &name):
		return "openccu-lite cannot find " + there + ", so it may have no way to the internet"
	case errors.As(err, &late) && late.Timeout():
		return there + " did not answer in time"
	case errors.As(err, &way) && way.Op == "dial":
		return fmt.Sprintf("openccu-lite cannot reach %s: %v", there, way.Err)
	case errors.As(err, &seal): // the clock may be wrong here, that it says as well
		return fmt.Sprintf("openccu-lite does not trust the certificate of %s: %s", there, strings.TrimPrefix(seal.Err.Error(), "x509: "))
	}
	return err.Error()
}

// allow decides whether reports may go out by themselves, and whom to answer then. With the hub's lock.
func (h *hub) allow(on bool, contact string) error {
	before := h.config
	h.config.Reports, h.config.Contact = on, ""
	if on {
		h.config.Contact = strings.TrimPrefix(strings.ReplaceAll(quoted(contact), "\n| ", " "), "| ")
	}
	if err := h.saveConfig(); err != nil {
		h.config = before
		return errors.New("the addon cannot store its settings")
	}
	// what was before is not meant, nor a report that waits for its next try: it names whom to answer
	h.troubles = nil
	if h.parcel != nil && h.parcel.itself {
		h.parcel = nil
	}
	return nil
}

// trouble notes that something went wrong. If the user has allowed it, a report goes out some minutes later. about says whose trouble it is:
// until that has worked again there is no second one. "": it is nobody's, and may always be told. With the hub's lock.
func (h *hub) trouble(about, what string) {
	if !h.config.Reports || slices.Contains(h.sent.About, about) || slices.ContainsFunc(h.troubles, func(t [2]string) bool { return t[0] == about }) {
		return
	}
	if h.troubles = append(h.troubles, [2]string{about, what}); len(h.troubles) == 1 {
		h.clock.AfterFunc(settles, h.reportItself)
	}
}

// reportItself sends the report about what went wrong some minutes ago.
func (h *hub) reportItself() {
	h.mu.Lock()
	defer h.release()
	if h.closed || !h.config.Reports || len(h.troubles) == 0 {
		return
	}
	if h.pairing() || h.parcel != nil && h.parcel.busy {
		h.clock.AfterFunc(settles, h.reportItself)
		return
	}
	now, about, whats := h.clock.Now(), []string{}, []string{}
	troubles := h.troubles
	h.troubles = nil
	if since := now.Sub(h.sent.Itself); since > -itselfPer && since < itselfPer { // what happens again tomorrow is told tomorrow
		return
	}
	for _, t := range troubles {
		if whats = append(whats, t[1]); t[0] != "" {
			about = append(about, t[0])
		}
	}
	h.sent.Itself = now // also if it is not taken: the next one comes tomorrow
	h.saveSent()
	h.passOn(&letter{why: strings.Join(whats, "; "), contact: h.config.Contact}, about...)
}

// works notes that something does what it should: whatever was wrong with it may be told again. With the hub's lock.
func (h *hub) works(about string) {
	if i := slices.Index(h.sent.About, about); i >= 0 {
		h.sent.About = slices.Delete(h.sent.About, i, i+1)
		h.saveSent()
	}
}

// posted says for the settings page what has become of the last report. With the hub's lock.
func (h *hub) posted() M {
	m := M{"by_itself": h.config.Reports, "contact": h.config.Contact, "number": h.sent.Number, "at": stamp(h.sent.At), "busy": false, "fail": "", "next": ""}
	if p := h.parcel; p != nil {
		m["busy"], m["fail"], m["next"] = p.busy, p.fail, stamp(p.next)
	}
	return m
}
