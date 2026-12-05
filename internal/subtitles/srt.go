package subtitles

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Cue is one SRT entry.
type Cue struct {
	Start, End time.Duration
	Text       string
}

// ErrNotSubtitle means the bytes aren't a usable SRT file.
var ErrNotSubtitle = errors.New("the file isn't a subtitle StayArrwhile can read (no SRT cues)")

// ToUTF8 returns b as UTF-8 without a byte-order mark. Bytes that aren't
// valid UTF-8 are read as Windows-1252, the usual encoding of older
// western-European subtitles.
func ToUTF8(b []byte) []byte {
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	switch {
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}), bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		return utf16ToUTF8(b)
	case utf8.Valid(b):
		return b
	}
	out, err := charmap.Windows1252.NewDecoder().Bytes(b)
	if err != nil {
		return b
	}
	return out
}

func utf16ToUTF8(b []byte) []byte {
	le := b[0] == 0xFF
	b = b[2:]
	var sb strings.Builder
	for i := 0; i+1 < len(b); i += 2 {
		var u uint16
		if le {
			u = uint16(b[i]) | uint16(b[i+1])<<8
		} else {
			u = uint16(b[i])<<8 | uint16(b[i+1])
		}
		if u >= 0xD800 && u < 0xDC00 && i+3 < len(b) {
			var lo uint16
			if le {
				lo = uint16(b[i+2]) | uint16(b[i+3])<<8
			} else {
				lo = uint16(b[i+2])<<8 | uint16(b[i+3])
			}
			sb.WriteRune((rune(u)-0xD800)<<10 + (rune(lo) - 0xDC00) + 0x10000)
			i += 2
			continue
		}
		sb.WriteRune(rune(u))
	}
	return []byte(sb.String())
}

// ParseSRT reads SRT cues. It is forgiving: blank-line variations, missing
// counters, "." instead of "," and CRLF are all fine.
func ParseSRT(b []byte) ([]Cue, error) {
	text := strings.ReplaceAll(string(ToUTF8(b)), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	var cues []Cue
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.Contains(line, "-->") {
			continue
		}
		parts := strings.SplitN(line, "-->", 2)
		start, err1 := parseStamp(parts[0])
		end, err2 := parseStamp(strings.Fields(parts[1] + " ")[0])
		if err1 != nil || err2 != nil {
			continue
		}
		var body []string
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
			i++
			body = append(body, strings.TrimRight(lines[i], " \t"))
		}
		cues = append(cues, Cue{Start: start, End: end, Text: strings.Join(body, "\n")})
	}
	if len(cues) == 0 {
		return nil, ErrNotSubtitle
	}
	return cues, nil
}

func parseStamp(s string) (time.Duration, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ".", ","))
	hms, ms, _ := strings.Cut(s, ",")
	parts := strings.Split(hms, ":")
	if len(parts) != 3 {
		return 0, fmt.Errorf("bad timestamp %q", s)
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || v < 0 {
			return 0, fmt.Errorf("bad timestamp %q", s)
		}
		n[i] = v
	}
	msv := 0
	if ms != "" {
		for len(ms) < 3 {
			ms += "0"
		}
		v, err := strconv.Atoi(ms[:3])
		if err != nil {
			return 0, fmt.Errorf("bad timestamp %q", s)
		}
		msv = v
	}
	return time.Duration(n[0])*time.Hour + time.Duration(n[1])*time.Minute + time.Duration(n[2])*time.Second +
		time.Duration(msv)*time.Millisecond, nil
}

func stamp(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3_600_000, ms/60_000%60, ms/1000%60, ms%1000)
}

// FormatSRT writes cues as a UTF-8 SRT file.
func FormatSRT(cues []Cue) []byte {
	var b bytes.Buffer
	for i, c := range cues {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, stamp(c.Start), stamp(c.End), c.Text)
	}
	return b.Bytes()
}

// MedianOffset is how far the cues moved from before to after (positive:
// later), the median over cues matched by position. alass keeps the cues
// in order, so position matches them.
func MedianOffset(before, after []Cue) time.Duration {
	n := min(len(before), len(after))
	if n == 0 {
		return 0
	}
	d := make([]time.Duration, n)
	for i := 0; i < n; i++ {
		d[i] = after[i].Start - before[i].Start
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	return d[n/2]
}

// Shift moves every cue by d (used by the tests' fake sync tool).
func Shift(cues []Cue, d time.Duration) []Cue {
	out := make([]Cue, len(cues))
	for i, c := range cues {
		out[i] = Cue{Start: c.Start + d, End: c.End + d, Text: c.Text}
	}
	return out
}
