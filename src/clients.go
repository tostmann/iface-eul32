// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// The interface's clients: whoever called init. In openccu-lite that is one, and it lives on the same machine.
//
// What a client is to be told waits until it has taken what came before. It may be slow or away for a while: then a newer
// value of a datapoint replaces the one that still waits, and a call that failed is made again. So it always ends up with the
// state as it is. Only keys are not made up for: a light must not go on long after the press.

const (
	eventsPerCall = 500
	longestPause  = time.Minute
	unreadTries   = 3 // of a call the client cannot read, although it can read others
	mostClients   = 8 // more only if they all answer
)

var (
	firstPause  = 2 * time.Second // after a call that failed
	keysAreNews = 5 * time.Second // after the press
)

type subscriber struct {
	URL, ID string
	knows   map[string]bool // the channels it has been told of since it signed in; with the hub's lock
	mu      sync.Mutex
	jobs    []*job
	doing   []event   // … and what was in the one that is under way
	failing time.Time // since when it has taken nothing. Zero: it takes what it gets, as far as anybody knows
	news    chan struct{}
	done    chan struct{}
	once    sync.Once
}

// job is one call to a client, or the events that go out together.
type job struct {
	do     func() error
	events []event
	tidy   int // number of events from which it is worth to leave out the overtaken ones
	singly int // so many of the next events go out one by one: the client could not read one of them
	unread int // so often it could not read the call
}

type event struct {
	address, key string
	value        any
	at           time.Time
}

func (e event) press() bool { return strings.HasPrefix(e.key, "PRESS_") }

func (e event) late() bool { return e.press() && time.Since(e.at) > keysAreNews }

func newSubscriber(url, id string) *subscriber {
	c := &subscriber{URL: url, ID: id, knows: map[string]bool{}, news: make(chan struct{}, 1), done: make(chan struct{})}
	go c.run()
	return c
}

func (c *subscriber) stop() { c.once.Do(func() { close(c.done) }) }

func (c *subscriber) add(j *job) {
	c.jobs = append(c.jobs, j)
	select {
	case c.news <- struct{}{}:
	default:
	}
}

// send makes a call after all that waits.
func (c *subscriber) send(do func() error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.add(&job{do: do})
}

// events tells what happened in one call or telegram, together with what already waits.
func (c *subscriber) events(list A) {
	if len(list) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if n := len(c.jobs); n == 0 || c.jobs[n-1].do != nil {
		c.add(&job{tidy: 1000})
	}
	j := c.jobs[len(c.jobs)-1]
	for _, e := range list {
		e := e.(A)
		j.events = append(j.events, event{e[0].(string), e[1].(string), e[2], time.Now()})
	}
	if len(j.events) > j.tidy {
		j.events = newest(j.events)
		j.tidy = 2*len(j.events) + 1000
	}
}

// newest leaves out the values that a later one has overtaken.
func newest(events []event) (out []event) {
	last := map[string]int{}
	for i, e := range events {
		last[e.address+"."+e.key] = i
	}
	for i, e := range events {
		if last[e.address+"."+e.key] == i {
			out = append(out, e)
		}
	}
	return out
}

func (c *subscriber) next() *job {
	select {
	case <-c.done:
		return nil
	default:
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.doing = nil
	if len(c.jobs) == 0 {
		return nil
	}
	j := c.jobs[0]
	c.jobs, c.doing = c.jobs[1:], slices.Clone(j.events)
	return j
}

// owed is what it has not been told yet, or may not have been.
func (c *subscriber) owed() []event {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := slices.Clone(c.doing)
	for _, j := range c.jobs {
		out = append(out, j.events...)
	}
	return newest(out)
}

// takes notes whether it has taken a call.
func (c *subscriber) takes(well bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if well {
		c.failing = time.Time{}
	} else if c.failing.IsZero() {
		c.failing = time.Now()
	}
}

func (c *subscriber) run() {
	for {
		select {
		case <-c.news:
		case <-c.done:
			return
		}
		for j := c.next(); j != nil; j = c.next() {
			c.deliver(j)
		}
	}
}

// deliver makes a call again and again until it was taken.
func (c *subscriber) deliver(j *job) {
	for pause := firstPause; ; pause = min(2*pause, longestPause) {
		err := c.carry(j)
		if c.takes(err == nil); err == nil {
			if pause > firstPause {
				log.Printf("client %s is back", c.ID)
			}
			return
		}
		if pause == firstPause {
			log.Printf("client %s: %v; trying again", c.ID, err)
		}
		select {
		case <-time.After(pause):
		case <-c.done:
			return
		}
		if c.tooLate(j) {
			return
		}
	}
}

// tooLate leaves out the overtaken values and the keys of what waits: of the first job, whose call failed, all of them, for
// they may have arrived. It says whether nothing is left of that job.
func (c *subscriber) tooLate(first *job) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	first.events = newest(slices.DeleteFunc(first.events, event.press))
	for _, j := range c.jobs {
		j.events = newest(slices.DeleteFunc(j.events, event.late))
	}
	return first.do == nil && len(first.events) == 0
}

