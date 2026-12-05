package audio

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// Native reads FLAC (STREAMINFO + Vorbis comments) and MP3 (ID3v2.3/2.4,
// ID3v1, the first frame header and a Xing/Info frame count) in pure Go.
type Native struct{}

// Read implements Reader.
func (Native) Read(_ context.Context, path string) (Info, error) {
	f, err := os.Open(path) //nolint:gosec // the importer passes files from the download folder
	if err != nil {
		return Info{}, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return Info{}, err
	}
	r := bufio.NewReader(f)
	head, err := r.Peek(10)
	if err != nil {
		return Info{}, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	var tags Tags
	skipped := int64(0)
	if string(head[:3]) == "ID3" {
		n, err := readID3v2(r, &tags)
		if err != nil {
			return Info{}, fmt.Errorf("read %s: %w", filepath.Base(path), err)
		}
		skipped = n
		head, _ = r.Peek(4)
	}
	switch {
	case len(head) >= 4 && string(head[:4]) == "fLaC":
		info, err := readFLAC(r)
		if err != nil {
			return Info{}, fmt.Errorf("read %s: %w", filepath.Base(path), err)
		}
		mergeTags(&info.Tags, tags)
		if info.DurationMs > 0 {
			info.BitRate = (st.Size() - skipped) * 8 * 1000 / info.DurationMs
		}
		return info, nil
	case len(head) >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0, skipped > 0:
		info, err := readMP3(r, st.Size()-skipped)
		if err != nil {
			return Info{}, fmt.Errorf("read %s: %w", filepath.Base(path), err)
		}
		if tags == (Tags{}) {
			readID3v1(f, st.Size(), &tags)
		}
		info.Tags = tags
		return info, nil
	}
	return Info{}, ErrUnsupported
}

func mergeTags(dst *Tags, extra Tags) {
	if dst.Title == "" {
		*dst = extra
	}
}

// --- FLAC ---

func readFLAC(r *bufio.Reader) (Info, error) {
	info := Info{Codec: "flac", Reader: "native"}
	if _, err := r.Discard(4); err != nil {
		return info, err
	}
	for {
		var hdr [4]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return info, fmt.Errorf("FLAC metadata: %w", err)
		}
		last := hdr[0]&0x80 != 0
		kind := hdr[0] & 0x7F
		size := int(hdr[1])<<16 | int(hdr[2])<<8 | int(hdr[3])
		if size > 16<<20 {
			return info, fmt.Errorf("FLAC metadata block too large")
		}
		switch kind {
		case 0: // STREAMINFO
			b := make([]byte, size)
			if _, err := io.ReadFull(r, b); err != nil {
				return info, fmt.Errorf("FLAC STREAMINFO: %w", err)
			}
			if size < 18 {
				return info, fmt.Errorf("FLAC STREAMINFO is %d bytes, too short", size)
			}
			x := binary.BigEndian.Uint64(b[10:18])
			info.SampleRate = int(x >> 44)
			info.Channels = int((x>>41)&0x7) + 1
			info.BitDepth = int((x>>36)&0x1F) + 1
			total := int64(x & 0xFFFFFFFFF)
			if info.SampleRate > 0 {
				info.DurationMs = total * 1000 / int64(info.SampleRate)
			}
		case 4: // VORBIS_COMMENT (little-endian lengths)
			b := make([]byte, size)
			if _, err := io.ReadFull(r, b); err != nil {
				return info, fmt.Errorf("FLAC tags: %w", err)
			}
			parseVorbis(b, &info.Tags)
		default:
			if _, err := r.Discard(size); err != nil {
				return info, err
			}
		}
		if last {
			return info, nil
		}
	}
}

func parseVorbis(b []byte, t *Tags) {
	rd := func(off int) (int, bool) {
		if off+4 > len(b) {
			return 0, false
		}
		return int(binary.LittleEndian.Uint32(b[off:])), true
	}
	n, ok := rd(0)
	if !ok || 4+n > len(b) {
		return
	}
	off := 4 + n
	count, ok := rd(off)
	if !ok {
		return
	}
	off += 4
	for i := 0; i < count && i < 4096; i++ {
		l, ok := rd(off)
		if !ok || off+4+l > len(b) {
			return
		}
		kv := string(b[off+4 : off+4+l])
		off += 4 + l
		if k, v, ok := strings.Cut(kv, "="); ok {
			t.setTag(k, v)
		}
	}
}

// --- ID3 / MP3 ---

func syncsafe(b []byte) int {
	return int(b[0]&0x7F)<<21 | int(b[1]&0x7F)<<14 | int(b[2]&0x7F)<<7 | int(b[3]&0x7F)
}

