// Package forecast builds the Forecast: the next days of releases across
// series, films and music, the storm warnings (predicted problems, each
// with a one-click fix) and advisories, and the iCal feed.
package forecast

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// EventStorm is published when a new storm warning appears.
const EventStorm = "storm.warning"

// Service builds forecasts and evaluates storm warnings.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Series   *library.Series
	Films    *library.Films
	Profiles *library.Profiles
	Indexers *indexers.Service
	Bus      *events.Bus
	Log      *slog.Logger
	// Zone is the household's time zone for days and times (default Local).
	Zone *time.Location
	// Phase 9: the free-space floor and free space for the disk forecast.
	Settings  *settings.Store
	FreeSpace func(path string) (int64, error)

	// changes counts changes the storm rules read (see Changed).
	changes atomic.Uint64
	// again asks the queue for one more run (Register's).
	again func(ctx context.Context)
}

func (s *Service) zone() *time.Location {
	if s.Zone != nil {
		return s.Zone
	}
	return time.Local
}

// Item is one release in a lane.
type Item struct {
	Kind       string  `json:"kind"` // episode | film | album
	ItemID     int64   `json:"itemId"`
	EpisodeID  int64   `json:"episodeId,omitempty"`
	Title      string  `json:"title"`
	Subtitle   string  `json:"subtitle"`
	At         int64   `json:"at"`
	AllDay     bool    `json:"allDay"`
	Time       string  `json:"time"`
	State      string  `json:"state"` // downloading | armed | waiting | aired | ondisk | warning | fixed | unmonitored
	Tag        string  `json:"tag"`
	Href       string  `json:"href"`
	PosterPath string  `json:"posterPath,omitempty"`
	Progress   float64 `json:"progress,omitempty"`
	WarningID  int64   `json:"warningId,omitempty"`

	runtime  int64
	seasonNo int64
	epNo     int64
	network  string
	overview string
}

// Day is one column.
type Day struct {
	Date     string `json:"date"`
	Series   []Item `json:"series"`
	Films    []Item `json:"films"`
	Music    []Item `json:"music"`
	Warnings int    `json:"warnings"`
}

// Advisory is a heads-up that needs no action.
type Advisory struct {
	When string `json:"when"`
	Text string `json:"text"`
	Link string `json:"link"`
	Href string `json:"href"`
}

// Forecast is the Forecast screen.
type Forecast struct {
	From       string     `json:"from"`
	To         string     `json:"to"`
	Zone       string     `json:"zone"`
	Now        int64      `json:"now"`
	Days       []Day      `json:"days"`
	Warnings   []Warning  `json:"warnings"`
	Advisories []Advisory `json:"advisories"`
	Arrivals   int        `json:"arrivals"`
	Next       string     `json:"next"`
}

// Today is the household's current date.
func (s *Service) Today() time.Time {
	n := s.Clock.Now().In(s.zone())
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, s.zone())
}

// ParseDay reads YYYY-MM-DD as a day in the household zone.
func (s *Service) ParseDay(v string) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01-02", v, s.zone())
	if err != nil {
		return time.Time{}, fmt.Errorf("use a date such as 2026-11-20")
	}
	return t, nil
}

type queueInfo struct {
	progress float64
	eta      int64
	status   string
}

func (s *Service) queues(ctx context.Context) (episodes map[int64]queueInfo, films map[int64]queueInfo) {
	episodes, films = map[int64]queueInfo{}, map[int64]queueInfo{}
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return episodes, films
	}
	for _, d := range rows {
		qi := queueInfo{progress: d.Progress, eta: d.EtaS, status: d.Status}
		switch d.ItemKind {
		case "film":
			films[d.ItemID] = qi
		case "series":
			for _, id := range downloads.DownloadEpisodes(d) {
				episodes[id] = qi
			}
		}
	}
	return episodes, films
}

func clockETA(s int64) string {
	if s <= 0 {
		return "--:--"
	}
	h, m := s/3600, (s%3600)/60
	return fmt.Sprintf("%02d:%02d", h, m)
}

