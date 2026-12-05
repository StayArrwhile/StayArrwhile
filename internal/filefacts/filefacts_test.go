package filefacts

import (
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// TestPace: "a few files a minute" is three when Background work is
// Gentle and thirty when Normal, and a read never starts early or while
// an import runs.
func TestPace(t *testing.T) {
	if got := int(time.Minute / GentleEvery); got != 3 {
		t.Fatalf("gentle reads %d files a minute, want 3", got)
	}
	if got := int(time.Minute / NormalEvery); got != 30 {
		t.Fatalf("normal reads %d files a minute, want 30", got)
	}
	t0 := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		since     time.Duration // since the last read began
		every     time.Duration
		importing bool
		first     bool
		want      bool
	}{
		{name: "the first read of a run", first: true, every: GentleEvery, want: true},
		{name: "gentle, a second after the last", since: time.Second, every: GentleEvery},
		{name: "gentle, a millisecond early", since: GentleEvery - time.Millisecond, every: GentleEvery},
		{name: "gentle, on time", since: GentleEvery, every: GentleEvery, want: true},
		{name: "gentle, late", since: 5 * time.Minute, every: GentleEvery, want: true},
		{name: "normal, early", since: NormalEvery - time.Millisecond, every: NormalEvery},
		{name: "normal, on time", since: NormalEvery, every: NormalEvery, want: true},
		{name: "on time, but an import is running", since: GentleEvery, every: GentleEvery, importing: true},
		{name: "long overdue, but an import is running", since: time.Hour, every: NormalEvery, importing: true},
		{name: "the first read, but an import is running", first: true, every: GentleEvery, importing: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			last := t0
			if c.first {
				last = time.Time{}
			}
			if got := mayRead(t0.Add(c.since), last, c.every, c.importing); got != c.want {
				t.Fatalf("mayRead = %v, want %v", got, c.want)
			}
		})
	}
}

// TestDue: which files "Read file details" reads. Unchanged files are
// skipped; a broken one is tried again when it changes, or after a long
// while, and not for ever.
func TestDue(t *testing.T) {
	now := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	at := func(ago time.Duration) int64 { return now.Add(-ago).UnixMilli() }
	row := func(probedAt, size, mtime int64, problem string, tries int64) dbgen.ListVideoFilesAfterRow {
		return dbgen.ListVideoFilesAfterRow{ProbedAt: probedAt, ProbeSize: size, ProbeMtime: mtime, ProbeError: problem, ProbeTries: tries}
	}
	cases := []struct {
		name        string
		row         dbgen.ListVideoFilesAfterRow
		size, mtime int64
		want        bool
	}{
		{"never read", row(0, 0, 0, "", 0), 100, 5, true},
		{"read, unchanged", row(at(time.Hour), 100, 5, "", 0), 100, 5, false},
		{"read years ago, unchanged", row(at(3*365*24*time.Hour), 100, 5, "", 0), 100, 5, false},
		{"read, then replaced by a bigger file", row(at(time.Hour), 100, 5, "", 0), 200, 5, true},
		{"read, then rewritten at the same size", row(at(time.Hour), 100, 5, "", 0), 100, 9, true},
		{"broken, tried a minute ago", row(at(time.Minute), 100, 5, "Invalid data", 1), 100, 5, false},
		{"broken, tried 29 days ago", row(at(29*24*time.Hour), 100, 5, "Invalid data", 1), 100, 5, false},
		{"broken, tried 30 days ago", row(at(RetryBrokenAfter), 100, 5, "Invalid data", 1), 100, 5, true},
		{"broken, tried twice, the last 31 days ago", row(at(31*24*time.Hour), 100, 5, "Invalid data", 2), 100, 5, true},
		{"broken three times: not again while it is the same file", row(at(365*24*time.Hour), 100, 5, "Invalid data", MaxTries), 100, 5, false},
		{"broken three times, then replaced", row(at(time.Minute), 100, 5, "Invalid data", MaxTries), 300, 7, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := due(c.row, c.size, c.mtime, now); got != c.want {
				t.Fatalf("due = %v, want %v", got, c.want)
			}
		})
	}
}

func TestWords(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 7: "7", 999: "999", 1000: "1,000", 4180: "4,180", 1234567: "1,234,567"} {
		if got := commas(n); got != want {
			t.Errorf("commas(%d) = %q, want %q", n, got, want)
		}
	}
	if got := progressWords(dbgen.CountFileFactsRow{Total: 4180, ReadOk: 120}, 0); got != "Read 120 of 4,180 files" {
		t.Errorf("progress = %q", got)
	}
	if got := progressWords(dbgen.CountFileFactsRow{Total: 4180, ReadOk: 4170, Failed: 6}, 4); got != "Read 4,170 of 4,180 files · 6 couldn't be read · 4 not on disk" {
		t.Errorf("progress = %q", got)
	}
	if got := progressWords(dbgen.CountFileFactsRow{Total: 1, ReadOk: 1}, 0); got != "Read 1 of 1 file" {
		t.Errorf("progress = %q", got)
	}
}
