package testfakes

import (
	"bytes"
	"encoding/binary"
)

// Synthetic audio for tests and the dev fakes (phase 8): small, valid
// files with real headers and tags, made in memory. Nothing here comes
// from a real recording.

// AudioTag is one tag (key as a Vorbis comment, e.g. "TITLE").
type AudioTag struct{ Key, Value string }

// FLACSpec describes a synthetic FLAC file.
type FLACSpec struct {
	SampleRate    int // Hz (default 44100)
	BitsPerSample int // 16 or 24 (default 16)
	Channels      int // default 2
	DurationMs    int64
	Tags          []AudioTag
	// PadBytes adds a PADDING block (a larger file, still silent).
	PadBytes int
}

// FLAC returns a valid FLAC stream: STREAMINFO, a Vorbis comment block
// and silent frames (CONSTANT subframes), which ffprobe and decoders read.
func FLAC(s FLACSpec) []byte {
	if s.SampleRate == 0 {
		s.SampleRate = 44100
	}
	if s.BitsPerSample == 0 {
		s.BitsPerSample = 16
	}
	if s.Channels == 0 {
		s.Channels = 2
	}
	total := int64(s.SampleRate) * s.DurationMs / 1000
	const block = 4096
	var b bytes.Buffer
	b.WriteString("fLaC")
	// STREAMINFO.
	si := make([]byte, 34)
	binary.BigEndian.PutUint16(si[0:], block)
	binary.BigEndian.PutUint16(si[2:], block)
	x := uint64(s.SampleRate)<<44 | uint64(s.Channels-1)<<41 | uint64(s.BitsPerSample-1)<<36 | uint64(total)&0xFFFFFFFFF
	binary.BigEndian.PutUint64(si[10:], x)
	writeBlockHeader(&b, false, 0, len(si))
	b.Write(si)
	// VORBIS_COMMENT.
	var vc bytes.Buffer
	vendor := "StayArrwhile test fixture"
	_ = binary.Write(&vc, binary.LittleEndian, uint32(len(vendor)))
	vc.WriteString(vendor)
	_ = binary.Write(&vc, binary.LittleEndian, uint32(len(s.Tags)))
	for _, t := range s.Tags {
		kv := t.Key + "=" + t.Value
		_ = binary.Write(&vc, binary.LittleEndian, uint32(len(kv)))
		vc.WriteString(kv)
	}
	writeBlockHeader(&b, s.PadBytes == 0, 4, vc.Len())
	b.Write(vc.Bytes())
	if s.PadBytes > 0 {
		writeBlockHeader(&b, true, 1, s.PadBytes)
		b.Write(make([]byte, s.PadBytes))
	}
	// Frames.
	bytesPerSample := (s.BitsPerSample + 7) / 8
	for frame, done := int64(0), int64(0); done < total; frame++ {
		n := min(int64(block), total-done)
		var f bytes.Buffer
		f.Write([]byte{0xFF, 0xF8})
		// Block size: 0111 = 16-bit (n-1) after the header; sample rate
		// 0000 = from STREAMINFO.
		f.WriteByte(0x70)
		// Channel assignment (independent), sample size from STREAMINFO.
		f.WriteByte(byte(s.Channels-1) << 4)
		f.Write(utf8Number(uint64(frame)))
		f.Write([]byte{byte((n - 1) >> 8), byte(n - 1)})
		f.WriteByte(crc8(f.Bytes()))
		for c := 0; c < s.Channels; c++ {
			f.WriteByte(0x00) // CONSTANT subframe
			f.Write(make([]byte, bytesPerSample))
		}
		crc := crc16(f.Bytes())
		f.Write([]byte{byte(crc >> 8), byte(crc)})
		b.Write(f.Bytes())
		done += n
	}
	return b.Bytes()
}

func writeBlockHeader(b *bytes.Buffer, last bool, kind byte, size int) {
	h := kind
	if last {
		h |= 0x80
	}
	b.Write([]byte{h, byte(size >> 16), byte(size >> 8), byte(size)})
}

// utf8Number encodes a frame number the way FLAC does (UTF-8-like).
func utf8Number(v uint64) []byte {
	switch {
	case v < 0x80:
		return []byte{byte(v)}
	case v < 0x800:
		return []byte{0xC0 | byte(v>>6), 0x80 | byte(v&0x3F)}
	case v < 0x10000:
		return []byte{0xE0 | byte(v>>12), 0x80 | byte((v>>6)&0x3F), 0x80 | byte(v&0x3F)}
	default:
		return []byte{0xF0 | byte(v>>18), 0x80 | byte((v>>12)&0x3F), 0x80 | byte((v>>6)&0x3F), 0x80 | byte(v&0x3F)}
	}
}

func crc8(b []byte) byte {
	var c byte
	for _, x := range b {
		c ^= x
		for i := 0; i < 8; i++ {
			if c&0x80 != 0 {
				c = c<<1 ^ 0x07
			} else {
				c <<= 1
			}
		}
	}
	return c
}

func crc16(b []byte) uint16 {
	var c uint16
	for _, x := range b {
		c ^= uint16(x) << 8
		for i := 0; i < 8; i++ {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x8005
			} else {
				c <<= 1
			}
		}
	}
	return c
}

// MP3Spec describes a synthetic constant-bit-rate MP3.
type MP3Spec struct {
	Kbps       int // 320, 256, 192 or 128 (default 320)
	DurationMs int64
	Tags       []AudioTag // ID3v2.4 frames: TIT2, TPE1, TALB, TRCK, TPOS, TDRC
}

// MP3 returns an ID3v2.4 tag followed by silent MPEG-1 Layer III frames
// at 44.1 kHz (zero side information decodes as silence).
func MP3(s MP3Spec) []byte {
	if s.Kbps == 0 {
		s.Kbps = 320
	}
	idx := map[int]byte{128: 9, 160: 10, 192: 11, 224: 12, 256: 13, 320: 14}[s.Kbps]
	var tag bytes.Buffer
	for _, t := range s.Tags {
		data := append([]byte{3}, []byte(t.Value)...) // UTF-8
		tag.WriteString(t.Key)
		tag.Write(syncsafeBytes(len(data)))
		tag.Write([]byte{0, 0})
		tag.Write(data)
	}
	var b bytes.Buffer
	b.WriteString("ID3")
	b.Write([]byte{4, 0, 0})
	b.Write(syncsafeBytes(tag.Len()))
	b.Write(tag.Bytes())
	frames := s.DurationMs * 44100 / 1152 / 1000
	size := 144 * s.Kbps * 1000 / 44100
	for i := int64(0); i < frames; i++ {
		frame := make([]byte, size)
		frame[0], frame[1], frame[2], frame[3] = 0xFF, 0xFB, idx<<4, 0x00
		b.Write(frame)
	}
	return b.Bytes()
}

func syncsafeBytes(n int) []byte {
	return []byte{byte(n>>21) & 0x7F, byte(n>>14) & 0x7F, byte(n>>7) & 0x7F, byte(n) & 0x7F}
}