// Items lists every release from from (inclusive) to to (exclusive).
func (s *Service) Items(ctx context.Context, from, to time.Time) ([]Item, error) {
	now := s.Clock.Now()
	epQ, filmQ := s.queues(ctx)
	var out []Item
	rows, err := s.DB.Q.ListEpisodesAiring(ctx, dbgen.ListEpisodesAiringParams{From: from.UnixMilli(), To: to.UnixMilli()})
	if err != nil {
		return nil, fmt.Errorf("list episodes airing: %w", err)
	}
	for _, r := range rows {
		e := r.Episode
		if e.SeasonNumber == 0 && r.IncludeSpecials == 0 {
			continue
		}
		if r.SeriesMonitored == 0 || e.Monitored == 0 {
			continue
		}
		at := time.UnixMilli(e.AirDateUtc).In(s.zone())
		it := Item{Kind: "episode", ItemID: e.SeriesID, EpisodeID: e.ID, Title: r.SeriesTitle, At: e.AirDateUtc,
			Href: "/series/" + strconv.FormatInt(e.SeriesID, 10), PosterPath: r.PosterPath, runtime: e.Runtime,
			seasonNo: e.SeasonNumber, epNo: e.EpisodeNumber, network: r.Network, overview: e.Overview}
		it.Subtitle = fmt.Sprintf("S%dE%d", e.SeasonNumber, e.EpisodeNumber)
		if r.SeriesType == "daily" {
			it.Subtitle = fmt.Sprintf("#%d", e.EpisodeNumber) // daily shows go by date
		}
		switch {
		case e.EpisodeNumber == 1 && e.SeasonNumber == 1:
			it.Subtitle += " · series premiere"
		case e.EpisodeNumber == 1:
			it.Subtitle += " · premiere"
		case e.Finale == "season" || e.Finale == "series":
			it.Subtitle += " · finale"
		}
		if e.Title != "" && !strings.HasPrefix(strings.ToLower(e.Title), "episode ") {
			it.Subtitle += " · " + e.Title
		}
		if r.Episode.AirDateUtc > 0 && seriesAirTimeKnown(at, e.AirDate) {
			it.Time = at.Format("15:04")
		} else {
			it.AllDay = true
			it.Time = "all day"
		}
		if e.EpisodeNumber == 1 {
			it.Time = "premiere"
			if !it.AllDay {
				it.Time = at.Format("15:04")
			}
		}
		aired := e.AirDateUtc <= now.UnixMilli()
		switch q, inQueue := epQ[e.ID]; {
		case e.FileID != nil:
			it.State, it.Tag = "ondisk", "● on disk"
		case inQueue:
			it.State, it.Progress = "downloading", q.progress
			it.Tag = fmt.Sprintf("◐ %d%% · eta %s", int(q.progress*100), clockETA(q.eta))
			if aired {
				it.Time = "aired"
			}
		case aired:
			it.State, it.Tag, it.Time = "aired", "▲ aired · wanted", "aired"
		case at.Sub(now) <= 24*time.Hour:
			it.State, it.Tag = "armed", "○ auto-grab armed"
		default:
			it.State, it.Tag = "waiting", "○ followed"
		}
		out = append(out, it)
	}
	// Films: cinema, digital and physical release days.
	fromDay, toDay := from.In(s.zone()).Format("2006-01-02"), to.In(s.zone()).Add(-time.Second).Format("2006-01-02")
	films, err := s.DB.Q.ListUpcomingFilms(ctx, dbgen.ListUpcomingFilmsParams{From: fromDay, To: toDay})
	if err != nil {
		return nil, fmt.Errorf("list upcoming films: %w", err)
	}
	for _, f := range films {
		if f.Monitored == 0 {
			continue
		}
		for _, rel := range []struct{ date, word string }{{f.CinemaRelease, "cinema"}, {f.DigitalRelease, "digital"}, {f.PhysicalRelease, "Blu-ray"}} {
			if rel.date < fromDay || rel.date > toDay || rel.date == "" {
				continue
			}
			day, _ := time.ParseInLocation("2006-01-02", rel.date, s.zone())
			it := Item{Kind: "film", ItemID: f.ID, Title: f.Title, At: day.UnixMilli(), AllDay: true, Time: rel.word,
				Href: "/films/" + strconv.FormatInt(f.ID, 10), PosterPath: f.PosterPath, runtime: f.Runtime, overview: f.Overview}
			it.Subtitle = rel.word + " release"
			if f.Year > 0 {
				it.Subtitle = fmt.Sprintf("%s release · %d", rel.word, f.Year)
			}
			switch q, inQueue := filmQ[f.ID]; {
			case f.FileID != nil:
				it.State, it.Tag = "ondisk", "● on disk"
			case inQueue:
				it.State, it.Progress = "downloading", q.progress
				it.Tag = fmt.Sprintf("◐ %d%% · eta %s", int(q.progress*100), clockETA(q.eta))
			default:
				it.State, it.Tag = "waiting", "○ followed"
			}
			out = append(out, it)
		}
	}
	albums, err := s.albumItems(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out = append(out, albums...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At < out[j].At
		}
		return out[i].Title < out[j].Title
	})
	return out, nil
}

// seriesAirTimeKnown is false when an episode's moment is just its date's
// midnight (no air time known).
func seriesAirTimeKnown(at time.Time, date string) bool {
	return at.Format("2006-01-02") != date || at.Hour() != 0 || at.Minute() != 0
}

