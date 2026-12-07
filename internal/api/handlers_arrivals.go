package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// F3 · a more cinematic Overview (v0.2.2): the Docked hero, the Harbour
// board, the poster tint and the This week numbers. The board's codes
// (inflight, taxiing, landed) read At sea, Unloading and Docked in the UI.

const (
	landedSlides  = 8              // the hero cross-fades through at most this many
	landedOnBoard = 6              // landed rows on the board
	landedWindow  = 24 * time.Hour // how long a landed title stays on the board
	arrivalsScan  = 60             // recent imports looked at (the 10k p95 budget)
	weekSpan      = 7 * 24 * time.Hour
)

// shortQuality is the short word for a quality: 2160p, REMUX, FLAC.
func shortQuality(name string) string {
	qq, ok := quality.ByName(name)
	switch {
	case ok && qq.Source == quality.SourceAudio:
		return strings.ToUpper(strings.SplitN(decision.MusicFormatLabel(qq, 0, 0), " ", 2)[0])
	case ok && qq.Modifier == quality.ModRemux:
		return "REMUX"
	case ok && qq.Resolution > 0:
		return fmt.Sprintf("%dp", qq.Resolution)
	}
	return name
}

func qualityNameOf(id int64) string {
	if q, ok := quality.ByID(int(id)); ok {
		return q.Name
	}
	return ""
}

// arrival is one import, by the title it belongs to.
type arrival struct {
	kind  string // film | series | album
	id    int64
	at    int64
	label string // S02E04 for an episode
	qual  string
	// upgrade is what an upgrade was (REPACK, PROPER, 1080p); empty for a
	// new arrival (item 92: an upgrade read as a new arrival).
	upgrade string
}

func arrivalOf(h dbgen.RecentArrivalsRow) arrival {
	a := arrival{kind: h.ItemKind, id: h.ItemID, at: h.At, qual: qualityNameOf(h.QualityID)}
	if h.Event == "upgraded" {
		a.upgrade = upgradeWord(h.SourceTitle, a.qual, h.ItemKind == "episode")
	}
	if h.ItemKind == "episode" {
		a.kind, a.id = "series", h.SeriesID
		var data struct {
			Label string `json:"label"`
		}
		_ = json.Unmarshal([]byte(h.DataJson), &data)
		a.label = data.Label
	}
	return a
}

// upgradeWord says what an upgrade was: REPACK or PROPER when the release
// says so (the same quality again, fixed), else the quality it came in at.
// A word of the title isn't one ("The Proper Film"), as the engine reads it.
func upgradeWord(release, qualityName string, episode bool) string {
	rev := parser.ParseRevision(release, episode)
	switch {
	case rev.IsRepack:
		return "REPACK"
	case rev.Version > 1:
		return "PROPER"
	}
	return shortQuality(qualityName)
}

