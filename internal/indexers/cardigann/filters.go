package cardigann

import (
	"encoding/json"
	"fmt"
	"html"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Filter is one step of a field's filter chain.
type Filter struct {
	Name string `yaml:"name"`
	Args any    `yaml:"args"`
}

func (f Filter) args() []string {
	switch a := f.Args.(type) {
	case nil:
		return nil
	case []any:
		out := make([]string, len(a))
		for i, x := range a {
			out[i] = toString(x)
		}
		return out
	default:
		return []string{toString(a)}
	}
}

func (f Filter) arg(i int) string {
	a := f.args()
	if i < len(a) {
		return a[i]
	}
	return ""
}

// applyFilters runs a chain; now dates relative filters ("3 hours ago").
func applyFilters(v string, fs []Filter, now time.Time, vars map[string]any) (string, error) {
	for _, f := range fs {
		var err error
		v, err = applyFilter(v, f, now, vars)
		if err != nil {
			return v, fmt.Errorf("filter %s: %w", f.Name, err)
		}
	}
	return v, nil
}

func applyFilter(v string, f Filter, now time.Time, vars map[string]any) (string, error) {
	arg := func(i int) (string, error) {
		a := f.arg(i)
		if vars != nil && strings.Contains(a, "{{") {
			return Render(a, vars)
		}
		return a, nil
	}
	switch strings.ToLower(f.Name) {
	case "querystring":
		name, _ := arg(0)
		u, err := url.Parse(strings.TrimSpace(v))
		if err != nil {
			return "", nil //nolint:nilerr // an unparseable link has no query value
		}
		return u.Query().Get(name), nil
	case "regexp":
		p, _ := arg(0)
		re, err := compileRegex(p)
		if err != nil {
			return v, err
		}
		m, err := re.FindStringMatch(v)
		if err != nil || m == nil {
			return "", err
		}
		if gs := m.Groups(); len(gs) > 1 {
			return gs[1].String(), nil
		}
		return m.String(), nil
	case "re_replace":
		p, _ := arg(0)
		r, err := arg(1)
		if err != nil {
			return v, err
		}
		re, err := compileRegex(p)
		if err != nil {
			return v, err
		}
		return re.Replace(v, r, -1, -1)
	case "replace":
		a, _ := arg(0)
		b, _ := arg(1)
		return strings.ReplaceAll(v, a, b), nil
	case "split":
		sep, _ := arg(0)
		idx, _ := strconv.Atoi(f.arg(1))
		parts := strings.Split(v, sep)
		if idx < 0 {
			idx += len(parts)
		}
		if idx < 0 || idx >= len(parts) {
			return "", nil
		}
		return parts[idx], nil
	case "trim":
		if c := f.arg(0); c != "" {
			return strings.Trim(v, c), nil
		}
		return strings.TrimSpace(v), nil
	case "prepend":
		a, err := arg(0)
		return a + v, err
	case "append":
		a, err := arg(0)
		return v + a, err
	case "tolower":
		return strings.ToLower(v), nil
	case "toupper":
		return strings.ToUpper(v), nil
	case "urldecode":
		d, err := url.QueryUnescape(v)
		if err != nil {
			return v, nil //nolint:nilerr // leave malformed escapes as they are
		}
		return d, nil
	case "urlencode":
		return url.QueryEscape(v), nil
	case "htmldecode":
		return html.UnescapeString(v), nil
	case "htmlencode":
		return html.EscapeString(v), nil
	case "diacritics":
		return removeDiacritics(v), nil
	case "validfilename":
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
				return -1
			}
			return r
		}, v), nil
	case "timeago", "reltime":
		t, ok := parseRelative(v, now)
		if !ok {
			return v, nil
		}
		return t.UTC().Format(time.RFC3339), nil
	case "fuzzytime":
		t, ok := ParseDate(v, now)
		if !ok {
			return v, nil
		}
		return t.UTC().Format(time.RFC3339), nil
	case "dateparse", "timeparse":
		layout := goLayout(f.arg(0))
		s := strings.TrimSpace(v)
		t, err := time.ParseInLocation(layout, s, time.UTC)
		if err != nil {
			// try with a normalised layout (single-digit days and so on)
			if t2, ok := ParseDate(s, now); ok {
				return t2.UTC().Format(time.RFC3339), nil
			}
			return v, fmt.Errorf("%q doesn't match %q", s, f.arg(0))
		}
		return t.UTC().Format(time.RFC3339), nil
	case "jsonjoinarray":
		path, sep := f.arg(0), f.arg(1)
		var data any
		if err := json.Unmarshal([]byte(v), &data); err != nil {
			return "", nil //nolint:nilerr // not JSON: nothing to join
		}
		got := jsonGet(data, path, nil)
		arr, _ := got.([]any)
		parts := make([]string, 0, len(arr))
		for _, x := range arr {
			parts = append(parts, jsonString(x))
		}
		return strings.Join(parts, sep), nil
	case "validate":
		allowed := map[string]bool{}
		for _, a := range strings.Split(f.arg(0), ",") {
			allowed[strings.ToLower(strings.TrimSpace(a))] = true
		}
		var keep []string
		for _, w := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
			if allowed[strings.ToLower(w)] {
				keep = append(keep, w)
			}
		}
		return strings.Join(keep, ","), nil
	case "strdump", "hexdump", "andmatch":
		return v, nil
	}
	return v, fmt.Errorf("unknown filter %q", f.Name)
}

