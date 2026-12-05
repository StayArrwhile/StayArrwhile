package forecast

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFoldingAndEscaping(t *testing.T) {
	var b bytes.Buffer
	long := "DESCRIPTION:" + escapeText(strings.Repeat("Gulls, wind; and «harbour lights» — ", 12)+"\nnext line")
	writeFolded(&b, long)
	out := b.String()
	for i, l := range strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Fatalf("line %d is %d octets", i, len(l))
		}
		if i > 0 && !strings.HasPrefix(l, " ") {
			t.Fatalf("continuation line %d doesn't start with a space", i)
		}
		if !utf8.ValidString(l) {
			t.Fatalf("line %d splits a UTF-8 character", i)
		}
	}
	unfolded := strings.ReplaceAll(strings.TrimSuffix(out, "\r\n"), "\r\n ", "")
	if unfolded != long {
		t.Fatal("unfolding doesn't give the original line back")
	}
	if got := escapeText(`a,b;c\d` + "\n"); got != `a\,b\;c\\d\n` {
		t.Fatalf("escape = %q", got)
	}
}

func TestValidatorCatchesProblems(t *testing.T) {
	good := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//x//y//EN\r\nBEGIN:VEVENT\r\nUID:a@x\r\nDTSTAMP:20261120T105800Z\r\n" +
		"DTSTART:20261120T210000Z\r\nDTEND:20261120T215200Z\r\nSUMMARY:Undertow - 2x05 - Low Water\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	if p := ValidateICal([]byte(good)); len(p) != 0 {
		t.Fatalf("a valid calendar failed: %v", p)
	}
	for name, bad := range map[string]string{
		"bare LF":          strings.ReplaceAll(good, "\r\n", "\n"),
		"long line":        strings.Replace(good, "SUMMARY:Undertow", "SUMMARY:"+strings.Repeat("U", 80), 1),
		"no UID":           strings.Replace(good, "UID:a@x\r\n", "", 1),
		"unescaped comma":  strings.Replace(good, "Low Water", "Low, Water", 1),
		"end before start": strings.Replace(good, "DTEND:20261120T215200Z", "DTEND:20261120T200000Z", 1),
		"bad date":         strings.Replace(good, "DTSTART:20261120T210000Z", "DTSTART:2026-11-20 21:00", 1),
		"unclosed":         strings.Replace(good, "END:VEVENT\r\n", "", 1),
		"no version":       strings.Replace(good, "VERSION:2.0\r\n", "", 1),
	} {
		if p := ValidateICal([]byte(bad)); len(p) == 0 {
			t.Errorf("%s: not caught", name)
		}
	}
}
