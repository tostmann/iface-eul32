// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"encoding/binary"
	"errors"
)

const (
	esp3Sync        = 0x55
	packetRadioERP1 = 0x01
	maxESP3Data     = 1024
)

// Packet is one complete, CRC-validated ESP3 packet.
type Packet struct {
	Type     byte
	Data     []byte
	Optional []byte
}

func crc8(data []byte) byte {
	var crc byte
	for _, b := range data {
		crc ^= b
		for i := 0; i < 8; i++ {
			if crc&0x80 != 0 {
				crc = (crc << 1) ^ 0x07
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// EncodePacket builds an ESP3 packet, including both CRCs.
func EncodePacket(packetType byte, data, optional []byte) ([]byte, error) {
	if len(data) > maxESP3Data || len(optional) > 255 {
		return nil, errors.New("ESP3 payload too large")
	}
	out := make([]byte, 7+len(data)+len(optional))
	out[0] = esp3Sync
	out[1] = byte(len(data) >> 8)
	out[2] = byte(len(data))
	out[3] = byte(len(optional))
	out[4] = packetType
	out[5] = crc8(out[1:5])
	copy(out[6:], data)
	copy(out[6+len(data):], optional)
	out[len(out)-1] = crc8(out[6 : len(out)-1])
	return out, nil
}

// Parser resynchronizes on 0x55 and drops boot banners and malformed frames.
type Parser struct {
	buf  []byte
	done int // bytes it needs no more
}

// Waiting says whether a packet has begun that is not complete yet, or something that looks like it.
func (p *Parser) Waiting() bool { return len(p.buf) > 0 }

// Skip gives that packet up and reads what stands behind its first byte once more: there may be good ones.
func (p *Parser) Skip() []Packet {
	p.drop(min(1, len(p.buf)))
	return p.Feed(nil)
}

func (p *Parser) drop(n int) { p.buf, p.done = p.buf[n:], p.done+n }

func (p *Parser) Feed(input []byte) []Packet {
	p.buf = append(p.buf, input...) // what is left after the loop is less than one packet
	var out []Packet
	for {
		if len(p.buf) < 6 {
			return out
		}
		if p.buf[0] != esp3Sync {
			i := 1
			for i < len(p.buf) && p.buf[i] != esp3Sync {
				i++
			}
			p.drop(i)
			continue
		}
		dataLen := int(p.buf[1])<<8 | int(p.buf[2])
		optLen := int(p.buf[3])
		total := 7 + dataLen + optLen
		if dataLen > maxESP3Data || crc8(p.buf[1:5]) != p.buf[5] {
			p.drop(1)
			continue
		}
		if len(p.buf) < total {
			return out
		}
		if crc8(p.buf[6:total-1]) != p.buf[total-1] {
			p.drop(1)
			continue
		}
		pkt := Packet{Type: p.buf[4], Data: append([]byte(nil), p.buf[6:6+dataLen]...),
			Optional: append([]byte(nil), p.buf[6+dataLen:total-1]...)}
		out = append(out, pkt)
		p.drop(total)
	}
}

// Radio is the common ERP1 envelope inside a RADIO_ERP1 packet.
type Radio struct {
	RORG     byte
	Payload  []byte
	SenderID uint32
	Status   byte
	Optional []byte
}

// to is the ID it is addressed to, 0 if the gateway did not say.
func (r Radio) to() uint32 {
	if len(r.Optional) < 5 {
		return 0
	}
	return binary.BigEndian.Uint32(r.Optional[1:])
}

// strength is the signal in dBm, 0 if the gateway did not say.
func (r Radio) strength() int {
	if len(r.Optional) < 6 || r.Optional[5] == 0xff {
		return 0
	}
	return -min(int(r.Optional[5]), 128)
}

func (p Packet) Radio() (Radio, error) {
	if p.Type != packetRadioERP1 {
		return Radio{}, errors.New("not a RADIO_ERP1 packet")
	}
	if len(p.Data) < 6 {
		return Radio{}, errors.New("short ERP1 data")
	}
	n := len(p.Data)
	return Radio{RORG: p.Data[0], Payload: append([]byte(nil), p.Data[1:n-5]...),
		SenderID: uint32(p.Data[n-5])<<24 | uint32(p.Data[n-4])<<16 | uint32(p.Data[n-3])<<8 | uint32(p.Data[n-2]),
		Status:   p.Data[n-1], Optional: p.Optional}, nil
}

func RadioPacket(rorg byte, payload []byte, sender uint32, status byte, optional []byte) ([]byte, error) {
	data := make([]byte, 0, 1+len(payload)+5)
	data = append(data, rorg)
	data = append(data, payload...)
	data = append(data, byte(sender>>24), byte(sender>>16), byte(sender>>8), byte(sender), status)
	return EncodePacket(packetRadioERP1, data, optional)
}