// readID3v2 reads the tag at the start of r and returns its length.
func readID3v2(r *bufio.Reader, t *Tags) (int64, error) {
	var h [10]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, err
	}
	ver := h[3]
	size := syncsafe(h[6:10])
	if size > 64<<20 {
		return 0, fmt.Errorf("ID3 tag too large")
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, err
	}
	total := int64(10 + size)
	if h[5]&0x10 != 0 { // footer
		_, _ = r.Discard(10)
		total += 10
	}
	off := 0
	if h[5]&0x40 != 0 && len(body) >= 4 { // extended header
		ext := int(binary.BigEndian.Uint32(body[:4]))
		if ver == 4 {
			ext = syncsafe(body[:4])
		} else {
			ext += 4
		}
		off = ext
	}
	for off+10 <= len(body) {
		id := string(body[off : off+4])
		if id[0] == 0 {
			break
		}
		fs := int(binary.BigEndian.Uint32(body[off+4 : off+8]))
		if ver == 4 {
			fs = syncsafe(body[off+4 : off+8])
		}
		off += 10
		if fs < 0 || off+fs > len(body) {
			break
		}
		data := body[off : off+fs]
		off += fs
		switch {
		case id == "TXXX":
			desc, val := splitText(data)
			t.setTag(desc, val)
		case id == "UFID":
			if owner, val, ok := strings.Cut(string(data), "\x00"); ok && strings.Contains(owner, "musicbrainz") && t.MBRecordingID == "" {
				t.MBRecordingID = strings.TrimSpace(val)
			}
		case id[0] == 'T':
			t.setTag(id, decodeText(data))
		}
	}
	return total, nil
}

// decodeText reads an ID3 text frame (encoding byte + text).
func decodeText(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	s := decodeEnc(b[0], b[1:])
	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i] // keep the first of several values
	}
	return s
}

// splitText reads a TXXX frame: description and value.
func splitText(b []byte) (string, string) {
	if len(b) == 0 {
		return "", ""
	}
	s := decodeEnc(b[0], b[1:])
	desc, val, _ := strings.Cut(s, "\x00")
	return desc, strings.Trim(val, "\x00")
}

func decodeEnc(enc byte, b []byte) string {
	switch enc {
	case 1, 2: // UTF-16 with BOM, UTF-16BE
		be := enc == 2
		var u []uint16
		for i := 0; i+1 < len(b); i += 2 {
			if i == 0 && enc == 1 && (b[0] == 0xFF && b[1] == 0xFE || b[0] == 0xFE && b[1] == 0xFF) {
				be = b[0] == 0xFE
				continue
			}
			var c uint16
			if be {
				c = uint16(b[i])<<8 | uint16(b[i+1])
			} else {
				c = uint16(b[i+1])<<8 | uint16(b[i])
			}
			if c == 0 {
				// Separator between description and value (TXXX).
				u = append(u, 0)
				if i+3 < len(b) && enc == 1 && (b[i+2] == 0xFF && b[i+3] == 0xFE || b[i+2] == 0xFE && b[i+3] == 0xFF) {
					be = b[i+2] == 0xFE
					i += 2
				}
				continue
			}
			u = append(u, c)
		}
		return string(utf16.Decode(u))
	case 3:
		return string(b)
	}
	// ISO-8859-1
	rs := make([]rune, len(b))
	for i, c := range b {
		rs[i] = rune(c)
	}
	return string(rs)
}

var (
	mpegBitrates = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0} // MPEG-1 Layer III
	mpegRates    = [4]int{44100, 48000, 32000, 0}
)

// readMP3 reads the first MPEG-1 Layer III frame (and a Xing/Info header
// for VBR files) to tell bit rate, sample rate and duration.
func readMP3(r *bufio.Reader, audioBytes int64) (Info, error) {
	info := Info{Codec: "mp3", Reader: "native", BitDepth: 0}
	// Find the first frame sync within 64 KB.
	for i := 0; i < 64<<10; i++ {
		b, err := r.Peek(4)
		if err != nil {
			return info, fmt.Errorf("no MPEG frame found")
		}
		if b[0] == 0xFF && b[1]&0xE0 == 0xE0 {
			ver := (b[1] >> 3) & 0x3
			layer := (b[1] >> 1) & 0x3
			br := mpegBitrates[b[2]>>4]
			sr := mpegRates[(b[2]>>2)&0x3]
			if ver == 3 && layer == 1 && br > 0 && sr > 0 {
				mode := b[3] >> 6
				info.SampleRate = sr
				info.Channels = map[bool]int{true: 1, false: 2}[mode == 3]
				info.BitRate = int64(br) * 1000
				frame, _ := r.Peek(200)
				sideInfo := 32
				if mode == 3 {
					sideInfo = 17
				}
				if xi := 4 + sideInfo; len(frame) >= xi+12 && (string(frame[xi:xi+4]) == "Xing" || string(frame[xi:xi+4]) == "Info") {
					flags := binary.BigEndian.Uint32(frame[xi+4 : xi+8])
					if flags&1 != 0 {
						frames := int64(binary.BigEndian.Uint32(frame[xi+8 : xi+12]))
						info.DurationMs = frames * 1152 * 1000 / int64(sr)
						if info.DurationMs > 0 {
							info.BitRate = (audioBytes - int64(i)) * 8 * 1000 / info.DurationMs
						}
						return info, nil
					}
				}
				info.DurationMs = (audioBytes - int64(i)) * 8 * 1000 / info.BitRate
				return info, nil
			}
		}
		if _, err := r.Discard(1); err != nil {
			return info, err
		}
	}
	return info, fmt.Errorf("no MPEG frame found")
}

func readID3v1(f *os.File, size int64, t *Tags) {
	if size < 128 {
		return
	}
	b := make([]byte, 128)
	if _, err := f.ReadAt(b, size-128); err != nil || string(b[:3]) != "TAG" {
		return
	}
	trim := func(x []byte) string { return strings.TrimRight(strings.TrimRight(string(x), "\x00"), " ") }
	t.Title, t.Artist, t.Album, t.Date = trim(b[3:33]), trim(b[33:63]), trim(b[63:93]), trim(b[93:97])
	if b[125] == 0 && b[126] != 0 {
		t.Track = int(b[126])
	}
}
