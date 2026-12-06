package cardigann

import "testing"

// Size cells ParseSize misread (grab audit F4). A misread size is tiny, so
// no size rule (a custom format, the quality's limits, the free-space
// floor) saw the release: "3 files (21.4 GB)" was 3 bytes, "1080p 21.4 GB"
// 1080 PB. The size is the first number with a unit; one letter alone
// counts only when nothing has a longer one.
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

// Counts as sites write them (grab audit F4): seeders "3.0" were 30 and
// "1.2k" were 12.
func TestParseIntReadsCounts(t *testing.T) {
	for in, want := range map[string]int{
		"1.2k": 1200, "1.5K": 1500, "12 / 3": 12, "↑ 45": 45, "-": 0, "1 234": 1234, "3.0": 3,
		"1,234": 1234, " 12 ": 12, "1.234": 1234, "1 234": 1234, "": 0, "9120010": 9120010, "0042": 42,
	} {
		if got := ParseInt(in); got != want {
			t.Errorf("ParseInt(%q) = %d, want %d", in, got, want)
		}
	}
}
