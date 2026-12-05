// Package discover is the household's Discover page (F2, field notes):
// rows of films and series from TMDB — trending, popular, in cinemas, on
// digital, on TV, by genre and "Because you have …" — with each title
// marked in the library, on its way, asked for, or free to ask for. The
// states and the ask itself go through the requests package, the same
// flow as Ask, ⌘K and the Plex watchlist, so quotas, approval and the
// kids' certification limit hold everywhere.
package discover

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

const (
	// minFill: a row asks TMDB for further pages until it has this many
	// titles (a kids account's rows lose the titles above its limit)…
	minFill = 10
	// … but asks for at most this many pages per answer.
	maxPages = 3
	// castShown is how much of the cast the detail lists.
	castShown = 12
	// seedsShown is how many "Because you have …" rows a page gets.
	seedsShown = 2
)

// Service builds Discover.
type Service struct {
	DB       *db.DB
	TMDB     *tmdb.Client
	Requests *requests.Service
	Users    *users.Service
	Clock    clock.Clock
	// LogoReads reports whether a title's logo art (a TMDB path) reads on a
	// dark ground (v0.3.2); nil means no logo art is used.
	LogoReads func(ctx context.Context, path string) bool
}

// Row is one row of Discover.
type Row struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Kind of titles in it: all, film or series.
	Kind string `json:"kind"`
	// Seed is the library title behind "Because you have …".
	Seed *Seed `json:"seed"`
	// Genre is the TMDB genre of a genre row (0 otherwise).
	Genre int `json:"genre"`
}

// Seed is a library title that recommendations start from.
type Seed struct {
	Kind   string `json:"kind"`
	TMDbID int    `json:"tmdbId"`
	ItemID int64  `json:"itemId"`
	Title  string `json:"title"`
}

// Genre is a genre chip.
type Genre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // film | series
}

// Index is the list of rows for a tab, and the genre chips.
type Index struct {
	Kind   string  `json:"kind"`
	Rows   []Row   `json:"rows"`
	Genres []Genre `json:"genres"`
	// Studios are the library's top studios and networks (v0.3.0).
	Studios []Studio `json:"studios"`
}

// Item is one title in a row: the Ask state plus the artwork and rating.
type Item struct {
	requests.AskResult
	BackdropPath string  `json:"backdropPath"`
	Rating       float64 `json:"rating"`
	// Date is the release or first air date (YYYY-MM-DD, or "").
	Date string `json:"date"`
}

// RowPage is a row's titles.
type RowPage struct {
	Row
	Items []Item `json:"items"`
	Page  int    `json:"page"`
	// NextPage continues the row (0 = the end).
	NextPage int `json:"nextPage"`
}

// spec is how a row is fetched.
type spec struct {
	Row
	// def is the kind of a TMDB list that doesn't say (film or series).
	def   string
	fetch func(ctx context.Context, page int) (tmdb.Page, error)
}

func problem(status int, title, detail, fix string) error {
	return &library.Problem{Status: status, Title: title, Detail: detail, Fix: fix}
}

// notFound is the answer for a row or title that doesn't exist, or that
// the viewer may not see (kids aren't told which).
func notFound() error {
	return problem(http.StatusNotFound, "Not here", "There's nothing to show for that.", "Go back to Discover.")
}

// ready checks there is a TMDB key, wording the fix for the viewer.
func (s *Service) ready(ctx context.Context, viewer users.User) error {
	if s.TMDB != nil && s.TMDB.Key != nil && strings.TrimSpace(s.TMDB.Key(ctx)) != "" {
		return nil
	}
	return s.tmdbProblem(viewer, tmdb.ErrNoKey)
}