// carry makes the call, or takes the events there one portion after the other. An error means: try again.
func (c *subscriber) carry(j *job) error {
	// done says that nothing would be better the next time: the client was there and did not want it, or cannot read it
	done := func(err error) bool {
		_, refused := err.(*Fault)
		if errors.Is(err, errNotRead) {
			if j.unread++; j.unread >= unreadTries { // is it the call, or can the client read nothing at all?
				_, e := call(c.URL, "system.multicall", A{callbackCall{method: "event", params: A{c.ID, "CENTRAL", "PONG", ""}}})
				_, said := e.(*Fault)
				refused = e == nil || said
			}
		}
		if refused {
			log.Printf("client %s: %v", c.ID, err)
		}
		return err == nil || refused || errors.Is(err, errUnreadable) // what it answers to events does not matter
	}
	if j.do != nil {
		if err := j.do(); !done(err) || errors.Is(err, errUnreadable) {
			return err
		}
		return nil
	}
	for {
		j.events = slices.DeleteFunc(j.events, event.late)
		if len(j.events) == 0 {
			return nil
		}
		n := min(eventsPerCall, len(j.events))
		if j.singly > 0 {
			n = 1
		}
		calls := A{}
		for _, e := range j.events[:n] {
			calls = append(calls, callbackCall{method: "event", params: A{c.ID, e.address, e.key, e.value}})
		}
		_, err := call(c.URL, "system.multicall", calls)
		if n > 1 && errors.Is(err, errNotRead) {
			j.singly = n // so that only the one it cannot read is lost
			continue
		}
		if !done(err) {
			return err
		}
		j.events, j.singly, j.unread = j.events[n:], max(j.singly-n, 0), 0
	}
}

