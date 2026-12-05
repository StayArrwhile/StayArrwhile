package discover

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"unicode"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// One page per title (v0.3.2, field notes F24, F25 decision 3): a title in
// the library and a title that isn't are the same page, so this answers
// both. For a library title the library's own facts stand in when TMDB
// can't be reached, so the page never depends on TMDB being up.

// writersShown is how many writers follow the cast.
const writersShown = 2

// Access is what the viewer may open (the API works it out from F7's pages).
type Access struct {
	// Discover: the Discover page, so any title on TMDB.
	Discover bool
	// Library: the library page of this kind (Films or Series).
	Library bool
}

// TitlePerson is one of the cast or crew, in the order the page shows them.
type TitlePerson struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Role        string `json:"role"`
	Crew        bool   `json:"crew"`
	ProfilePath string `json:"profilePath"`
}

// TitleCollection is the collection a film belongs to, with what the
// library has of it.
type TitleCollection struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Here  int    `json:"here"`
	Total int    `json:"total"`
}

// TitleDetail is a title's page.
type TitleDetail struct {
	Detail
	Tagline          string `json:"tagline"`
	OriginalLanguage string `json:"originalLanguage"`
	Physical         string `json:"physical"`
	LastAired        string `json:"lastAired"`
	IMDbID           string `json:"imdbId"`
	// LogoPath is logo art that reads on a dark ground ("" = the text title).
	LogoPath string `json:"logoPath"`
	// TrailerURL is a link out to YouTube; the app never loads it.
	TrailerURL string           `json:"trailerUrl"`
	StudioID   int              `json:"studioId"`
	People     []TitlePerson    `json:"people"`
	Collection *TitleCollection `json:"collection"`
	// Copy is a film's file in words; the API fills it in for viewers who
	// may open Films.
	Copy any `json:"copy"`
	// Library: the library has it and the viewer may open that library page.
	Library  bool    `json:"library"`
	Specials *Season `json:"specials"`
	// Flight is where it stands while on its way (v0.3.3); the API fills it.
	Flight any `json:"flight,omitempty"`
}

func forbidden() error {
	return problem(http.StatusForbidden, "Not available to your account", "Your account can't open that title.",
		"Ask the owner to switch Discover on for you under Settings · Users.")
}