// arrivals fills the Overview's landed slides, the Harbour board and the
// poster tint. card gives a title's name and link, or "" when the account
// may not see it.
func (s *Server) arrivals(ctx context.Context, admin bool, queue []downloads.QueueItem,
	info func(kind string, id int64) flightTitle, out *apigen.Overview) {
	now := s.Clock.Now()
	out.Landed, out.Board = []apigen.LandedSlide{}, []apigen.Flight{}

	// The board: delayed first, then at sea, then unloading, then waiting
	// (v0.3.3: each row is the one Flight shape; its state is harbour.go's).
	order := map[apigen.FlightState]int{apigen.FlightStateDelayed: 0, apigen.FlightStateInflight: 1,
		apigen.FlightStateTaxiing: 2, apigen.FlightStateWaiting: 3}
	var lanes [4][]apigen.Flight
	for _, q := range queue {
		t := info(q.ItemKind, q.ItemID)
		if t.title == "" {
			continue
		}
		f := flightOf(q, admin, t)
		i, ok := order[f.State]
		if !ok {
			continue
		}
		lanes[i] = append(lanes[i], f)
	}
	for _, r := range lanes {
		out.Board = append(out.Board, r...)
	}

	// Landed: the board's last 24 h, and the hero's slides.
	rows, err := s.DB.Q.RecentArrivals(ctx, arrivalsScan)
	if err != nil {
		s.log.Warn("read recent arrivals", "err", err)
		return
	}
	onBoard, inHero := map[string]bool{}, map[string]bool{}
	landed := 0
	for _, h := range rows {
		a := arrivalOf(h)
		// Newest first: stop once the hero is full and the board has all the
		// landed rows it shows (or the rest are older than a day).
		if len(out.Landed) >= landedSlides && (landed >= landedOnBoard || now.Sub(time.UnixMilli(a.at)) > landedWindow) {
			break
		}
		key := a.kind + strconv.FormatInt(a.id, 10)
		if a.id == 0 || (onBoard[key] && inHero[key]) {
			continue
		}
		t := info(a.kind, a.id)
		title, poster, href := t.title, t.poster, t.href
		if title == "" {
			onBoard[key], inHero[key] = true, true
			continue
		}
		if !onBoard[key] {
			onBoard[key] = true
			if landed < landedOnBoard && now.Sub(time.UnixMilli(a.at)) <= landedWindow {
				landed++
				f := apigen.Flight{State: apigen.FlightStateLanded, Kind: flightKind(a.kind), Id: a.id, Title: title, Href: href}
				at, qual := a.at, shortQuality(a.qual)
				f.At = &at
				if qual != "" {
					f.Quality = &qual
				}
				if a.label != "" {
					l := a.label
					f.Label = &l
				}
				if a.upgrade != "" {
					u := a.upgrade
					f.Upgrade = &u
				}
				if poster != "" {
					f.PosterPath = &poster
				}
				if t.tmdbID > 0 {
					id := t.tmdbID
					f.TmdbId = &id
				}
				out.Board = append(out.Board, f)
			}
		}
		if !inHero[key] {
			inHero[key] = true
			if a.kind == "album" || len(out.Landed) >= landedSlides {
				continue
			}
			sl := apigen.LandedSlide{Kind: apigen.LandedSlideKind(a.kind), Id: a.id, Title: title, Label: a.label,
				Quality: shortQuality(a.qual), At: a.at, PosterPath: poster, Href: href}
			if a.upgrade != "" {
				u := a.upgrade
				sl.Upgrade = &u
			}
			if a.kind == "film" {
				f, err := s.DB.Q.GetFilm(ctx, a.id)
				if err != nil {
					continue
				}
				sl.Year, sl.BackdropPath, sl.Playable = int(f.Year), f.BackdropPath, f.FileID != nil
			} else {
				sr, err := s.DB.Q.GetSeries(ctx, a.id)
				if err != nil {
					continue
				}
				sl.Year, sl.BackdropPath, sl.Playable = int(sr.Year), sr.BackdropPath, true
			}
			if sl.BackdropPath == "" {
				continue
			}
			out.Landed = append(out.Landed, sl)
		}
	}

	// The tint follows the latest arrival's poster, unless the owner
	// switched it off (Settings · General · Interface).
	if g, err := s.Settings.General(ctx); err == nil && !g.Interface.PosterTint {
		return
	}
	if s.PosterColours != nil && len(out.Landed) > 0 && out.Landed[0].PosterPath != "" {
		if t, ok := s.PosterColours.Lookup(ctx, out.Landed[0].PosterPath); ok && t.Accent != "" {
			out.Tint = &apigen.OverviewTint{Accent: t.Accent, Light: t.Light, From: out.Landed[0].Title}
		}
	}
}

// GetOverviewWeek implements GET /overview/week: what arrived in the last 7
// days and the 7 before, counting only what the account may see.
func (s *Server) GetOverviewWeek(w http.ResponseWriter, r *http.Request) {
	p, ok := ownerHome(w, r)
	if !ok {
		return
	}
	out, err := s.week(r.Context(), p)
	if err != nil {
		s.fail(w, r, "count this week's arrivals", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) week(ctx context.Context, p auth.Principal) (apigen.WeekNumbers, error) {
	now := s.Clock.Now()
	since, before := now.Add(-weekSpan), now.Add(-2*weekSpan)
	out := apigen.WeekNumbers{Since: since.UnixMilli(), Until: now.UnixMilli()}
	rows, err := s.DB.Q.ImportsBetween(ctx, dbgen.ImportsBetweenParams{Since: before.UnixMilli(), Until: now.UnixMilli() + 1})
	if err != nil {
		return out, err
	}
	vf := s.viewFilter(ctx, p)
	allowed := map[string]bool{}
	may := func(kind string, id int64) bool {
		k := kind + strconv.FormatInt(id, 10)
		if v, ok := allowed[k]; ok {
			return v
		}
		v := s.itemAllowed(ctx, vf, kind, id)
		allowed[k] = v
		return v
	}
	type tally struct {
		c     *apigen.WeekCounts
		seen  map[string]bool
		paths map[string]bool
	}
	cur := tally{&out.Current, map[string]bool{}, map[string]bool{}}
	prev := tally{&out.Previous, map[string]bool{}, map[string]bool{}}
	for _, h := range rows {
		owner := h.ItemKind
		ownerID := h.ItemID
		if h.ItemKind == "episode" {
			owner, ownerID = "series", h.SeriesID
		}
		if !may(owner, ownerID) {
			continue
		}
		t := prev
		if h.At >= since.UnixMilli() {
			t = cur
		}
		key := h.ItemKind + strconv.FormatInt(h.ItemID, 10)
		if !t.seen[key] {
			t.seen[key] = true
			switch h.ItemKind {
			case "film":
				t.c.Films++
			case "episode":
				t.c.Episodes++
			case "album":
				t.c.Albums++
			}
		}
		var data struct {
			Size int64  `json:"size"`
			Path string `json:"path"`
		}
		_ = json.Unmarshal([]byte(h.DataJson), &data)
		// A multi-episode file is recorded once per episode: count it once.
		if data.Path == "" || !t.paths[data.Path] {
			if data.Path != "" {
				t.paths[data.Path] = true
			}
			t.c.Bytes += data.Size
		}
	}
	return out, nil
}
