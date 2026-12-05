package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// F16 quality fallback over time (v0.4.3): a profile's fallback, and the
// titles that use it. The autopilot turns it on for a title that has waited
// long enough; the owner can turn it on or off on the title page.

// Fallback states and who decided.
const (
	FallbackOn  = "on"
	FallbackOff = "off"

	ByAutopilot = "autopilot"
	ByOwner     = "owner"
	ByCard      = "card"
)

// validateFallback checks a profile's fallback in plain words.
func validateFallback(pr decision.Profile) error {
	f := pr.Fallback
	if f.Suggested {
		return nil
	}
	if f.AfterDays < 1 || f.AfterDays > 365 {
		return &Problem{Status: 422, Title: "Wait out of range", Detail: "The fallback waits 1 to 365 days before it starts.", Fix: "Use a number of days such as 14.", Field: "fallback.afterDays"}
	}
	if f.MinSeeders < 0 || f.MinSeeders > 1000 {
		return &Problem{Status: 422, Title: "Fallback seeders out of range", Detail: "The fallback's minimum seeders must be between 0 and 1000.", Fix: "Use 0 to keep the profile's own minimum, or a lower number such as 5.", Field: "fallback.minSeeders"}
	}
	for _, id := range f.Allow {
		if _, ok := quality.ByID(id); !ok {
			return &Problem{Status: 422, Title: "Unknown quality", Detail: fmt.Sprintf("Quality id %d doesn't exist.", id), Fix: "Pick the fallback's qualities from the profile's list.", Field: "fallback.allow"}
		}
		if r, _ := pr.Rank(id); r < 0 {
			return &Problem{Status: 422, Title: "Not in the profile", Detail: fmt.Sprintf("%s isn't in this profile's list of qualities.", qualityName(id)), Fix: "Pick the fallback's qualities from the profile's list.", Field: "fallback.allow"}
		}
	}
	return nil
}

