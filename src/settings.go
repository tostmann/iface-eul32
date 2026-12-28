// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// The settings of a device are its MASTER paramset, and the same on the settings page. They never change a description:
// openccu-lite keeps one for all devices of a type.

const (
	cyclicOff = iota
	cyclicAutomatic
	cyclicFixed
)

func number(key, label, kind, unit string, decimals int, from, to, usual any) datapoint {
	return datapoint{Key: key, Label: label, Type: kind, Unit: unit, Decimals: decimals, Ops: opRead | opWrite, Flags: 1, Min: from, Max: to, Default: usual}
}

func words(key, label string, usual int, list ...string) datapoint {
	return datapoint{Key: key, Label: label, Type: "ENUM", Words: list, Ops: opRead | opWrite, Flags: 1, Min: 0, Max: len(list) - 1, Default: usual}
}

func yesNo(key, label string) datapoint {
	return datapoint{Key: key, Label: label, Type: "BOOL", Words: []string{"no", "yes"}, Ops: opRead | opWrite, Flags: 1, Min: false, Max: true, Default: false}
}

// settings lists the ones of a channel, or with nil the ones of the device itself.
func (p *profile) settings(c *channel) (out []datapoint) {
	if c == nil {
		usual := cyclicAutomatic
		if p.Every == 0 {
			usual = cyclicOff
		}
		if p.virtual() { // nobody can miss it
			return append(out, number("LONG_PRESS_TIME", "A long press lasts", "FLOAT", "s", 1, 0.3, 60.0, 1.0))
		}
		out = append(out, words("CYCLIC_INFO_MSG", "Report it as unreachable", usual, "OFF", "AUTOMATIC", "FIXED"),
			number("CYCLIC_TIMEOUT", "… after this silence, if fixed", "INTEGER", "min", 0, 1, 20160, max(3*p.Every, 60)))
		if p.keys() {
			out = append(out, number("LONG_PRESS_TIME", "A key press is long after", "FLOAT", "s", 1, 0.3, 5.0, 0.8))
		}
		if !p.tells("LOW_BAT") {
			if p.has("OPERATING_VOLTAGE") {
				out = append(out, number("LOW_BAT_LIMIT", "Battery low from this voltage down, 0 never", "FLOAT", "V", 2, 0.0, 5.0, 0.0))
			} else if p.has("BATTERY_LEVEL") {
				out = append(out, number("LOW_BAT_LIMIT", "Battery low from this level down, 0 never", "FLOAT", "%", 0, 0.0, 100.0, 5.0))
			}
		}
		return out
	}
	for _, d := range c.DPs {
		switch d.Key {
		case "TEMPERATURE", "ACTUAL_TEMPERATURE":
			if !p.replies() || c.find("INTERNAL_TEMPERATURE") != nil {
				out = append(out, number("TEMPERATURE_OFFSET", "Correct the temperature by", "FLOAT", "K", 1, -10.0, 10.0, 0.0))
			}
		case "HUMIDITY":
			out = append(out, number("HUMIDITY_OFFSET", "Correct the humidity by", "FLOAT", "%", 0, -20.0, 20.0, 0.0))
		case "SET_POINT":
			out = append(out, number("SET_POINT_MIN", "Dial fully left means", "FLOAT", "", 1, -100.0, 255.0, 0.0),
				number("SET_POINT_MAX", "Dial fully right means", "FLOAT", "", 1, -100.0, 255.0, 100.0))
		case "MOTION", "PRESENCE_DETECTION_STATE", "VIBRATION":
			out = append(out, number("MOTION_TIMEOUT", "Without news it is over after, 0 never", "INTEGER", "min", 0, 0, 1440, 30))
		case "STATE":
			if slices.Contains([]string{"SHUTTER_CONTACT", "DIGITAL_INPUT", "POSITION"}, c.Type) {
				out = append(out, yesNo("INVERT", "Invert"))
			} else if m := p.message("set", 1, "STATE"); m != nil && m.Up {
				out = append(out, yesNo("SWAP_KEYS", "On and off are the wrong way round"))
			}
		case "STOP":
			out = append(out, yesNo("INVERT", "Up and down are the wrong way round"))
			if p.message("set", 1, "LEVEL").carries("WAY") {
				out = append(out, words("DRIVING_MODE", "To a position in between", viaNone, "DIRECT", "VIA_UPPER_END", "VIA_LOWER_END", "VIA_NEXT_END"))
			}
			if p.tapped() {
				out = append(out, words("KEY_ACTION", "Its motor", tapStarts, "STARTS_AND_STOPS_WITH_A_TAP", "STARTS_WITH_A_LONG_PRESS", "RUNS_WHILE_PRESSED"),
					number("LONG_PRESS_TIME", "… if it starts with a long press: that lasts (0.4 s must still be a short one)", "FLOAT", "s", 1, 0.3, 10.0, 1.0),
					number("START_DELAY", "It starts so long after the key goes down", "FLOAT", "s", 1, 0.0, 5.0, 0.0),
					number("ACTUATOR_RUN_TIME", "The actuator itself switches the motor off after, 0 unknown", "INTEGER", "s", 0, 0, 3600, 0))
			}
			if p.timed() {
				out = append(out, number("REFERENCE_RUNNING_TIME_BOTTOM_TOP", "Takes all the way up, 0 unknown", "FLOAT", "s", 1, 0.0, 230.0, 0.0),
					number("REFERENCE_RUNNING_TIME_TOP_BOTTOM", "Takes all the way down, 0 unknown", "FLOAT", "s", 1, 0.0, 230.0, 0.0),
					number("REFERENCE_RUN_COUNTER", "Goes to an end first after so many places in between, 0 never", "INTEGER", "", 0, 0, 100, 0))
			}
			if p.message("set", 1, "LEVEL").carries("RUN_TIME_IN_TENTHS") {
				out = append(out, yesNo("RUN_TIME_IN_TENTHS", "Takes its run time in tenths of a second, older ones do not"))
			}
			if c.find("LEVEL_2") != nil {
				if p.timed() {
					out = append(out, number("SLATS_TIME", "The slats take to turn all the way", "FLOAT", "s", 1, 0.1, 10.0, 1.5))
				}
				out = append(out, yesNo("ADJUST_SLATS", "Turn the slats back after a new position"))
			}
		case "REGULATING":
			if p.controls() {
				out = append(out, words("CONTROLLER", "The set point is kept by", controllerAutomatic, "AUTOMATIC", "VALVE", "ADDON"))
			}
			out = append(out, number("PROPORTIONAL_BAND", "The addon opens the valve fully this far below the set point", "FLOAT", "K", 1, 0.5, 20.0, 5.0),
				number("INTEGRAL_TIME", "… and as much again within, 0 never", "INTEGER", "min", 0, 0, 1440, 150),
				number("VALVE_LEAST_MOVE", "It does not move the valve by less than", "INTEGER", "%", 0, 1, 20, 5),
				number("ROOM_TEMPERATURE_TIMEOUT", "The sensor in the room counts for", "INTEGER", "min", 0, 10, 1440, 120))
			if c.find("WINDOW_OPEN") != nil {
				out = append(out, number("WINDOW_OPEN_TEMPERATURE", "Set point while a window is open, 0 as ever", "FLOAT", "°C", 1, 0.0, 30.0, 0.0))
			}
		case "LEVEL":
			if m := p.message("set", 1, "LEVEL"); c.Type == "DIMMER" && m.carries("DIM_SPEED") {
				if speed := m.asItIs("DIM_SPEED"); speed == 0 {
					out = append(out, number("DIM_SPEED", "Dims fast (1) to very slowly (255), 0 as set at the device", "INTEGER", "", 0, 0, 255, 0))
				} else {
					out = append(out, number("DIM_SPEED", "Dims fast (1) to very slowly (255)", "INTEGER", "", 0, speed, 255, speed))
				}
			}
		}
	}
	for _, key := range p.Own {
		switch key {
		case "SWAP_REPORTS":
			out = append(out, yesNo(key, "It reports on and off the wrong way round, if it does so like a rocker switch"))
		case "TIMER_IN_DEVICE":
			out = append(out, yesNo(key, "After ON_TIME it also switches off by itself, if it can"))
		case "SWAP_KEYS":
			out = append(out, yesNo(key, "On and off are the wrong way round"))
		case "REPEAT_EVERY": // a magnet contact with EnOcean's STM 320 does so every 20 to 30 minutes
			out = append(out, number(key, "Says so again every, 0 never", "INTEGER", "min", 0, 0, 1440, 25))
		case "SHORT_TEACH_IN":
			out = append(out, yesNo(key, "Its teach-in telegram does not name the profile"))
		case "RAMP_TIME_USUAL":
			out = append(out, number(key, "Dims all the way within, if RAMP_TIME does not say", "INTEGER", "s", 0, 0, 255, 1))
		}
	}
	for _, key := range c.InDevice {
		s := dictionary.Settings[key]
		x := s.datapoint
		own := func(v any) any {
			if f, ok := v.(float64); ok && x.Type != "FLOAT" {
				return int(f)
			}
			return v
		}
		x.Key, x.Ops, x.Flags, x.InDevice = key, opRead|opWrite, 1, !s.Along
		x.Min, x.Max, x.Default = own(s.Range[0]), own(s.Range[1]), own(s.Range[2])
		out = append(out, x)
	}
	return out
}

