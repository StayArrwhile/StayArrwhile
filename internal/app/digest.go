package app

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/notify"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
)

// digestData gathers the weekly digest (field notes item 102): the week's
// arrivals, one a title with a series' episodes together, what the
// autopilot put right, what needs the owner, the coming week, what's still
// wanted, and disk and indexer health.
func (a *App) digestData(ctx context.Context) (notify.DigestData, error) {
	var d notify.DigestData
	now := a.Clock.Now()
	since := now.Add(-7 * 24 * time.Hour).UnixMilli()
	if err := a.digestArrivals(ctx, since, &d); err != nil {
		return d, err
	}
	var rescued int
	if err := a.DB.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM autopilot_log WHERE at >= ? AND action IN ('rescued', 'healed')`,
		since).Scan(&rescued); err == nil {
		d.Rescued = rescued
	}
	if a.API != nil {
		d.NeedsYou = a.API.NeedsYouTotal(ctx)
	}
	d.Next = a.digestNext(ctx)

	films, _ := a.DB.Q.ListWantedFilms(ctx, dbgen.ListWantedFilmsParams{Now: now.UnixMilli(), Lim: 500})
	eps, _ := a.DB.Q.ListWantedEpisodes(ctx, dbgen.ListWantedEpisodesParams{Now: now.UnixMilli(), Lim: 5000})
	bySeries := map[int64]int{}
	for _, e := range eps {
		bySeries[e.SeriesID]++
	}
	d.WantTotal = len(films) + len(bySeries)
	for i, f := range films {
		if i >= 4 {
			break
		}
		d.Want = append(d.Want, fmt.Sprintf("%s (%d)", f.Title, f.Year))
	}
	ids := make([]int64, 0, len(bySeries))
	for id := range bySeries {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return bySeries[ids[i]] > bySeries[ids[j]] })
	for _, id := range ids {
		if len(d.Want) >= 6 {
			break
		}
		if sr, err := a.DB.Q.GetSeries(ctx, id); err == nil {
			n := bySeries[id]
			d.Want = append(d.Want, fmt.Sprintf("%s · %d %s", sr.Title, n, map[bool]string{true: "episode", false: "episodes"}[n == 1]))
		}
	}
	if total, free, err := system.DiskUsage(a.Config.MediaDir); err == nil {
		d.Sys = append(d.Sys, fmt.Sprintf("%s free of %s on %s", decision.FormatBytes(int64(free)), decision.FormatBytes(int64(total)), a.Config.MediaDir)) //nolint:gosec // fits
	}
	if ixs, err := a.Indexers.List(ctx); err == nil && len(ixs) > 0 {
		// Item 165: answering as Home and System health count it, over the
		// switched-on ones; switched-off ones said apart.
		t := indexers.Count(ixs)
		line := fmt.Sprintf("Indexers %d of %d answering", t.Up, t.On())
		if t.Off > 0 {
			line += fmt.Sprintf(" · %d switched off", t.Off)
		}
		d.Sys = append(d.Sys, line)
	}
	return d, nil
}

// digestArrivals reads the week's imports and upgrades: one entry a title,
// newest first, a series' episodes together ("S1E1–6"), in plain quality
// words. A title counts as upgraded when the week only upgraded it.
func (a *App) digestArrivals(ctx context.Context, since int64, d *notify.DigestData) error {
	rows, err := a.DB.SQL.QueryContext(ctx, `SELECT h.item_kind, h.item_id, h.series_id, h.quality_id, h.event,
	COALESCE(e.season_number, 0), COALESCE(e.episode_number, 0)
FROM history h LEFT JOIN episodes e ON h.item_kind = 'episode' AND e.id = h.item_id
WHERE h.event IN ('imported', 'upgraded') AND h.at >= ?
ORDER BY h.at DESC, h.id DESC LIMIT 5000`, since)
	if err != nil {
		return fmt.Errorf("digest imports: %w", err)
	}
	defer func() { _ = rows.Close() }()
	type entry struct {
		kind     string
		id       int64
		quality  int64
		imported bool
		eps      []notify.SeasonEpisode
	}
	var order []string
	byKey := map[string]*entry{}
	for rows.Next() {
		var kind, event string
		var item, series, q int64
		var season, ep int
		if err := rows.Scan(&kind, &item, &series, &q, &event, &season, &ep); err != nil {
			return fmt.Errorf("digest imports: %w", err)
		}
		if kind == "episode" {
			if series == 0 {
				continue
			}
			kind, item = "series", series
		}
		if kind != "film" && kind != "series" {
			continue
		}
		key := kind + ":" + strconv.FormatInt(item, 10)
		e := byKey[key]
		if e == nil {
			e = &entry{kind: kind, id: item, quality: q}
			byKey[key] = e
			order = append(order, key)
		}
		if event == "imported" {
			e.imported = true
		}
		if season > 0 || ep > 0 {
			e.eps = append(e.eps, notify.SeasonEpisode{Season: season, Episode: ep})
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("digest imports: %w", err)
	}
	for _, key := range order {
		e := byKey[key]
		t := notify.DigestTitle{Kind: e.kind, Upgraded: !e.imported}
		if q, ok := quality.ByID(int(e.quality)); ok {
			t.Quality = quality.Words(q.Name)
		}
		switch e.kind {
		case "film":
			f, err := a.DB.Q.GetFilm(ctx, e.id)
			if err != nil {
				continue // removed since
			}
			t.Title, t.Year, t.Poster, t.Path = f.Title, int(f.Year), f.PosterPath, "/title/film/"+strconv.FormatInt(f.TmdbID, 10)
		case "series":
			sr, err := a.DB.Q.GetSeries(ctx, e.id)
			if err != nil {
				continue
			}
			t.Title, t.Year, t.Poster, t.Path = sr.Title, int(sr.Year), sr.PosterPath, "/title/series/"+strconv.FormatInt(sr.TmdbID, 10)
			t.Episodes = notify.EpisodeRange(e.eps)
		}
		if t.Upgraded {
			d.Upgraded++
		} else {
			d.ArrivedTotal++
		}
		if len(d.Arrived) < 40 {
			d.Arrived = append(d.Arrived, t)
		}
	}
	return nil
}

// episodeCode reads "S1E2" at the start of a forecast item's subtitle.
var episodeCode = regexp.MustCompile(`^S(\d+)E(\d+)`)

// digestNext is the coming week from the forecast, a series' episodes on
// one day together: "Thu 26 · Pride and Prejudice · S1E1–6 · 05:00".
func (a *App) digestNext(ctx context.Context) []string {
	if a.Forecast == nil {
		return nil
	}
	fc, err := a.Forecast.Week(ctx, a.Forecast.Today(), 7)
	if err != nil {
		return nil
	}
	var out []string
	for _, day := range fc.Days {
		t, _ := time.Parse("2006-01-02", day.Date)
		date := t.Format("Mon 2")
		type group struct {
			title, time string
			eps         []notify.SeasonEpisode
			other       []string
		}
		var order []string
		groups := map[string]*group{}
		for _, it := range append(append([]forecastItem(nil), day.Series...), day.Films...) {
			g := groups[it.Title]
			if g == nil {
				g = &group{title: it.Title}
				if it.Time != "" && !it.AllDay {
					g.time = it.Time
				}
				groups[it.Title] = g
				order = append(order, it.Title)
			}
			code := strings.SplitN(it.Subtitle, " · ", 2)[0]
			if m := episodeCode.FindStringSubmatch(code); m != nil {
				s, _ := strconv.Atoi(m[1])
				e, _ := strconv.Atoi(m[2])
				g.eps = append(g.eps, notify.SeasonEpisode{Season: s, Episode: e})
			} else if code != "" {
				g.other = append(g.other, code)
			}
		}
		for _, k := range order {
			g := groups[k]
			parts := []string{date, g.title}
			if eps := notify.EpisodeRange(g.eps); eps != "" {
				parts = append(parts, eps)
			}
			parts = append(parts, g.other...)
			if g.time != "" {
				parts = append(parts, g.time)
			}
			out = append(out, strings.Join(parts, " · "))
		}
	}
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}
