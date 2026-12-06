package cardigann

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// How sites write sizes and counts. A size is the first number with a unit:
// a cell may hold a file count, a codec, a resolution or a date before it
// ("3 files (21.4 GB)", "x265 700 MB", "1080p 21.4 GB", "2024-11-20 700
// MB"), and run on after it (1337x's "21.4 GB29"). A number with no unit is
// a size in bytes only when it is the whole cell. Anything else is unknown
// (0): a size of a few bytes, read from the wrong number, once slipped past
// every size rule.

// groupSep is what a site groups thousands with: a space of any kind (a
// no-break, thin or figure space, a tab, two spaces) or an apostrophe, as
// in Swiss "21'400".
const groupSep = `(?:[\s\p{Zs}]+|['’])`

// grouped is a number with its thousands grouped so ("21 400,5"); plain is
// digits with dots and commas as the site writes them ("1.234,56",
// "1,234.5", "21.4").
const (
	grouped = `\d{1,3}(?:` + groupSep + `\d{3})+(?:[.,]\d+)?`
	plain   = `\d+(?:[.,]\d+)*`
)

// unitWords are the units a size is written with: GB, GiB, GBytes, Go,
// gigabytes, gigs, ГБ, Гб, байт. One letter alone (1.2G, 512 B) counts only
// when no number in the cell has a longer unit: "4K" and "1080p" are no
// sizes.
const unitWords = `[kmgtp]i?b(?:ytes?)?|[kmgtp]i?o(?:ctets?)?|(?:kilo|mega|giga|tera|peta)(?:bytes?|octets?)|gigs?|megs?|bytes?|octets?|[кмгтп]и?б(?:айт\pL*)?|байт\pL*`

const unit = `[\s\p{Zs}]*(` + unitWords + `|[kmgtbo]|б)?(?:\PL|$)`

var (
	sizeRe = regexp.MustCompile(`(?i)(` + grouped + `|` + plain + `)` + unit)
	// plainRe reads the number at the start of what it is given without
	// grouping: for a number glued to what comes before it.
	plainRe = regexp.MustCompile(`(?i)^(` + plain + `)` + unit)
	// bareRe is a cell that is a number and nothing else: bytes.
	bareRe = regexp.MustCompile(`^(?:\d{1,3}(?:` + groupSep + `\d{3})+|\d{1,3}(?:,\d{3})+|\d{1,3}(?:\.\d{3}){2,}|\d+(?:\.\d+)?)$`)
	// thousandsComma is "1,234": a comma that groups thousands.
	thousandsComma = regexp.MustCompile(`,\d{3}$`)
)

// maxSize is past any real release (1 EiB): a size beyond it is unknown,
// not a number that wraps negative ("1e19").
const maxSize = 1 << 60

// ParseSize reads a size as sites write it: "1.5 GB", "700 MiB", "1,234.5
// MB", "1.234,56 MB", "21 400 MB", "21'400 MB", "21,4 Go", "21.4 ГБ", "21.4
// gigabytes", "1.2G", "512 B", or bytes ("22978125414", "734,003,200",
// "2.2978125414e+10"). KB, MB and GB are binary units, as the sites mean
// them. 0 means it couldn't be read.
func ParseSize(s string) int64 {
	s = strings.TrimSpace(s)
	if bareRe.MatchString(s) {
		t := digitsOnly(s)
		if strings.Count(t, ".") > 1 {
			t = strings.ReplaceAll(t, ".", "")
		}
		v, err := strconv.ParseFloat(strings.ReplaceAll(t, ",", ""), 64)
		return bounded(v, err)
	}
	if strings.ContainsAny(s, "eE") {
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			return bounded(v, err) // "2.2978125414e+10"
		}
	}
	// The largest number with a one-letter unit, when nothing has a longer
	// one: in "4K 1.2G" the size is 1.2 GB.
	var single int64
	// Each number in turn, the next search starting where the number ends:
	// what follows a number with no unit ("265 21.4 GB") is the next one.
	for pos := 0; pos < len(s); {
		loc := sizeRe.FindStringSubmatchIndex(s[pos:])
		if loc == nil {
			break
		}
		start := pos + loc[2]
		if glued(s, start) && strings.ContainsFunc(s[start:pos+loc[3]], isGroupSep) {
			// "x265 700 MB", "S01E03 700 MB", "2024-11-20 700 MB": the number
			// belongs to what it is glued to, and groups no thousands.
			loc = plainRe.FindStringSubmatchIndex(s[start:])
			pos = start
		}
		num, u := s[pos+loc[2]:pos+loc[3]], ""
		if loc[4] >= 0 {
			u = s[pos+loc[4] : pos+loc[5]]
		}
		pos += loc[3]
		switch {
		case u == "":
		case len([]rune(u)) == 1:
			single = max(single, sizeOf(num, u))
		default:
			return sizeOf(num, u)
		}
	}
	return single
}

