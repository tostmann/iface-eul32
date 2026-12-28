// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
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

// Names live in the system's metadata (scope meta:interface). The addon gives a device its first name; after that it is the
// user's and never written again.

var tokens = "/run/occulite/addon-tokens/" + addonID // with .api for the system's data; without it for the addon's own matters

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
	done                func() // after it was taken; called with the hub's lock
}

// naming is a write to the names.
func naming(body M, done func()) systemJob {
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
	h.enqueue(naming(M{"set": d.names(-1)}, func() {
		if h.devices[d.Sender] != d {
			return // gone in the meantime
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
		set[ifaceName+"."+d.Address] = M{"name": d.Name}
	}
	for i := max(from, 1); i < len(d.Channels); i++ {
		name := d.Name
		if sign := d.p.Channels[min(i, len(d.p.Channels))-1].Name; sign != "" {
			name += " " + sign // what the maker calls the key
		} else if len(d.Channels) > 2 || d.p.Grow > 0 {
			name = fmt.Sprintf("%s %d", d.Name, i)
		}
		set[fmt.Sprintf("%s.%s:%d", ifaceName, d.Address, i)] = M{"name": name}
	}
	return set
}

// forget drops the names of a device that is no more. With the hub's lock.
func (h *hub) forget(d *device) {
	keys := []string{ifaceName + "." + d.Address}
	for i := 1; i < len(d.Channels); i++ {
		keys = append(keys, fmt.Sprintf("%s.%s:%d", ifaceName, d.Address, i))
	}
	h.enqueue(naming(M{"delete": keys}, nil))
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
		} else if h.request(ctx, *j) && j.done != nil {
			h.mu.Lock()
			j.done()
			h.mu.Unlock()
		}
	}
}

// request tries for some minutes: at a start of the system the addon may be there first.
func (h *hub) request(ctx context.Context, j systemJob) bool {
	encoded, _ := json.Marshal(j.body)
	last := ""
	for attempt := 0; attempt < 40; attempt++ {
		token, err := os.ReadFile(j.token)
		if err == nil {
			var rq *http.Request
			rq, err = http.NewRequestWithContext(ctx, j.method, apiBase()+j.path, bytes.NewReader(encoded))
			if err != nil {
				log.Printf("system: %v", err)
				return false
			}
			rq.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(token)))
			rq.Header.Set("Content-Type", "application/json")
			var rs *http.Response
			if rs, err = httpClient.Do(rq); err == nil {
				rs.Body.Close()
				if rs.StatusCode/100 == 2 || rs.StatusCode == http.StatusNotModified || rs.StatusCode == http.StatusNotFound && j.method == http.MethodDelete { // nothing to change
					return true
				}
				err = fmt.Errorf("HTTP %s", rs.Status)
				switch rs.StatusCode {
				case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusNotImplemented:
					log.Printf("system: %s refused: %v", j.path, err)
					return false
				}
			}
		}
		if s := err.Error(); s != last { // once is enough
			last = s
			log.Printf("system: %v", err)
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(systemPause):
		}
	}
	log.Printf("system: %s given up until the next start", j.path)
	return false
}

var systemPause = 5 * time.Second