// inOrder looks at the settings of which one must not be greater than another.
func (d *device) inOrder(ch int, chosen M) error {
	for _, x := range [][2]string{{"REPORT_PAUSE", "REPORT_AFTER"}, {"LEVEL_MIN", "LEVEL_MAX"}} {
		will := func(key string) float64 {
			if v, ok := chosen[key]; ok {
				return asFloat(v)
			}
			return d.amount(ch, key)
		}
		if (chosen[x[0]] != nil || chosen[x[1]] != nil) && will(x[0]) > will(x[1]) {
			return &Fault{-1, x[0] + " must not be greater than " + x[1]}
		}
	}
	return nil
}

// settingName is how a setting is stored: the ones of the device itself without a channel.
func settingName(channel int, key string) string {
	if channel < 0 {
		return key
	}
	return valueKey(channel, key)
}

// settings lists the ones of a channel, with -1 the ones of the device itself.
func (d *device) settings(channel int) []datapoint {
	if channel < 0 {
		return d.p.settings(nil)
	}
	return d.p.settings(&d.Channels[channel])
}

// setting is what the user chose, or the usual.
func (d *device) setting(channel int, key string) any {
	if v, ok := d.Settings[settingName(channel, key)]; ok {
		return v
	}
	for _, s := range d.settings(channel) {
		if s.Key == key {
			return s.Default
		}
	}
	return nil
}