// glued reports whether the number at s[i:] runs on from a word, a number or
// a date before it rather than starting one.
func glued(s string, i int) bool {
	if i == 0 {
		return false
	}
	r := []rune(s[:i])
	p := r[len(r)-1]
	return unicode.IsLetter(p) || unicode.IsDigit(p) || strings.ContainsRune("-/.,", p)
}

func isGroupSep(r rune) bool {
	return unicode.IsSpace(r) || unicode.Is(unicode.Zs, r) || r == '\'' || r == '’'
}

func sizeOf(num, u string) int64 {
	v, ok := decimal(num)
	if !ok {
		return 0
	}
	u = strings.ToLower(u)
	mult := 1.0
	switch {
	case strings.HasPrefix(u, "k"), strings.HasPrefix(u, "к"):
		mult = 1 << 10
	case strings.HasPrefix(u, "m"), strings.HasPrefix(u, "м"):
		mult = 1 << 20
	case strings.HasPrefix(u, "g"), strings.HasPrefix(u, "г"):
		mult = 1 << 30
	case strings.HasPrefix(u, "t"), strings.HasPrefix(u, "т"):
		mult = 1 << 40
	case strings.HasPrefix(u, "p"), strings.HasPrefix(u, "п"):
		mult = 1 << 50
	}
	return bounded(v*mult, nil)
}

// bounded is a size in bytes, or 0 (unknown) for anything that isn't one.
func bounded(v float64, err error) int64 {
	if err != nil || math.IsNaN(v) || v <= 0 || v >= maxSize {
		return 0
	}
	return int64(math.Round(v))
}

// decimal reads "21.4", "21,4", "1,234.5", "1.234,56", "21 400,5" and
// "1.234.567".
func decimal(num string) (float64, bool) {
	num = digitsOnly(num)
	comma, dot := strings.LastIndex(num, ","), strings.LastIndex(num, ".")
	switch {
	case comma >= 0 && dot >= 0 && comma > dot: // "1.234,56": dots group thousands
		num = strings.Replace(strings.ReplaceAll(num, ".", ""), ",", ".", 1)
	case comma >= 0 && dot >= 0: // "1,234.5"
		num = strings.ReplaceAll(num, ",", "")
	case comma >= 0 && thousandsComma.MatchString(num): // "1,234"
		num = strings.ReplaceAll(num, ",", "")
	case comma >= 0: // "1,5"
		num = strings.ReplaceAll(num, ",", ".")
	case strings.Count(num, ".") > 1: // "1.234.567"
		num = strings.ReplaceAll(num, ".", "")
	}
	v, err := strconv.ParseFloat(num, 64)
	return v, err == nil
}

// digitsOnly drops what groups thousands: spaces of any kind, apostrophes.
func digitsOnly(s string) string {
	return strings.Map(func(r rune) rune {
		if isGroupSep(r) {
			return -1
		}
		return r
	}, s)
}

// intRe is the first count in a cell: "1,234", "1 234", "1.234" (dots
// grouping thousands), "3.0", "1.2k" or "2M". The letter after the number
// counts only as k or M standing alone: in "45seeders" or "1337x" every
// digit is the count's.
var intRe = regexp.MustCompile(`(?i)(\d{1,3}(?:(?:[\s\p{Zs}]|['’,.])\d{3})+|\d+)(?:[.,](\d+))?(?:[\s\p{Zs}]*([km])(?:\PL|$))?`)

// ParseInt reads a count as sites write it: "1,234", " 12 ", "1 234",
// "1.2k", "3.0", "12 / 3" (the first), "↑ 45", "45seeders". 0 if there is
// none.
func ParseInt(s string) int {
	m := intRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	whole := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, m[1])
	v, err := strconv.ParseFloat(whole+"."+m[2]+"0", 64)
	if err != nil {
		return 0
	}
	switch strings.ToLower(m[3]) {
	case "k":
		v *= 1e3
	case "m":
		v *= 1e6
	}
	if v >= 1<<53 {
		return 0
	}
	return int(math.Round(v))
}
