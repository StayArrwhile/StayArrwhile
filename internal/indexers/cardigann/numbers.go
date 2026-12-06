package cardigann

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// How sites write sizes and counts. A size is the first number with a unit:
// a cell may hold a file count, a codec, a resolution or a date before it
// ("3 files (21.4 GB)", "x265 21.4 GB", "1080p 21.4 GB", "2024-11-20 21.4
// GB"), and run on after it (1337x's "21.4 GB29"). A number with no unit is
// a size in bytes only when it is the whole cell. Anything else is unknown
// (0): a size of a few bytes, read from the wrong number, once slipped past
// every size rule.

// number is digits with thousands grouped by spaces ("21 400,5"), or with
// dots and commas as the site writes them ("1.234,56", "1,234.5").
const number = `(\d{1,3}(?:[ \x{a0}\x{202f}]\d{3})+(?:[.,]\d+)?|\d+(?:[.,]\d+)*)`

// unitWords are the units a size is written with: GB, GiB, GBytes, Go,
// gigabytes, gigs, ГБ, Гб, байт. One letter alone (1.2G) counts only when no
// number in the cell has a longer unit: "4K" and "1080p" are no sizes.
const unitWords = `[kmgtp]i?b(?:ytes?)?|[kmgtp]i?o(?:ctets?)?|(?:kilo|mega|giga|tera|peta)(?:bytes?|octets?)|gigs?|megs?|bytes?|octets?|[кмгтп]и?б(?:айт\pL*)?|байт\pL*`

var (
	sizeRe = regexp.MustCompile(`(?i)` + number + `[\s\p{Zs}]*(` + unitWords + `|[kmgt])?(?:\PL|$)`)
	// bareRe is a cell that is a number and nothing else: bytes.
	bareRe = regexp.MustCompile(`^(\d{1,3}(?:[ \x{a0}\x{202f}]\d{3})+|\d+)$`)
	// thousandsComma is "1,234": a comma that groups thousands.
	thousandsComma = regexp.MustCompile(`,\d{3}$`)
)

// ParseSize reads a size as sites write it: "1.5 GB", "700 MiB", "1,234.5
// MB", "1.234,56 MB", "21 400 MB", "21,4 Go", "21.4 ГБ", "21.4 gigabytes",
// "1.2G", or bytes ("22978125414", "2.2978125414e+10"). KB, MB and GB are
// binary units, as the sites mean them. 0 means it couldn't be read.
func ParseSize(s string) int64 {
	s = strings.TrimSpace(s)
	if bareRe.MatchString(s) {
		v, _ := strconv.ParseFloat(digitsOnly(s), 64)
		return int64(v)
	}
	if strings.ContainsAny(s, "eE") {
		if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 && !math.IsInf(v, 0) {
			return int64(math.Round(v)) // "2.2978125414e+10"
		}
	}
	var single [2]string
	// Each number in turn, the next search starting where the number ends:
	// what follows a number with no unit ("265 21.4 GB") is the next one.
	for pos := 0; pos < len(s); {
		loc := sizeRe.FindStringSubmatchIndex(s[pos:])
		if loc == nil {
			break
		}
		num, unit := s[pos+loc[2]:pos+loc[3]], ""
		if loc[4] >= 0 {
			unit = s[pos+loc[4] : pos+loc[5]]
		}
		pos += loc[3]
		switch {
		case unit == "":
		case len([]rune(unit)) == 1:
			if single[1] == "" {
				single = [2]string{num, unit}
			}
		default:
			return sizeOf(num, unit)
		}
	}
	if single[1] != "" {
		return sizeOf(single[0], single[1])
	}
	return 0
}

func sizeOf(num, unit string) int64 {
	v, ok := decimal(num)
	if !ok {
		return 0
	}
	u := strings.ToLower(unit)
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
	return int64(math.Round(v * mult))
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

// digitsOnly drops the spaces that group thousands.
func digitsOnly(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
}

// intRe is the first count in a cell: "1,234", "1 234", "1.234" (dots
// grouping thousands), "3.0", or "1.2k".
var intRe = regexp.MustCompile(`(?i)(\d{1,3}(?:[ \x{a0}\x{202f},.]\d{3})+|\d+)(?:\.(\d+))?[\s\p{Zs}]*(k)?(?:\PL|$)`)

// ParseInt reads a count as sites write it: "1,234", " 12 ", "1 234",
// "1.2k", "3.0", "12 / 3" (the first), "↑ 45". 0 if there is none.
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
	if m[3] != "" {
		v *= 1000
	}
	return int(math.Round(v))
}
