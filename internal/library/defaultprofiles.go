package library

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// KeyProfileDefaults stores ProfileDefaults in the settings table.
const KeyProfileDefaults = "profiles.defaults"

// profileDefaultsVersion is the default profile set an install has been
// given: 1 is the v0.2.1 set (five film and four series profiles).
const profileDefaultsVersion = 1

// ProfileDefaults says which quality profile new films and series get when
// nothing else names one (a request from Discover, ⌘K or a watchlist, or
// an add without a root-folder default).
type ProfileDefaults struct {
	// Version of the default profile set this install was given.
	Version int `json:"version"`
	// FilmProfileID and SeriesProfileID: 0 means "not chosen", which
	// falls back to the first profile by name, as before v0.2.1.
	FilmProfileID   int64 `json:"filmProfileId"`
	SeriesProfileID int64 `json:"seriesProfileId"`
}

// ensureDefaultProfiles gives the install the v0.2.1 default profiles,
// once. A new install gets the whole set, with HD-1080p as the film
// default and TV HD-1080p as the series default. An existing install gets
// only the profiles it lacks (matched by name), keeps its own profiles and
// its current defaults, and its factory HD-1080p (untouched since it was
// seeded) gets the new minimum of 20 seeders.
func (p *Profiles) ensureDefaultProfiles(ctx context.Context) error {
	var st ProfileDefaults
	if p.Settings != nil {
		if err := p.Settings.LoadJSON(ctx, KeyProfileDefaults, &st); err != nil {
			return err
		}
	}
	if st.Version >= profileDefaultsVersion {
		return nil
	}
	rows, err := p.DB.Q.ListQualityProfiles(ctx)
	if err != nil {
		return fmt.Errorf("list profiles: %w", err)
	}
	// Fresh: no film or series profile yet (music ones may exist).
	fresh := true
	for _, r := range rows {
		if r.Kind != "music" {
			fresh = false
		}
	}
	if !fresh {
		// Keep today's default: the first film or series profile by name
		// (what a request without a profile used), before new names sort
		// in front of it.
		for _, r := range rows {
			if r.Kind != "music" {
				if st.FilmProfileID == 0 {
					st.FilmProfileID = r.ID
				}
				if st.SeriesProfileID == 0 {
					st.SeriesProfileID = r.ID
				}
				break
			}
		}
		if err := p.upgradeFactoryHD(ctx, rows); err != nil {
			return err
		}
	}
	have := map[string]bool{}
	for _, r := range rows {
		have[strings.ToLower(r.Name)] = true
	}
	profiles, scores := decision.DefaultProfiles()
	formatIDs, err := p.ensureVideoFormats(ctx, profiles, scores, have)
	if err != nil {
		return err
	}
	for _, pr := range profiles {
		if have[strings.ToLower(pr.Name)] {
			continue
		}
		pr.FormatScores = map[int]int{}
		for name, sc := range scores[pr.Name] {
			if id, ok := formatIDs[strings.ToLower(name)]; ok {
				pr.FormatScores[id] = sc
			}
		}
		saved, err := p.Save(ctx, pr)
		if err != nil {
			return fmt.Errorf("seed profile %s: %w", pr.Name, err)
		}
		if fresh && pr.Name == decision.DefaultFilmProfile {
			st.FilmProfileID = int64(saved.ID)
		}
		if fresh && pr.Name == decision.DefaultSeriesProfile {
			st.SeriesProfileID = int64(saved.ID)
		}
	}
	st.Version = profileDefaultsVersion
	if p.Settings == nil {
		return nil
	}
	return p.Settings.SaveJSON(ctx, KeyProfileDefaults, st)
}

// ensureVideoFormats creates the default video formats the missing
// profiles score, reusing any format of the same name, and returns every
// format id by lower-case name.
func (p *Profiles) ensureVideoFormats(ctx context.Context, profiles []decision.Profile, scores map[string]map[string]int, have map[string]bool) (map[string]int, error) {
	ids := map[string]int{}
	existing, err := p.Formats(ctx)
	if err != nil {
		return nil, err
	}
	for _, f := range existing {
		ids[strings.ToLower(f.Name)] = f.ID
	}
	needed := map[string]bool{}
	for _, pr := range profiles {
		if have[strings.ToLower(pr.Name)] {
			continue
		}
		for name := range scores[pr.Name] {
			needed[strings.ToLower(name)] = true
		}
	}
	for _, f := range decision.DefaultVideoFormats() {
		key := strings.ToLower(f.Name)
		if _, ok := ids[key]; ok || !needed[key] {
			continue
		}
		saved, err := p.SaveFormat(ctx, f)
		if err != nil {
			return nil, fmt.Errorf("seed format %s: %w", f.Name, err)
		}
		ids[key] = saved.ID
	}
	return ids, nil
}

