package subtitles

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// Field notes item 129, R5-1: a failure that had nothing to do with the
// subtitle (here the work folder can't be made; on the owner's share, a
// folder StayArrwhile can't write) made the search download every other
// candidate too, a quota download and a sync each, and again on every
// 6-hourly run. Placing failures now stop at the first candidate and are
// tried again a day later.
func TestAPlacingFailureDoesntUseUpTheQuota(t *testing.T) {
	w := newWorld(t)
	r := w.addFilm(t, "Northlight", 6)
	blocker := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.s.WorkDir = filepath.Join(blocker, "work") // can't be made
	w.runMissing(t)
	if n := w.prov.nDownloads(); n != 1 {
		t.Fatalf("the first run downloaded %d candidates, want 1", n)
	}
	if res := w.result(t, r); res.Result != ResultCantPlace {
		t.Fatalf("result %q (%s)", res.Result, res.Detail)
	}
	for i := 0; i < 2; i++ {
		w.clk.Set(w.clk.Now().Add(6 * time.Hour))
		w.runMissing(t)
	}
	if n := w.prov.nDownloads(); n != 1 {
		t.Fatalf("two more runs within the day downloaded again: %d in all", n)
	}
	w.clk.Set(w.clk.Now().Add(13 * time.Hour)) // a day after the first try
	w.runMissing(t)
	if n := w.prov.nDownloads(); n != 2 {
		t.Fatalf("a day later: %d downloads in all, want 2", n)
	}
}

// Field notes item 129, R5-7: two subtitle jobs on one file at once (an
// import's search and a manual one, say) both downloaded and synced the
// same subtitle, and one copy recycled the other. The second now waits,
// then finds the subtitle the first placed.
func TestTwoJobsOnOneFileDownloadOnce(t *testing.T) {
	w := newWorld(t)
	r := w.addFilm(t, "Alpha", 1)
	w.sync.gate, w.sync.entered = make(chan struct{}), make(chan struct{}, 1)
	waiting := make(chan struct{}, 1)
	w.s.fileWaits = func(int64) { waiting <- struct{}{} }
	done := make(chan error, 2)
	go func() { _, err := w.s.process(context.Background(), r, processOpts{reason: "import"}); done <- err }()
	<-w.sync.entered // the first is syncing
	go func() {
		_, err := w.s.process(context.Background(), r, processOpts{reason: "manual", upgrade: true})
		done <- err
	}()
	<-waiting // the second is waiting for it
	close(w.sync.gate)
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if n := w.prov.nDownloads(); n != 1 {
		t.Fatalf("one file, one subtitle: %d downloads, %d syncs", n, w.sync.nCalls())
	}
}

// Field notes item 129, R5-2: a refused download (item 68's "Invalid
// domain" on the download only) was recorded as an ordinary failure and
// rested the whole provider, so every run stopped at that title and the
// films after it were never searched. It's that title's refusal now: the
// provider keeps going, and the two-strikes stop applies to the title.
func TestARefusedDownloadIsThatTitlesOnly(t *testing.T) {
	w := newWorld(t)
	w.addFilm(t, "Alpha", 1)
	b := w.addFilm(t, "Bravo", 1)
	w.addFilm(t, "Charlie", 1)
	w.prov.dlErr = func(cd Candidate) error {
		if strings.HasPrefix(cd.ID, "Bravo") {
			return &AuthError{Message: "OpenSubtitles refused the download (Invalid domain) on the download at api.opensubtitles.com", Call: "download"}
		}
		return nil
	}
	w.runMissing(t)
	if w.prov.nSearches("Charlie") == 0 {
		t.Fatal("Charlie, after Bravo, wasn't searched: Bravo's refused download rested the provider")
	}
	if res := w.result(t, b); res.Result != ResultRefused {
		t.Fatalf("Bravo: %q (%s)", res.Result, res.Detail)
	}
	if p, _ := w.d.Q.GetSubtitleProvider(context.Background(), "opensubtitles"); p.Status == "login" {
		t.Fatal("one title's refused download set the provider to signed-out")
	}
	w.clk.Set(w.clk.Now().Add(6 * time.Hour))
	w.runMissing(t)
	if res := w.result(t, b); res.Result != ResultStopped || len(w.refused) != 1 {
		t.Fatalf("refused twice: Bravo %q, autopilot told %v", res.Result, w.refused)
	}
}

