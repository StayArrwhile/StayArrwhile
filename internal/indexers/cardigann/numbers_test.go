package cardigann

import "testing"

// Size cells ParseSize misread. A misread size is tiny, so no size rule (a
// custom format, the quality's limits, the free-space floor) saw the
// release: "3 files (21.4 GB)" was 3 bytes, "1080p 21.4 GB" 1080 PB. The
// size is the first number with a unit; one letter alone counts only when
// nothing has a longer one.
func TestParseSizeReadsTheNumberWithAUnit(t *testing.T) {
	const gb = 1 << 30
	for _, c := range []struct {
		in       string
		min, max int64
	}{
		{"3 files (21.4 GB)", 21 * gb, 22 * gb}, // a file count first
		{"2 files, 21.4 GB", 21 * gb, 22 * gb},
		{"21 400 MB", 20 * gb, 22 * gb}, // a space groups thousands
		{"21 400,5 MB", 20 * gb, 22 * gb},
		{"1.234,56 MB", gb, 2 * gb},   // dots group, comma decimal
		{"21.4 ГБ", 21 * gb, 22 * gb}, // Cyrillic units
		{"21.4 Гб", 21 * gb, 22 * gb},
		{"812 Мб", 812 << 20, 813 << 20},
		{"21.4 gigabytes", 21 * gb, 22 * gb},
		{"21.4 Gigs", 21 * gb, 22 * gb},
		{"x265 21.4 GB", 21 * gb, 22 * gb}, // a codec before the size
		{"H.264 21.4 GB", 21 * gb, 22 * gb},
		{"1080p 21.4 GB", 21 * gb, 22 * gb}, // a resolution, not petabytes
		{"4K 21.4 GB", 21 * gb, 22 * gb},
		{"4K 1.2G", gb, 2 * gb},
		{"2024-11-20 21.4 GB", 21 * gb, 22 * gb}, // a date in the same cell
		{"Size: 21.4 GB", 21 * gb, 22 * gb},
		{"~21.4 GB", 21 * gb, 22 * gb},
		{"21.4GB", 21 * gb, 22 * gb},
		{"21.4 GiB (22978125414 bytes)", 21 * gb, 22 * gb},
		{"21,4 Go", 21 * gb, 22 * gb},
		{"21.4 TiB", 21 << 40, 22 << 40},
		{"2.2978125414e+10", 21 * gb, 22 * gb},
		{"1.2G", gb, 2 * gb}, // one letter, alone
	} {
		if got := ParseSize(c.in); got < c.min || got > c.max {
			t.Errorf("ParseSize(%q) = %d bytes, want %d..%d", c.in, got, c.min, c.max)
		}
	}
}

// A number glued to a codec, an episode number or a date isn't the start of
// a thousands group: "x265 700 MB" was read as 265 700 MB (259 GB). And
// thousands grouped by a space the parser didn't know (a thin or figure
// space, a tab, two spaces, an apostrophe) were read as the last group
// alone: "21 400 MB" as 400 MB, a big release read small.
func TestParseSizeGroupsThousandsOnlyWhereTheyAre(t *testing.T) {
	const mb = 1 << 20
	for in, want := range map[string]int64{
		"x265 700 MB": 700 * mb, "H264 700 MB": 700 * mb, "S01E03 700 MB": 700 * mb, "E03 350 MB": 350 * mb,
		"2024-11-20 700 MB": 700 * mb, "5.1 700 MB": 700 * mb, "2 files 700 MB": 700 * mb,
		"21 400 MB": 21400 * mb, "Size: 21 400 MB": 21400 * mb, "(21 400 MB)": 21400 * mb,
		"21 400 MB": 21400 * mb, "21 400 MB": 21400 * mb, "21 400 MB": 21400 * mb, "21 400 MB": 21400 * mb,
		"21'400 MB": 21400 * mb, "21’400 MB": 21400 * mb, "21  400 MB": 21400 * mb, "21\t400 MB": 21400 * mb,
	} {
		if got := ParseSize(in); got != want {
			t.Errorf("ParseSize(%q) = %d MB, want %d MB", in, got/mb, want/mb)
		}
	}
}