// upgradeFactoryHD gives HD-1080p the new minimum of 20 seeders when it
// still has the settings it was seeded with before v0.2.1.
func (p *Profiles) upgradeFactoryHD(ctx context.Context, rows []dbgen.QualityProfile) error {
	factory := decision.FactoryProfilesV1()[0]
	for _, r := range rows {
		if r.Name != factory.Name || r.Kind != "film" {
			continue
		}
		cur, err := p.Get(ctx, r.ID)
		if err != nil {
			return err
		}
		if !sameFactory(cur, factory) {
			return nil
		}
		if err := p.DB.Q.SetQualityProfileMinSeeders(ctx, dbgen.SetQualityProfileMinSeedersParams{
			ID: r.ID, MinSeeders: decision.MinSeedersFilm,
		}); err != nil {
			return fmt.Errorf("set HD-1080p minimum seeders: %w", err)
		}
	}
	return nil
}

// sameFactory reports whether a saved profile still has a factory
// profile's settings.
func sameFactory(cur, factory decision.Profile) bool {
	ci, _ := json.Marshal(cur.Items)
	fi, _ := json.Marshal(factory.Items)
	return string(ci) == string(fi) && cur.UpgradeAllowed == factory.UpgradeAllowed && cur.Cutoff == factory.Cutoff &&
		cur.Language == factory.Language && cur.MinFormatScore == 0 && cur.CutoffFormatScore == 0 &&
		cur.MinUpgradeFormatScore == 1 && len(cur.RequiredFormats) == 0 && len(cur.FormatScores) == 0 &&
		cur.MinSeeders == 0 && cur.Kind == "film"
}

// Defaults returns which profiles new films and series get.
func (p *Profiles) Defaults(ctx context.Context) (ProfileDefaults, error) {
	var st ProfileDefaults
	if p.Settings == nil {
		return st, nil
	}
	err := p.Settings.LoadJSON(ctx, KeyProfileDefaults, &st)
	return st, err
}

// SaveDefaults stores the default film and series profiles (0 = none).
func (p *Profiles) SaveDefaults(ctx context.Context, film, series int64) (ProfileDefaults, error) {
	for _, c := range []struct {
		id    int64
		field string
	}{{film, "filmProfileId"}, {series, "seriesProfileId"}} {
		if c.id == 0 {
			continue
		}
		pr, err := p.Get(ctx, c.id)
		if err != nil || pr.Kind == "music" {
			return ProfileDefaults{}, &Problem{Status: 422, Title: "Unknown profile", Detail: "That isn't a film or series quality profile.",
				Fix: "Pick a profile from the list.", Field: c.field}
		}
	}
	st, err := p.Defaults(ctx)
	if err != nil {
		return st, err
	}
	st.FilmProfileID, st.SeriesProfileID = film, series
	if st.Version == 0 {
		st.Version = profileDefaultsVersion
	}
	return st, p.Settings.SaveJSON(ctx, KeyProfileDefaults, st)
}

// DefaultFor returns the profile a new film ("film") or series ("series")
// gets when nothing else names one: the chosen default, else the first
// film or series profile by name.
func (p *Profiles) DefaultFor(ctx context.Context, kind string) (int64, error) {
	st, err := p.Defaults(ctx)
	if err != nil {
		return 0, err
	}
	want := st.FilmProfileID
	if kind == "series" {
		want = st.SeriesProfileID
	}
	if want != 0 {
		if r, err := p.DB.Q.GetQualityProfile(ctx, want); err == nil && r.Kind != "music" {
			return r.ID, nil
		}
	}
	rows, err := p.DB.Q.ListQualityProfiles(ctx)
	if err != nil {
		return 0, fmt.Errorf("list profiles: %w", err)
	}
	for _, r := range rows {
		if r.Kind != "music" {
			return r.ID, nil
		}
	}
	return 0, problem(422, "No quality profile", "There's no quality profile to use.", "Create one under Profiles.")
}
