package jvc

import (
	"bytes"
	"encoding/hex"
	"testing"
)

// Made by bridge/jvcproto.py's build_frame, with bytes that need escaping in every field.
var vectors = []struct {
	src, dst, grp, cmd, seq byte
	payload                 string
	ack                     bool
	frame                   string
}{
	{0x1f, 0x7d, 0x7d, 0x94, 0x7c, "007c7eff7c007c7c7c7d", false, "7e0b011f7d5d7d5d947d5c0001000a007d5c7d5eff7d5c007d5c7d5c7d5c7d5da7967c"},
	{0x7d, 0xfa, 0x7c, 0x7e, 0xb3, "7c7effffff007eff7e7d5c7cff7e7e7c7d", false, "7e0b017d5dfa7d5c7d5eb3000100117d5c7d5effffff007d5eff7d5e7d5d5c7d5cff7d5e7d5e7d5c7d5d85237c"},
	{0x7d, 0xe5, 0x7d, 0x7e, 0x7e, "7c007c9e7ec57c7eff007d7d0000", false, "7e0b017d5de57d5d7d5e7d5e0001000e7d5c007d5c9e7d5ec57d5c7d5eff007d5d7d5d0000350e7c"},
	{0xcc, 0x35, 0x7c, 0x7c, 0x6a, "7d7d7d7cff7e7c00ff7d0000", true, "7e0b01cc357d5c7d5c6a0101000c7d5d7d5d7d5d7d5cff7d5e7d5c00ff7d5d00003d1c7c"},
	{0xf9, 0xf5, 0x7c, 0x7c, 0x7e, "7cffff7e7cff7d7e007c", false, "7e0b01f9f57d5c7d5c7d5e0001000a7d5cffff7d5e7d5cff7d5d7d5e007d5c02257c"},
	{0x7d, 0x7d, 0x7c, 0x7e, 0x7c, "ff7d7dff982eff7d7da8ff7dcd7d7e7c007d007e7d7d", false, "7e0b017d5d7d5d7d5c7d5e7d5c00010016ff7d5d7d5dff982eff7d5d7d5da8ff7d5dcd7d5d7d5e7d5c007d5d007d5e7d5d7d5db2537c"},
	{0x7d, 0x7c, 0x7d, 0x7d, 0x7d, "00007c00cd2b7d7cffeefff27d7c07ff007d7e7eff7e7d1f00", false, "7e0b017d5d7d5c7d5d7d5d7d5d0001001900007d5c00cd2b7d5d7d5cffeefff27d5d7d5c07ff007d5d7d5e7d5eff7d5e7d5d1f001b2e7c"},
	{0x7d, 0x7d, 0x7d, 0x30, 0x7d, "ff7e7c7d7e7cff7c7e6600ff7eff0000007e25007d7c4f", false, "7e0b017d5d7d5d7d5d307d5d00010017ff7d5e7d5c7d5d7d5e7d5cff7d5c7d5e6600ff7d5eff0000007d5e25007d5d7d5c4f1a817c"},
	{0x7e, 0x7d, 0x7e, 0x3e, 0x7e, "7dff7e7d7e2f7cff0000ffff7c7c7e7c7e0000fffd7c7c007e08", false, "7e0b017d5e7d5d7d5e3e7d5e0001001a7d5dff7d5e7d5d7d5e2f7d5cff0000ffff7d5c7d5c7d5e7d5c7d5e0000fffd7d5c7d5c007d5e0884537c"},
	{0x61, 0x7d, 0x36, 0xfd, 0x7d, "ff7c7c7e7d7eff7eff7e7c7c7c", false, "7e0b01617d5d36fd7d5d0001000dff7d5c7d5c7d5e7d5d7d5eff7d5eff7d5e7d5c7d5c7d5cb2ab7c"},
	{0x7e, 0x17, 0x7d, 0x89, 0x7e, "65007c7c24007c2bffff", false, "7e0b017d5e177d5d897d5e0001000a65007d5c7d5c24007d5c2bffff2b0e7c"},
	{0x49, 0x15, 0x7e, 0x7d, 0x7d, "7d7e7e7c0000ff7d7c7c", false, "7e0b0149157d5e7d5d7d5d0001000a7d5d7d5e7d5e7d5c0000ff7d5d7d5c7d5c70677c"},
	{0x7d, 0xeb, 0x7c, 0x7e, 0x7d, "7e7d917cdbff087c7c447c001909007c7c2f217e7e78", true, "7e0b017d5deb7d5c7d5e7d5d010100167d5e7d5d917d5cdbff087d5c7d5c447d5c001909007d5c7d5c2f217d5e7d5e7837257c"},
	{0x7e, 0x7d, 0x7e, 0x92, 0xee, "7eff7c7c", false, "7e0b017d5e7d5d7d5e92ee000100047d5eff7d5c7d5cd71a7c"},
	{0xc9, 0x7e, 0x7e, 0x7e, 0x7c, "7e007e7c7e7d7c7d7eff7c7d007c7cfb009a00007c7c7e7c64067e7c", false, "7e0b01c97d5e7d5e7d5e7d5c0001001c7d5e007d5e7d5c7d5e7d5d7d5c7d5d7d5eff7d5c7d5d007d5c7d5cfb009a00007d5c7d5c7d5e7d5c64067d5e7d5cfe407c"},
	{0x7e, 0x7c, 0x7d, 0xf1, 0x7e, "7d007d000eff687c00", true, "7e0b017d5e7d5c7d5df17d5e010100097d5d007d5d000eff687d5c00d4e97c"},
	{0x7e, 0x7d, 0x7e, 0x7f, 0xcc, "007eff7c557cffff00007d7d7dff7e7eff7c00d3007e00", false, "7e0b017d5e7d5d7d5e7fcc00010017007d5eff7d5c557d5cffff00007d5d7d5d7d5dff7d5e7d5eff7d5c00d3007d5e00a39c7c"},
	{0x37, 0x7c, 0x7d, 0x7c, 0x7d, "7d00ff7c00007c7dff", false, "7e0b01377d5c7d5d7d5c7d5d000100097d5d00ff7d5c00007d5c7d5dff8c927c"},
	{0x7d, 0x7e, 0x74, 0x7e, 0x7e, "df7c7e007d7c007e00ff7cd27c7dff7c", false, "7e0b017d5d7d5e747d5e7d5e00010010df7d5c7d5e007d5d7d5c007d5e00ff7d5cd27d5c7d5dff7d5c25dc7c"},
	{0x7c, 0x7d, 0x72, 0x7c, 0x4a, "7e7d7d7d007e", true, "7e0b017d5c7d5d727d5c4a010100067d5e7d5d7d5d7d5d007d5eef7d5e7c"},
	{0x48, 0x7c, 0x5e, 0x7e, 0x7c, "", false, "7e0b01487d5c5e7d5e7d5c0001000042907c"},
	{0x6a, 0x7e, 0x7c, 0x19, 0x7e, "7d7c9f7e007c7c7c00ff", false, "7e0b016a7d5e7d5c197d5e0001000a7d5d7d5c9f7d5e007d5c7d5c7d5c00ff8ab17c"},
	{0x7c, 0x7c, 0x7c, 0xf3, 0x7e, "7eba7c7d7c7c7c7e63ff7e7e7e7e", false, "7e0b017d5c7d5c7d5cf37d5e0001000e7d5eba7d5c7d5d7d5c7d5c7d5c7d5e63ff7d5e7d5e7d5e7d5eda7a7c"},
	{0x7e, 0x65, 0x7d, 0x7d, 0x7e, "7d7d049bff7e00ffff007d7c007d7c7e7d00ff7d7d00787e7e7e", false, "7e0b017d5e657d5d7d5d7d5e0001001a7d5d7d5d049bff7d5e00ffff007d5d7d5c007d5d7d5c7d5e7d5d00ff7d5d7d5d00787d5e7d5e7d5e68c47c"},
	{0x7e, 0x7d, 0x7d, 0x7c, 0x7c, "7e007d76337c7c7d7e7e7c7d7cff00857c7d", false, "7e0b017d5e7d5d7d5d7d5c7d5c000100127d5e007d5d76337d5c7d5c7d5d7d5e7d5e7d5c7d5d7d5cff00857d5c7d5d68297c"},
	{0x7e, 0xb6, 0x7c, 0x7d, 0xc8, "7d7c7cff7c7cca4f2e00009100", true, "7e0b017d5eb67d5c7d5dc80101000d7d5d7d5c7d5cff7d5c7d5cca4f2e000091001e9c7c"},
	{0x7d, 0x7c, 0x2e, 0xba, 0x7d, "", true, "7e0b017d5d7d5c2eba7d5d010100006ca67c"},
	{0x7d, 0x15, 0x50, 0x7c, 0x7d, "487cbd7d7eff7c007d7d007c7c52ffff00", false, "7e0b017d5d15507d5c7d5d00010011487d5cbd7d5d7d5eff7d5c007d5d7d5d007d5c7d5c52ffff0089707c"},
	{0x7c, 0x7d, 0x7e, 0x7d, 0x7e, "7c137cffff9c7e00c7007d7c00007d007c7e7e007c7ca07cc17c", false, "7e0b017d5c7d5d7d5e7d5d7d5e0001001a7d5c137d5cffff9c7d5e00c7007d5d7d5c00007d5d007d5c7d5e7d5e007d5c7d5ca07d5cc17d5c73d57c"},
	{0x7d, 0x7e, 0x7d, 0x7c, 0x7e, "7e007e7dff7e7c7d", false, "7e0b017d5d7d5e7d5d7d5c7d5e000100087d5e007d5e7d5dff7d5e7d5c7d5d5fbd7c"},
	{0xdd, 0x7c, 0x43, 0x7c, 0x7c, "7ec97e7e7e7c7dff7e7ea0007d7e", true, "7e0b01dd7d5c437d5c7d5c0101000e7d5ec97d5e7d5e7d5e7d5c7d5dff7d5e7d5ea0007d5d7d5e7d5c347c"},
	{0x7e, 0x7e, 0x7c, 0xb3, 0x7d, "7cff00ff7dff7d7c7c007c", true, "7e0b017d5e7d5e7d5cb37d5d0101000b7d5cff00ff7d5dff7d5d7d5c7d5c007d5c6d827c"},
	{0x7c, 0x0c, 0x7d, 0x7c, 0x7c, "", false, "7e0b017d5c0c7d5d7d5c7d5c0001000087e27c"},
	{0x7d, 0x7d, 0x7d, 0x7d, 0x7e, "7d7dffff7c9918f400df7c7d7c7d7cab867edf7e7c", false, "7e0b017d5d7d5d7d5d7d5d7d5e000100157d5d7d5dffff7d5c9918f400df7d5c7d5d7d5c7d5d7d5cab867d5edf7d5e7d5cde777c"},
	{0x7c, 0x7d, 0x7c, 0x7c, 0x7d, "007cdfff7dffff7d7c7c7e48", false, "7e0b017d5c7d5d7d5c7d5c7d5d0001000c007d5cdfff7d5dffff7d5d7d5c7d5c7d5e48506f7c"},
	{0x7e, 0x7c, 0xb2, 0x30, 0x5e, "217c7d7c7c2c007d327e7e7e7e7e187e7e00007ef0ff6eff7d7c", false, "7e0b017d5e7d5cb2305e0001001a217d5c7d5d7d5c7d5c2c007d5d327d5e7d5e7d5e7d5e7d5e187d5e7d5e00007d5ef0ff6eff7d5d7d5c5ee17c"},
	{0x7e, 0x7d, 0x7d, 0x7e, 0x7d, "ff7e6d007c00357e00ca007e7e000000ff7eff007d00ff7d00ff", false, "7e0b017d5e7d5d7d5d7d5e7d5d0001001aff7d5e6d007d5c00357d5e00ca007d5e7d5e000000ff7d5eff007d5d00ff7d5d00ff5cb17c"},
	{0x7d, 0x7c, 0x7d, 0xc6, 0x7c, "847d7d7d7e00", false, "7e0b017d5d7d5c7d5dc67d5c00010006847d5d7d5d7d5d7d5e0090f47c"},
	{0x7e, 0x33, 0x68, 0x7e, 0xaf, "dfff007dff7c007d755c007e8500007e007cff5d7c007cff7d", false, "7e0b017d5e33687d5eaf00010019dfff007d5dff7d5c007d5d755c007d5e8500007d5e007d5cff5d7d5c007d5cff7d5d34a57c"},
	{0x7d, 0x7d, 0x7d, 0x7d, 0x7e, "6b003eb67e007c7c00ff7c7eff00", false, "7e0b017d5d7d5d7d5d7d5d7d5e0001000e6b003eb67d5e007d5c7d5c00ff7d5c7d5eff0008c87c"},
}

