// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Names live in the system's metadata (scope meta:interface). The addon gives a device its first name. After that it is the user's,
// who changes it on the settings page or elsewhere, and the addon writes it only when told to.

var (
	tokens     = cmp.Or(os.Getenv("OCULITE_TOKENS"), "/run/occulite/addon-tokens") + "/" + addonID // with .api for the system's data; without it for the addon's own matters
	localToken = cmp.Or(os.Getenv("OCULITE_STATE"), "/usr/local/etc/occulite") + "/local-token"    // with it every program on the system may read names
)

func apiBase() string {
	if s := os.Getenv("OCULITE_API"); s != "" {
		return strings.TrimRight(s, "/")
	}
	return "http://127.0.0.1:8183"
}

// systemJob is one request to the system. They go out in order: a device may leave and come back within a second.
type systemJob struct {
	method, path, token string
	body                M
	done                func(error) // nil: it was taken; called with the hub's lock
}

// naming is a write to the names.
func naming(body M, done func(error)) systemJob {
	return systemJob{http.MethodPost, "/api/meta/v1/interfaces/" + ifaceName + "/objects:bulk", tokens + ".api", body, done}
}

func checkName(name string) error {
	if len(name) > 200 || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return fmt.Errorf("a name has at most 200 bytes and no control characters")
	}
	return nil
}

// name gives a new device and its channels their first names. With the hub's lock.
func (h *hub) name(d *device) {
	if d.Named {
		return
	}
	h.enqueue(naming(M{"set": d.names(-1)}, func(err error) {
		if err != nil || h.devices[d.Sender] != d {
			return // not taken, or gone in the meantime
		}
		d.Named = true
		if err := h.saveDevices(); err != nil {
			log.Printf("save devices: %v", err)
		}
	}))
}

// nameChannels names the channels a known device has got since, from the first new one on.
func (h *hub) nameChannels(d *device, from int) {
	h.enqueue(naming(M{"set": d.names(from)}, nil))
}

// names are the first names of the channels from this one on, with -1 also of the device itself.
func (d *device) names(from int) M {
	set := M{}
	if from < 0 {
		set[d.ref(-1)] = M{"name": d.Name}
	}
	for i := max(from, 1); i < len(d.Channels); i++ {
		set[d.ref(i)] = M{"name": d.Name + d.ending(i)}
	}
	return set
}

// ref is how the system's metadata call the device, -1, or a channel.
func (d *device) ref(ch int) string {
	if ch < 0 {
		return ifaceName + "." + d.Address
	}
	return fmt.Sprintf("%s.%s:%d", ifaceName, d.Address, ch)
}

// ending is what a channel has behind the name of the device until somebody gives it a name of its own.
func (d *device) ending(ch int) string {
	if sign := d.sign(ch); sign != "" {
		return " " + sign
	}
	if len(d.Channels) > 2 || d.p.Grow > 0 {
		return fmt.Sprintf(" %d", ch)
	}
	return ""
}

// sign is what the maker calls the key of a channel, "" if it is none.
func (d *device) sign(ch int) string { return d.p.Channels[min(ch, len(d.p.Channels))-1].Name }

// rename gives the device, -1, and its channels the names the user wants. The answer waits a moment until the system has taken
// them: the page shows what it finds there. With the hub's lock.
func (h *hub) rename(d *device, names map[int]string) (any, error) {
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			return nil, errors.New("a name is needed")
		}
		if err := checkName(name); err != nil {
			return nil, err
		}
	}
	if len(names) == 0 {
		return "", nil
	}
	set := M{}
	if !d.Named { // the system has not taken the first names yet. By themselves they could go out later, over these
		set = d.names(-1)
	}
	for ch, name := range names {
		set[d.ref(ch)] = M{"name": name}
	}
	taken := make(chan error, 1)
	h.enqueue(naming(M{"set": set}, func(err error) {
		if err == nil && h.devices[d.Sender] == d {
			d.Name, d.Named = cmp.Or(names[-1], d.Name), true
			if err := h.saveDevices(); err != nil {
				log.Printf("save devices: %v", err)
			}
		}
		taken <- err
	}))
	return later(func() (any, error) {
		select {
		case err := <-taken:
			if err != nil {
				return nil, asFault(err)
			}
			return "", nil
		case <-time.After(namePatience):
			return nil, &Fault{-1, "openccu-lite has not taken it yet, the addon goes on trying for some minutes"}
		}
	}), nil
}

// forget drops the names of a device that is no more. With the hub's lock.
func (h *hub) forget(d *device) {
	keys := []string{d.ref(-1)}
	for i := 1; i < len(d.Channels); i++ {
		keys = append(keys, d.ref(i))
	}
	h.enqueue(naming(M{"delete": keys}, nil))
}

