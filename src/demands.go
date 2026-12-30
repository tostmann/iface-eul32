// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// What openccu-lite, its programs and the settings page have wanted of late, for the report. What was refused leaves no telegram, so
// whoever reads the report could not tell otherwise that anybody had wanted it. The last ones are in memory only.

const mostDemands = 200

// demand is a call that was to change something.
type demand struct {
	at     time.Time
	id     uint32 // the device it was about, 0: none
	what   string
	answer string // "": there is none yet
	then   string // what has become of it since
}

type demands struct {
	mu  sync.Mutex
	all []*demand
}

func (y *demands) add(x *demand) {
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.all = append(y.all, x); len(y.all) > mostDemands {
		y.all = slices.Delete(y.all, 0, 1)
	}
}

// change notes something about a demand: others may be reading it.
func (y *demands) change(x *demand, f func(x *demand)) {
	y.mu.Lock()
	defer y.mu.Unlock()
	f(x)
}

func (y *demands) last() (out []demand) {
	y.mu.Lock()
	defer y.mu.Unlock()
	for _, x := range y.all {
		out = append(out, *x)
	}
	return out
}

// do answers a call, and notes what it wants. With the hub's lock.
func (h *hub) do(method string, p A) (any, error) {
	what, about, private := wanted(method, p)
	if what == "" {
		return h.act(method, p)
	}
	x := &demand{at: h.clock.Now(), id: about, what: what}
	h.demands.add(x)
	h.noting = x
	v, err := h.act(method, p)
	h.noting = nil
	answered := func(err error, bad string) {
		s := "accepted"
		if err != nil {
			f := asFault(err)
			s = fmt.Sprintf("%s: %s (%d)", bad, private.Replace(f.Msg), f.Code)
		}
		if took := h.clock.Now().Sub(x.at); took >= 100*time.Millisecond { // it had to wait for the air, or for the gateway
			s += fmt.Sprintf(" after %.1f s", took.Seconds())
		}
		h.demands.change(x, func(x *demand) { x.answer = s })
	}
	if w, ok := v.(later); ok && err == nil {
		return later(func() (any, error) {
			v, err := w()
			answered(err, "failed")
			return v, err
		}), nil
	}
	answered(err, "refused")
	return v, err
}

// became notes what has become of a wish for whoever had it. With the hub's lock.
func (h *hub) became(w *wish, how string) {
	if w.by == nil {
		return
	}
	often := []string{"not sent", "sent once", "sent twice", fmt.Sprintf("sent %d times", w.sent)}[min(w.sent, 3)]
	if w.first.IsZero() { // the gateway has not taken it
		often = "not sent"
	}
	s := fmt.Sprintf("; %s: %s after %.2f s, %s", valueKey(w.ch, w.key), how, h.clock.Now().Sub(w.began).Seconds(), often)
	h.demands.change(w.by, func(x *demand) { x.then += s })
}

// remark notes something about the call at hand. With the hub's lock.
func (h *hub) remark(s string) {
	if h.noting != nil {
		h.demands.change(h.noting, func(x *demand) { x.then += "; " + s })
	}
}