// fallbackAllow is the fallback's qualities in ladder order, without the
// ones the profile allows anyway.
func fallbackAllow(pr decision.Profile) []int {
	out := []int{}
	for _, it := range pr.Items {
		if it.Allowed {
			continue
		}
		for _, id := range it.Members() {
			if pr.Fallback.Allows(id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// TitleFallback is a title's fallback state: "" (not decided), "on" or
// "off", who decided, and since when (ms).
type TitleFallback struct {
	State string `json:"state"`
	By    string `json:"by"`
	Since int64  `json:"since"`
}

// TitleFallback reads a title's fallback state (kind film, series or album).
func (p *Profiles) TitleFallback(ctx context.Context, kind string, id int64) (TitleFallback, error) {
	r, err := p.DB.Q.GetQualityFallback(ctx, dbgen.GetQualityFallbackParams{ItemKind: kind, ItemID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return TitleFallback{}, nil
	}
	if err != nil {
		return TitleFallback{}, fmt.Errorf("read the title's fallback: %w", err)
	}
	return TitleFallback{State: r.State, By: r.DecidedBy, Since: r.Since}, nil
}

// SetTitleFallback turns a title's fallback on or off, by whom.
func (p *Profiles) SetTitleFallback(ctx context.Context, kind string, id int64, on bool, by string) error {
	state := FallbackOff
	if on {
		state = FallbackOn
	}
	if err := p.DB.Q.SetQualityFallback(ctx, dbgen.SetQualityFallbackParams{
		ItemKind: kind, ItemID: id, State: state, DecidedBy: by, Since: p.Clock.Now().UnixMilli(),
	}); err != nil {
		return fmt.Errorf("set the title's fallback: %w", err)
	}
	return nil
}

// ClearTitleFallback forgets a title's fallback state.
func (p *Profiles) ClearTitleFallback(ctx context.Context, kind string, id int64) error {
	return p.DB.Q.DeleteQualityFallback(ctx, dbgen.DeleteQualityFallbackParams{ItemKind: kind, ItemID: id})
}

// applyFallback turns the profile's fallback on in a title's decision
// context when the title uses it. The engine applies it only to releases
// for what has no file; for a series, only to episodes that have waited
// (item 157 D-7). A series' fallback stays off when its episodes can't be
// read: a release is then judged by the profile's own qualities.
func (p *Profiles) applyFallback(ctx context.Context, dctx *decision.Context, kind string, id int64) {
	if id == 0 {
		return
	}
	f, err := p.TitleFallback(ctx, kind, id)
	if err != nil || f.State != FallbackOn {
		return
	}
	if kind == "series" {
		eps, err := p.fallbackEpisodes(ctx, dctx.Profile.Fallback.AfterDays, id, f)
		if err != nil {
			return
		}
		dctx.FallbackEpisodes = eps
	}
	dctx.FallbackOn = true
}

// fallbackEpisodes are the episodes a series' fallback may take: each has
// waited afterDays itself (aired, in the library and without a file that
// long), or was already missing when the owner lowered the bar, by hand or
// on the autopilot's card. The autopilot lowers it once one episode has
// waited, which says nothing about an episode that aired today (D-7).
func (p *Profiles) fallbackEpisodes(ctx context.Context, afterDays int, seriesID int64, f TitleFallback) (map[int64]bool, error) {
	var lowered int64
	if f.By == ByOwner || f.By == ByCard {
		lowered = f.Since
	}
	ids, err := p.DB.Q.ListFallbackEpisodes(ctx, dbgen.ListFallbackEpisodesParams{
		SeriesID: seriesID, Before: p.Clock.Now().AddDate(0, 0, -afterDays).UnixMilli(), Lowered: lowered,
	})
	if err != nil {
		return nil, fmt.Errorf("list the episodes the fallback may take: %w", err)
	}
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// EndFallbacks drops the fallback of titles that have their file now (a
// series: nothing aired is missing), or are gone. It reports how many.
func (p *Profiles) EndFallbacks(ctx context.Context) (int64, error) {
	a, err := p.DB.Q.EndFilmFallbacks(ctx)
	if err != nil {
		return 0, fmt.Errorf("end films' fallbacks: %w", err)
	}
	b, err := p.DB.Q.EndSeriesFallbacks(ctx, p.Clock.Now().UnixMilli())
	if err != nil {
		return a, fmt.Errorf("end series' fallbacks: %w", err)
	}
	c, err := p.DB.Q.EndAlbumFallbacks(ctx)
	if err != nil {
		return a + b, fmt.Errorf("end albums' fallbacks: %w", err)
	}
	return a + b + c, nil
}

// FallbackDue is a title that has waited its profile's fallback days with
// nothing the profile itself takes, and no decision about the fallback yet.
type FallbackDue struct {
	Kind         string `json:"kind"` // film | series | album
	ID           int64  `json:"id"`
	Title        string `json:"title"` // "Northlight (2024)", "The Northern Arc · Glass Weather"
	ProfileID    int64  `json:"profileId"`
	Profile      string `json:"profile"`
	Lower        string `json:"lower"` // what the fallback takes, in words: "720p, or 5+ seeders"
	AfterDays    int    `json:"afterDays"`
	WaitingSince int64  `json:"waitingSince"`
}

// DueFallbacks lists the titles whose fallback is due: they have waited the
// profile's days, and nobody has said yes or no yet. A "Keep waiting" from a
// card counts again once another wait has passed; the owner's "no" on the
// title page holds. A profile whose fallback lowers nothing has none, and
// so has one with upgrades off: what it took would be kept for good (item
// 157 D-6).
func (p *Profiles) DueFallbacks(ctx context.Context) ([]FallbackDue, error) {
	rows, err := p.DB.Q.ListQualityFallbacks(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the titles' fallbacks: %w", err)
	}
	decided := map[string]dbgen.QualityFallback{}
	for _, r := range rows {
		decided[fmt.Sprintf("%s:%d", r.ItemKind, r.ItemID)] = r
	}
	video, err := p.List(ctx)
	if err != nil {
		return nil, err
	}
	music, err := p.MusicProfiles(ctx)
	if err != nil {
		return nil, err
	}
	now := p.Clock.Now()
	out := []FallbackDue{}
	for _, pr := range append(video, music...) {
		lower := decision.FallbackWords(pr)
		if lower == "" || !pr.UpgradeAllowed {
			continue
		}
		days := pr.Fallback.AfterDays
		before := now.AddDate(0, 0, -days).UnixMilli()
		add := func(kind string, id int64, title string, since int64) {
			if r, ok := decided[fmt.Sprintf("%s:%d", kind, id)]; ok {
				if r.State == FallbackOn || r.DecidedBy == ByOwner || r.Since > before {
					return
				}
			}
			out = append(out, FallbackDue{Kind: kind, ID: id, Title: title, ProfileID: int64(pr.ID), Profile: pr.Name,
				Lower: lower, AfterDays: days, WaitingSince: since})
		}
		pid := int64(pr.ID)
		if pr.Kind == "music" {
			albums, err := p.DB.Q.ListFallbackAlbums(ctx, dbgen.ListFallbackAlbumsParams{ProfileID: pid, Before: before})
			if err != nil {
				return nil, fmt.Errorf("list albums waiting on %s: %w", pr.Name, err)
			}
			for _, a := range albums {
				add("album", a.ID, a.ArtistName+" · "+a.Title, a.WaitingSince)
			}
			continue
		}
		films, err := p.DB.Q.ListFallbackFilms(ctx, dbgen.ListFallbackFilmsParams{ProfileID: pid, Before: before})
		if err != nil {
			return nil, fmt.Errorf("list films waiting on %s: %w", pr.Name, err)
		}
		for _, f := range films {
			add("film", f.ID, yearTitle(f.Title, f.Year), f.WaitingSince)
		}
		series, err := p.DB.Q.ListFallbackSeries(ctx, dbgen.ListFallbackSeriesParams{ProfileID: pid, Before: before})
		if err != nil {
			return nil, fmt.Errorf("list series waiting on %s: %w", pr.Name, err)
		}
		for _, s := range series {
			add("series", s.ID, yearTitle(s.Title, s.Year), s.WaitingSince)
		}
	}
	return out, nil
}

func yearTitle(title string, year int64) string {
	if year <= 0 {
		return title
	}
	return fmt.Sprintf("%s (%d)", title, year)
}