// words turns a stored language name ("english") into words ("English").
func words(lang string) string {
	if lang == "" || lang == "unknown" {
		return ""
	}
	r := []rune(lang)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// TitlePage answers a title's page. A kids account gets "not here" for a
// title above its limit; an account without Discover gets only titles the
// library has, and only with that library page.
func (s *Service) TitlePage(ctx context.Context, viewer users.User, kind string, tmdbID int, access Access) (TitleDetail, error) {
	if (kind != "film" && kind != "series") || tmdbID <= 0 {
		return TitleDetail{}, notFound()
	}
	var film *dbgen.Film
	var series *dbgen.Series
	switch kind {
	case "film":
		if f, err := s.DB.Q.GetFilmByTMDB(ctx, int64(tmdbID)); err == nil {
			film = &f
		}
	case "series":
		if sr, err := s.DB.Q.GetSeriesByTMDB(ctx, int64(tmdbID)); err == nil {
			series = &sr
		}
	}
	inLibrary := film != nil || series != nil
	if !access.Discover && (!inLibrary || !access.Library) {
		return TitleDetail{}, forbidden()
	}
	if !inLibrary {
		if err := s.ready(ctx, viewer); err != nil {
			return TitleDetail{}, err
		}
	}
	country := s.Users.Country(ctx)
	out := TitleDetail{Detail: Detail{Genres: []string{}, Cast: []CastMember{}, Seasons: []Season{}}, People: []TitlePerson{}}
	d := &out.Detail
	ask := requests.AskResult{Kind: kind, TMDbID: tmdbID}
	collection := 0
	collectionName := ""
	switch kind {
	case "film":
		m, err := s.TMDB.Movie(ctx, tmdbID)
		switch {
		case err == nil:
			dates := m.Dates(country)
			ask.Title, ask.Year, ask.Overview, ask.PosterPath = m.Title, m.Year(), m.Overview, m.PosterPath
			d.BackdropPath, d.Rating, d.Date = m.BackdropPath, m.VoteAverage, m.ReleaseDate
			d.Runtime, d.Certification, d.Genres, d.Status = m.Runtime, dates.Certification, m.GenreNames(), m.Status
			d.Cinema, d.Digital, out.Physical = dates.Cinema, dates.Digital, dates.Physical
			d.Network, out.StudioID = m.Studio(), m.StudioID()
			out.Tagline, out.IMDbID = m.Tagline, m.IMDbID
			out.OriginalLanguage = words(decision.LanguageFromISO(m.OriginalLanguage))
			if c := m.BelongsToCollection; c != nil && c.ID > 0 {
				collection, collectionName = c.ID, c.Name
			}
		case film != nil:
			// TMDB can't be reached: the library's own facts.
			f := *film
			ask.Title, ask.Year, ask.Overview, ask.PosterPath = f.Title, int(f.Year), f.Overview, f.PosterPath
			d.BackdropPath, d.Rating, d.Date = f.BackdropPath, f.Rating, f.CinemaRelease
			d.Runtime, d.Certification, d.Status = int(f.Runtime), f.Certification, f.TmdbStatus
			_ = json.Unmarshal([]byte(f.GenresJson), &d.Genres)
			d.Cinema, d.Digital, out.Physical = f.CinemaRelease, f.DigitalRelease, f.PhysicalRelease
			d.Network, out.Tagline, out.IMDbID = f.Studio, f.Tagline, f.ImdbID
			out.OriginalLanguage = words(f.OriginalLanguage)
			collection = int(f.CollectionID)
		default:
			return TitleDetail{}, s.tmdbProblem(viewer, err)
		}
	case "series":
		t, err := s.TMDB.TV(ctx, tmdbID)
		switch {
		case err == nil:
			ask.Title, ask.Year, ask.Overview, ask.PosterPath = t.Name, t.Year(), t.Overview, t.PosterPath
			d.BackdropPath, d.Rating, d.Date = t.BackdropPath, t.VoteAverage, t.FirstAirDate
			d.Runtime, d.Certification, d.Genres, d.Status = t.Runtime(), t.Certification(country), t.GenreNames(), t.Status
			d.Network, out.StudioID = t.Network(), t.NetworkID()
			out.Tagline, out.IMDbID, out.LastAired = t.Tagline, t.ExternalIDs.IMDbID, t.LastAirDate
			out.OriginalLanguage = words(decision.LanguageFromISO(t.OriginalLanguage))
			for _, se := range t.Seasons {
				row := Season{Number: se.SeasonNumber, Name: se.Name, Episodes: se.EpisodeCount, AirDate: se.AirDate}
				if se.SeasonNumber > 0 {
					d.Seasons = append(d.Seasons, row)
				} else if se.SeasonNumber == 0 && se.EpisodeCount > 0 {
					row.Name = "Specials"
					out.Specials = &row
				}
			}
		case series != nil:
			sr := *series
			ask.Title, ask.Year, ask.Overview, ask.PosterPath = sr.Title, int(sr.Year), sr.Overview, sr.PosterPath
			d.BackdropPath, d.Rating = sr.BackdropPath, sr.Rating
			d.Runtime, d.Certification, d.Status = int(sr.Runtime), sr.Certification, sr.TmdbStatus
			_ = json.Unmarshal([]byte(sr.GenresJson), &d.Genres)
			d.Network, out.IMDbID = sr.Network, sr.ImdbID
			out.OriginalLanguage = words(sr.OriginalLanguage)
		default:
			return TitleDetail{}, s.tmdbProblem(viewer, err)
		}
	}
	if d.Genres == nil {
		d.Genres = []string{}
	}
	described := s.Requests.Describe(ctx, viewer, []requests.AskResult{ask})
	if len(described) == 0 {
		return TitleDetail{}, notFound()
	}
	d.AskResult = described[0]
	out.Library = inLibrary && access.Library
	if !access.Discover {
		// The studio's page is Discover's.
		out.StudioID = 0
	}
	s.people(ctx, kind, tmdbID, &out)
	if kind == "series" {
		s.seasonsInLibrary(ctx, d)
		s.specialsInLibrary(ctx, &out)
	}
	if collection > 0 {
		out.Collection = s.collectionOf(ctx, viewer, collection, collectionName)
	}
	return out, nil
}

// people fills in the cast and crew, the trailer and the logo art: one
// cached TMDB call, and the page is whole without it.
func (s *Service) people(ctx context.Context, kind string, tmdbID int, out *TitleDetail) {
	ex, err := s.TMDB.Extras(ctx, media(kind), tmdbID)
	if err != nil {
		return
	}
	lang := "en"
	if s.TMDB.Language != nil {
		if l := s.TMDB.Language(ctx); len(l) >= 2 {
			lang = strings.ToLower(l[:2])
		}
	}
	if key := ex.Trailer(lang); key != "" {
		out.TrailerURL = "https://www.youtube.com/watch?v=" + key
	}
	if logo := ex.Logo(lang); logo != "" && s.LogoReads != nil && s.LogoReads(ctx, logo) {
		out.LogoPath = logo
	}
	seen := map[int]bool{}
	add := func(p TitlePerson) {
		if p.ID <= 0 || p.Name == "" || seen[p.ID] {
			return
		}
		seen[p.ID] = true
		out.People = append(out.People, p)
	}
	// The director first (a series' creators), then the cast, then the writers.
	if kind == "series" {
		for _, c := range ex.CreatedBy {
			add(TitlePerson{ID: c.ID, Name: c.Name, Role: "Creator", Crew: true, ProfilePath: c.ProfilePath})
		}
	}
	for _, c := range ex.Credits.Crew {
		if c.Job == "Director" && kind == "film" {
			add(TitlePerson{ID: c.ID, Name: c.Name, Role: "Director", Crew: true, ProfilePath: c.ProfilePath})
		}
	}
	cast := append([]tmdb.CastMember(nil), ex.Credits.Cast...)
	sort.SliceStable(cast, func(i, j int) bool { return cast[i].Order < cast[j].Order })
	for i, c := range cast {
		if i >= castShown {
			break
		}
		out.Cast = append(out.Cast, CastMember{Name: c.Name, Character: c.Character, ProfilePath: c.ProfilePath})
		add(TitlePerson{ID: c.ID, Name: c.Name, Role: c.Character, ProfilePath: c.ProfilePath})
	}
	writers := 0
	for _, c := range ex.Credits.Crew {
		if writers >= writersShown {
			break
		}
		if c.Department == "Writing" && !seen[c.ID] {
			add(TitlePerson{ID: c.ID, Name: c.Name, Role: "Writer", Crew: true, ProfilePath: c.ProfilePath})
			writers++
		}
	}
}

// specialsInLibrary counts what the library has of a series' specials.
func (s *Service) specialsInLibrary(ctx context.Context, out *TitleDetail) {
	if out.ItemID == 0 {
		return
	}
	eps, err := s.DB.Q.ListEpisodes(ctx, out.ItemID)
	if err != nil {
		return
	}
	n, onDisk, followed := 0, 0, false
	for _, e := range eps {
		if e.SeasonNumber != 0 {
			continue
		}
		n++
		if e.FileID != nil {
			onDisk++
		}
		if e.Monitored != 0 {
			followed = true
		}
	}
	if n == 0 {
		return
	}
	if out.Specials == nil {
		out.Specials = &Season{Number: 0, Name: "Specials", Episodes: n}
	}
	out.Specials.OnDisk, out.Specials.Followed = onDisk, followed
}

// collectionOf says what the library has of a collection, as the viewer may
// see it. The total comes from the stored collection (0 when not read yet).
func (s *Service) collectionOf(ctx context.Context, viewer users.User, id int, name string) *TitleCollection {
	c := &TitleCollection{ID: id, Name: library.CollectionName(name)}
	if row, err := s.DB.Q.GetCollection(ctx, int64(id)); err == nil {
		c.Name = library.CollectionName(row.Name)
		c.Total = len(library.CollectionParts(row))
	} else if !errors.Is(err, context.Canceled) && name == "" {
		return nil
	}
	country := s.Users.Country(ctx)
	if films, err := s.DB.Q.ListFilmsOfCollection(ctx, int64(id)); err == nil {
		for _, f := range films {
			if viewer.Role != users.RoleKids || users.CertAllowed(country, viewer.MaxCertification, f.Certification) {
				c.Here++
			}
		}
	}
	if c.Total < c.Here {
		c.Total = c.Here
	}
	return c
}