func removeDiacritics(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		return s
	}
	return out
}

// goLayout turns a .NET date format ("yyyy-MM-dd HH:mm") into a Go layout;
// Go layouts (Jackett-era definitions) pass through.
func goLayout(f string) string {
	if strings.Contains(f, "2006") || strings.Contains(f, "Jan") || strings.Contains(f, "15:04") || strings.Contains(f, "01/02") {
		return f
	}
	repl := []struct{ from, to string }{
		{"yyyy", "2006"}, {"yy", "06"}, {"MMMM", "January"}, {"MMM", "Jan"}, {"MM", "01"}, {"M", "1"},
		{"dddd", "Monday"}, {"ddd", "Mon"}, {"dd", "02"}, {"d", "2"}, {"HH", "15"}, {"H", "15"}, {"hh", "03"}, {"h", "3"},
		{"mm", "04"}, {"m", "4"}, {"ss", "05"}, {"s", "5"}, {"tt", "PM"}, {"zzz", "-07:00"}, {"zz", "-07"}, {"fff", "000"},
	}
	var b strings.Builder
	for i := 0; i < len(f); {
		if f[i] == '\'' { // quoted literal
			end := strings.IndexByte(f[i+1:], '\'')
			if end < 0 {
				b.WriteString(f[i+1:])
				break
			}
			b.WriteString(f[i+1 : i+1+end])
			i += end + 2
			continue
		}
		matched := false
		for _, r := range repl {
			if strings.HasPrefix(f[i:], r.from) {
				b.WriteString(r.to)
				i += len(r.from)
				matched = true
				break
			}
		}
		if !matched {
			b.WriteByte(f[i])
			i++
		}
	}
	return b.String()
}

