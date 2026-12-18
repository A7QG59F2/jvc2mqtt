// Package jvc is the JVC Remote protocol's framing and values (PROTOCOL.md). A port of
// bridge/jvcproto.py: pure functions, no I/O.
package jvc

import (
	"bytes"
	"fmt"
	"strings"
)

const (
	Phone = 0xA4
	Radio = 0x50

	Center = 0x0F // fader / balance center; front and right are lower numbers
)

// Keys for 11 05.
const (
	KeyMutePlay = iota + 1
	KeySound
	KeyRight
	KeyLeft
	KeyUp
	KeyDown
	KeyVolDown
	KeyVolUp
)

// Source is one input of the radio (11 01 / 12 01).
type Source struct {
	Hi, Lo byte
	Name   string
}

var Sources = []Source{{0x02, 0x00, "AUX"}, {0x03, 0x01, "AM"}, {0x03, 0x02, "FM"}, {0x06, 0x14, "BT audio"}}

var (
	EQPresets = []string{"FLAT", "DVRN 3", "DVRN 2", "DVRN 1", "HARDROCK", "HIP HOP", "JAZZ", "POP",
		"R&B", "USER", "CLASSICAL"}
	// 13 EQ bands, 00–0c.
	EQBands = []string{"62.5 Hz", "100 Hz", "160 Hz", "250 Hz", "400 Hz", "630 Hz", "1 kHz", "1.6 kHz",
		"2.5 kHz", "4 kHz", "6.3 kHz", "10 kHz", "16 kHz"}
	Loudness  = []string{"Off", "Level 1", "Level 2"}
	BassBoost = []string{"Off", "Level 1", "Level 2", "Level 3", "Level 4", "Level 5"}
)

// CRC16ARC is the frame checksum.
func CRC16ARC(data []byte) uint16 {
	var c uint16
	for _, b := range data {
		c ^= uint16(b)
		for range 8 {
			if c&1 != 0 {
				c = c>>1 ^ 0xA001
			} else {
				c >>= 1
			}
		}
	}
	return c
}

// Build is one frame, escaped, with its flags.
func Build(src, dst, grp, cmd, seq byte, payload []byte, ack bool) []byte {
	a := byte(0)
	if ack {
		a = 1
	}
	body := append([]byte{0x0B, 0x01, src, dst, grp, cmd, seq, a, 0x01, 0x00, byte(len(payload))}, payload...)
	crc := CRC16ARC(body)
	body = append(body, byte(crc>>8), byte(crc))
	out := []byte{0x7E}
	for _, b := range body {
		if b == 0x7C || b == 0x7D || b == 0x7E {
			out = append(out, 0x7D, b^0x20)
		} else {
			out = append(out, b)
		}
	}
	return append(out, 0x7C)
}

// Frame is one frame received.
type Frame struct {
	Src, Dst, Grp, Cmd, Seq byte
	Ack                     bool
	Payload                 []byte
}

func (f Frame) String() string {
	ack := ""
	if f.Ack {
		ack = " ACK"
	}
	return fmt.Sprintf("Frame(%02x>%02x %02x %02x seq=%02x%s [% x])", f.Src, f.Dst, f.Grp, f.Cmd, f.Seq, ack, f.Payload)
}

// Deframer takes raw RFCOMM bytes and gives back whole frames, unescaped, CRC-checked.
type Deframer struct{ buf []byte }

