package subtitles

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// The pipeline harness (field notes item 129, the audit's R5 verdicts): a
// fake provider and sync tool, real jobs, films on disk in a temp folder.

type fakeProv struct {
	mu        sync.Mutex
	cands     map[string][]Candidate // by title
	searches  map[string]int
	downloads []string
	searchErr error
	dlErr     func(c Candidate) error
}

func (p *fakeProv) Name() string { return "opensubtitles" }

func (p *fakeProv) Search(_ context.Context, q Query) ([]Candidate, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.searches[q.Title]++
	if p.searchErr != nil {
		return nil, p.searchErr
	}
	return append([]Candidate(nil), p.cands[q.Title]...), nil
}

func (p *fakeProv) Download(_ context.Context, c Candidate) ([]byte, Quota, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dlErr != nil {
		if err := p.dlErr(c); err != nil {
			return nil, Quota{Remaining: -1}, err
		}
	}
	p.downloads = append(p.downloads, c.ID)
	return []byte("1\n00:00:02,000 --> 00:00:04,000\nHello " + c.ID + "\n\n"), Quota{Total: 1000, Remaining: 1000 - len(p.downloads)}, nil
}

func (p *fakeProv) Check(context.Context) (Quota, error) {
	return Quota{Total: 1000, Remaining: 1000}, nil
}

func (p *fakeProv) nSearches(title string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.searches[title]
}

func (p *fakeProv) nDownloads() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.downloads)
}

// fakeSync copies the subtitle as "synced", moved by shift; gate holds a
// sync until closed and entered says a sync has started.
type fakeSync struct {
	mu      sync.Mutex
	calls   int
	gate    chan struct{}
	entered chan struct{}
	shift   time.Duration
}

func (s *fakeSync) Version(context.Context) (string, error) { return "alass 2.0.0", nil }

func (s *fakeSync) Sync(ctx context.Context, _, in, out string) error {
	s.mu.Lock()
	s.calls++
	gate, entered, shift := s.gate, s.entered, s.shift
	s.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	b, err := os.ReadFile(in) //nolint:gosec // the test's own file
	if err != nil {
		return err
	}
	if shift != 0 {
		cues, err := ParseSRT(b)
		if err != nil {
			return err
		}
		for i := range cues {
			cues[i].Start += shift
			cues[i].End += shift
		}
		b = FormatSRT(cues)
	}
	return os.WriteFile(out, b, 0o600)
}

func (s *fakeSync) nCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

type world struct {
	d     *db.DB
	clk   *clock.Fake
	s     *Service
	prov  *fakeProv
	sync  *fakeSync
	q     *jobs.Queue
	media string

	mu         sync.Mutex
	recycled   []string
	refused    []string
	recycleErr error
	profileID  int64
	nextTMDB   int64
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := events.New(clk.Now)
	w := &world{d: d, clk: clk, prov: &fakeProv{cands: map[string][]Candidate{}, searches: map[string]int{}}, sync: &fakeSync{},
		media: t.TempDir(), nextTMDB: 900000}
	s := &Service{DB: d, Secrets: sec, Settings: settings.New(d, clk), Clock: clk, Bus: bus, Log: log, Syncer: w.sync, WorkDir: t.TempDir()}
	bin := t.TempDir()
	s.Recycle = func(_ context.Context, _, path string) (string, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.recycleErr != nil {
			return "", w.recycleErr
		}
		w.recycled = append(w.recycled, path)
		to := filepath.Join(bin, fmt.Sprintf("%d-%s", len(w.recycled), filepath.Base(path)))
		return to, os.Rename(path, to)
	}
	s.Refused = func(_ context.Context, r FileRef, _, detail string) bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.refused = append(w.refused, r.Label()+" | "+detail)
		return true
	}
	if err := s.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	old, had := Factories["opensubtitles"]
	Factories["opensubtitles"] = func(*Service, ProviderConfig) Provider { return w.prov }
	t.Cleanup(func() {
		if had {
			Factories["opensubtitles"] = old
		} else {
			delete(Factories, "opensubtitles")
		}
	})
	if _, err := s.SaveProvider(ctx, "opensubtitles", ProviderInput{Enabled: true, Username: "u", APIKey: "key-1234", Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	res, err := d.SQL.Exec(`INSERT INTO quality_profiles (name, cutoff, items_json, created_at, updated_at) VALUES ('Any', 1, '[]', 1, 1)`)
	if err != nil {
		t.Fatal(err)
	}
	w.profileID, _ = res.LastInsertId()
	q := jobs.New(d, bus, clk, log, map[string]int{"subtitles": 2, "subsync": 1})
	q.Idle = 20 * time.Millisecond
	s.Jobs = q
	s.Register(q)
	qctx, cancel := context.WithCancel(context.Background())
	if err := q.Start(qctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); q.Wait() })
	w.s, w.q = s, q
	return w
}