func h(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func TestFramesMatchPython(t *testing.T) {
	var d Deframer
	var stream []byte
	for i, v := range vectors {
		got := Build(v.src, v.dst, v.grp, v.cmd, v.seq, h(v.payload), v.ack)
		if !bytes.Equal(got, h(v.frame)) {
			t.Fatalf("vector %d: built % x, want %s", i, got, v.frame)
		}
		stream = append(append(stream, 0x00, 0x42), got...) // noise between frames
	}
	// Fed in awkward pieces, every frame comes back as it was.
	var frames []Frame
	for i := 0; i < len(stream); i += 7 {
		frames = append(frames, d.Feed(stream[i:min(i+7, len(stream))])...)
	}
	if len(frames) != len(vectors) {
		t.Fatalf("%d frames back, want %d", len(frames), len(vectors))
	}
	for i, f := range frames {
		v := vectors[i]
		if f.Src != v.src || f.Dst != v.dst || f.Grp != v.grp || f.Cmd != v.cmd || f.Seq != v.seq ||
			f.Ack != v.ack || !bytes.Equal(f.Payload, h(v.payload)) {
			t.Fatalf("frame %d: %v", i, f)
		}
	}
}

func TestProtocolExample(t *testing.T) {
	// Vol+ with seq 09, from PROTOCOL.md.
	if got := Build(Phone, Radio, 0x11, 0x05, 0x09, []byte{KeyVolUp}, false); !bytes.Equal(got, h("7e0b01a45011050900010001088"+"0ce7c")) {
		t.Fatalf("% x", got)
	}
}

func TestBadCRCIsDropped(t *testing.T) {
	f := Build(Radio, Phone, 0x12, 0x04, 1, []byte{5}, false)
	f[len(f)-2] ^= 1
	var d Deframer
	if got := d.Feed(f); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestEQLayouts(t *testing.T) {
	pairs := []byte{0x01}
	for i := range 13 {
		pairs = append(pairs, byte(i), 9)
	}
	for _, p := range [][]byte{pairs, bytes.Repeat([]byte{1, 9}, 13), append([]byte{1}, bytes.Repeat([]byte{9}, 13)...)} {
		e, err := ParseEQ(p)
		if err != nil {
			t.Fatal(err)
		}
		e.SetDB(2, -2)
		if e.DB(2) != -2 || e.DB(0) != 0 || len(e.Payload()) != len(p) {
			t.Fatalf("% x", e.Payload())
		}
	}
	if _, err := ParseEQ(make([]byte, 5)); err == nil {
		t.Fatal("a wrong length was taken")
	}
}

func TestText(t *testing.T) {
	if s := ASCIIField([]byte("\x08RADIO 1 "), 1); s != "RADIO 1" {
		t.Fatal(s)
	}
	if s := TrackText(append(make([]byte, 18), "Song é\x00junk"...)); s != "Song é" {
		t.Fatal(s)
	}
}
