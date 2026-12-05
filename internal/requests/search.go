package requests

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// AskResult is one search result in the household's "Ask for something".
type AskResult struct {
	Kind       string `json:"kind"`
	TMDbID     int    `json:"tmdbId"`
	Title      string `json:"title"`
	Year       int    `json:"year"`
	Overview   string `json:"overview"`
	PosterPath string `json:"posterPath"`
	// InLibrary: on disk (Available) or being fetched.
	InLibrary bool  `json:"inLibrary"`
	Available bool  `json:"available"`
	ItemID    int64 `json:"itemId"`
	// Request is the open request for it, if someone asked.
	Request *View `json:"request"`
	// State: available | downloading | requested | coming | missing (F2).
	State string `json:"state"`
	// Progress of the download, 0–1, when State is downloading.
	Progress float64 `json:"progress"`
	// Action: ask | metoo | asked | open | none.
	Action string `json:"action"`
	// Note explains the state in a few words.
	Note string `json:"note"`
	// SearchNote says why the last automatic search grabbed nothing, while
	// the title is wanted ("needs 20+ seeders · the best had 3").
	SearchNote string `json:"searchNote,omitempty"`
}

// Search finds films and series for the viewer to ask for. Kids only see
// titles within their certification limit.
func (s *Service) Search(ctx context.Context, viewer users.User, term string) ([]AskResult, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return []AskResult{}, nil
	}
	var films []AskResult
	var series []AskResult
	var ferr, serr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		res, err := s.Films.Lookup(ctx, term)
		if err != nil {
			ferr = err
			return
		}
		for i, r := range res {
			if i >= 8 {
				break
			}
			films = append(films, AskResult{Kind: "film", TMDbID: r.TMDbID, Title: r.Title, Year: r.Year, Overview: r.Overview, PosterPath: r.PosterPath, ItemID: r.FilmID})
		}
	}()
	go func() {
		defer wg.Done()
		res, err := s.Series.Lookup(ctx, term)
		if err != nil {
			serr = err
			return
		}
		for i, r := range res {
			if i >= 8 {
				break
			}
			series = append(series, AskResult{Kind: "series", TMDbID: r.TMDbID, Title: r.Title, Year: r.Year, Overview: r.Overview, PosterPath: r.PosterPath, ItemID: r.SeriesID})
		}
	}()
	wg.Wait()
	if ferr != nil && serr != nil {
		return nil, s.tmdbProblem(ferr)
	}
	all := append(films, series...)
	// Library titles first, then by how well the title matches.
	lt := strings.ToLower(term)
	sort.SliceStable(all, func(i, j int) bool {
		a, b := strings.HasPrefix(strings.ToLower(all[i].Title), lt), strings.HasPrefix(strings.ToLower(all[j].Title), lt)
		return a && !b
	})
	return s.Describe(ctx, viewer, all), nil
}

func (s *Service) seriesOnDisk(ctx context.Context, id int64) bool {
	eps, err := s.DB.Q.ListEpisodes(ctx, id)
	if err != nil {
		return false
	}
	for _, e := range eps {
		if e.FileID != nil {
			return true
		}
	}
	return false
}

func (s *Service) action(viewer users.User, r *AskResult) {
	switch {
	case r.Request != nil && (r.Request.Mine || r.Request.Voted):
		r.Action = "asked"
		r.Note = "you asked · " + statusWord(r.Request)
	case r.Request != nil:
		r.Action = "metoo"
		r.Note = r.Request.User.Name + " already asked · " + statusWord(r.Request)
	case r.Available:
		r.Action = "open"
		r.Note = "in the library"
	case r.InLibrary:
		r.Action = "open"
		r.Note = "on its way · being searched for"
		if r.SearchNote != "" {
			r.Note = "on its way · " + r.SearchNote
		}
	case !viewer.Can(kindPerm(r.Kind)):
		r.Action = "none"
		r.Note = "asking for " + kindWord(r.Kind, 2) + " is off for you"
	default:
		r.Action = "ask"
		r.Note = "not in the library"
	}
	if r.SearchNote != "" && r.Request != nil {
		r.Note += " · " + r.SearchNote
	}
}

func statusWord(v *View) string {
	switch v.Status {
	case Pending:
		return "waiting for approval"
	case Approved:
		if v.Waiting {
			return "approved · waiting for release"
		}
		return "approved"
	case Searching:
		return "searching"
	}
	return v.Status
}