// Week builds the Forecast for days starting at from.
func (s *Service) Week(ctx context.Context, from time.Time, days int) (Forecast, error) {
	if days <= 0 {
		days = 7
	}
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, s.zone())
	to := from.AddDate(0, 0, days)
	items, err := s.Items(ctx, from, to)
	if err != nil {
		return Forecast{}, err
	}
	warnings, err := s.Warnings(ctx)
	if err != nil {
		return Forecast{}, err
	}
	byItem := map[string]Warning{}
	for _, w := range warnings {
		byItem[w.ItemKind+":"+strconv.FormatInt(w.ItemID, 10)+":"+strconv.FormatInt(w.EpisodeID, 10)] = w
	}
	fc := Forecast{From: from.Format("2006-01-02"), To: to.AddDate(0, 0, -1).Format("2006-01-02"), Zone: s.zone().String(),
		Now: s.Clock.Now().UnixMilli(), Warnings: []Warning{}, Advisories: []Advisory{}}
	index := map[string]int{}
	for i := 0; i < days; i++ {
		d := from.AddDate(0, 0, i).Format("2006-01-02")
		index[d] = i
		fc.Days = append(fc.Days, Day{Date: d, Series: []Item{}, Films: []Item{}, Music: []Item{}})
	}
	now := s.Clock.Now().UnixMilli()
	for _, it := range items {
		di, ok := index[time.UnixMilli(it.At).In(s.zone()).Format("2006-01-02")]
		if !ok {
			continue
		}
		kind := "series"
		switch it.Kind {
		case "film":
			kind = "film"
		case "album":
			kind = "album"
		}
		if w, ok := byItem[kind+":"+strconv.FormatInt(it.ItemID, 10)+":"+strconv.FormatInt(it.EpisodeID, 10)]; ok {
			it.WarningID = w.ID
			switch w.Status {
			case "open":
				it.State, it.Tag = "warning", "▲ "+w.Short
				fc.Days[di].Warnings++
			case "fixed":
				it.State, it.Tag = "fixed", "● "+w.FixedShort
			case "dismissed":
				it.Tag = "▲ " + w.Short + " · kept as it is"
			}
		}
		fc.Arrivals++
		if fc.Next == "" && it.At >= now && !it.AllDay {
			fc.Next = time.UnixMilli(it.At).In(s.zone()).Format("15:04")
		}
		switch it.Kind {
		case "episode":
			fc.Days[di].Series = append(fc.Days[di].Series, it)
		case "film":
			fc.Days[di].Films = append(fc.Days[di].Films, it)
		default:
			fc.Days[di].Music = append(fc.Days[di].Music, it)
		}
	}
	for _, w := range warnings {
		if w.Status == "cleared" {
			continue
		}
		fc.Warnings = append(fc.Warnings, w)
	}
	fc.Advisories = s.advisories(ctx, items, warnings)
	return fc, nil
}

// advisories are heads-ups: an indexer resting before something airs, and
// films whose release day is coming with nothing to fix.
func (s *Service) advisories(ctx context.Context, items []Item, warnings []Warning) []Advisory {
	out := []Advisory{}
	now := s.Clock.Now()
	var firstEp *Item
	for i := range items {
		if items[i].Kind == "episode" && items[i].State == "armed" {
			firstEp = &items[i]
			break
		}
	}
	if s.Indexers != nil {
		ixs, _ := s.Indexers.List(ctx)
		enabled, resting := 0, []indexers.Indexer{}
		for _, ix := range ixs {
			if !ix.Enabled || !ix.EnableSearch {
				continue
			}
			enabled++
			if ix.Status.State == indexers.StateBackoff {
				resting = append(resting, ix)
			}
		}
		for _, ix := range resting {
			until := time.UnixMilli(ix.Status.DisabledUntil).In(s.zone())
			// v0.3.3: its own reason (a rate limit isn't an error).
			why := "after errors"
			if ix.Status.Reason == indexers.ReasonRateLimited {
				why = "because it asked to slow down"
			}
			text := fmt.Sprintf("%s is resting until %s, %s.", ix.Name, until.Format("15:04"), why)
			when := "Now"
			if firstEp != nil {
				at := time.UnixMilli(firstEp.At).In(s.zone())
				when = dayWord(at, now.In(s.zone()))
				if until.Before(at) {
					text += fmt.Sprintf(" That's before %s airs, so all %d enabled indexers will be searched at %s.", firstEp.Title, enabled, at.Format("15:04"))
				} else {
					text += fmt.Sprintf(" %s airs at %s, while it's still resting: %d of %d indexers will be searched.", firstEp.Title, at.Format("15:04"), enabled-1, enabled)
				}
			}
			out = append(out, Advisory{When: when, Text: text, Link: "Indexers", Href: "/indexers"})
		}
	}
	warned := map[int64]bool{}
	for _, w := range warnings {
		if w.ItemKind == "film" && w.Status == "open" {
			warned[w.ItemID] = true
		}
	}
	for _, it := range items {
		if it.Kind != "film" || it.State != "waiting" || it.Time != "digital" || warned[it.ItemID] {
			continue
		}
		at := time.UnixMilli(it.At).In(s.zone())
		out = append(out, Advisory{When: dayWord(at, now.In(s.zone())),
			Text: fmt.Sprintf("%s gets its digital release. It's followed and will be searched from 00:00.", it.Title),
			Link: "Open film", Href: it.Href})
	}
	return out
}

func dayWord(at, now time.Time) string {
	d0 := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	d1 := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
	switch int(d1.Sub(d0).Hours() / 24) {
	case 0:
		if at.Hour() >= 18 {
			return "Tonight"
		}
		return "Today"
	case 1:
		return "Tomorrow"
	}
	return at.Format("Mon 2")
}