var relRe = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(seconds?|secs?|s|minutes?|mins?|m|hours?|hrs?|h|days?|d|weeks?|wks?|w|months?|mos?|years?|yrs?|y)\b`)

// parseRelative reads "3 hours ago", "1 day, 2 hours", "today 10:20",
// "yesterday" and "now".
func parseRelative(s string, now time.Time) (time.Time, bool) {
	l := strings.ToLower(strings.TrimSpace(s))
	switch {
	case l == "now" || l == "just now":
		return now, true
	case strings.HasPrefix(l, "today"), strings.HasPrefix(l, "yesterday"):
		day := now
		if strings.HasPrefix(l, "yesterday") {
			day = now.AddDate(0, 0, -1)
		}
		base := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, now.Location())
		rest := strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(l, "today"), "yesterday"), " ,at"))
		if rest != "" {
			for _, lay := range []string{"15:04:05", "15:04", "3:04 pm", "3:04pm"} {
				if t, err := time.Parse(lay, rest); err == nil {
					return base.Add(time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute + time.Duration(t.Second())*time.Second), true
				}
			}
		}
		return base, true
	}
	ms := relRe.FindAllStringSubmatch(l, -1)
	if len(ms) == 0 {
		return time.Time{}, false
	}
	t := now
	for _, m := range ms {
		n, _ := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		u := m[2]
		var d time.Duration
		switch {
		case strings.HasPrefix(u, "s"):
			d = time.Second
		case strings.HasPrefix(u, "mo"):
			t = t.AddDate(0, -int(n), 0)
			continue
		case strings.HasPrefix(u, "m"):
			d = time.Minute
		case strings.HasPrefix(u, "h"):
			d = time.Hour
		case strings.HasPrefix(u, "d"):
			d = 24 * time.Hour
		case strings.HasPrefix(u, "w"):
			d = 7 * 24 * time.Hour
		case strings.HasPrefix(u, "y"):
			t = t.AddDate(-int(n), 0, 0)
			continue
		}
		t = t.Add(-time.Duration(n * float64(d)))
	}
	return t, true
}

var dateLayouts = []string{
	time.RFC3339, time.RFC3339Nano, time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700",
	"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02", "2006/01/02 15:04:05", "2006/01/02",
	"02-01-2006 15:04", "02-01-2006", "02/01/2006 15:04", "02/01/2006", "01/02/2006", "2 Jan 2006", "02 Jan 2006",
	"Jan 2, 2006", "January 2, 2006", "2 January 2006", "Jan 2 2006", "02.01.2006 15:04", "02.01.2006", "Jan. 2, 2006",
	"Mon Jan 2 15:04:05 2006", "2006-01-02 15:04:05 -0700", "2006-01-02 15:04:05 MST",
}

// ParseDate reads the date formats indexer sites use, absolute or relative.
func ParseDate(s string, now time.Time) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 100000000 {
		if n > 1e12 {
			return time.UnixMilli(n).UTC(), true
		}
		return time.Unix(n, 0).UTC(), true
	}
	for _, l := range dateLayouts {
		if t, err := time.ParseInLocation(l, s, time.UTC); err == nil {
			return t, true
		}
	}
	return parseRelative(s, now)
}

// sizeRe is a number, any kind of space (a no-break one too), and a unit
// that ends where letters do: a cell may run on into more text, as
// 1337x's does into its seeders ("21.4 GB29"). It once had to end at a
// word boundary, so "21.4 GB29" and "21.4&nbsp;GB" read as 21 bytes.
var sizeRe = regexp.MustCompile(`(?i)([\d.,]+)[\s\p{Zs}]*((?:[kmgtp]i?)?(?:bytes?|octets?|[bo])|[kmgtp])?(?:\PL|$)`)

// ParseSize reads "1.5 GB", "700 MiB", "1,234.5 MB", "1.2G" or bytes.
// Cardigann treats KB/MB/GB as binary units, as the sites mean them.
func ParseSize(s string) int64 {
	s = strings.TrimSpace(s)
	m := sizeRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	num := m[1]
	switch {
	case strings.Count(num, ",") > 0 && strings.Count(num, ".") == 0 && !regexp.MustCompile(`,\d{3}$`).MatchString(num):
		num = strings.ReplaceAll(num, ",", ".") // decimal comma: "1,5 GB"
	default:
		num = strings.ReplaceAll(num, ",", "")
	}
	v, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0
	}
	unit := strings.ToLower(m[2])
	mult := 1.0
	switch {
	case strings.HasPrefix(unit, "k"):
		mult = 1 << 10
	case strings.HasPrefix(unit, "m"):
		mult = 1 << 20
	case strings.HasPrefix(unit, "g"):
		mult = 1 << 30
	case strings.HasPrefix(unit, "t"):
		mult = 1 << 40
	case strings.HasPrefix(unit, "p"):
		mult = 1 << 50
	}
	return int64(math.Round(v * mult))
}

// ParseInt reads "1,234" or " 12 " as a number (0 if none).
func ParseInt(s string) int {
	s = strings.Map(func(r rune) rune {
		if r == ',' || r == ' ' || r == ' ' || r == '.' {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	n, err := strconv.Atoi(s)
	if err != nil {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return int(f)
		}
		re := regexp.MustCompile(`\d+`)
		if d := re.FindString(s); d != "" {
			n, _ = strconv.Atoi(d)
			return n
		}
		return 0
	}
	return n
}