// namesNow are the names as the system has them, by address, a channel's as EO…:1. nil: it does not tell them.
func namesNow(ctx context.Context) map[string]string {
	token, err := os.ReadFile(localToken)
	if err != nil {
		return nil
	}
	rq, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase()+"/api/meta/v1/objects", nil)
	if err != nil {
		return nil
	}
	rq.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(token)))
	rs, err := (&http.Client{Timeout: 3 * time.Second}).Do(rq)
	if err != nil {
		return nil
	}
	defer rs.Body.Close()
	var all struct {
		Objects map[string]struct {
			Name string `json:"name"`
		} `json:"objects"`
	}
	if rs.StatusCode != http.StatusOK || json.NewDecoder(rs.Body).Decode(&all) != nil {
		return nil
	}
	names := map[string]string{}
	for ref, o := range all.Objects {
		if address, ours := strings.CutPrefix(ref, ifaceName+"."); ours {
			names[address] = o.Name
		}
	}
	return names
}

const notice = "/api/system/v1/addon-notices/gateway"

// warn puts a message for the administrator on the system's Status page: the gateway is away. With the hub's lock.
func (h *hub) warn(since time.Time) {
	at := since.Local().Format("2006-01-02 15:04")
	h.enqueue(systemJob{method: http.MethodPut, path: notice, token: tokens, body: M{"severity": "error",
		"title": M{"en": "The EnOcean gateway does not answer", "de": "Das EnOcean-Gateway antwortet nicht"},
		"text": M{"en": "Since " + at + ": " + h.transportState + ". Until it is back nothing is heard of the EnOcean devices, and none can be switched.",
			"de": "Seit " + at + ": " + h.transportState + ". Bis es wieder da ist, kommt von den EnOcean-Geräten nichts an, und keines lässt sich schalten."}}})
}

func (h *hub) unwarn() {
	h.enqueue(systemJob{method: http.MethodDelete, path: notice, token: tokens})
}

// enqueue puts a request behind the others, however many there are: a program may add hundreds of devices in one call. With the hub's
// lock.
func (h *hub) enqueue(j systemJob) {
	h.jobs = append(h.jobs, j)
	select {
	case h.more <- struct{}{}:
	default:
	}
}

// job takes the next request, nil if there is none.
func (h *hub) job() *systemJob {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.jobs) == 0 {
		return nil
	}
	j := h.jobs[0]
	h.jobs = slices.Delete(h.jobs, 0, 1)
	return &j
}

// tellSystem makes the requests to the system until ctx ends.
func (h *hub) tellSystem(ctx context.Context) {
	for ctx.Err() == nil {
		if j := h.job(); j == nil {
			select {
			case <-ctx.Done():
			case <-h.more:
			}
		} else if err := h.request(ctx, *j); j.done != nil {
			h.mu.Lock()
			j.done(err)
			h.mu.Unlock()
		}
	}
}

// request tries for some minutes: at a start of the system the addon may be there first.
func (h *hub) request(ctx context.Context, j systemJob) error {
	encoded, _ := json.Marshal(j.body)
	last := ""
	for attempt := 0; attempt < 40; attempt++ {
		token, err := os.ReadFile(j.token)
		if err == nil {
			var rq *http.Request
			rq, err = http.NewRequestWithContext(ctx, j.method, apiBase()+j.path, bytes.NewReader(encoded))
			if err != nil {
				log.Printf("system: %v", err)
				return err
			}
			rq.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(token)))
			rq.Header.Set("Content-Type", "application/json")
			var rs *http.Response
			if rs, err = httpClient.Do(rq); err == nil {
				rs.Body.Close()
				if rs.StatusCode/100 == 2 || rs.StatusCode == http.StatusNotModified || rs.StatusCode == http.StatusNotFound && j.method == http.MethodDelete { // nothing to change
					return nil
				}
				err = fmt.Errorf("HTTP %s", rs.Status)
				switch rs.StatusCode {
				case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusNotImplemented:
					log.Printf("system: %s refused: %v", j.path, err)
					return fmt.Errorf("openccu-lite refused it: %w", err)
				}
			}
		}
		if s := err.Error(); s != last { // once is enough
			last = s
			log.Printf("system: %v", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(systemPause):
		}
	}
	log.Printf("system: %s given up until the next start", j.path)
	return errors.New("openccu-lite does not answer")
}

var (
	systemPause  = 5 * time.Second
	namePatience = 3 * time.Second // … of somebody who has renamed a device; the page itself waits for 5 s
)