// addFilm puts "<title> (2020)/<title> (2020) [WEBDL-1080p].mkv" on disk and
// in the library, with n English candidates at the provider.
func (w *world) addFilm(t *testing.T, title string, n int) FileRef {
	t.Helper()
	ctx := context.Background()
	folder := filepath.Join(w.media, title+" (2020)")
	video := filepath.Join(folder, title+" (2020) [WEBDL-1080p].mkv")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(video, bytes.Repeat([]byte{1}, 200*1024), 0o644); err != nil { //nolint:gosec // a test video
		t.Fatal(err)
	}
	w.nextTMDB++
	res, err := w.d.SQL.Exec(`INSERT INTO films (tmdb_id, title, sort_title, clean_title, profile_id, path, added_at, year)
		VALUES (?, ?, ?, ?, ?, ?, 1, 2020)`, w.nextTMDB, title, strings.ToLower(title), strings.ToLower(title), w.profileID, filepath.ToSlash(folder))
	if err != nil {
		t.Fatal(err)
	}
	filmID, _ := res.LastInsertId()
	res, err = w.d.SQL.Exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added, scene_name) VALUES ('film', ?, ?, ?, 3, 1, ?)`,
		filmID, filepath.ToSlash(video), 200*1024, title+".2020.1080p.WEB-DL.DDP5.1.H.264-HARBOUR")
	if err != nil {
		t.Fatal(err)
	}
	mfID, _ := res.LastInsertId()
	if _, err := w.d.SQL.Exec(`UPDATE films SET file_id = ? WHERE id = ?`, mfID, filmID); err != nil {
		t.Fatal(err)
	}
	w.prov.mu.Lock()
	for i := 1; i <= n; i++ {
		w.prov.cands[title] = append(w.prov.cands[title], Candidate{Provider: "opensubtitles", ID: fmt.Sprintf("%s-c%d", title, i), Lang: "en",
			Release: fmt.Sprintf("%s.2020.1080p.WEB-DL.H.264-OTHER%d", title, i)})
	}
	w.prov.mu.Unlock()
	r, err := w.s.Ref(ctx, mfID)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// runMissing runs the scheduled missing-subtitle job to its end.
func (w *world) runMissing(t *testing.T) jobs.View {
	t.Helper()
	ctx := context.Background()
	v, _, err := w.q.Enqueue(ctx, JobMissing, map[string]any{"run": time.Now().UnixNano()}, jobs.EnqueueOptions{Trigger: jobs.TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		got, err := w.q.Get(ctx, v.ID)
		if err == nil && (got.Status == "done" || got.Status == "failed") {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the missing-subtitle job didn't finish")
	return jobs.View{}
}

// result is the last search recorded for r's English subtitle.
func (w *world) result(t *testing.T, r FileRef) dbgen.SubtitleSearch {
	t.Helper()
	x, _ := w.d.Q.GetSubtitleSearch(context.Background(), dbgen.GetSubtitleSearchParams{MediaFileID: r.MediaFileID, Lang: "en", Forced: 0})
	return x
}

// TestTheHarnessDownloadsASubtitle: one film, one candidate, a run.
func TestTheHarnessDownloadsASubtitle(t *testing.T) {
	w := newWorld(t)
	r := w.addFilm(t, "Alpha", 1)
	job := w.runMissing(t)
	if w.prov.nDownloads() != 1 || w.sync.nCalls() != 1 {
		t.Fatalf("%q: downloads %d, syncs %d", job.Message, w.prov.nDownloads(), w.sync.nCalls())
	}
	if _, err := os.Stat(strings.TrimSuffix(r.Path, ".mkv") + ".en.srt"); err != nil {
		t.Fatal(err)
	}
}
