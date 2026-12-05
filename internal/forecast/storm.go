package forecast

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Storm-warning rules (DECISION-ENGINE §10; phase 4 has the first two).
const (
	RuleUHDDayOne       = "uhd_day_one"       // a 4K-only profile on a digital release day
	RulePackWhileAiring = "pack_while_airing" // season packs preferred while the season airs weekly
)

// Fact is one line of a warning's detail.
type Fact struct {
	K string `json:"k"`
	V string `json:"v"`
}

// Fix is a one-click way out, and what it did in words.
type Fix struct {
	Label string `json:"label"`
	Done  string `json:"done"`
	// Link makes the fix a place to go rather than a change (phase 9: the
	// disk and indexer warnings send the owner to look).
	Link string `json:"link,omitempty"`
}

// Warning is a storm warning as the Forecast shows it.
type Warning struct {
	ID         int64  `json:"id"`
	Rule       string `json:"rule"`
	ItemKind   string `json:"itemKind"` // film | series
	ItemID     int64  `json:"itemId"`
	EpisodeID  int64  `json:"episodeId,omitempty"`
	Season     int64  `json:"season,omitempty"`
	Status     string `json:"status"` // open | fixed | dismissed | snoozed | cleared
	Severity   string `json:"severity"`
	DueAt      int64  `json:"dueAt"`
	When       string `json:"when"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	Facts      []Fact `json:"facts"`
	Primary    Fix    `json:"primary"`
	Secondary  Fix    `json:"secondary"`
	Href       string `json:"href"`
	FixedAt    int64  `json:"fixedAt,omitempty"`
	Choice     string `json:"choice,omitempty"`
	Short      string `json:"short"`      // the lane tag: "4K unlikely day one"
	FixedShort string `json:"fixedShort"` // the lane tag once fixed
	// SnoozedUntil is when a snoozed warning opens again (unix ms).
	SnoozedUntil int64 `json:"snoozedUntil,omitempty"`
}

type card struct {
	EpisodeID  int64  `json:"episodeId,omitempty"`
	Season     int64  `json:"season,omitempty"`
	When       string `json:"when"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	Facts      []Fact `json:"facts"`
	Primary    Fix    `json:"primary"`
	Secondary  Fix    `json:"secondary"`
	Href       string `json:"href"`
	Short      string `json:"short"`
	FixedShort string `json:"fixedShort"`
}

type undo struct {
	Choice     string `json:"choice"`
	Override   bool   `json:"override,omitempty"`   // a profile override was added
	PrevSeason *int64 `json:"prevSeason,omitempty"` // the series' episodes_then_pack before
	PrevAvail  string `json:"prevAvail,omitempty"`  // a film's minimum availability before
}

func toWarning(r dbgen.StormWarning) Warning {
	w := Warning{ID: r.ID, Rule: r.Rule, ItemKind: r.ItemKind, ItemID: r.ItemID, Status: r.Status, Severity: r.Severity,
		DueAt: r.DueAt, FixedAt: r.FixedAt}
	var c card
	_ = json.Unmarshal([]byte(r.DataJson), &c)
	w.EpisodeID, w.Season, w.When, w.Title, w.Body, w.Facts = c.EpisodeID, c.Season, c.When, c.Title, c.Body, c.Facts
	w.Primary, w.Secondary, w.Href, w.Short, w.FixedShort = c.Primary, c.Secondary, c.Href, c.Short, c.FixedShort
	if w.Facts == nil {
		w.Facts = []Fact{}
	}
	var u undo
	if json.Unmarshal([]byte(r.UndoJson), &u) == nil {
		w.Choice = u.Choice
	}
	if r.Status == "dismissed" && r.SnoozedUntil > 0 {
		w.Status, w.SnoozedUntil = "snoozed", r.SnoozedUntil
	}
	return w
}

// Warnings lists every warning that hasn't cleared, soonest first.
func (s *Service) Warnings(ctx context.Context) ([]Warning, error) {
	rows, err := s.DB.Q.ListStormWarnings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list storm warnings: %w", err)
	}
	out := make([]Warning, 0, len(rows))
	for _, r := range rows {
		out = append(out, toWarning(r))
	}
	return out, nil
}

// found is a warning a rule produced in this evaluation.
type found struct {
	key, rule, kind string
	id              int64
	due             int64
	card            card
}