func validCallback(raw string) (string, bool) {
	if rest, ok := strings.CutPrefix(raw, "xmlrpc://"); ok {
		if raw = rest; !strings.Contains(rest, "://") {
			raw = "http://" + rest
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Hostname() == "" {
		return "", false
	}
	host := u.Hostname()
	if !strings.EqualFold(host, "localhost") {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return "", false
		}
	}
	return raw, true
}

func (h *hub) register(raw, id string) error {
	raw, ok := validCallback(raw)
	if id == "" {
		return errors.New("a client needs a name")
	}
	if !ok {
		return errors.New("only a client on this machine can be registered, like http://127.0.0.1:2010")
	}
	owed := A{}
	for _, old := range h.clients {
		if old.URL == raw || old.ID == id {
			owed = append(owed, h.stillSo(old.owed())...)
		}
	}
	if old := h.clients[raw]; old != nil {
		old.stop()
	}
	delete(h.clients, raw)
	h.makeRoom()
	c := newSubscriber(raw, id)
	h.clients[raw] = c
	for _, address := range slices.Sorted(maps.Keys(h.gone)) {
		h.farewell(c, address)
	}
	want := h.allDescriptions()
	c.send(func() error {
		v, err := call(c.URL, "listDevices", c.ID)
		if err != nil {
			return err
		}
		have := map[any]any{} // the version by the address
		list, _ := v.(A)
		for _, entry := range list {
			if m, ok := entry.(M); ok {
				have[m["ADDRESS"]] = m["VERSION"]
			}
		}
		news := A{}
		for _, entry := range want {
			if m := entry.(M); have[m["ADDRESS"]] != m["VERSION"] {
				news = append(news, entry)
			}
		}
		if len(news) > 0 {
			_, err = call(c.URL, "newDevices", c.ID, news)
		}
		if err == nil {
			log.Printf("client %s: has %d, sent %d descriptions", c.ID, len(have), len(news))
		}
		return err
	})
	c.events(h.whole(c, append(owed, h.complaints()...)))
	return nil
}

// stillSo are the values as they are now of what a client was to be told before it signed in anew. Many a device says something only
// when somebody touches it, so nothing else would bring them. An order under way will bring its channel. With the hub's lock.
func (h *hub) stillSo(events []event) (out A) {
	for _, e := range events {
		if d, ch, err := h.find(e.address); err == nil && d.Values[valueKey(ch, "WORKING")].V != true {
			if r, holds := d.Values[valueKey(ch, e.key)]; holds {
				out = append(out, A{e.address, e.key, r.V})
			}
		}
	}
	return out
}

// makeRoom forgets the clients that have been away for the longest time, if there are too many: whoever signs in with another
// address each time leaves the old one behind. With the hub's lock.
func (h *hub) makeRoom() {
	for len(h.clients) >= mostClients {
		var out *subscriber
		var longest time.Time
		for _, c := range h.clients {
			c.mu.Lock()
			if t := c.failing; !t.IsZero() && (out == nil || t.Before(longest)) {
				out, longest = c, t
			}
			c.mu.Unlock()
		}
		if out == nil {
			return
		}
		log.Printf("client %s at %s does not answer and is forgotten", out.ID, out.URL)
		out.stop()
		delete(h.clients, out.URL)
	}
}

// whole adds to the news what else holds in their channels, the first time a client hears of one after it has signed in. For
// openccu-lite knows a channel then, and asks only for those it knows nothing of. While a channel has an order to carry out, that
// waits: what held before would look like the answer. With the hub's lock.
func (h *hub) whole(c *subscriber, news A) A {
	all := slices.Clip(news)
	for _, e := range news {
		address := e.(A)[0].(string)
		if c.knows[address] {
			continue
		}
		d, ch, err := h.find(address)
		if err != nil || d.Values[valueKey(ch, "WORKING")].V == true {
			continue
		}
		c.knows[address] = true
		for _, p := range d.Channels[ch].DPs {
			v, holds := d.Values[valueKey(ch, p.Key)]
			if holds && p.Ops&opRead != 0 && !slices.ContainsFunc(news, func(e any) bool { return e.(A)[0] == address && e.(A)[1] == p.Key }) {
				all = append(all, A{address, p.Key, v.V})
			}
		}
	}
	return all
}

func (h *hub) initSubscriber(raw, id string) error {
	if id == "" {
		raw, _ = validCallback(raw)
		if c := h.clients[raw]; c != nil {
			c.stop()
			delete(h.clients, raw)
		}
	} else if err := h.register(raw, id); err != nil {
		return err
	}
	h.saveClients()
	return nil
}

// saveClients keeps them for the next start. With the hub's lock.
func (h *hub) saveClients() {
	stored := map[string]string{}
	for u, c := range h.clients {
		stored[u] = c.ID
	}
	if err := writeJSONAtomic(h.path("clients.json"), stored); err != nil {
		log.Printf("save clients: %v", err)
	}
}

func (h *hub) restoreClients() {
	stored := map[string]string{}
	if err := readJSON(h.path("clients.json"), &stored); err != nil {
		if !os.IsNotExist(err) {
			log.Printf("read clients: %v", err)
		}
		return
	}
	h.mu.Lock()
	for raw, id := range stored {
		if err := h.register(raw, id); err != nil {
			log.Printf("client %s: %v", id, err)
		}
	}
	h.mu.Unlock()
	log.Printf("%d OCL subscribers restored", len(stored))
}

// gone is a device that was removed, until every client has been told.
type gone struct {
	Channels int `json:"channels"`
	waiting  map[string]*subscriber
}

// farewell tells a client that a device was removed. If it is away now, it learns of it when it is back, also if the addon has
// been started again by then: nobody else would ever clear away what it keeps of the device. With the hub's lock.
//
// It may be back by then, with other channels: then its new descriptions follow.
func (h *hub) farewell(c *subscriber, address string) {
	g := h.gone[address]
	if g.waiting == nil {
		g.waiting = map[string]*subscriber{}
	}
	g.waiting[c.URL] = c
	maps.DeleteFunc(c.knows, func(channel string, _ bool) bool { return strings.HasPrefix(channel, address+":") })
	addresses := []string{address}
	for i := range g.Channels {
		addresses = append(addresses, fmt.Sprintf("%s:%d", address, i))
	}
	c.send(func() error {
		_, err := call(c.URL, "deleteDevices", c.ID, addresses)
		if _, refused := err.(*Fault); err != nil && !refused {
			return err
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.gone[address] == g && g.waiting[c.URL] == c {
			if delete(g.waiting, c.URL); len(g.waiting) == 0 {
				delete(h.gone, address)
				if err := h.saveDevices(); err != nil {
					log.Printf("save devices: %v", err)
				}
			}
		}
		return err
	})
}

// announce tells the clients of a new device, or of a known one that has got more channels.
func (h *hub) announce(d *device) {
	list := A{}
	for _, item := range d.describe() {
		list = append(list, item)
	}
	for _, c := range h.clients {
		c.send(func() error { _, err := call(c.URL, "newDevices", c.ID, list); return err })
	}
}