func (s *Service) tmdbProblem(viewer users.User, err error) error {
	var p *library.Problem
	switch {
	case errors.As(err, &p):
		return err
	case errors.Is(err, tmdb.ErrNoKey):
		// A setting not made yet, not a fault: 422 as the films lookup answers,
		// so the logs don't fill with errors before a key is set.
		if viewer.IsAdmin() {
			return problem(http.StatusUnprocessableEntity, "TMDB isn't set up", "Discover needs your TMDB API key to list films and series.",
				"Add the key under Settings · General · Metadata. It's free from themoviedb.org.")
		}
		return problem(http.StatusUnprocessableEntity, "TMDB isn't set up", "Discover can't list anything until the owner adds a TMDB key.",
			"Ask the owner to add it under Settings · General.")
	case errors.Is(err, tmdb.ErrNotFound):
		return problem(http.StatusNotFound, "Not on TMDB", "TMDB doesn't know that title.", "Go back to Discover.")
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return problem(http.StatusGatewayTimeout, "TMDB is slow", "TMDB took too long to answer.", "Try again in a moment.")
	}
	return problem(http.StatusBadGateway, "TMDB didn't answer", "Couldn't reach TMDB just now.", "Try again in a moment.")
}

// Kind normalises a tab: all, film or series.
func Kind(k string) (string, error) {
	switch k {
	case "", "all":
		return "all", nil
	case "film", "series":
		return k, nil
	}
	return "", &library.Problem{Status: http.StatusUnprocessableEntity, Title: "Films or series", Detail: "Pick all, films or series.", Field: "kind"}
}

// Genres Discover opens with, when the viewer hasn't picked one. Names
// are TMDB's (used when TMDB's genre list can't be read).
type defaultGenre struct {
	kind string
	id   int
	name string
}

var (
	adultGenres = map[string][]defaultGenre{
		"all":    {{"film", 35, "Comedy"}, {"series", 80, "Crime"}, {"film", 878, "Science Fiction"}},
		"film":   {{"film", 28, "Action"}, {"film", 35, "Comedy"}, {"film", 878, "Science Fiction"}},
		"series": {{"series", 35, "Comedy"}, {"series", 80, "Crime"}, {"series", 10765, "Sci-Fi & Fantasy"}},
	}
	kidsGenres = map[string][]defaultGenre{
		"all":    {{"film", 10751, "Family"}, {"film", 16, "Animation"}, {"series", 10762, "Kids"}},
		"film":   {{"film", 10751, "Family"}, {"film", 16, "Animation"}, {"film", 35, "Comedy"}},
		"series": {{"series", 10762, "Kids"}, {"series", 16, "Animation"}, {"series", 10751, "Family"}},
	}
)

func media(kind string) string {
	if kind == "series" {
		return "tv"
	}
	return "movie"
}

func kindWord(kind string) string {
	if kind == "series" {
		return "series"
	}
	return "films"
}

// Index lists the rows of a tab (all, film or series) for viewer.
func (s *Service) Index(ctx context.Context, viewer users.User, kind string) (Index, error) {
	kind, err := Kind(kind)
	if err != nil {
		return Index{}, err
	}
	if err := s.ready(ctx, viewer); err != nil {
		return Index{}, err
	}
	ids := []string{"trending-" + kind}
	for _, sd := range s.seeds(ctx, viewer, kind) {
		ids = append(ids, fmt.Sprintf("because-%s-%d", sd.Kind, sd.TMDbID))
	}
	switch kind {
	case "all":
		ids = append(ids, "popular-film", "popular-series", "cinemas", "coming-soon", "digital", "on-tv")
	case "film":
		ids = append(ids, "popular-film", "cinemas", "coming-soon", "digital")
	case "series":
		ids = append(ids, "popular-series", "on-tv")
	}
	defaults := adultGenres[kind]
	if viewer.Role == users.RoleKids {
		defaults = kidsGenres[kind]
	}
	for _, g := range defaults {
		ids = append(ids, fmt.Sprintf("genre-%s-%d", g.kind, g.id))
	}
	out := Index{Kind: kind, Rows: make([]Row, 0, len(ids)), Genres: []Genre{}, Studios: s.studios(ctx, viewer, kind)}
	for _, id := range ids {
		sp, err := s.spec(ctx, viewer, id)
		if err != nil {
			continue
		}
		out.Rows = append(out.Rows, sp.Row)
	}
	for _, k := range []string{"film", "series"} {
		if kind != "all" && kind != k {
			continue
		}
		gs, err := s.TMDB.Genres(ctx, media(k))
		if err != nil {
			continue
		}
		for _, g := range gs {
			out.Genres = append(out.Genres, Genre{ID: g.ID, Name: g.Name, Kind: k})
		}
	}
	return out, nil
}

