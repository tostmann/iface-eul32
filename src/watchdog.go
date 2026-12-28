// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"log"
	"net"
	"os"
	"strconv"
	"time"
)

// alive tells the system that the addon works (runtime.watchdog_seconds in openccu-lite.json). An addon that says nothing any
// more is ended and started again, like one that crashed.
func (h *hub) alive(ctx context.Context) {
	usec, _ := strconv.Atoi(os.Getenv("WATCHDOG_USEC"))
	socket := os.Getenv("NOTIFY_SOCKET")
	if usec <= 0 || socket == "" {
		return
	}
	c, err := net.Dial("unixgram", socket)
	if err != nil {
		log.Printf("watchdog: %v", err)
		return
	}
	defer c.Close()
	for {
		h.mu.Lock() // whoever keeps it for ever has stopped everything
		h.mu.Unlock()
		if _, err := c.Write([]byte("WATCHDOG=1")); err != nil {
			log.Printf("watchdog: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(usec/2) * time.Microsecond):
		}
	}
}
