package library

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

func testProfiles(t *testing.T) *Profiles {
	t.Helper()
	d := dbtest.Open(t)
	c := clock.NewFake(time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC))
	return &Profiles{DB: d, Clock: c, Settings: settings.New(d, c)}
}

func byName(t *testing.T, p *Profiles) map[string]decision.Profile {
	t.Helper()
	all, err := p.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]decision.Profile{}
	for _, pr := range all {
		out[pr.Name] = pr
	}
	return out
}

func TestDefaultProfilesFreshInstall(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	got := byName(t, p)
	want, _ := decision.DefaultProfiles()
	if len(got) != len(want) {
		t.Errorf("%d film and series profiles, want %d", len(got), len(want))
	}
	for _, w := range want {
		g, ok := got[w.Name]
		if !ok {
			t.Errorf("missing %s", w.Name)
			continue
		}
		if g.MinSeeders != w.MinSeeders {
			t.Errorf("%s: min seeders %d, want %d", w.Name, g.MinSeeders, w.MinSeeders)
		}
	}
	// Two scores of their own, and the Upscaled and Interpolated formats'
	// (v0.4.5).
	if len(got[decision.ProfileHDSpaceSaver].FormatScores) != 4 || len(got[decision.ProfileUHD2160p].FormatScores) != 4 {
		t.Errorf("format scores not resolved: space saver %v, UHD %v",
			got[decision.ProfileHDSpaceSaver].FormatScores, got[decision.ProfileUHD2160p].FormatScores)
	}
	// Every film and series profile refuses upscales, and every film
	// profile frame interpolation.
	formats, err := p.Formats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int{}
	for _, f := range formats {
		ids[f.Name] = f.ID
	}
	upscaled, interpolated := ids[decision.FormatUpscaled], ids[decision.FormatInterpolated]
	if upscaled == 0 || interpolated == 0 {
		t.Fatalf("formats %v", ids)
	}
	for _, w := range want {
		if s := got[w.Name].FormatScores[upscaled]; s != decision.ScoreUpscaled {
			t.Errorf("%s scores Upscaled %d, want %d", w.Name, s, decision.ScoreUpscaled)
		}
		wantI := decision.ScoreInterpolated
		if decision.SeriesProfileName(w.Name) {
			wantI = 0
		}
		if s := got[w.Name].FormatScores[interpolated]; s != wantI {
			t.Errorf("%s scores Interpolated %d, want %d", w.Name, s, wantI)
		}
	}
	film, _ := p.DefaultFor(ctx, "film")
	series, _ := p.DefaultFor(ctx, "series")
	if film != int64(got[decision.ProfileHD1080p].ID) || series != int64(got[decision.ProfileTVHD1080p].ID) {
		t.Errorf("defaults film %d series %d, want HD-1080p %d and TV HD-1080p %d",
			film, series, got[decision.ProfileHD1080p].ID, got[decision.ProfileTVHD1080p].ID)
	}
	music, _ := p.MusicProfiles(ctx)
	if len(music) == 0 {
		t.Error("music profiles weren't seeded")
	}
}

