package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Home for the household (F25 decision 4, v0.3.0): everyone lands on Home,
// and a member's is their own. It is built here, apart from the owner's
// Overview, so that nothing an admin sees can be in it: no Needs you, no
// harbour board, no instruments, and only the viewer's own requests. The
// page can't show what the answer doesn't carry. Kids see only titles
// within their limit (the filter Discover and the library use).

const (
	// homeReady is the most cards "Ready for you" carries; homeRecent the
	// same for "New in the library".
	homeReady  = 20
	homeRecent = 20
)

// GetHome implements GET /home.
func (s *Server) GetHome(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requirePage(w, r, users.PageOverview)
	if !ok {
		return
	}
	ctx := r.Context()
	out := apigen.HomeView{Ready: []apigen.LibraryCard{}, Requests: []apigen.LibraryCard{}, Recent: []apigen.LibraryCard{}, Flights: []apigen.Flight{}}
	u, err := s.actor(ctx, p)
	if err != nil {
		s.fail(w, r, "load your account", err)
		return
	}
	vf := s.viewFilter(ctx, p)
	allowed := func(cert string) bool { return vf.Unlimited() || vf.Allows(cert) }
	seeFilms, seeSeries := s.canSee(ctx, p, users.PageFilms), s.canSee(ctx, p, users.PageSeries)
	seeDiscover := s.canSee(ctx, p, users.PageDiscover)
	// Where a title opens: its page (one for every title since v0.3.2),
	// when the viewer has its library page or Discover; else nowhere (the
	// card still says where it stands).
	href := func(kind string, _, tmdbID int64) string {
		if tmdbID > 0 && (seeDiscover || (kind == "film" && seeFilms) || (kind == "series" && seeSeries)) {
			return titleHref(kind, tmdbID)
		}
		return ""
	}
	type title struct {
		name, poster, backdrop, cert, overview string
		year, runtime, tmdbID                  int64
		rating                                 float64
		hasFile                                bool
	}
	lookup := func(kind string, id int64) (title, bool) {
		switch kind {
		case "film":
			f, err := s.DB.Q.GetFilm(ctx, id)
			if err != nil || !allowed(f.Certification) {
				return title{}, false
			}
			return title{f.Title, f.PosterPath, f.BackdropPath, f.Certification, f.Overview, f.Year, f.Runtime, f.TmdbID, f.Rating, f.FileID != nil}, true
		case "series":
			sr, err := s.DB.Q.GetSeries(ctx, id)
			if err != nil || !allowed(sr.Certification) {
				return title{}, false
			}
			return title{sr.Title, sr.PosterPath, sr.BackdropPath, sr.Certification, sr.Overview, sr.Year, sr.Runtime, sr.TmdbID, sr.Rating, true}, true
		}
		return title{}, false
	}
	seen := map[string]bool{}
	key := func(kind string, id int64) string { return kind + ":" + strconv.FormatInt(id, 10) }
	setHero := func(kind string, id int64, t title, reason string) {
		if out.Hero != nil || t.backdrop == "" {
			return
		}
		out.Hero = &apigen.HomeHero{Kind: apigen.HomeHeroKind(kind), Id: id, Title: t.name, Year: t.year, Certification: t.cert,
			Runtime: t.runtime, Rating: float32(t.rating), Overview: t.overview, BackdropPath: t.backdrop, PosterPath: t.poster,
			Href: href(kind, id, t.tmdbID), Reason: apigen.HomeHeroReason(reason)}
	}

	// The download queue, to say "on its way" for a request that is moving.
	moving := map[string]float64{}
	var byTitle map[string]downloads.QueueItem
	if queue, err := s.Downloads.Queue(ctx); err == nil {
		byTitle = queueByTitle(queue)
		for _, q := range queue {
			if q.Status == "blocked" {
				continue // a stuck download is the owner's to see, not the household's
			}
			kind, id := q.ItemKind, q.ItemID
			if kind == "episode" {
				if ep, err := s.DB.Q.GetEpisode(ctx, id); err == nil {
					kind, id = "series", ep.SeriesID
				}
			}
			moving[key(kind, id)] = max(moving[key(kind, id)], q.Progress)
		}
	}

	// The viewer's own requests: the ones that arrived are ready for them,
	// the rest are on their way. Never anyone else's.
	if s.Requests != nil {
		mine, _ := s.Requests.List(ctx, u, requests.Filter{UserID: u.ID, Limit: 60})
		for _, v := range mine {
			if (v.Kind != "film" && v.Kind != "series") || v.User.ID != u.ID {
				continue
			}
			switch v.Status {
			case requests.Declined:
				continue
			case requests.Available:
				if v.ItemID == nil || seen[key(v.Kind, *v.ItemID)] || len(out.Ready) >= homeReady {
					continue
				}
				t, ok := lookup(v.Kind, *v.ItemID)
				if !ok {
					continue
				}
				seen[key(v.Kind, *v.ItemID)] = true
				c := newCard(v.Kind, *v.ItemID, t.name, href(v.Kind, *v.ItemID, t.tmdbID))
				c.PosterPath, c.BackdropPath, c.Year, c.Playable = t.poster, t.backdrop, t.year, true
				// Ready for you: all here, so the badge is quiet and the line says when it docked.
				say(&c, badgeHere)
				c.Meta = "You asked"
				c.At, c.AtWord = v.AvailableAt, apigen.LibraryCardAtWordDocked
				out.Ready = append(out.Ready, c)
				setHero(v.Kind, *v.ItemID, t, "yours")
			default:
				c := newCard(v.Kind, v.ID, v.Title, "/requests")
				if !s.canSee(ctx, p, users.PageRequests) {
					c.Href = ""
				}
				c.PosterPath, c.Year, c.Meta = v.PosterPath, v.Year, v.Next
				switch {
				case v.Status == requests.Pending:
					say(&c, badgeAsked)
				case v.Status == requests.Failed:
					// Nothing found yet: still wanted, and the line says why.
					say(&c, badgeWanted)
					if v.Reason != "" {
						c.Meta = v.Reason
					}
				case v.Waiting:
					say(&c, badgeNotOutYet)
				default:
					say(&c, badgeAskedMoving)
					if v.ItemID != nil {
						if pr, ok := moving[key(v.Kind, *v.ItemID)]; ok {
							atSea(&c, pr)
						}
					}
				}
				out.Requests = append(out.Requests, c)
				if fl := requestFlight(v, byTitle, false, href(v.Kind, 0, v.TMDbID)); fl != nil {
					out.Flights = append(out.Flights, *fl)
				}
			}
		}
	}

	// Then the latest arrivals the viewer can watch, one card a title.
	arrivals, _ := s.DB.Q.RecentArrivals(ctx, 120)
	for _, a := range arrivals {
		if len(out.Ready) >= homeReady {
			break
		}
		kind, id := a.ItemKind, a.ItemID
		meta := "Film"
		if kind == "episode" {
			kind, id = "series", a.SeriesID
			var data struct {
				Label string `json:"label"`
			}
			_ = json.Unmarshal([]byte(a.DataJson), &data)
			meta = data.Label
			if meta == "" {
				meta = "Series"
			}
		}
		if (kind != "film" && kind != "series") || id == 0 || seen[key(kind, id)] {
			continue
		}
		t, ok := lookup(kind, id)
		if !ok {
			continue
		}
		seen[key(kind, id)] = true
		c := newCard(kind, id, t.name, href(kind, id, t.tmdbID))
		c.PosterPath, c.BackdropPath, c.Year, c.Playable = t.poster, t.backdrop, t.year, true
		say(&c, badgeHere)
		c.Meta = meta
		c.At, c.AtWord = a.At, apigen.LibraryCardAtWordDocked
		out.Ready = append(out.Ready, c)
		setHero(kind, id, t, "new")
	}

	// New in the library, for a viewer with a library page: the newest
	// titles added that have something to watch and aren't already above.
	type added struct {
		at   int64
		card apigen.LibraryCard
	}
	var fresh []added
	if seeFilms {
		films, _ := s.DB.Q.ListRecentlyAddedFilms(ctx, 60)
		for _, f := range films {
			if f.FileID == nil || seen[key("film", f.ID)] || !allowed(f.Certification) {
				continue
			}
			c := newCard("film", f.ID, f.Title, href("film", f.ID, f.TmdbID))
			c.PosterPath, c.BackdropPath, c.Year, c.Playable = f.PosterPath, f.BackdropPath, f.Year, true
			say(&c, badgeHere)
			c.Meta = "Film"
			fresh = append(fresh, added{f.AddedAt, c})
		}
	}
	if seeSeries {
		list, series, _ := s.seriesList(ctx, vf)
		for _, row := range list.Items {
			if row.OnDisk == 0 || seen[key("series", row.Id)] {
				continue
			}
			c := seriesCard(row, series[row.Id])
			c.Href = href("series", row.Id, row.TmdbId)
			say(&c, badgeHere)
			c.Progress, c.At, c.AtWord = -1, 0, apigen.LibraryCardAtWordEmpty
			c.Meta = count(row.Seasons, "season", "seasons")
			fresh = append(fresh, added{series[row.Id].AddedAt, c})
		}
	}
	sort.SliceStable(fresh, func(i, j int) bool { return fresh[i].at > fresh[j].at })
	for _, f := range fresh {
		if len(out.Recent) >= homeRecent {
			break
		}
		out.Recent = append(out.Recent, f.card)
	}
	// Ready for you and New in the library are the viewer's own library:
	// "● Here" is quiet there, and the line under a card says when it docked.
	out.Ready, out.Recent = quiet(out.Ready), quiet(out.Recent)
	writeJSON(w, http.StatusOK, out)
}