// Horizon is how far ahead storm warnings look.
const Horizon = 14 * 24 * time.Hour

// Evaluate runs every rule. New problems open warnings; fixes and
// dismissals stick; a warning whose problem is gone clears.
func (s *Service) Evaluate(ctx context.Context) (opened int, err error) {
	now := s.Clock.Now()
	var all []found
	f, err := s.ruleUHDDayOne(ctx, now)
	if err != nil {
		return 0, err
	}
	all = append(all, f...)
	if f, err = s.rulePackWhileAiring(ctx, now); err != nil {
		return 0, err
	}
	all = append(all, f...)
	// Phase 9: disk forecast, indexer coverage and availability.
	due, err := s.due(ctx, now)
	if err != nil {
		return 0, err
	}
	if f, err = s.ruleDiskFloor(ctx, now, due); err != nil {
		return 0, err
	}
	all = append(all, f...)
	if f, err = s.ruleIndexerGap(ctx, due); err != nil {
		return 0, err
	}
	all = append(all, f...)
	if f, err = s.ruleAvailability(ctx, now); err != nil {
		return 0, err
	}
	all = append(all, f...)
	seen := map[string]bool{}
	for _, w := range all {
		seen[w.key] = true
		data, _ := json.Marshal(w.card)
		before, berr := s.DB.Q.GetStormWarningByKey(ctx, w.key)
		row, err := s.DB.Q.UpsertStormWarning(ctx, dbgen.UpsertStormWarningParams{
			Key: w.key, Rule: w.rule, ItemKind: w.kind, ItemID: w.id, Severity: "warn", DueAt: w.due, DataJson: string(data), Now: now.UnixMilli(),
		})
		if err != nil {
			return opened, fmt.Errorf("save storm warning: %w", err)
		}
		if errors.Is(berr, sql.ErrNoRows) || (berr == nil && before.Status == "cleared") {
			opened++
			s.Log.Info("storm warning", "rule", w.rule, "item_kind", w.kind, "item_id", w.id, "title", w.card.Title)
			s.Bus.Publish(EventStorm, events.Admins, toWarning(row))
		}
	}
	// Snoozed warnings whose time is up come back only if a rule still
	// produced them; the rest clear below without a word (item 134,
	// R10-3: one notified when its snooze ended though its problem had gone).
	s.wakeSnoozed(ctx, now, seen)
	rows, err := s.DB.Q.ListAllStormWarnings(ctx)
	if err != nil {
		return opened, err
	}
	for _, r := range rows {
		// A warning put away for good clears too once its problem is gone,
		// so the same problem coming back is told again (item 134, R10-4:
		// it stayed silent for up to a week).
		if !seen[r.Key] && (r.Status == "open" || (r.Status == "dismissed" && r.SnoozedUntil == 0)) {
			_ = s.DB.Q.ClearStormWarning(ctx, dbgen.ClearStormWarningParams{ID: r.ID, Now: now.UnixMilli()})
		}
	}
	_ = s.DB.Q.DeleteOldStormWarnings(ctx, now.Add(-7*24*time.Hour).UnixMilli())
	s.expireOverrides(ctx)
	return opened, nil
}

// expireOverrides ends a film's temporary override once its file meets the
// real profile's cutoff (the 4K arrived).
func (s *Service) expireOverrides(ctx context.Context) {
	rows, err := s.DB.Q.ListProfileOverrides(ctx)
	if err != nil {
		return
	}
	for _, o := range rows {
		if o.ItemKind != "film" {
			continue
		}
		f, err := s.DB.Q.GetFilm(ctx, o.ItemID)
		if err != nil {
			_ = s.Profiles.ClearOverride(ctx, o.ItemKind, o.ItemID)
			continue
		}
		if f.FileID == nil {
			continue
		}
		mf, err := s.DB.Q.GetMediaFile(ctx, *f.FileID)
		if err != nil {
			continue
		}
		p, err := s.Profiles.Get(ctx, f.ProfileID)
		if err == nil && decision.CutoffMet(p, &decision.ExistingFile{QualityID: int(mf.QualityID), CFScore: int(mf.CfScore)}) {
			_ = s.Profiles.ClearOverride(ctx, "film", f.ID)
			s.Log.Info("temporary profile override ended: cutoff met", "film_id", f.ID, "title", f.Title)
		}
	}
}