// TestDefaultProfilesExistingInstall: a v0.2.0 install gets the missing
// default profiles once, by name; its own profiles, its edited profiles
// and its current default stay as they were.
func TestDefaultProfilesExistingInstall(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	// What v0.2.0 seeded, then what the owner did.
	for _, fp := range decision.FactoryProfilesV1() {
		if fp.Name == "UHD-2160p" {
			fp.MinFormatScore = 10 // edited by the owner
		}
		if _, err := p.Save(ctx, fp); err != nil {
			t.Fatal(err)
		}
	}
	imported, err := p.Save(ctx, decision.Profile{Name: "HD - 720p/1080p (Films)", UpgradeAllowed: true, Cutoff: quality.Bluray1080p.ID,
		Language: "english", Items: decision.Allow(decision.DefaultLadder(), decision.GroupWEB720p, decision.GroupWEB1080p, quality.Bluray1080p.ID)})
	if err != nil {
		t.Fatal(err)
	}
	// An owner's format with a default format's name is reused, not replaced.
	own, err := p.SaveFormat(ctx, decision.CustomFormat{Name: "HDR", Specs: []decision.FormatSpec{{Name: "HDR10", Implementation: decision.SpecReleaseTitle, Value: `\bHDR10\b`}}})
	if err != nil {
		t.Fatal(err)
	}
	before := byName(t, p)

	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	after := byName(t, p)
	want, _ := decision.DefaultProfiles()
	if len(after) != len(want)+1 { // the nine defaults and the imported one
		t.Errorf("%d profiles after the upgrade, want %d", len(after), len(want)+1)
	}
	for _, name := range []string{"Any", "UHD-2160p", "HD - 720p/1080p (Films)"} {
		if !reflect.DeepEqual(before[name], after[name]) {
			t.Errorf("%s changed:\nbefore %+v\nafter  %+v", name, before[name], after[name])
		}
	}
	hd := after["HD-1080p"]
	if hd.MinSeeders != decision.MinSeedersFilm {
		t.Errorf("factory HD-1080p min seeders %d, want %d", hd.MinSeeders, decision.MinSeedersFilm)
	}
	hd.MinSeeders = 0
	hd.Fallback = decision.SuggestFallback(hd) // the suggested fallback follows the profile's minimum (F16)
	if !reflect.DeepEqual(before["HD-1080p"], hd) {
		t.Error("HD-1080p changed beyond its minimum seeders")
	}
	if got := after[decision.ProfileTVUHD2160p].FormatScores; got[own.ID] != 100 {
		t.Errorf("TV UHD-2160p should score the owner's HDR format %d, got %v", own.ID, got)
	}
	// The default stays what a request used before: the first by name.
	for _, kind := range []string{"film", "series"} {
		if id, _ := p.DefaultFor(ctx, kind); id != int64(before["Any"].ID) {
			t.Errorf("%s default %d, want Any (%d)", kind, id, before["Any"].ID)
		}
	}

	// Once only: a default the owner deletes isn't added back, and a
	// second start changes nothing.
	if err := p.Delete(ctx, int64(after[decision.ProfileBestQuality].ID)); err != nil {
		t.Fatal(err)
	}
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	again := byName(t, p)
	if _, ok := again[decision.ProfileBestQuality]; ok {
		t.Error("a deleted default profile came back")
	}
	if len(again) != len(after)-1 {
		t.Errorf("%d profiles after a second start, want %d", len(again), len(after)-1)
	}
	if !reflect.DeepEqual(again[imported.Name], after[imported.Name]) {
		t.Error("the imported profile changed on the second start")
	}
}

// TestFactoryHDEditedIsLeftAlone: an HD-1080p the owner changed keeps
// its settings, minimum seeders included.
func TestFactoryHDEditedIsLeftAlone(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	hd := decision.FactoryProfilesV1()[0]
	hd.UpgradeAllowed = false
	if _, err := p.Save(ctx, hd); err != nil {
		t.Fatal(err)
	}
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	if got := byName(t, p)["HD-1080p"]; got.MinSeeders != 0 || got.UpgradeAllowed {
		t.Errorf("edited HD-1080p changed: min seeders %d, upgrades %v", got.MinSeeders, got.UpgradeAllowed)
	}
}

func TestProfileMinSeedersSavedAndValidated(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	pr := decision.FactoryProfilesV1()[1]
	pr.MinSeeders = 15
	saved, err := p.Save(ctx, pr)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := p.Get(ctx, int64(saved.ID)); got.MinSeeders != 15 {
		t.Errorf("min seeders %d after save, want 15", got.MinSeeders)
	}
	saved.MinSeeders = -1
	_, err = p.Save(ctx, saved)
	var prob *Problem
	if pp, ok := err.(*Problem); ok {
		prob = pp
	}
	if prob == nil || prob.Field != "minSeeders" {
		t.Errorf("want a minSeeders problem, got %v", err)
	}
	dctx, err := p.Context(ctx, int64(saved.ID), "auto")
	if err != nil {
		t.Fatal(err)
	}
	if dctx.Profile.MinSeeders != 15 {
		t.Errorf("decision context min seeders %d, want 15", dctx.Profile.MinSeeders)
	}
}

func TestSaveDefaults(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	ps := byName(t, p)
	music, _ := p.MusicProfiles(ctx)
	if _, err := p.SaveDefaults(ctx, int64(music[0].ID), 0); err == nil {
		t.Error("a music profile was accepted as the film default")
	}
	st, err := p.SaveDefaults(ctx, int64(ps["UHD-2160p"].ID), int64(ps["Anime 1080p"].ID))
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := p.DefaultFor(ctx, "series"); id != st.SeriesProfileID || id != int64(ps["Anime 1080p"].ID) {
		t.Errorf("series default %d, want Anime 1080p", id)
	}
}