// seeds are the newest arrivals the viewer may see, for "Because you
// have …": the newest film and the newest series on the "all" tab, the
// two newest of the kind otherwise.
func (s *Service) seeds(ctx context.Context, viewer users.User, kind string) []Seed {
	country := s.Users.Country(ctx)
	allowed := func(cert string) bool {
		return viewer.Role != users.RoleKids || users.CertAllowed(country, viewer.MaxCertification, cert)
	}
	films := func(n int) []Seed {
		var out []Seed
		seen := map[int64]bool{}
		add := func(f dbgen.Film) {
			if len(out) < n && !seen[f.ID] && f.TmdbID > 0 && allowed(f.Certification) {
				seen[f.ID] = true
				out = append(out, Seed{Kind: "film", TMDbID: int(f.TmdbID), ItemID: f.ID, Title: f.Title})
			}
		}
		if rows, err := s.DB.Q.RecentImportHistory(ctx, dbgen.RecentImportHistoryParams{ItemKind: "film", Lim: 40}); err == nil {
			for _, h := range rows {
				if f, err := s.DB.Q.GetFilm(ctx, h.ItemID); err == nil {
					add(f)
				}
			}
		}
		if len(out) < n {
			if fs, err := s.DB.Q.ListRecentlyAddedFilms(ctx, 40); err == nil {
				for _, f := range fs {
					add(f)
				}
			}
		}
		return out
	}
	series := func(n int) []Seed {
		var out []Seed
		seen := map[int64]bool{}
		add := func(sr dbgen.Series) {
			if len(out) < n && !seen[sr.ID] && sr.TmdbID > 0 && allowed(sr.Certification) {
				seen[sr.ID] = true
				out = append(out, Seed{Kind: "series", TMDbID: int(sr.TmdbID), ItemID: sr.ID, Title: sr.Title})
			}
		}
		if rows, err := s.DB.Q.RecentImportHistory(ctx, dbgen.RecentImportHistoryParams{ItemKind: "episode", Lim: 120}); err == nil {
			for _, h := range rows {
				if h.SeriesID == 0 || seen[h.SeriesID] {
					continue
				}
				if sr, err := s.DB.Q.GetSeries(ctx, h.SeriesID); err == nil {
					add(sr)
				}
			}
		}
		if len(out) < n {
			if all, err := s.DB.Q.ListAllSeries(ctx); err == nil {
				sort.SliceStable(all, func(i, j int) bool { return all[i].AddedAt > all[j].AddedAt })
				for _, sr := range all {
					add(sr)
				}
			}
		}
		return out
	}
	switch kind {
	case "film":
		return films(seedsShown)
	case "series":
		return series(seedsShown)
	}
	return append(films(1), series(1)...)
}

