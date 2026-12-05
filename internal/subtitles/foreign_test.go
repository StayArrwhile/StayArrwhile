package subtitles

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

// forcedOnly sets the harness's profile to forced subtitles only, as the
// owner's carried-over "English" profile is (field notes item 115).
func (w *world) forcedOnly(t *testing.T, mode string) {
	t.Helper()
	ctx := context.Background()
	st, _ := w.s.LoadSettings(ctx)
	p, err := w.s.GetProfile(ctx, st.DefaultProfileID)
	if err != nil {
		t.Fatal(err)
	}
	p.Forced = mode
	if _, err := w.s.UpdateProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
}

// forcedResult is the last search recorded for r's forced English subtitle.
func (w *world) forcedResult(t *testing.T, r FileRef) dbgen.SubtitleSearch {
	t.Helper()
	x, _ := w.d.Q.GetSubtitleSearch(context.Background(), dbgen.GetSubtitleSearchParams{MediaFileID: r.MediaFileID, Lang: "en", Forced: 1})
	return x
}

// Field notes item 115: a forced-only profile searched every film with no
// forced track to find on every run, and counted them all as "still
// wanted" (2,061 of 2,193). A search that finds no forced subtitle at all
// now means none is needed: not counted as wanted, checked once more after
// the upgrade days, and then left.
func TestAFilmWithNothingForcedToFindNeedsNone(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.forcedOnly(t, "only")
	r := w.addFilm(t, "Alpha", 2) // two full subtitles, nothing forced
	job := w.runMissing(t)
	if strings.Contains(job.Message, "still wanted") || !strings.Contains(job.Message, "1 with nothing forced to find") {
		t.Fatalf("first run: %q", job.Message)
	}
	if res := w.forcedResult(t, r); res.Result != ResultNoForced {
		t.Fatalf("first run: %q (%s)", res.Result, res.Detail)
	}
	state, err := w.s.ItemStates(ctx, "film", r.FilmID)
	if err != nil {
		t.Fatal(err)
	}
	if tr := state.Files[0].Tracks[0]; tr.State != "none_needed" || !tr.Forced || !strings.HasPrefix(tr.Detail, "No foreign parts found") {
		t.Fatalf("the film's track: %+v", tr)
	}
	searched := func() int { return w.prov.nSearches("Alpha") }
	// Not searched again by the 6-hourly runs.
	for i := 0; i < 4; i++ {
		w.clk.Set(w.clk.Now().Add(6 * time.Hour))
		if job := w.runMissing(t); strings.Contains(job.Message, "still wanted") {
			t.Fatalf("a later run counts it as wanted: %q", job.Message)
		}
	}
	if searched() != 1 {
		t.Fatalf("searched %d times in a day; want once", searched())
	}
	// Once more after the upgrade days (7), then never.
	w.clk.Set(w.clk.Now().Add(7 * 24 * time.Hour))
	w.runMissing(t)
	if searched() != 2 || w.forcedResult(t, r).Result != ResultNoForcedDone {
		t.Fatalf("after a week: %d searches, %q", searched(), w.forcedResult(t, r).Result)
	}
	w.clk.Set(w.clk.Now().Add(30 * 24 * time.Hour))
	w.runMissing(t)
	if searched() != 2 {
		t.Fatalf("searched again after the second check: %d", searched())
	}
	if w.prov.nDownloads() != 0 {
		t.Fatalf("a forced-only profile downloaded %d full subtitles", w.prov.nDownloads())
	}
}

// A forced subtitle that exists but doesn't match is still wanted: only
// "nothing forced at all" means none is needed.
func TestAForcedSubtitleThatDoesntMatchIsStillWanted(t *testing.T) {
	w := newWorld(t)
	w.forcedOnly(t, "only")
	r := w.addFilm(t, "Alpha", 0)
	w.prov.mu.Lock()
	w.prov.cands["Alpha"] = []Candidate{{Provider: "opensubtitles", ID: "Alpha-f1", Lang: "en", Forced: true, Release: "Something.Else.1999.DVDRip"}}
	w.prov.mu.Unlock()
	job := w.runMissing(t)
	if res := w.forcedResult(t, r); res.Result == ResultNoForced || res.Result == ResultNoForcedDone || !strings.Contains(job.Message, "1 still wanted") {
		t.Fatalf("%q: %q (%s)", job.Message, res.Result, res.Detail)
	}
}

