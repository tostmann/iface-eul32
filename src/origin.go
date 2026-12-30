// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"fmt"
	"log"
	"time"
)

// A device obeys whoever it has learned, and nobody can look into it. What is known is how it came here, what was done so that it
// learns this gateway, and whether it was seen to follow an order. The settings page and the report say just that.

// how a device came here
const (
	cameByPairing = "paired"
	cameByHand    = "hand"
)

// why it should know the ID that the addon sends to it with
const (
	learnedPaired  = "paired"  // it has asked, and was told
	learnedTold    = "told"    // the teach-in telegram went out …
	learnedSaid    = "said"    // … and it has answered that it knows that ID now
	learnedGone    = "gone"    // … or that it does not know it any more
	learnedEntered = "entered" // the user has chosen the ID, for the device knows it from before
	learnedNothing = "nothing" // the addon has chosen it, and nobody has told the device
)

// learns notes why a device should know the ID in As. With the hub's lock.
func (h *hub) learns(d *device, why string) {
	if d.Learned, d.Since = why, h.clock.Now(); why == learnedGone {
		d.obeyed = time.Time{}
	}
	if err := h.saveDevices(); err != nil {
		log.Printf("save devices: %v", err)
	}
}

// knows says why a device should know that ID, "" if that was not noted.
func (d *device) knows() string {
	at := d.Since.Format("2006-01-02 15:04")
	switch d.Learned {
	case learnedPaired:
		return "it learned that ID when it was paired, " + at
	case learnedTold:
		return "it was sent a teach-in telegram with that ID, " + at
	case learnedSaid:
		return "it said that it has learned that ID, " + at
	case learnedGone:
		return "it said that it has forgotten that ID, " + at
	case learnedEntered:
		return "that ID was chosen by hand, " + at + ", so it obeys only if it knows that one already"
	case learnedNothing:
		return "it was not taught that ID here, so it obeys only if it knows that one already"
	}
	return ""
}

// follows notes that a device has done what it was told, and has said so: it knows this gateway. With the hub's lock.
func (h *hub) follows(d *device) {
	d.obeyed = h.clock.Now()
	h.works(d.Address)
}

// obeysIt says for the settings page why a device should obey, "" if nobody knows. With the hub's lock.
func (h *hub) obeysIt(d *device) string {
	switch {
	case d.p.virtual(): // it is no device: others obey it
		return ""
	case !d.obeyed.IsZero():
		return "it obeys that ID, for it has followed an order"
	}
	return d.knows()
}

// origin says for the report how a device came here.
func (d *device) origin() string {
	switch d.Came {
	case cameByPairing:
		return "paired"
	case cameByHand:
		return "added by hand"
	}
	return "added before that was noted"
}

// sentWith says for the report with which ID the addon speaks to a device, and why that should know it. With the hub's lock.
func (h *hub) sentWith(d *device) string {
	id := "the ID of another gateway"
	switch {
	case d.As == 0:
		return "it was not sent anything yet"
	case h.module.sends(d.As):
		id = fmt.Sprintf("the gateway's base ID + %d", d.As-h.module.Base)
	case d.As == h.module.Chip:
		id = "the gateway's own ID"
	case h.module.Base == 0:
		id = fmt.Sprintf("the base ID + %d of a gateway, and nobody knows whether it is this one while it is away", d.As%allOffsets)
	}
	s := "what goes to it is sent with " + id
	if why := d.knows(); why != "" && !d.p.virtual() {
		s += "; " + why
	}
	return s
}