// Field notes item 129, R5-4: an account-wide sign-in refusal (a changed
// password) was treated as each title's refusal: titles were stopped one
// by one, the card blamed the API key's allowed domains, and they stayed
// stopped after the password was fixed. A sign-in refusal now rests the
// provider and leaves every title on the schedule.
func TestASignInRefusalStopsNoTitle(t *testing.T) {
	w := newWorld(t)
	a := w.addFilm(t, "Alpha", 1)
	b := w.addFilm(t, "Bravo", 1)
	w.prov.searchErr = &AuthError{Message: "OpenSubtitles refused the username or password (invalid username/password) on the sign-in at api.opensubtitles.com",
		Call: "sign-in"}
	for i := 0; i < 4; i++ {
		w.runMissing(t)
		w.clk.Set(w.clk.Now().Add(6 * time.Hour))
	}
	if ra, rb := w.result(t, a), w.result(t, b); ra.Result == ResultStopped || rb.Result == ResultStopped || len(w.refused) > 0 {
		t.Fatalf("a sign-in refusal stopped titles: Alpha %q, Bravo %q, autopilot told %v", ra.Result, rb.Result, w.refused)
	}
	// The owner fixes the password: both come in.
	w.prov.searchErr = nil
	if _, err := w.s.SaveProvider(context.Background(), "opensubtitles", ProviderInput{Enabled: true, Username: "u", Password: "pw2"}); err != nil {
		t.Fatal(err)
	}
	w.runMissing(t)
	if n := w.prov.nDownloads(); n != 2 {
		t.Fatalf("after the password was fixed: %d downloads, want 2", n)
	}
}

// Field notes item 129, R5-3: an upgrade check that found nothing better
// wrote nothing, so the next check was spaced from the subtitle's download
// and every 6-hourly run searched again, using up the run's 100 searches.
// It's spaced from the last check now: once a day.
func TestAnUpgradeCheckIsOnceADay(t *testing.T) {
	w := newWorld(t)
	r := w.addFilm(t, "Alpha", 1)
	w.runMissing(t)
	if w.prov.nDownloads() != 1 {
		t.Fatalf("downloads = %d", w.prov.nDownloads())
	}
	w.clk.Set(w.clk.Now().Add(25 * time.Hour))
	before := w.prov.nSearches("Alpha")
	for i := 0; i < 4; i++ {
		w.runMissing(t)
		w.clk.Set(w.clk.Now().Add(6 * time.Hour))
	}
	if n := w.prov.nSearches("Alpha") - before; n != 1 {
		t.Fatalf("%d upgrade searches in 18 hours; want 1", n)
	}
	// The subtitle goes: it's wanted again at once, whatever the last
	// upgrade check said.
	if err := os.Remove(strings.TrimSuffix(r.Path, ".mkv") + ".en.srt"); err != nil {
		t.Fatal(err)
	}
	w.runMissing(t)
	if w.prov.nDownloads() != 2 {
		t.Fatalf("a missing subtitle waited for the upgrade check's day: downloads = %d", w.prov.nDownloads())
	}
}

// Field notes item 129, R5-5: a film removed with its files kept left its
// unsynced subtitle counted in System health ("choose in Needs you") while
// Needs you couldn't list it, so the warning never cleared. Both count the
// same subtitles now.
func TestAnUnsyncedSubtitleOfARemovedFilmRaisesNoWarning(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	r := w.addFilm(t, "Alpha", 0)
	if _, err := w.d.Q.UpsertSubtitleFile(ctx, dbgen.UpsertSubtitleFileParams{MediaFileID: r.MediaFileID, Lang: "en", Source: "download",
		Path: filepath.ToSlash(strings.TrimSuffix(r.Path, ".mkv") + ".en.srt"), StreamIndex: -1, Codec: "srt", Sync: "failed", Problem: "no audio", Now: 1}); err != nil {
		t.Fatal(err)
	}
	warning := func() string {
		for _, h := range w.s.Health(ctx) {
			if h.ID == "subtitles-problems" {
				return h.State
			}
		}
		return ""
	}
	if ps, _ := w.s.Problems(ctx, 20); warning() == "" || len(ps) != 1 {
		t.Fatalf("before: health %q, Needs you %d", warning(), len(ps))
	}
	// Removed, files kept: the film row goes, the file's row stays.
	if _, err := w.d.SQL.Exec(`DELETE FROM films WHERE id = ?`, r.FilmID); err != nil {
		t.Fatal(err)
	}
	if ps, _ := w.s.Problems(ctx, 20); warning() != "" || len(ps) != 0 {
		t.Fatalf("after: health %q, Needs you %d", warning(), len(ps))
	}
}

