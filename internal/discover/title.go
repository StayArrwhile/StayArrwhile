package discover

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"

	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// CastMember is one person in the detail's cast.
type CastMember struct {
	Name        string `json:"name"`
	Character   string `json:"character"`
	ProfilePath string `json:"profilePath"`
}

// Season is a series' season in the detail, with what the library has.
type Season struct {
	Number   int    `json:"number"`
	Name     string `json:"name"`
	Episodes int    `json:"episodes"`
	AirDate  string `json:"airDate"`
	// OnDisk counts its episodes with a file.
	OnDisk int `json:"onDisk"`
	// Followed: in the library and monitored.
	Followed bool `json:"followed"`
	// Requested: part of an open request.
	Requested bool `json:"requested"`
}

// Detail is the detail panel: the title's state, facts, cast and seasons.
type Detail struct {
	Item
	// Runtime in minutes (a typical episode for a series).
	Runtime       int      `json:"runtime"`
	Certification string   `json:"certification"`
	Genres        []string `json:"genres"`
	// Status in TMDB's words: Released, In Production, Returning Series…
	Status  string `json:"status"`
	Network string `json:"network"`
	// Cinema and Digital release dates of a film (YYYY-MM-DD, or "").
	Cinema  string       `json:"cinema"`
	Digital string       `json:"digital"`
	Cast    []CastMember `json:"cast"`
	Seasons []Season     `json:"seasons"`
}

// Title answers the detail panel for a film or series. A kids account
// gets "not here" for a title above its limit.
func (s *Service) Title(ctx context.Context, viewer users.User, kind string, tmdbID int) (Detail, error) {
	if kind != "film" && kind != "series" {
		return Detail{}, notFound()
	}
	if tmdbID <= 0 {
		return Detail{}, notFound()
	}
	if err := s.ready(ctx, viewer); err != nil {
		return Detail{}, err
	}
	country := s.Users.Country(ctx)
	d := Detail{Genres: []string{}, Cast: []CastMember{}, Seasons: []Season{}}
	ask := requests.AskResult{Kind: kind, TMDbID: tmdbID}
	switch kind {
	case "film":
		m, err := s.TMDB.Movie(ctx, tmdbID)
		if err != nil {
			return Detail{}, s.tmdbProblem(viewer, err)
		}
		dates := m.Dates(country)
		ask.Title, ask.Year, ask.Overview, ask.PosterPath = m.Title, m.Year(), m.Overview, m.PosterPath
		d.BackdropPath, d.Rating, d.Date = m.BackdropPath, m.VoteAverage, m.ReleaseDate
		d.Runtime, d.Certification, d.Genres, d.Status = m.Runtime, dates.Certification, m.GenreNames(), m.Status
		d.Cinema, d.Digital = dates.Cinema, dates.Digital
		d.Network = m.Studio()
	case "series":
		t, err := s.TMDB.TV(ctx, tmdbID)
		if err != nil {
			return Detail{}, s.tmdbProblem(viewer, err)
		}
		ask.Title, ask.Year, ask.Overview, ask.PosterPath = t.Name, t.Year(), t.Overview, t.PosterPath
		d.BackdropPath, d.Rating, d.Date = t.BackdropPath, t.VoteAverage, t.FirstAirDate
		d.Runtime, d.Certification, d.Genres, d.Status = t.Runtime(), t.Certification(country), t.GenreNames(), t.Status
		d.Network = t.Network()
		for _, se := range t.Seasons {
			if se.SeasonNumber > 0 {
				d.Seasons = append(d.Seasons, Season{Number: se.SeasonNumber, Name: se.Name, Episodes: se.EpisodeCount, AirDate: se.AirDate})
			}
		}
	}
	if d.Genres == nil {
		d.Genres = []string{}
	}
	described := s.Requests.Describe(ctx, viewer, []requests.AskResult{ask})
	if len(described) == 0 {
		return Detail{}, notFound()
	}
	d.AskResult = described[0]
	if cr, err := s.TMDB.Credits(ctx, media(kind), tmdbID); err == nil {
		for i, c := range cr.Cast {
			if i >= castShown {
				break
			}
			d.Cast = append(d.Cast, CastMember{Name: c.Name, Character: c.Character, ProfilePath: c.ProfilePath})
		}
	}
	if kind == "series" {
		s.seasonsInLibrary(ctx, &d)
	}
	return d, nil
}

// seasonsInLibrary marks what the library has of each season, and which
// seasons are asked for.
func (s *Service) seasonsInLibrary(ctx context.Context, d *Detail) {
	byNum := reindex(d.Seasons)
	if d.ItemID != 0 {
		if eps, err := s.DB.Q.ListEpisodes(ctx, d.ItemID); err == nil {
			for _, e := range eps {
				n := int(e.SeasonNumber)
				if n <= 0 {
					continue
				}
				if _, ok := byNum[n]; !ok {
					// The library knows a season TMDB doesn't list (yet).
					d.Seasons = append(d.Seasons, Season{Number: n, Name: "Season " + strconv.Itoa(n)})
					byNum = reindex(d.Seasons)
				}
				se := byNum[n]
				if e.FileID != nil {
					se.OnDisk++
				}
				if e.Monitored != 0 {
					se.Followed = true
				}
			}
		}
	}
	open, err := s.DB.Q.ListOpenRequests(ctx)
	if err != nil {
		return
	}
	for _, r := range open {
		if r.Kind != "series" || r.TmdbID != int64(d.TMDbID) {
			continue
		}
		var seasons []int
		_ = json.Unmarshal([]byte(r.SeasonsJson), &seasons)
		markRequested(d, seasons)
	}
	sort.Slice(d.Seasons, func(i, j int) bool { return d.Seasons[i].Number < d.Seasons[j].Number })
}

func markRequested(d *Detail, seasons []int) {
	if len(seasons) == 0 {
		// The whole series was asked for.
		for i := range d.Seasons {
			d.Seasons[i].Requested = true
		}
		return
	}
	for _, n := range seasons {
		for i := range d.Seasons {
			if d.Seasons[i].Number == n {
				d.Seasons[i].Requested = true
			}
		}
	}
}

func reindex(ss []Season) map[int]*Season {
	m := make(map[int]*Season, len(ss))
	for i := range ss {
		m[ss[i].Number] = &ss[i]
	}
	return m
}