func (d *device) amount(channel int, key string) float64 {
	switch v := d.setting(channel, key).(type) {
	case float64:
		return v
	case int:
		return float64(v)
	}
	return 0
}

// accept turns a value from the interface, a file or a form into the datapoint's own type, if it is one it may have.
func (p *datapoint) accept(v any) (any, error) {
	wrong := fmt.Errorf("%s: %v is no value for it", p.Key, v)
	truth := p.Type == "BOOL" || p.Type == "ACTION"
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if truth {
			b, err := strconv.ParseBool(s)
			if err != nil {
				return nil, wrong
			}
			v = b
		} else if f, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64); err == nil {
			v = f
		} else {
			return nil, wrong
		}
	}
	if truth {
		if b, ok := v.(bool); ok {
			return b, nil
		}
		return nil, wrong
	}
	f, ok := v.(float64)
	if n, isInt := v.(int); isInt {
		f, ok = float64(n), true
	}
	if !ok || math.IsNaN(f) || f < asFloat(p.Min) || f > asFloat(p.Max) {
		if ok {
			return nil, fmt.Errorf("%s: from %v to %v", p.Key, p.Min, p.Max)
		}
		return nil, wrong
	}
	switch p.Type {
	case "FLOAT":
		return f, nil
	case "INTEGER", "ENUM":
		if f == math.Trunc(f) {
			return int(f), nil
		}
	}
	return nil, wrong
}

func asFloat(v any) float64 {
	if n, ok := v.(int); ok {
		return float64(n)
	}
	f, _ := v.(float64)
	return f
}
