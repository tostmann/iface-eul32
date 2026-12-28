// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// clock is the time of day and the timers. The tests have one of their own, in which hours pass at once.
type clock interface {
	Now() time.Time
	Uptime() time.Duration // of the system. It runs evenly, also when somebody corrects the time of day; 0: unknown
	AfterFunc(d time.Duration, f func()) (stop func() bool)
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func (systemClock) Uptime() time.Duration {
	b, _ := os.ReadFile("/proc/uptime")
	s, _, _ := strings.Cut(string(b), " ")
	seconds, _ := strconv.ParseFloat(s, 64)
	return time.Duration(seconds * float64(time.Second))
}

func (systemClock) AfterFunc(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }
