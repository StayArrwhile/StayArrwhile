package library

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// fitWorld is a library with the default profiles, for the fit check.
type fitWorld struct {
	t    *testing.T
	ctx  context.Context
	p    *Profiles
	prof map[string]int64
	n    int64
}

func newFitWorld(t *testing.T) *fitWorld {
	t.Helper()
	w := &fitWorld{t: t, ctx: context.Background(), p: testProfiles(t), prof: map[string]int64{}}
	if err := w.p.EnsureDefaults(w.ctx); err != nil {
		t.Fatal(err)
	}
	for name, pr := range byName(t, w.p) {
		w.prof[name] = int64(pr.ID)
	}
	return w
}

// film adds a film of runtime minutes with a file of size bytes.
func (w *fitWorld) film(profile string, runtime int64, scene string, q quality.Quality, size int64, facts string) (dbgen.Film, int64) {
	w.t.Helper()
	w.n++
	f, err := w.p.DB.Q.CreateFilm(w.ctx, dbgen.CreateFilmParams{TmdbID: w.n, Title: "Northlight", SortTitle: "Northlight", CleanTitle: "northlight", Monitored: 1,
		ProfileID: w.prof[profile], Path: fmt.Sprintf("/films/Northlight %d", w.n), MinimumAvailability: "released", GenresJson: "[]", AltTitlesJson: "[]",
		OriginalLanguage: "english", AddedAt: 1, Runtime: runtime})
	if err != nil {
		w.t.Fatal(err)
	}
	mf := w.file("film", f.ID, scene, q, size, facts)
	if err := w.p.DB.Q.SetFilmFile(w.ctx, dbgen.SetFilmFileParams{ID: f.ID, FileID: &mf}); err != nil {
		w.t.Fatal(err)
	}
	return f, mf
}

func (w *fitWorld) file(kind string, item int64, scene string, q quality.Quality, size int64, facts string) int64 {
	w.t.Helper()
	w.n++
	if facts == "" {
		facts = "{}"
	}
	mf, err := w.p.DB.Q.CreateMediaFile(w.ctx, dbgen.CreateMediaFileParams{Kind: kind, ItemID: item, Path: fmt.Sprintf("/media/%d/%s.mkv", w.n, scene),
		Size: size, QualityID: int64(q.ID), SceneName: scene, LanguagesJson: `["english"]`, MediainfoJson: facts, DateAdded: 1})
	if err != nil {
		w.t.Fatal(err)
	}
	return mf.ID
}