// spec parses a row id.
func (s *Service) spec(ctx context.Context, viewer users.User, id string) (spec, error) {
	row := func(title, kind string) Row { return Row{ID: id, Title: title, Kind: kind} }
	list := func(title, kind, def string, fetch func(ctx context.Context, page int) (tmdb.Page, error)) (spec, error) {
		return spec{Row: row(title, kind), def: def, fetch: fetch}, nil
	}
	switch id {
	case "trending-all":
		return list("Trending this week", "all", "", func(ctx context.Context, p int) (tmdb.Page, error) { return s.TMDB.Trending(ctx, "all", p) })
	case "trending-film":
		return list("Trending this week", "film", "film", func(ctx context.Context, p int) (tmdb.Page, error) { return s.TMDB.Trending(ctx, "movie", p) })
	case "trending-series":
		return list("Trending this week", "series", "series", func(ctx context.Context, p int) (tmdb.Page, error) { return s.TMDB.Trending(ctx, "tv", p) })
	case "popular-film":
		return list("Popular films", "film", "film", func(ctx context.Context, p int) (tmdb.Page, error) { return s.TMDB.MovieList(ctx, "popular", p) })
	case "popular-series":
		return list("Popular series", "series", "series", func(ctx context.Context, p int) (tmdb.Page, error) { return s.TMDB.TVList(ctx, "popular", p) })
	case "cinemas":
		return list("In cinemas now", "film", "film", func(ctx context.Context, p int) (tmdb.Page, error) { return s.TMDB.MovieList(ctx, "now_playing", p) })
	case "coming-soon":
		return list("Coming soon", "film", "film", func(ctx context.Context, p int) (tmdb.Page, error) { return s.TMDB.MovieList(ctx, "upcoming", p) })
	case "digital":
		// Out on digital lately or soon: the ones that can be fetched now
		// or within the month.
		now := s.Clock.Now()
		q := tmdb.DiscoverQuery{Digital: true, From: now.AddDate(0, 0, -42).Format("2006-01-02"), To: now.AddDate(0, 0, 30).Format("2006-01-02")}
		return list("New on digital", "film", "film", func(ctx context.Context, p int) (tmdb.Page, error) { return s.TMDB.DiscoverMovies(ctx, q, p) })
	case "on-tv":
		return list("On TV this week", "series", "series", func(ctx context.Context, p int) (tmdb.Page, error) { return s.TMDB.TVList(ctx, "on_the_air", p) })
	}
	prefix, kind, n, ok := parseID(id)
	if !ok {
		return spec{}, notFound()
	}
	switch prefix {
	case "because":
		sd, ok := s.seed(ctx, viewer, kind, n)
		if !ok {
			return spec{}, notFound()
		}
		sp := spec{Row: row("Because you have "+sd.Title, kind), def: kind,
			fetch: func(ctx context.Context, p int) (tmdb.Page, error) {
				return s.TMDB.Recommendations(ctx, media(kind), n, p)
			}}
		sp.Seed = &sd
		return sp, nil
	case "like":
		return list("More like this", kind, kind, func(ctx context.Context, p int) (tmdb.Page, error) {
			return s.TMDB.Recommendations(ctx, media(kind), n, p)
		})
	case "studio", "network":
		// A studio's films or a network's series, most popular first.
		if (prefix == "studio") != (kind == "film") {
			return spec{}, notFound()
		}
		q := tmdb.DiscoverQuery{Company: n}
		if kind == "series" {
			q = tmdb.DiscoverQuery{Network: n}
		}
		return spec{Row: row(s.studioName(ctx, kind, n), kind), def: kind, fetch: func(ctx context.Context, p int) (tmdb.Page, error) {
			if kind == "series" {
				return s.TMDB.DiscoverTV(ctx, q, p)
			}
			return s.TMDB.DiscoverMovies(ctx, q, p)
		}}, nil
	case "genre":
		name := s.genreName(ctx, kind, n)
		if name == "" {
			return spec{}, notFound()
		}
		q := tmdb.DiscoverQuery{Genre: n, MinVotes: 20}
		sp := spec{Row: row(name+" "+kindWord(kind), kind), def: kind, fetch: func(ctx context.Context, p int) (tmdb.Page, error) {
			if kind == "series" {
				return s.TMDB.DiscoverTV(ctx, q, p)
			}
			return s.TMDB.DiscoverMovies(ctx, q, p)
		}}
		sp.Genre = n
		return sp, nil
	}
	return spec{}, notFound()
}

// parseID splits "because-film-812011" into its parts.
func parseID(id string) (prefix, kind string, n int, ok bool) {
	parts := strings.Split(id, "-")
	if len(parts) != 3 || (parts[1] != "film" && parts[1] != "series") {
		return "", "", 0, false
	}
	n, err := strconv.Atoi(parts[2])
	if err != nil || n <= 0 {
		return "", "", 0, false
	}
	return parts[0], parts[1], n, true
}