func (d *Deframer) Feed(data []byte) []Frame {
	d.buf = append(d.buf, data...)
	var out []Frame
	for {
		start := bytes.IndexByte(d.buf, 0x7E)
		if start < 0 {
			d.buf = d.buf[:0]
			break
		}
		end := bytes.IndexByte(d.buf[start+1:], 0x7C)
		if end < 0 {
			d.buf = append(d.buf[:0], d.buf[start:]...)
			break
		}
		end += start + 1
		raw := d.buf[start+1 : end]
		body := make([]byte, 0, len(raw))
		for i := 0; i < len(raw); i++ {
			if raw[i] == 0x7D && i+1 < len(raw) {
				body = append(body, raw[i+1]^0x20)
				i++
			} else {
				body = append(body, raw[i])
			}
		}
		d.buf = append(d.buf[:0], d.buf[end+1:]...)
		if len(body) >= 13 && len(body) >= 13+int(body[10]) {
			body = body[:13+int(body[10])]
			if CRC16ARC(body[:len(body)-2]) == uint16(body[len(body)-2])<<8|uint16(body[len(body)-1]) {
				out = append(out, Frame{Src: body[2], Dst: body[3], Grp: body[4], Cmd: body[5], Seq: body[6],
					Ack: body[7] != 0, Payload: append([]byte(nil), body[11:11+int(body[10])]...)})
			}
		}
	}
	return out
}

// FaderBalanceFrom reads a 3d 0b reply [00 f 01 b]: + is front / right.
func FaderBalanceFrom(p []byte) (fader, balance int, ok bool) {
	if len(p) >= 4 && p[0] == 0 && p[2] == 1 {
		return Center - int(p[1]), Center - int(p[3]), true
	}
	return 0, 0, false
}

func FaderBalancePayload(fader, balance int) []byte {
	return []byte{0x00, byte(Center - fader), 0x01, byte(Center - balance)}
}

// EQ is the 3d 04 reply / 3d 05 payload, value = 9 − dB, written back in the layout it was read in.
type EQ struct {
	layout string
	q, raw []byte
}

func ParseEQ(p []byte) (*EQ, error) {
	e := &EQ{q: make([]byte, 13), raw: make([]byte, 13)}
	switch len(p) {
	case 27:
		for i := range 13 {
			if p[1+2*i] != byte(i) {
				return nil, fmt.Errorf("unexpected EQ band numbers % x", p)
			}
			e.q[i], e.raw[i] = p[0], p[2+2*i]
		}
		e.layout = "q_band_pairs"
	case 26:
		for i := range 13 {
			e.q[i], e.raw[i] = p[2*i], p[2*i+1]
		}
		e.layout = "pairs"
	case 14:
		for i := range 13 {
			e.q[i], e.raw[i] = p[0], p[1+i]
		}
		e.layout = "single_q"
	default:
		return nil, fmt.Errorf("unexpected EQ band payload length %d", len(p))
	}
	return e, nil
}

func (e *EQ) DB(i int) int        { return 9 - int(e.raw[i]) }
func (e *EQ) SetDB(i int, db int) { e.raw[i] = byte(9 - db) }

func (e *EQ) Payload() []byte {
	var out []byte
	switch e.layout {
	case "q_band_pairs":
		out = append(out, e.q[0])
		for i := range 13 {
			out = append(out, byte(i), e.raw[i])
		}
	case "pairs":
		for i := range 13 {
			out = append(out, e.q[i], e.raw[i])
		}
	default:
		out = append(append(out, e.q[0]), e.raw...)
	}
	return out
}

// pyText is Python's bytes.split(b"\0")[0].decode(…, "replace").strip(), as far as it matters here.
func pyText(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(b), "\uFFFD"))
}

// ASCIIField is the text from start to the first NUL; bytes above 0x7f become U+FFFD, as in Python.
func ASCIIField(p []byte, start int) string {
	if start > len(p) {
		return ""
	}
	return asciiReplace(p, start)
}

func asciiReplace(p []byte, start int) string {
	b := p[start:]
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	var s strings.Builder
	for _, c := range b {
		if c < 0x80 {
			s.WriteByte(c)
		} else {
			s.WriteRune('\uFFFD')
		}
	}
	return strings.TrimSpace(s.String())
}

// TrackText reads 5b 80 / 81 / 91: an 18-byte header, then text.
func TrackText(p []byte) string {
	if len(p) <= 18 {
		return ""
	}
	return pyText(p[18:])
}