// Field notes item 115: Eternals' subtitle was synced with a 149.75 s
// shift, which usually means a different cut, and nothing said so because
// the offset check was off. A shift of more than a minute is kept synced
// but put in Needs you for a look, whatever the offset check says.
func TestALargeSyncShiftIsFlaggedForALook(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	r := w.addFilm(t, "Alpha", 1)
	w.sync.shift = 149750 * time.Millisecond
	w.runMissing(t)
	ps, err := w.s.Problems(ctx, 20)
	if err != nil || len(ps) != 1 {
		t.Fatalf("Needs you: %+v %v", ps, err)
	}
	p := ps[0]
	if p.Kind != ProblemShift || !strings.Contains(p.Problem, "+2 min 29 s") || !strings.Contains(p.Problem, "different cut") {
		t.Fatalf("the card: %+v", p)
	}
	rows, _ := w.d.Q.ListSubtitleFiles(ctx, r.MediaFileID)
	if len(rows) != 1 || rows[0].Sync != "synced" {
		t.Fatalf("the subtitle: %+v", rows)
	}
	// The unsynced count in System health is for unsynced ones only.
	for _, h := range w.s.Health(ctx) {
		if h.ID == "subtitles-problems" {
			t.Fatalf("health counts a synced subtitle as unsynced: %s", h.Title)
		}
	}
	// Keep it: the card goes.
	if err := w.s.ResolveProblem(ctx, p.ID, ActKeep); err != nil {
		t.Fatal(err)
	}
	if ps, _ := w.s.Problems(ctx, 20); len(ps) != 0 {
		t.Fatalf("kept, still in Needs you: %+v", ps)
	}
}

// A shift under a minute is just a sync.
func TestASmallSyncShiftIsNotFlagged(t *testing.T) {
	w := newWorld(t)
	w.addFilm(t, "Alpha", 1)
	w.sync.shift = 42 * time.Second
	w.runMissing(t)
	if ps, _ := w.s.Problems(context.Background(), 20); len(ps) != 0 {
		t.Fatalf("Needs you: %+v", ps)
	}
}

// speaks gives r's file these audio tracks (ffprobe's facts; none = no
// facts) and its film this original language from TMDB.
func (w *world) speaks(t *testing.T, r FileRef, original string, tracks ...mediainfo.AudioTrack) {
	t.Helper()
	f := mediainfo.Facts{V: mediainfo.Version, ProbedAt: 1, AudioTracks: tracks, Audio: len(tracks), Subtitles: []mediainfo.Track{}}
	if len(tracks) == 0 {
		f = mediainfo.Facts{}
	}
	b, _ := json.Marshal(f)
	if _, err := w.d.SQL.Exec(`UPDATE media_files SET mediainfo_json = ? WHERE id = ?`, string(b), r.MediaFileID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.d.SQL.Exec(`UPDATE films SET original_language = ? WHERE id = ?`, original, r.FilmID); err != nil {
		t.Fatal(err)
	}
}

// Field notes item 115, the owner's rule: "subs ONLY for foreign language
// parts". With "Only what I can't understand", a film spoken in one of the
// profile's languages wants forced parts only, and one spoken in another
// language wants full subtitles. The file's audio decides (the default
// track, or any track in the language: a dual-audio ITA.ENG release), and
// TMDB's original language when the file says nothing.
func TestOnlyWhatICantUnderstand(t *testing.T) {
	type audio = mediainfo.AudioTrack
	for _, c := range []struct {
		name     string
		original string
		tracks   []audio
		full     bool // a full English subtitle is wanted
	}{
		{"English audio", "en", []audio{{Lang: "en", Default: true}}, false},
		{"French audio", "fr", []audio{{Lang: "fr", Default: true}}, true},
		{"a dual-audio ITA.ENG release", "it", []audio{{Lang: "it", Default: true}, {Lang: "en"}}, false},
		{"an English commentary on a French film", "fr", []audio{{Lang: "fr", Default: true}, {Lang: "en", Commentary: true}}, true},
		{"no audio facts: TMDB says French", "fr", nil, true},
		{"no audio facts: TMDB says English", "en", nil, false},
		{"untagged audio: TMDB says Japanese", "ja", []audio{{Default: true}}, true},
		{"nothing says: as forced-only did", "", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			ctx := context.Background()
			w.forcedOnly(t, ForcedByAudio)
			r := w.addFilm(t, "Alpha", 1) // one full English subtitle, nothing forced
			w.speaks(t, r, c.original, c.tracks...)
			w.runMissing(t)
			state, err := w.s.ItemStates(ctx, "film", r.FilmID)
			if err != nil {
				t.Fatal(err)
			}
			tr := state.Files[0].Tracks[0]
			if c.full {
				if w.prov.nDownloads() != 1 || tr.Forced || tr.State != "have" {
					t.Fatalf("a full subtitle is wanted: downloads %d, track %+v", w.prov.nDownloads(), tr)
				}
				return
			}
			if w.prov.nDownloads() != 0 || !tr.Forced || tr.State != "none_needed" {
				t.Fatalf("forced parts only: downloads %d, track %+v", w.prov.nDownloads(), tr)
			}
		})
	}
}

// The mode is its own choice in the profile, kept as such.
func TestTheProfileKeepsOnlyWhatICantUnderstand(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	p, err := w.s.CreateProfile(ctx, Profile{Name: "Foreign parts", Languages: []string{"en"}, Forced: ForcedByAudio, MinScore: 40})
	if err != nil || p.Forced != ForcedByAudio {
		t.Fatalf("%+v %v", p, err)
	}
	p.Forced = "only"
	if p, err = w.s.UpdateProfile(ctx, p); err != nil || p.Forced != "only" {
		t.Fatalf("back to forced only: %+v %v", p, err)
	}
	p.Forced = ForcedByAudio
	if p, err = w.s.UpdateProfile(ctx, p); err != nil || p.Forced != ForcedByAudio {
		t.Fatalf("and again: %+v %v", p, err)
	}
}

// Item 158 Q-5: the owner pressed Replace on a forced subtitle the sync
// moved by minutes, which blocklists it. The next search found only that
// one, so the film read as having no foreign parts, and closed for good:
// it has them, the owner turned down one file. It stays wanted.
func TestAReplacedForcedSubtitleStaysWanted(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.forcedOnly(t, "only")
	r := w.addFilm(t, "Alpha", 0)
	w.prov.mu.Lock()
	w.prov.cands["Alpha"] = []Candidate{{Provider: "opensubtitles", ID: "Alpha-f1", Lang: "en", Forced: true, Release: "Alpha.2020.1080p.WEB-DL.DDP5.1.H.264-HARBOUR"}}
	w.prov.mu.Unlock()
	w.sync.shift = 149750 * time.Millisecond
	w.runMissing(t)
	ps, err := w.s.Problems(ctx, 20)
	if err != nil || len(ps) != 1 || ps[0].Kind != ProblemShift {
		t.Fatalf("Needs you: %+v %v", ps, err)
	}
	before := w.forcedResult(t, r)
	if err := w.s.ResolveProblem(ctx, ps[0].ID, ActReplace); err != nil {
		t.Fatal(err)
	}
	res := before
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if res = w.forcedResult(t, r); res.SearchedAt != before.SearchedAt || res.Result != before.Result {
			break
		}
	}
	for day := 0; day < 2; day++ {
		if res.Result == ResultNoForced || res.Result == ResultNoForcedDone || strings.HasPrefix(res.Detail, "No foreign parts found") {
			t.Fatalf("one forced subtitle turned down, and the film reads as having no foreign parts (day %d): %q (%s)", day*8, res.Result, res.Detail)
		}
		if res.Result != ResultNone {
			t.Fatalf("after Replace (day %d): %q (%s), want %q", day*8, res.Result, res.Detail, ResultNone)
		}
		w.clk.Set(w.clk.Now().Add(8 * 24 * time.Hour))
		w.runMissing(t)
		res = w.forcedResult(t, r)
	}
}