// Field notes item 129, R5-6: an upgrade imported while the old release's
// subtitle was syncing got that subtitle beside it: a stray sidecar named
// for the old video (recorded as the new file's when SQLite gave the new
// row the old id), or, when the new id was different, every candidate
// downloaded in turn. The video is checked again before anything is put in
// place, and nothing is.
func TestAVideoReplacedDuringTheSyncGetsNoOldSubtitle(t *testing.T) {
	for _, sameID := range []bool{true, false} {
		t.Run(map[bool]string{true: "the new file has the old id", false: "a new id"}[sameID], func(t *testing.T) {
			w := newWorld(t)
			ctx := context.Background()
			r := w.addFilm(t, "Alpha", 3)
			if !sameID {
				w.addFilm(t, "Bravo", 0) // holds the highest id, so the new row gets another
			}
			w.sync.gate, w.sync.entered = make(chan struct{}), make(chan struct{}, 1)
			done := make(chan error, 1)
			go func() { _, err := w.s.process(ctx, r, processOpts{reason: "import"}); done <- err }()
			<-w.sync.entered
			// What the importer does for an upgrade: the new video in, the
			// old one to the bin, the old row out and the new one in.
			folder := filepath.Dir(r.Path)
			bPath := filepath.Join(folder, "Alpha (2020) [Bluray-1080p].mkv")
			if err := os.WriteFile(bPath, bytes.Repeat([]byte{2}, 200*1024), 0o644); err != nil { //nolint:gosec // a test video
				t.Fatal(err)
			}
			if err := os.Rename(r.Path, filepath.Join(t.TempDir(), filepath.Base(r.Path))); err != nil {
				t.Fatal(err)
			}
			if _, err := w.d.SQL.Exec(`DELETE FROM media_files WHERE id = ?`, r.MediaFileID); err != nil {
				t.Fatal(err)
			}
			res, err := w.d.SQL.Exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added, scene_name) VALUES ('film', ?, ?, 1, 1, 0, ?)`,
				r.FilmID, filepath.ToSlash(bPath), "Alpha.2020.1080p.BluRay.x264-HARBOUR")
			if err != nil {
				t.Fatal(err)
			}
			bid, _ := res.LastInsertId()
			if (bid == r.MediaFileID) != sameID {
				t.Fatalf("the new row's id %d, the old %d: the case isn't set up", bid, r.MediaFileID)
			}
			if _, err := w.d.SQL.Exec(`UPDATE films SET file_id = ? WHERE id = ?`, bid, r.FilmID); err != nil {
				t.Fatal(err)
			}
			w.prov.mu.Lock()
			w.prov.cands["Alpha"] = append(w.prov.cands["Alpha"], Candidate{Provider: "opensubtitles", ID: "Alpha-b1", Lang: "en", Release: "Alpha.2020.1080p.BluRay.x264-HARBOUR"})
			w.prov.mu.Unlock()
			close(w.sync.gate)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(strings.TrimSuffix(r.Path, ".mkv") + ".en.srt"); err == nil {
				t.Fatal("the old release's subtitle was put beside the new video")
			}
			if n := w.prov.nDownloads(); n != 1 {
				t.Fatalf("%d downloads for the replaced video; want the one already made", n)
			}
			if rows, _ := w.d.Q.ListSubtitleFiles(ctx, bid); len(rows) != 0 {
				t.Fatalf("the new file has the old one's subtitle recorded: %+v", rows)
			}
			// The new file's own search gives it its own.
			rb, err := w.s.Ref(ctx, bid)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.s.process(ctx, rb, processOpts{reason: "import"}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(strings.TrimSuffix(bPath, ".mkv") + ".en.srt"); err != nil {
				t.Fatalf("the new video's own subtitle: %v", err)
			}
		})
	}
}

// Field notes item 129, R5-8: while OpenSubtitles rested after a refused
// sign-in, the manual search said no provider was set up and a pick said it
// was turned off. Both say it's resting, until when, as a sign-in refusal.
func TestARestingProviderSaysSoToAManualSearch(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	r := w.addFilm(t, "Alpha", 1)
	w.s.noteResult(ctx, "opensubtitles", Quota{}, &AuthError{Message: "OpenSubtitles refused the username or password (x) on the sign-in at host", Call: "sign-in"})
	_, _, err1 := w.s.Candidates(ctx, r.MediaFileID, "en", false)
	_, err2 := w.s.DownloadCandidate(ctx, r.MediaFileID, Candidate{Provider: "opensubtitles", ID: "Alpha-c1", Lang: "en"})
	for i, err := range []error{err1, err2} {
		if err == nil || !errors.Is(err, ErrAuth) || !strings.Contains(err.Error(), "OpenSubtitles.com is resting after a refused sign-in until 11:00") {
			t.Errorf("%s: %v", []string{"search", "pick"}[i], err)
		}
	}
	if w.prov.nSearches("Alpha") != 0 || w.prov.nDownloads() != 0 {
		t.Fatal("a resting provider was asked")
	}
}