func (s *Service) dayName(t time.Time) string { return t.In(s.zone()).Format("Monday") }

// allowedBelow reports whether a profile allows any quality below res.
func allowedBelow(p decision.Profile, res int) bool {
	for _, it := range p.Items {
		if !it.Allowed {
			continue
		}
		for _, id := range it.Members() {
			if q, ok := quality.ByID(id); ok && q.Resolution > 0 && q.Resolution < res {
				return true
			}
		}
	}
	return false
}

// Day-one 1080p qualities a 4K film accepts while the override lasts.
var dayOneQualities = []int{quality.WEBDL1080p.ID, quality.WEBRip1080p.ID, quality.Bluray1080p.ID}

func (s *Service) ruleUHDDayOne(ctx context.Context, now time.Time) ([]found, error) {
	today := now.In(s.zone()).Format("2006-01-02")
	until := now.Add(Horizon).In(s.zone()).Format("2006-01-02")
	films, err := s.DB.Q.ListUpcomingFilms(ctx, dbgen.ListUpcomingFilmsParams{From: today, To: until})
	if err != nil {
		return nil, err
	}
	var out []found
	for _, f := range films {
		if f.Monitored == 0 || f.FileID != nil || f.DigitalRelease < today || f.DigitalRelease > until {
			continue
		}
		p, err := s.Profiles.Get(ctx, f.ProfileID)
		if err != nil || p.HighestAllowedRank() < 0 {
			continue
		}
		top := p.Items[p.HighestAllowedRank()]
		q, _ := quality.ByID(top.Members()[0])
		if q.Resolution < 2160 || allowedBelow(p, 2160) {
			continue
		}
		day, _ := time.ParseInLocation("2006-01-02", f.DigitalRelease, s.zone())
		dayName := s.dayName(day)
		upgrades := "upgrades on, cutoff " + p.CutoffName()
		done := fmt.Sprintf("%s will take WEBDL-1080p on %s and upgrade when 2160p appears.", f.Title, dayName)
		if !p.UpgradeAllowed {
			upgrades = "upgrades off"
			done = fmt.Sprintf("%s will take WEBDL-1080p on %s. Upgrades are off in %s, so turn them on to move to 2160p later.", f.Title, dayName, p.Name)
		}
		c := card{
			When:  day.Format("Mon 2 Jan") + " · digital release",
			Title: f.Title,
			Body: fmt.Sprintf("This film uses the %s profile, but day-one digital releases are usually 1080p. With the current profile nothing would be grabbed on %s.",
				p.Name, dayName),
			Facts: []Fact{
				{"profile", p.Name + " · no 1080p allowed"},
				{"upgrades", upgrades},
				{"if unchanged", "stays wanted until a 2160p release appears"},
			},
			Primary:    Fix{Label: "Accept 1080p, upgrade to 4K later", Done: done},
			Secondary:  Fix{Label: "Keep waiting for 4K", Done: fmt.Sprintf("Kept as it is: %s waits for a 2160p release.", f.Title)},
			Href:       "/films/" + strconv.FormatInt(f.ID, 10),
			Short:      "4K unlikely day one",
			FixedShort: "1080p first, upgrade later",
		}
		out = append(out, found{key: fmt.Sprintf("%s:film:%d", RuleUHDDayOne, f.ID), rule: RuleUHDDayOne, kind: "film", id: f.ID,
			due: day.UnixMilli(), card: c})
	}
	return out, nil
}