// A thousands group can't end inside a longer number: "3 1536 MB" was read
// as 3 153 and a lone 6 (6 MB), a big release read small. A line break
// groups nothing: "12\n700 MB" is a count and a size on two lines.
func TestParseSizeNoGroupEndsInsideANumber(t *testing.T) {
	const mb = 1 << 20
	for in, want := range map[string]int64{
		"3 1536 MB": 1536 * mb, "2 1024 MB": 1024 * mb, "29 1465 MB": 1465 * mb, "5 12345 MB": 12345 * mb,
		"3 1536.5 MB": 1536*mb + mb/2, "12 1400 MB": 1400 * mb, "12 1401MB": 1401 * mb, "3'2024 MB": 2024 * mb,
		"12\n1401 MB": 1401 * mb, "12\n700 MB": 700 * mb, "3\n\n700 MB": 700 * mb, "1 234 567 KB": 1234567 << 10,
	} {
		if got := ParseSize(in); got != want {
			t.Errorf("ParseSize(%q) = %d bytes, want %d", in, got, want)
		}
	}
}

// Only a number glued to a letter (x265, E03, H.264) or inside a date or a
// version (2024-11-20, DDP5.1) is kept from starting a thousands group:
// after "/", "(", ":", "~" or a "-" that starts the cell, "21 400 MB" is
// 20.9 GB.
func TestParseSizeGroupsAfterPunctuation(t *testing.T) {
	const mb = 1 << 20
	for in, want := range map[string]int64{
		"/21 400 MB": 21400 * mb, "3 files/21 400 MB": 21400 * mb, "-21 400 MB": 21400 * mb, "Size:21 400 MB": 21400 * mb,
		"(21 400 MB)": 21400 * mb, "~21 400 MB": 21400 * mb, "≈21 400 MB": 21400 * mb, "Размер:21 400 МБ": 21400 * mb,
		"H.264 700 MB": 700 * mb, "DDP5.1 700 MB": 700 * mb, "AAC2.0 350 MB": 350 * mb,
		"x265 21 400 MB": 21400 * mb, "E03 1 400 MB": 1400 * mb, "2024-11-20 1 400 MB": 1400 * mb,
	} {
		if got := ParseSize(in); got != want {
			t.Errorf("ParseSize(%q) = %d MB, want %d MB", in, got/mb, want/mb)
		}
	}
}

// Bytes as sites write them, and numbers that are no size.
func TestParseSizeBytes(t *testing.T) {
	for in, want := range map[string]int64{
		"734003200": 734003200, "734,003,200": 734003200, "734.003.200": 734003200, "734 003 200": 734003200,
		"22978125414.0": 22978125414, "734003200 B": 734003200, "512 B": 512, "1234567 o": 1234567, "512 байт": 512,
		// Past any real release, or no number at all: unknown, never negative.
		"1e19": 0, "9.3e18": 0, "1e400": 0, "99999999999999999999": 0, "99999999 TB": 0, "-5 GB": 5 << 30,
		"NaN": 0, "Inf": 0, "1.5 Г": 0, "1.2 Gbits": 0,
	} {
		if got := ParseSize(in); got != want {
			t.Errorf("ParseSize(%q) = %d, want %d", in, got, want)
		}
	}
}

// Counts as sites write them: seeders "3.0" were 30 and "1.2k" were 12.
// And a count with a letter straight after it keeps every digit: "45seeders"
// was 4 and "1337x" 133 while the letter's boundary gave a digit back.
func TestParseIntReadsCounts(t *testing.T) {
	for in, want := range map[string]int{
		"1.2k": 1200, "1.5K": 1500, "12 / 3": 12, "↑ 45": 45, "-": 0, "1 234": 1234, "3.0": 3,
		"1,234": 1234, " 12 ": 12, "1.234": 1234, "1 234": 1234, "": 0, "9120010": 9120010, "0042": 42,
		"45seeders": 45, "12x": 12, "3x": 3, "120S": 120, "1337x": 1337, "15↑": 15, "15 x": 15,
		"1,2k": 1200, "2M": 2000000, "1'234": 1234, "99999999999999999999": 0,
		// A group never ends inside a longer number, nor spans a line break;
		// k, K and M count only straight after the digits.
		"12 3456": 12, "5 1234": 5, "12\n345": 12, "12\t345": 12,
		"5 m": 5, "5 M": 5, "5m": 5, "5 min": 5, "12 k": 12, "2 MB": 2,
	} {
		if got := ParseInt(in); got != want {
			t.Errorf("ParseInt(%q) = %d, want %d", in, got, want)
		}
	}
}
