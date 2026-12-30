// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"time"
)

// If the addon crashes, or hangs and is ended for that, openccu-lite starts it again, and nobody would know why it was gone. So it writes
// what it was doing into memory just before, and the next start puts that into the report.

const mostCrash = 24 << 10 // bytes of it

var arguments = regexp.MustCompile(`0x[0-9a-fA-F]+\??`)

// crash is how the addon ended the last time, if that was one.
type crash struct {
	at   time.Time
	said string
}

// watchCrashes has the next crash written down, and returns the one before this start, nil: there was none.
func watchCrashes(dir string) (last *crash) {
	path := filepath.Join(dir, "crash.txt")
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		last = &crash{said: strings.ToValidUTF8(string(b[:min(len(b), mostCrash)]), "")}
		if is, err := os.Stat(path); err == nil {
			last.at = is.ModTime()
		}
		first, _, _ := strings.Cut(strings.TrimSpace(last.said), "\n")
		log.Printf("the addon has crashed before this start: %s", first)
	}
	err := os.MkdirAll(dir, 0o750)
	if err == nil {
		var f *os.File
		if f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
			err = debug.SetCrashOutput(f, debug.CrashOptions{})
			f.Close() // it has one of its own now
		}
	}
	if err != nil {
		log.Printf("a crash would not be written down: %v", err)
	}
	return last
}

// lines are what it was doing. The numbers a function was called with say little, and one could be an ID.
func (c *crash) lines() []string {
	return strings.Split(strings.TrimSpace(arguments.ReplaceAllString(c.said, "…")), "\n")
}