func (s *Service) rulePackWhileAiring(ctx context.Context, now time.Time) ([]found, error) {
	rows, err := s.DB.Q.ListEpisodesAiring(ctx, dbgen.ListEpisodesAiringParams{From: now.Add(-6 * time.Hour).UnixMilli(), To: now.Add(7 * 24 * time.Hour).UnixMilli()})
	if err != nil {
		return nil, err
	}
	type key struct{ series, season int64 }
	first := map[key]dbgen.ListEpisodesAiringRow{}
	var order []key
	for _, r := range rows {
		e := r.Episode
		if r.SeriesMonitored == 0 || e.Monitored == 0 || e.SeasonNumber == 0 || r.SeasonPack != "prefer" || e.FileID != nil {
			continue
		}
		k := key{e.SeriesID, e.SeasonNumber}
		if _, ok := first[k]; !ok {
			first[k] = r
			order = append(order, k)
		}
	}
	var out []found
	for _, k := range order {
		r := first[k]
		sr, err := s.Series.Get(ctx, k.series)
		if err != nil {
			continue
		}
		eps, err := s.DB.Q.ListEpisodes(ctx, sr.ID)
		if err != nil {
			continue
		}
		var finale, lastAir int64
		unaired := 0
		for _, e := range eps {
			if e.SeasonNumber != k.season {
				continue
			}
			if e.AirDateUtc == 0 || e.AirDateUtc > now.UnixMilli() {
				unaired++
			}
			lastAir = max(lastAir, e.AirDateUtc)
			if e.Finale == "season" || e.Finale == "series" {
				finale = e.AirDateUtc
			}
		}
		if unaired == 0 {
			continue
		}
		if finale == 0 {
			finale = lastAir
		}
		p, _ := s.Profiles.Get(ctx, sr.ProfileID)
		at := time.UnixMilli(r.Episode.AirDateUtc).In(s.zone())
		what := fmt.Sprintf("S%dE%d", r.Episode.SeasonNumber, r.Episode.EpisodeNumber)
		event := what
		if r.Episode.EpisodeNumber == 1 {
			event = "season premiere"
		}
		ends := "the season ends"
		if finale > 0 {
			ends = "the season ends on " + time.UnixMilli(finale).In(s.zone()).Format("2 Jan")
		}
		facts := []Fact{{"profile", p.Name + " · season pack preferred"}}
		if prev := k.season - 1; prev > 0 {
			have, total := 0, 0
			var size int64
			files := map[int64]bool{}
			for _, e := range eps {
				if e.SeasonNumber != prev {
					continue
				}
				total++
				if e.FileID != nil {
					have++
					if !files[*e.FileID] {
						files[*e.FileID] = true
						if mf, err := s.DB.Q.GetMediaFile(ctx, *e.FileID); err == nil {
							size += mf.Size
						}
					}
				}
			}
			if total > 0 {
				v := fmt.Sprintf("%d of %d on disk", have, total)
				if have > 0 {
					v += " · " + decision.FormatBytes(size)
				}
				if have == total && len(files) == 1 {
					v = "on disk as a pack · " + decision.FormatBytes(size)
				}
				facts = append(facts, Fact{fmt.Sprintf("season %d", prev), v})
			}
		}
		facts = append(facts, Fact{"if unchanged", "no episodes until the pack is released"})
		c := card{
			EpisodeID: r.Episode.ID, Season: k.season,
			When:  at.Format("Mon 2 Jan") + " · " + event,
			Title: fmt.Sprintf("%s S%d", sr.Title, k.season),
			Body: fmt.Sprintf("This series is set to prefer season packs. A pack for season %d won't exist until %s, so %s's %s would be skipped.",
				k.season, ends, s.dayName(at), map[bool]string{true: "premiere", false: "episode"}[r.Episode.EpisodeNumber == 1]),
			Facts:      facts,
			Primary:    Fix{Label: "Grab weekly, replace with pack later", Done: "Episodes will be grabbed each week and replaced by the season pack when it scores higher."},
			Secondary:  Fix{Label: "Wait for the pack", Done: fmt.Sprintf("Kept as it is: season %d waits for a pack.", k.season)},
			Href:       "/series/" + strconv.FormatInt(sr.ID, 10),
			Short:      "no season pack for weeks",
			FixedShort: "weekly episodes",
		}
		out = append(out, found{key: fmt.Sprintf("%s:series:%d:%d", RulePackWhileAiring, sr.ID, k.season), rule: RulePackWhileAiring,
			kind: "series", id: sr.ID, due: r.Episode.AirDateUtc, card: c})
	}
	return out, nil
}

// ErrLinkFix means the warning's fix is a place to go, not a change.
var ErrLinkFix = errors.New("this warning's fix is a link to where it is fixed")

// ErrNotOpen means a fix was asked for a warning that isn't open (or an
// undo for one that wasn't fixed).
var ErrNotOpen = errors.New("this storm warning isn't open")

