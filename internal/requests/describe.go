package requests

import (
	"context"
	"strconv"
	"sync"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// What a title is to the household (Ask, ⌘K and Discover, F2). The web
// shows each with a symbol and a word.
const (
	StateAvailable   = "available"   // ● in the library, ready to watch
	StateDownloading = "downloading" // ◐ found and downloading (Progress)
	StateRequested   = "requested"   // ◐ someone asked; waiting for approval or release
	StateComing      = "coming"      // ◐ in the library, being searched for
	StateMissing     = "missing"     // ○ not here: free to ask for
)

// certWorkers bounds the TMDB look-ups for a kids account's titles (each
// is cached for 12 h; the TMDB limiter still paces them).
const certWorkers = 6

// fromLibrary is what the library knows about a title (no TMDB call).
func (s *Service) fromLibrary(ctx context.Context, kind string, tmdbID int) (Lookup, bool) {
	l := Lookup{Kind: kind, TMDbID: tmdbID}
	switch kind {
	case "film":
		f, err := s.DB.Q.GetFilmByTMDB(ctx, int64(tmdbID))
		if err != nil {
			return l, false
		}
		l.Title, l.Year, l.PosterPath, l.Certification = f.Title, int(f.Year), f.PosterPath, f.Certification
		l.ItemID, l.Monitored, l.HasFile = f.ID, f.Monitored != 0, f.FileID != nil
		l.SearchNote = f.LastSearchNote
		return l, true
	case "series":
		sr, err := s.DB.Q.GetSeriesByTMDB(ctx, int64(tmdbID))
		if err != nil {
			return l, false
		}
		l.Title, l.Year, l.PosterPath, l.Certification = sr.Title, int(sr.Year), sr.PosterPath, sr.Certification
		l.ItemID, l.Monitored = sr.ID, sr.Monitored != 0
		l.SearchNote = sr.LastSearchNote
		if eps, err := s.DB.Q.ListEpisodes(ctx, sr.ID); err == nil {
			seen := map[int]bool{}
			for _, e := range eps {
				if !seen[int(e.SeasonNumber)] && e.SeasonNumber > 0 {
					seen[int(e.SeasonNumber)] = true
					l.Seasons = append(l.Seasons, int(e.SeasonNumber))
				}
			}
		}
		return l, true
	}
	return l, false
}

func titleKey(kind string, tmdbID int64) string {
	return kind + ":" + strconv.FormatInt(tmdbID, 10)
}

// Describe fills in each title's state for viewer — in the library, on
// its way, asked for, or free to ask for — and what the viewer can do
// about it (Action, Note). A kids account doesn't get titles above its
// certification limit: titles not in the library are looked up on TMDB
// for their certification, and any doubt (unrated, TMDB unreachable)
// hides them. Ask, ⌘K and Discover all use it, so a title reads the same
// everywhere. Titles keep their order.
func (s *Service) Describe(ctx context.Context, viewer users.User, in []AskResult) []AskResult {
	if len(in) == 0 {
		return []AskResult{}
	}
	country := s.Users.Country(ctx)
	kids := viewer.Role == users.RoleKids
	libs := make([]Lookup, len(in))
	found := make([]bool, len(in))
	for i, r := range in {
		libs[i], found[i] = s.fromLibrary(ctx, r.Kind, r.TMDbID)
	}
	certs := make([]string, len(in))
	for i := range in {
		certs[i] = libs[i].Certification
	}
	if kids {
		// Titles outside the library: ask TMDB (cached) for the rating.
		var wg sync.WaitGroup
		sem := make(chan struct{}, certWorkers)
		for i, r := range in {
			if found[i] {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(i int, r AskResult) {
				defer wg.Done()
				defer func() { <-sem }()
				if l, err := s.lookup(ctx, r.Kind, r.TMDbID); err == nil {
					certs[i] = l.Certification
				}
			}(i, r)
		}
		wg.Wait()
	}

	// Open requests, in one go.
	open := map[string]dbgen.Request{}
	if rs, err := s.DB.Q.ListOpenRequests(ctx); err == nil {
		for _, r := range rs {
			k := titleKey(r.Kind, r.TmdbID)
			if _, ok := open[k]; !ok {
				open[k] = r
			}
		}
	}
	var asked []dbgen.Request
	for _, r := range in {
		if o, ok := open[titleKey(r.Kind, int64(r.TMDbID))]; ok {
			asked = append(asked, o)
		}
	}
	views := map[string]View{}
	if len(asked) > 0 {
		if vs, err := s.views(ctx, viewer, asked); err == nil {
			for _, v := range vs {
				views[titleKey(v.Kind, v.TMDbID)] = v
			}
		}
	}
	seeAll := viewer.IsAdmin() || viewer.Can(users.PermSeeOthers)

	out := make([]AskResult, 0, len(in))
	for i, r := range in {
		if kids && !users.CertAllowed(country, viewer.MaxCertification, certs[i]) {
			continue
		}
		l := libs[i]
		r.ItemID, r.InLibrary, r.Available, r.Request, r.Progress, r.SearchNote = 0, false, false, nil, 0, ""
		if found[i] {
			r.ItemID = l.ItemID
			r.InLibrary = l.ItemID != 0 && (l.Monitored || l.HasFile)
			r.Available = l.HasFile
			if r.Kind == "series" {
				r.Available = s.seriesOnDisk(ctx, l.ItemID)
			}
			// Why nothing was grabbed may name an indexer or a profile, which
			// household members never see: only the owner and admins get it.
			if r.InLibrary && !r.Available && viewer.IsAdmin() {
				r.SearchNote = l.SearchNote
			}
		}
		if v, ok := views[titleKey(r.Kind, int64(r.TMDbID))]; ok {
			if !seeAll && !v.Mine && !v.Voted {
				v.User = Person{Name: "someone"}
				v.Votes = []Person{}
			}
			r.Request = &v
		}
		r.State = StateMissing
		switch {
		case r.Available:
			r.State = StateAvailable
		case r.ItemID != 0 && s.downloading(ctx, &r):
			r.State = StateDownloading
		case r.Request != nil:
			r.State = StateRequested
		case r.InLibrary:
			r.State = StateComing
		}
		s.action(viewer, &r)
		out = append(out, r)
	}
	return out
}

// downloading reports an active download for the title, and its progress.
func (s *Service) downloading(ctx context.Context, r *AskResult) bool {
	dl, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: r.Kind, ItemID: r.ItemID})
	if err != nil {
		return false
	}
	r.Progress = dl.Progress
	return true
}