// seed is a library title the viewer may see.
func (s *Service) seed(ctx context.Context, viewer users.User, kind string, tmdbID int) (Seed, bool) {
	country := s.Users.Country(ctx)
	allowed := func(cert string) bool {
		return viewer.Role != users.RoleKids || users.CertAllowed(country, viewer.MaxCertification, cert)
	}
	switch kind {
	case "film":
		if f, err := s.DB.Q.GetFilmByTMDB(ctx, int64(tmdbID)); err == nil && allowed(f.Certification) {
			return Seed{Kind: kind, TMDbID: tmdbID, ItemID: f.ID, Title: f.Title}, true
		}
	case "series":
		if sr, err := s.DB.Q.GetSeriesByTMDB(ctx, int64(tmdbID)); err == nil && allowed(sr.Certification) {
			return Seed{Kind: kind, TMDbID: tmdbID, ItemID: sr.ID, Title: sr.Title}, true
		}
	}
	return Seed{}, false
}

func (s *Service) genreName(ctx context.Context, kind string, id int) string {
	if gs, err := s.TMDB.Genres(ctx, media(kind)); err == nil {
		for _, g := range gs {
			if g.ID == id {
				return g.Name
			}
		}
		return ""
	}
	for _, list := range []map[string][]defaultGenre{adultGenres, kidsGenres} {
		for _, gs := range list {
			for _, g := range gs {
				if g.kind == kind && g.id == id {
					return g.name
				}
			}
		}
	}
	return ""
}

// RowPage answers one row, from TMDB page page on.
func (s *Service) RowPage(ctx context.Context, viewer users.User, id string, page int) (RowPage, error) {
	if page < 1 || page > tmdb.MaxPage {
		return RowPage{}, &library.Problem{Status: http.StatusUnprocessableEntity, Title: "No such page",
			Detail: fmt.Sprintf("Pages run from 1 to %d.", tmdb.MaxPage), Field: "page"}
	}
	if err := s.ready(ctx, viewer); err != nil {
		return RowPage{}, err
	}
	sp, err := s.spec(ctx, viewer, id)
	if err != nil {
		return RowPage{}, err
	}
	out := RowPage{Row: sp.Row, Items: []Item{}, Page: page}
	seen := map[string]bool{}
	p := page
	for fetched := 0; fetched < maxPages; fetched++ {
		pg, err := sp.fetch(ctx, p)
		if err != nil {
			if fetched == 0 {
				return RowPage{}, s.tmdbProblem(viewer, err)
			}
			out.NextPage = p // try this page again on the next scroll
			break
		}
		out.Items = append(out.Items, s.items(ctx, viewer, sp, pg.Results, seen)...)
		last := pg.TotalPages
		if last > tmdb.MaxPage {
			last = tmdb.MaxPage
		}
		if p >= last {
			out.NextPage = 0
			break
		}
		p++
		out.NextPage = p
		if len(out.Items) >= minFill {
			break
		}
	}
	return out, nil
}

// items turns TMDB list entries into described titles: no people, no
// adult titles, nothing without a poster, no repeats.
func (s *Service) items(ctx context.Context, viewer users.User, sp spec, list []tmdb.ListItem, seen map[string]bool) []Item {
	extra := map[string]tmdb.ListItem{}
	var asks []requests.AskResult
	for _, it := range list {
		kind := it.Kind(sp.def)
		if kind == "" || it.Adult || it.PosterPath == "" || it.ID <= 0 {
			continue
		}
		if sp.Kind != "all" && kind != sp.Kind {
			continue
		}
		key := kind + ":" + strconv.Itoa(it.ID)
		if seen[key] {
			continue
		}
		seen[key] = true
		extra[key] = it
		asks = append(asks, requests.AskResult{Kind: kind, TMDbID: it.ID, Title: it.DisplayTitle(), Year: it.Year(),
			Overview: it.Overview, PosterPath: it.PosterPath})
	}
	described := s.Requests.Describe(ctx, viewer, asks)
	out := make([]Item, 0, len(described))
	for _, a := range described {
		it := extra[a.Kind+":"+strconv.Itoa(a.TMDbID)]
		out = append(out, Item{AskResult: a, BackdropPath: it.BackdropPath, Rating: it.VoteAverage, Date: it.Date()})
	}
	return out
}