func (w *fitWorld) check() FilesChecked {
	w.t.Helper()
	res, err := w.p.CheckFiles(w.ctx, 0, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return res
}

func (w *fitWorld) fit(fileID int64) *FileFit {
	w.t.Helper()
	f, err := w.p.FileFit(w.ctx, fileID)
	if err != nil {
		w.t.Fatal(err)
	}
	return f
}

func texts(f *FileFit) string {
	if f == nil {
		return "(fits)"
	}
	var out []string
	for _, r := range f.Reasons {
		out = append(out, r.Text)
	}
	return strings.Join(out, " | ")
}

// The library's films that don't fit their profile get their reasons; the
// ones that fit get none; a pass with nothing new writes nothing; and once
// the profile changes so a file fits, its reasons go.
func TestCheckFilesFlagsAFilmOverItsSizeFormat(t *testing.T) {
	w := newFitWorld(t)
	big, bigFile := w.film(decision.ProfileHDSpaceSaver, 129, "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", quality.Bluray1080p, 42_390_678_232, "")
	_, smallFile := w.film(decision.ProfileHDSpaceSaver, 129, "Northlight.2024.1080p.BluRay.x264-SPARKS", quality.Bluray1080p, 8<<30, "")

	res := w.check()
	if res.Files != 2 || res.Misfits != 1 || len(res.Titles) != 1 || res.Titles[0] != (FitTitle{Kind: "film", ID: big.ID}) {
		t.Fatalf("pass = %+v, want 2 files, 1 that doesn't fit (film %d)", res, big.ID)
	}
	if got := texts(w.fit(bigFile)); !strings.Contains(got, "42.4 GB, which your “Size: over 10 GB” format scores -10000") ||
		!strings.Contains(got, "Scores -10000, under HD Space Saver's minimum of 0") {
		t.Errorf("the 42.4 GB file's reasons: %s", got)
	}
	if f := w.fit(smallFile); f != nil {
		t.Errorf("an 8 GiB file under 10 GB doesn't fit: %s", texts(f))
	}
	if again := w.check(); again.Misfits != 1 || len(again.Titles) != 0 || again.Rescored != 0 {
		t.Errorf("a second pass with nothing new: %+v", again)
	}

	// The owner stops scoring the size format: the file fits now.
	pr, err := w.p.Get(w.ctx, w.prof[decision.ProfileHDSpaceSaver])
	if err != nil {
		t.Fatal(err)
	}
	for id := range pr.FormatScores {
		pr.FormatScores[id] = 0
	}
	if _, err := w.p.Save(w.ctx, pr); err != nil {
		t.Fatal(err)
	}
	if res := w.check(); res.Misfits != 0 || len(res.Titles) != 1 {
		t.Errorf("after the format's score went: %+v", res)
	}
	if f := w.fit(bigFile); f != nil {
		t.Errorf("the 42.4 GB file still doesn't fit: %s", texts(f))
	}
}

// Episodes are held to the series' size limits and to the runtime of every
// episode a file holds; a file longer than its episodes (a double-length
// finale) is held to its own length.
func TestCheckFilesHoldsEpisodesToTheirEpisodesAndLength(t *testing.T) {
	w := newFitWorld(t)
	sr, err := w.p.DB.Q.CreateSeries(w.ctx, dbgen.CreateSeriesParams{TmdbID: 900, Title: "Undertow", SortTitle: "Undertow", CleanTitle: "undertow", GenresJson: "[]",
		AltTitlesJson: "[]", SeriesType: "standard", Monitored: 1, MonitorNew: "all", ProfileID: w.prof[decision.ProfileTVHD1080p], Path: "/tv/Undertow",
		SeasonFolder: 1, SeasonPack: "auto", AddedAt: 1, Runtime: 45})
	if err != nil {
		t.Fatal(err)
	}
	ep := func(n int64, file int64) {
		e, err := w.p.DB.Q.UpsertEpisode(w.ctx, dbgen.UpsertEpisodeParams{SeriesID: sr.ID, TmdbID: 9000 + n, SeasonNumber: 1, EpisodeNumber: n, Monitored: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := w.p.DB.Q.SetEpisodeFile(w.ctx, dbgen.SetEpisodeFileParams{ID: e.ID, FileID: &file}); err != nil {
			t.Fatal(err)
		}
	}
	// 8 GiB is over one 45-minute episode's 6.1 GB limit for WEBDL-1080p...
	single := w.file("episode", sr.ID, "Undertow.S01E01.1080p.WEB-DL.DDP5.1.H.264-GRP", quality.WEBDL1080p, 8<<30, "")
	ep(1, single)
	// ...but not two episodes' (90 minutes, 12.3 GB)...
	double := w.file("episode", sr.ID, "Undertow.S01E02E03.1080p.WEB-DL.DDP5.1.H.264-GRP", quality.WEBDL1080p, 8<<30, "")
	ep(2, double)
	ep(3, double)
	// ...nor a finale the file says runs 100 minutes.
	finale := w.file("episode", sr.ID, "Undertow.S01E04.1080p.WEB-DL.DDP5.1.H.264-GRP", quality.WEBDL1080p, 8<<30, `{"durationS": 6000}`)
	ep(4, finale)

	res := w.check()
	if res.Files != 3 || res.Misfits != 1 {
		t.Fatalf("pass = %+v, want 3 files, 1 that doesn't fit", res)
	}
	if got := texts(w.fit(single)); !strings.Contains(got, "8.6 GB, over the 6.1 GB limit for WEBDL-1080p on 1 episode (45 min)") {
		t.Errorf("the single episode's reasons: %s", got)
	}
	for name, id := range map[string]int64{"two episodes": double, "the long finale": finale} {
		if f := w.fit(id); f != nil {
			t.Errorf("%s doesn't fit: %s", name, texts(f))
		}
	}
	fits, err := w.p.SeriesFits(w.ctx, sr.ID)
	if err != nil {
		t.Fatal(err)
	}
	counts, _ := w.p.SeriesMisfitCounts(w.ctx)
	if len(fits) != 1 || counts[sr.ID] != 1 {
		t.Errorf("the series' episodes that don't fit: %v, counted %v", fits, counts)
	}
}

// A title's time-boxed override lets in a quality for now, so a file of it
// fits while the override lasts; and a file the owner keeps stays kept
// when the check finds it again.
func TestCheckFilesHonoursOverridesAndKeeps(t *testing.T) {
	w := newFitWorld(t)
	f, remux := w.film(decision.ProfileHD1080p, 112, "Northlight.2024.2160p.UHD.BluRay.REMUX.HEVC-GRP", quality.Remux2160p, 58<<30, "")
	w.check()
	if got := texts(w.fit(remux)); !strings.Contains(got, "Remux-2160p, above anything HD-1080p takes") {
		t.Fatalf("the remux's reasons: %s", got)
	}
	if err := w.p.SetOverride(w.ctx, "film", f.ID, Override{Allow: []int{quality.Remux2160p.ID}, ExpiresAt: w.p.Clock.Now().UnixMilli() + 3600_000}); err != nil {
		t.Fatal(err)
	}
	if res, err := w.p.CheckTitle(w.ctx, "film", f.ID); err != nil || res.Misfits != 0 || len(res.Titles) != 1 {
		t.Fatalf("with the override: %+v %v", res, err)
	}
	if err := w.p.ClearOverride(w.ctx, "film", f.ID); err != nil {
		t.Fatal(err)
	}
	// The owner's Import anyway, as the importer writes it.
	if err := w.p.DB.Q.UpsertMisfit(w.ctx, dbgen.UpsertMisfitParams{FileID: remux, ReasonsJson: `[]`, CheckedAt: 1, Kept: 1}); err != nil {
		t.Fatal(err)
	}
	w.check()
	got := w.fit(remux)
	if got == nil || !got.Kept || len(got.Reasons) != 1 {
		t.Fatalf("a kept file found again: %+v", got)
	}
	raw, _ := json.Marshal(got.Reasons)
	if !strings.Contains(string(raw), "quality_not_allowed") {
		t.Errorf("reasons %s", raw)
	}
}
