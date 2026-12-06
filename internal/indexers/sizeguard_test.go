package indexers

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A film or episode release that reads under 1 MB was misread (a cell
// that runs on past the unit, a unit the parser doesn't know): a size of a
// few bytes slipped past every size rule. It is unknown (0) instead, which
// the decision engine doesn't let past a size rule, and the log says so
// once for the indexer. A real short episode (7 minutes, 62 MB) keeps its
// size, and so does an album, whatever it weighs.
func TestATinyVideoSizeIsUnknown(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	var logs lockedBuffer
	svc := New(d, sec, clk, events.New(clk.Now), slog.New(slog.NewTextHandler(&logs, nil)))
	fake := testfakes.NewIndexer(true, "k", []testfakes.Release{
		{Title: "Northlight.2024.1080p.BluRay.REMUX.AVC.DTS-HD.MA.7.1-GRP", Size: 41, Age: 30 * time.Hour, Seeders: 29, Category: 2040},
		{Title: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-FLUX", Size: 6 << 30, Age: 30 * time.Hour, Seeders: 40, Category: 2040},
		{Title: "Undertow.S01E03.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 44 << 10, Age: 30 * time.Hour, Seeders: 12, Category: 5040},
		{Title: "Harbour.Pups.S02E05.1080p.WEB.H265-GRP", Size: 62 << 20, Age: 30 * time.Hour, Seeders: 60, Category: 5040},     // 7 minutes
		{Title: "Paper.Planets.S01E01.Short.480p.WEB.x264-GRP", Size: 3 << 20, Age: 30 * time.Hour, Seeders: 9, Category: 5030}, // 2 minutes
		{Title: "The Northern Arc - Northlight (2024) [MP3 320]", Size: 21 << 20, Age: 30 * time.Hour, Seeders: 8, Category: 3010},
	})
	t.Cleanup(fake.Close)
	if _, err := svc.Create(ctx, Input{Name: "Breakwater", Kind: "torznab", URL: fake.URL, APIKey: "k", Enabled: true, EnableRSS: true,
		EnableSearch: true, Categories: []int{2000, 5000, 3000}}); err != nil {
		t.Fatal(err)
	}
	sizes := map[string]int64{}
	for range 2 { // the log says so once over both
		cands, _, err := svc.SearchFilm(ctx, FilmQuery{Title: "Northlight", Year: 2024})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cands {
			sizes[c.Title] = c.Size
		}
	}
	for title, want := range map[string]int64{
		"Northlight.2024.1080p.BluRay.REMUX.AVC.DTS-HD.MA.7.1-GRP": 0,
		"Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-FLUX":           6 << 30,
	} {
		if got, ok := sizes[title]; !ok || got != want {
			t.Errorf("%s: %d bytes (listed %v), want %d", title, got, ok, want)
		}
	}
	if n := strings.Count(logs.String(), "release size couldn't be read"); n != 1 {
		t.Errorf("the log says so %d times over two searches, want once:\n%s", n, logs.String())
	}
	if !strings.Contains(logs.String(), "indexer=Breakwater") || !strings.Contains(logs.String(), "read_as=") {
		t.Errorf("the log doesn't name the indexer and what was read:\n%s", logs.String())
	}

	// RSS reads every kind: there the categories decide.
	feeds, err := svc.RSS(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, f := range feeds {
		for _, c := range f.Candidates {
			got[c.Title] = c.Size
		}
	}
	if got["Northlight.2024.1080p.BluRay.REMUX.AVC.DTS-HD.MA.7.1-GRP"] != 0 || got["Undertow.S01E03.1080p.WEB-DL.DDP5.1.H.264-NTb"] != 0 {
		t.Errorf("RSS kept a film or episode's tiny size: %v", got)
	}
	if got["The Northern Arc - Northlight (2024) [MP3 320]"] != 21<<20 {
		t.Errorf("RSS dropped an album's size: %v", got)
	}
	if got["Harbour.Pups.S02E05.1080p.WEB.H265-GRP"] != 62<<20 || got["Paper.Planets.S01E01.Short.480p.WEB.x264-GRP"] != 3<<20 {
		t.Errorf("RSS dropped a real short episode's size: %v", got)
	}
}

func TestVideoCategories(t *testing.T) {
	for _, c := range []struct {
		cats []int
		want bool
	}{
		{[]int{2040}, true}, {[]int{5040, 5000}, true}, {[]int{2000, 100054}, true},
		{nil, false}, {[]int{3010}, false}, {[]int{2000, 3000}, false}, {[]int{100054}, false}, {[]int{7020}, false},
	} {
		if got := videoCategories(c.cats); got != c.want {
			t.Errorf("videoCategories(%v) = %v, want %v", c.cats, got, c.want)
		}
	}
}