// Fix applies a warning's primary fix, or records the secondary choice
// (keep things as they are).
func (s *Service) Fix(ctx context.Context, id int64, choice string) (Warning, error) {
	r, err := s.DB.Q.GetStormWarning(ctx, id)
	if err != nil {
		return Warning{}, library.ErrNotFound
	}
	if r.Status != "open" {
		return toWarning(r), ErrNotOpen
	}
	w := toWarning(r)
	u := undo{Choice: choice}
	status := "dismissed"
	if choice == "primary" {
		status = "fixed"
		switch r.Rule {
		case RuleUHDDayOne:
			if err := s.Profiles.SetOverride(ctx, "film", r.ItemID, library.Override{Allow: dayOneQualities,
				Reason: "Storm warning: accept 1080p on release day, upgrade to 4K later"}); err != nil {
				return w, err
			}
			u.Override = true
		case RulePackWhileAiring:
			sr, err := s.Series.Get(ctx, r.ItemID)
			if err != nil {
				return w, err
			}
			prev := sr.EpisodesThenPack
			u.PrevSeason = &prev
			if err := s.DB.Q.SetSeriesEpisodesThenPack(ctx, dbgen.SetSeriesEpisodesThenPackParams{ID: sr.ID, Season: w.Season}); err != nil {
				return w, err
			}
		case RuleAvailability:
			fl, err := s.DB.Q.GetFilm(ctx, r.ItemID)
			if err != nil {
				return w, err
			}
			u.PrevAvail = fl.MinimumAvailability
			if err := s.DB.Q.SetFilmAvailability(ctx, dbgen.SetFilmAvailabilityParams{ID: fl.ID, MinimumAvailability: "inCinemas",
				AvailableAt: library.AvailableAt("inCinemas", fl.TmdbStatus, fl.CinemaRelease, fl.DigitalRelease, fl.PhysicalRelease)}); err != nil {
				return w, err
			}
		default:
			if w.Primary.Link != "" {
				return w, ErrLinkFix
			}
			return w, fmt.Errorf("no fix for rule %s", r.Rule)
		}
	}
	uj, _ := json.Marshal(u)
	now := s.Clock.Now().UnixMilli()
	if err := s.DB.Q.SetStormStatus(ctx, dbgen.SetStormStatusParams{ID: id, Status: status, UndoJson: string(uj), FixedAt: now, Now: now}); err != nil {
		return w, err
	}
	s.Log.Info("storm warning fixed", "warning_id", id, "rule", r.Rule, "item_kind", r.ItemKind, "item_id", r.ItemID, "choice", choice)
	r, _ = s.DB.Q.GetStormWarning(ctx, id)
	return toWarning(r), nil
}

// Undo reverses a fix (or a "keep as it is") and opens the warning again.
func (s *Service) Undo(ctx context.Context, id int64) (Warning, error) {
	r, err := s.DB.Q.GetStormWarning(ctx, id)
	if err != nil {
		return Warning{}, library.ErrNotFound
	}
	if r.Status != "fixed" && r.Status != "dismissed" {
		return toWarning(r), ErrNotOpen
	}
	var u undo
	_ = json.Unmarshal([]byte(r.UndoJson), &u)
	if u.Override {
		if err := s.Profiles.ClearOverride(ctx, "film", r.ItemID); err != nil {
			return toWarning(r), err
		}
	}
	if u.PrevSeason != nil {
		if err := s.DB.Q.SetSeriesEpisodesThenPack(ctx, dbgen.SetSeriesEpisodesThenPackParams{ID: r.ItemID, Season: *u.PrevSeason}); err != nil {
			return toWarning(r), err
		}
	}
	if u.PrevAvail != "" {
		fl, err := s.DB.Q.GetFilm(ctx, r.ItemID)
		if err == nil {
			if err := s.DB.Q.SetFilmAvailability(ctx, dbgen.SetFilmAvailabilityParams{ID: fl.ID, MinimumAvailability: u.PrevAvail,
				AvailableAt: library.AvailableAt(u.PrevAvail, fl.TmdbStatus, fl.CinemaRelease, fl.DigitalRelease, fl.PhysicalRelease)}); err != nil {
				return toWarning(r), err
			}
		}
	}
	now := s.Clock.Now().UnixMilli()
	if err := s.DB.Q.SetStormStatus(ctx, dbgen.SetStormStatusParams{ID: id, Status: "open", UndoJson: "", FixedAt: 0, Now: now}); err != nil {
		return toWarning(r), err
	}
	r, _ = s.DB.Q.GetStormWarning(ctx, id)
	return toWarning(r), nil
}
