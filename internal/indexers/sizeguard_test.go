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
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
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

// A film or episode whose size couldn't be read at all reads as 0, not a
// few bytes, and the log said nothing of it. It says so now, once per
// indexer, with the site's own words and why: the definition's stand-in,
// words the parser doesn't know, or no size at all.
func TestAnUnreadableSizeIsLoggedOnce(t *testing.T) {
	var logs lockedBuffer
	s := &Service{Log: slog.New(slog.NewTextHandler(&logs, nil))}
	film := []int{2040}
	for _, c := range []struct {
		ix   dbgen.Indexer
		rel  newznab.Release
		says string
	}{
		{dbgen.Indexer{ID: 1, Name: "Lantern"}, newznab.Release{Title: "Northlight.2024.1080p.BluRay.x264-GRP", SizeText: "512 MB", SizeStandIn: true, Categories: film},
			"the definition fills it in"},
		{dbgen.Indexer{ID: 2, Name: "Breakwater"}, newznab.Release{Title: "Northlight.2024.1080p.BluRay.x264-GRP", SizeText: "1.5 Г", Categories: film},
			"couldn't be read"},
		{dbgen.Indexer{ID: 3, Name: "Jetty"}, newznab.Release{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Categories: film},
			"gives no size"},
	} {
		for range 2 {
			rel := c.rel
			s.guardSize(c.ix, &rel, true)
		}
		if n := strings.Count(logs.String(), "indexer="+c.ix.Name+" "); n != 1 {
			t.Errorf("%s: logged %d times, want once:\n%s", c.ix.Name, n, logs.String())
		}
	}
	for _, words := range []string{"the definition fills it in", "couldn't be read", "gives no size", `size_text="512 MB"`, `size_text="1.5 Г"`} {
		if !strings.Contains(logs.String(), words) {
			t.Errorf("the log doesn't say %q:\n%s", words, logs.String())
		}
	}
	// An album's missing size isn't a film's.
	before := logs.String()
	rel := newznab.Release{Title: "The Northern Arc - Glass Weather (2022) [FLAC]", Categories: []int{3040}}
	s.guardSize(dbgen.Indexer{ID: 4, Name: "Quay"}, &rel, false)
	if logs.String() != before {
		t.Errorf("an album's missing size was logged as a film's")
	}
}

// The same torrent from two indexers: the preferred one's copy has no size
// (a stand-in, or a cell that couldn't be read), the other's the real one.
// The copy kept takes the size that was known, rather than being refused
// for an unknown one.
func TestDedupeKeepsAKnownSize(t *testing.T) {
	const hash = "eeee000000000000000000000000000000000031"
	noSize := Found{Indexer: dbgen.Indexer{ID: 1, Name: "Lantern", Priority: 10, Protocol: "torrent"},
		Release: newznab.Release{Title: "Undertow S01E03 1080p WEB H264-NTb", InfoHash: hash, SizeText: "512 MB", SizeStandIn: true, Seeders: 1}}
	sized := Found{Indexer: dbgen.Indexer{ID: 2, Name: "EZTV", Priority: 25, Protocol: "torrent"},
		Release: newznab.Release{Title: "Undertow S01E03 1080p WEB H264-NTb [eztv]", InfoHash: hash, Size: 1471026299, SizeText: "1.37 GB", Seeders: 412}}
	for _, in := range [][]Found{{noSize, sized}, {sized, noSize}} {
		out, dups := dedupe(in)
		if len(out) != 1 || out[0].Indexer.Name != "Lantern" || dups[2] != 1 {
			t.Fatalf("kept %+v, dropped %v: want Lantern's copy (the preferred indexer)", out, dups)
		}
		if r := out[0].Release; r.Size != 1471026299 || r.SizeText != "1.37 GB" || r.SizeStandIn {
			t.Errorf("the copy kept has %d bytes from %q (stand-in %v), want EZTV's 1471026299", r.Size, r.SizeText, r.SizeStandIn)
		}
	}
	// A size misread as a few bytes isn't a size known: it isn't carried.
	misread := sized
	misread.Release.Size, misread.Release.SizeText = 41, "21.4 GB41"
	if out, _ := dedupe([]Found{noSize, misread}); out[0].Release.Size != 0 {
		t.Errorf("a misread %d bytes was carried onto the copy kept", out[0].Release.Size)
	}
}
