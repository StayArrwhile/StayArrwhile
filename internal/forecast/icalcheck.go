package forecast

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	icalName     = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	icalDateTime = regexp.MustCompile(`^\d{8}T\d{6}Z$`)
	icalDate     = regexp.MustCompile(`^\d{8}$`)
)

// ValidateICal checks a calendar against the parts of RFC 5545 a feed
// must get right, and returns every problem found (none means valid):
// CRLF line endings, lines of at most 75 octets with folding, content
// lines of the form NAME[;PARAM=…]:VALUE, a VCALENDAR with VERSION:2.0
// and PRODID, properly nested components, VEVENTs with a unique UID,
// DTSTAMP and DTSTART, well-formed dates, DTEND after DTSTART, and TEXT
// values with commas, semicolons and newlines escaped.
func ValidateICal(data []byte) []string {
	var probs []string
	add := func(f string, a ...any) { probs = append(probs, fmt.Sprintf(f, a...)) }
	if !bytes.HasSuffix(data, []byte("\r\n")) {
		add("the calendar doesn't end with CRLF")
	}
	raw := strings.Split(strings.TrimSuffix(string(data), "\r\n"), "\r\n")
	var lines []string
	for i, l := range raw {
		if strings.Contains(l, "\n") || strings.Contains(l, "\r") {
			add("line %d has a bare LF or CR", i+1)
		}
		if len(l) > 75 {
			add("line %d is %d octets (max 75)", i+1, len(l))
		}
		if strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t") {
			if len(lines) == 0 {
				add("line %d continues nothing", i+1)
				continue
			}
			lines[len(lines)-1] += l[1:]
			continue
		}
		lines = append(lines, l)
	}
	var stack []string
	type event struct{ props map[string][]string }
	var cur *event
	calProps := map[string]int{}
	uids := map[string]bool{}
	events := 0
	for i, l := range lines {
		name, value, ok := strings.Cut(l, ":")
		if !ok {
			add("content line %d has no colon: %q", i+1, l)
			continue
		}
		params := ""
		if n, p, has := strings.Cut(name, ";"); has {
			name, params = n, p
		}
		if !icalName.MatchString(name) {
			add("content line %d has a bad name %q", i+1, name)
		}
		switch name {
		case "BEGIN":
			if len(stack) == 0 && value != "VCALENDAR" {
				add("the first component is %s, not VCALENDAR", value)
			}
			if value == "VEVENT" {
				if len(stack) != 1 || stack[0] != "VCALENDAR" {
					add("VEVENT at line %d isn't inside VCALENDAR", i+1)
				}
				cur = &event{props: map[string][]string{}}
				events++
			}
			stack = append(stack, value)
			continue
		case "END":
			if len(stack) == 0 || stack[len(stack)-1] != value {
				add("END:%s at line %d doesn't close %v", value, i+1, stack)
				continue
			}
			stack = stack[:len(stack)-1]
			if value == "VEVENT" && cur != nil {
				probs = append(probs, checkEvent(cur.props, uids)...)
				cur = nil
			}
			continue
		}
		full := value
		if params != "" {
			full = params + "|" + value
		}
		if cur != nil {
			cur.props[name] = append(cur.props[name], full)
		} else if len(stack) == 1 {
			calProps[name]++
		}
		switch name {
		case "SUMMARY", "DESCRIPTION", "LOCATION", "X-WR-CALNAME":
			if bad := unescaped(value); bad != "" {
				add("%s at line %d has an unescaped %s", name, i+1, bad)
			}
		}
	}
	if len(stack) != 0 {
		add("unclosed components: %v", stack)
	}
	if calProps["VERSION"] != 1 {
		add("VCALENDAR needs exactly one VERSION")
	}
	if calProps["PRODID"] != 1 {
		add("VCALENDAR needs exactly one PRODID")
	}
	if !bytes.Contains(data, []byte("\r\nVERSION:2.0\r\n")) {
		add("VERSION must be 2.0")
	}
	_ = events
	return probs
}

// unescaped finds a comma, semicolon or newline not escaped in TEXT.
func unescaped(v string) string {
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '\\':
			if i+1 >= len(v) || !strings.ContainsRune(`\;,nN`, rune(v[i+1])) {
				return "backslash"
			}
			i++
		case ',':
			return "comma"
		case ';':
			return "semicolon"
		}
	}
	return ""
}

func parseICalTime(params, v string) (time.Time, bool, error) {
	if strings.Contains(params, "VALUE=DATE") {
		if !icalDate.MatchString(v) {
			return time.Time{}, true, fmt.Errorf("%q isn't a DATE", v)
		}
		t, err := time.Parse("20060102", v)
		return t, true, err
	}
	if !icalDateTime.MatchString(v) {
		return time.Time{}, false, fmt.Errorf("%q isn't a UTC DATE-TIME", v)
	}
	t, err := time.Parse("20060102T150405Z", v)
	return t, false, err
}

func checkEvent(props map[string][]string, uids map[string]bool) []string {
	var probs []string
	one := func(n string) (params, value string, ok bool) {
		v := props[n]
		if len(v) != 1 {
			probs = append(probs, fmt.Sprintf("VEVENT has %d %s (needs exactly 1)", len(v), n))
			return "", "", false
		}
		p, val, has := strings.Cut(v[0], "|")
		if !has {
			return "", v[0], true
		}
		return p, val, true
	}
	if _, uid, ok := one("UID"); ok {
		if uids[uid] {
			probs = append(probs, "UID "+uid+" is used twice")
		}
		uids[uid] = true
	}
	if _, st, ok := one("DTSTAMP"); ok && !icalDateTime.MatchString(st) {
		probs = append(probs, "DTSTAMP "+st+" isn't a UTC DATE-TIME")
	}
	sp, sv, ok := one("DTSTART")
	if !ok {
		return probs
	}
	start, startDate, err := parseICalTime(sp, sv)
	if err != nil {
		probs = append(probs, "DTSTART "+err.Error())
		return probs
	}
	if ends := props["DTEND"]; len(ends) == 1 {
		ep, ev, _ := strings.Cut(ends[0], "|")
		if !strings.Contains(ends[0], "|") {
			ep, ev = "", ends[0]
		}
		end, endDate, err := parseICalTime(ep, ev)
		switch {
		case err != nil:
			probs = append(probs, "DTEND "+err.Error())
		case endDate != startDate:
			probs = append(probs, "DTSTART and DTEND mix DATE and DATE-TIME")
		case !end.After(start):
			probs = append(probs, "DTEND isn't after DTSTART")
		}
	}
	if len(props["SUMMARY"]) != 1 {
		probs = append(probs, "VEVENT needs one SUMMARY")
	}
	return probs
}