var (
	plainKey     = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,39}$`)
	plainProfile = regexp.MustCompile(`^[0-9A-F]{2}-[0-9A-F]{2}-[0-9A-F]{2}$`)
)

// shown is a value as it stands in the report. A text can be anything, also the name of somebody, and then only its length does.
func shown(v any) string {
	switch x := v.(type) {
	case nil:
		return "nothing"
	case bool, int, int64:
		return fmt.Sprint(x)
	case float64:
		return strconv.FormatFloat(x, 'g', 6, 64)
	case string:
		s := strings.TrimSpace(x)
		_, wrong := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
		if _, err := strconv.ParseBool(s); err != nil && wrong != nil {
			return fmt.Sprintf("a text of %d characters", utf8.RuneCountInString(x))
		}
		return s
	}
	return "a list"
}

// shownKey is the same for the name of a datapoint or of a setting.
func shownKey(key string) string {
	if !plainKey.MatchString(key) {
		return fmt.Sprintf("a name of %d characters", utf8.RuneCountInString(key))
	}
	return key
}

// whose is the sender that an address names, with or without a channel at its end. whole says that nothing else stands there.
func whose(address string) (number uint32, whole bool) {
	if number, err := parseSender(address); err == nil {
		return number, true
	}
	name, ch, _ := splitAddress(address)
	number, err := parseSender(name)
	return number, err == nil && ch >= 0
}

// wanted says what a call wants, "" if it changes nothing, and of which device. Names, keys and the gateway's address are left out.
// private takes them out of the answer, for some name what was wrong: whatever stands in the call, unless it is a number, an address
// (that gets its number in the report) or the name of a datapoint or of a profile.
func wanted(method string, p A) (what string, about uint32, private *strings.Replacer) {
	address, second := strArg(p, 0), strArg(p, 1)
	ch := "?"
	if _, n, ok := splitAddress(address); ok {
		ch = strconv.Itoa(n)
	}
	number, _ := whose(address)
	hide := []string{}
	// named: the name of a datapoint belongs there, and that may be the fault. deep: so deep in it are such names, 0: there are none
	var veil func(v any, named bool, deep int)
	veil = func(v any, named bool, deep int) {
		switch x := v.(type) {
		case string:
			s := strings.TrimSpace(x)
			big := strings.ToUpper(s)
			if _, whole := whose(s); !whole && shown(s) != s && !(named && plainKey.MatchString(s)) && !plainProfile.MatchString(big) && findProfile(big) == nil && utf8.RuneCountInString(s) > 2 {
				hide = append(hide, x, "…", s, "…", big, "…")
			}
		case A:
			hide = append(hide, fmt.Sprint(x), "…")
			for _, v := range x {
				veil(v, false, 0)
			}
		case M:
			hide = append(hide, fmt.Sprint(x), "…")
			for _, key := range slices.Sorted(maps.Keys(x)) {
				veil(key, deep == 1, 0)
				veil(x[key], false, deep-1)
			}
		}
	}
	for i, v := range p {
		veil(v, i == 1 && (method == "setValue" || method == "putParamset"), map[string]int{"putParamset": 1, "eul32.set": 2}[method])
	}
	texts := func(ch string, values M) string {
		out := []string{}
		for _, key := range slices.Sorted(maps.Keys(values)) {
			out = append(out, fmt.Sprintf("%s.%s = %s", ch, shownKey(key), shown(values[key])))
		}
		return strings.Join(out, ", ")
	}
	at := func(i int) any {
		if i < len(p) {
			return p[i]
		}
		return nil
	}
	word, own := strings.CutPrefix(method, "eul32.")
	switch {
	case method == "setValue":
		what = "setValue " + texts(ch, M{second: at(2)})
	case method == "putParamset":
		values, _ := at(2).(M)
		what = fmt.Sprintf("putParamset %s %s", shownKey(second), texts(ch, values))
	case method == "deleteDevice":
		what = method
	case method == "setInstallMode":
		if what, number = "setInstallMode "+shown(at(0)), 0; at(1) != nil {
			what += ", " + shown(at(1)) + " s"
		}
	case !own:
	case word == "set":
		form, _ := at(1).(M)
		out := []string{}
		for _, channel := range slices.Sorted(maps.Keys(form)) {
			if values, ok := form[channel].(M); ok && shown(channel) == channel {
				out = append(out, texts(channel, values))
			}
		}
		what = "settings " + strings.Join(out, ", ")
	case word == "add":
		id := strings.ToUpper(strings.TrimSpace(second))
		if what = "add as " + id; findProfile(id) == nil && !plainProfile.MatchString(id) {
			what = "add as an unknown profile"
		}
	case word == "teach":
		if what = "send the teach-in telegram"; second == "learn" {
			what = "let it learn more senders"
		}
	case word == "try":
		if what = "try a telegram that is none"; second != "" {
			if rorg, data, err := telegramIn(second); err == nil {
				what = fmt.Sprintf("try %02X % X", rorg, data)
			}
		}
	case word == "key":
		if what = "key: one that was typed"; second == "use" || second == "forget" {
			what = "key: " + second
		}
	case word == "encrypt", word == "offset":
		what = word + " " + shown(at(1))
	case word == "base", word == "configure":
		what, number = map[string]string{"base": "change the gateway's base ID", "configure": "choose the gateway"}[word], 0
	case word == "remove", word == "replace", word == "room", word == "rename":
		what = word
	}
	return strings.TrimSpace(what), number, strings.NewReplacer(hide...)
}
