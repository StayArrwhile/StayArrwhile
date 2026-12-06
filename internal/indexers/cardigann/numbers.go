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
// no-break, thin or figure space, a tab, or two of them) or an apostrophe,
// as in Swiss "21'400". Not a line break: "12\n700 MB" is two values, a
// count and a size, on two lines of one cell.
const groupSep = `(?:[\t\p{Zs}]{1,2}|['’])`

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
		start, end := pos+loc[2], pos+loc[3]
		if strings.ContainsFunc(s[start:end], isGroupSep) && (glued(s, start) || (end < len(s) && isDigit(s[end]))) {
			// No thousands group: "x265 700 MB", "S01E03 700 MB" and
			// "2024-11-20 700 MB" belong to what they are glued to, and in
			// "3 1536 MB" the group would end inside a longer number (3 153).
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

// glued reports whether the number at s[i:] runs on from a word (x265,
// E03, H.264) or from a date or a version before it (2024-11-20, DDP5.1)
// rather than starting one. After anything else (a space, "/", "(", ":", a
// "-" that starts the cell) it starts a number of its own.
func glued(s string, i int) bool {
	r := []rune(s[:i])
	if len(r) == 0 {
		return false
	}
	p := r[len(r)-1]
	if unicode.IsLetter(p) {
		return true
	}
	if len(r) < 2 {
		return false
	}
	pp := r[len(r)-2]
	return strings.ContainsRune("-./", p) && unicode.IsDigit(pp) || p == '.' && unicode.IsLetter(pp)
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func isGroupSep(r rune) bool {
	return r == '\t' || unicode.Is(unicode.Zs, r) || r == '\'' || r == '’'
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
// grouping thousands, one space at most between groups), "3.0", "1.2k" or
// "2M". The letter counts only as k, K or M straight after the digits and
// standing alone: in "45seeders" or "1337x" every digit is the count's, and
// "5 m" is five.
const intSuffix = `(?:[.,](\d+))?(?:([kKM])(?:\PL|$))?`

var (
	intRe = regexp.MustCompile(`(\d{1,3}(?:(?:\p{Zs}|['’,.])\d{3})+|\d+)` + intSuffix)
	// intPlainRe is the count at the start of what it is given, no groups:
	// for "12 3456", where a group would end inside a longer number.
	intPlainRe = regexp.MustCompile(`^(\d+)` + intSuffix)
)

// ParseInt reads a count as sites write it: "1,234", " 12 ", "1 234",
// "1.2k", "3.0", "12 / 3" (the first), "↑ 45", "45seeders". 0 if there is
// none.
func ParseInt(s string) int {
	s = strings.TrimSpace(s)
	loc := intRe.FindStringSubmatchIndex(s)
	if loc == nil {
		return 0
	}
	if loc[3] < len(s) && isDigit(s[loc[3]]) {
		s = s[loc[2]:]
		loc = intPlainRe.FindStringSubmatchIndex(s)
	}
	m := make([]string, 4)
	for i := range m {
		if loc[2*i] >= 0 {
			m[i] = s[loc[2*i]:loc[2*i+1]]
		}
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
