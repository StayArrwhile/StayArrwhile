package api

import (
	"context"
	"net/http"
	"strconv"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/discover"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// v0.3.2: one page per title (field notes F24, F25 phase 2), a person's
// page, a collection's list, and what "Add with…" offers (item 56).

// titleHref is a title's page in the web app: one address for every
// title, by TMDB id (/title/film/812001).
func titleHref(kind string, tmdbID int64) string {
	return "/title/" + kind + "/" + strconv.FormatInt(tmdbID, 10)
}

// kindPage is the library page of a title kind.
func kindPage(kind string) string {
	if kind == "series" {
		return users.PageSeries
	}
	return users.PageFilms
}

// GetTitle implements GET /titles/{kind}/{tmdbId}. Anyone with Discover
// may open any title; a title the library has is also open to whoever has
// that library page. The film's copy is for those with the Films page.
func (s *Server) GetTitle(w http.ResponseWriter, r *http.Request, kind string, tmdbID int) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover, users.PageFilms, users.PageSeries)
	if !ok {
		return
	}
	access := discover.Access{Discover: u.CanSee(users.PageDiscover), Library: u.CanSee(kindPage(kind))}
	ctx, cancel := context.WithTimeout(r.Context(), discoverTimeout)
	defer cancel()
	res, err := s.Discover.TitlePage(ctx, u, kind, tmdbID, access)
	if err != nil {
		s.fail(w, r, "load the title", err)
		return
	}
	if kind == "film" && res.Library && res.ItemID != 0 {
		if f, err := s.DB.Q.GetFilm(ctx, res.ItemID); err == nil {
			if d, err := s.filmDetail(ctx, f); err == nil && d.Copy != nil {
				if !u.IsAdmin() {
					householdCopy(d.Copy)
				}
				res.Copy = d.Copy
			}
		}
	}
	// Where it stands while it is on its way (v0.3.3): the same Flight as
	// the harbour board and Activity show for its download.
	if res.Library && res.ItemID != 0 && s.Downloads != nil {
		if queue, err := s.Downloads.Queue(ctx); err == nil {
			if q, ok := queueByTitle(queue)[kind+":"+strconv.FormatInt(res.ItemID, 10)]; ok {
				f := flightOf(q, u.IsAdmin(), flightTitle{res.Title, res.PosterPath, titleHref(kind, int64(tmdbID)), int64(tmdbID)})
				res.Flight = f
			}
		}
	}
	writeJSON(w, http.StatusOK, res)
}

// pageAccess is what the caller may open, for a page of mixed titles.
func pageAccess(u users.User) discover.PageAccess {
	return discover.PageAccess{Discover: u.CanSee(users.PageDiscover), Films: u.CanSee(users.PageFilms), Series: u.CanSee(users.PageSeries)}
}

// GetPerson implements GET /people/{id}.
func (s *Server) GetPerson(w http.ResponseWriter, r *http.Request, id int) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover, users.PageFilms, users.PageSeries)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), discoverTimeout)
	defer cancel()
	res, err := s.Discover.Person(ctx, u, id, pageAccess(u))
	if err != nil {
		s.fail(w, r, "load the person", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// GetCollection implements GET /collections/{id}.
func (s *Server) GetCollection(w http.ResponseWriter, r *http.Request, id int) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover, users.PageFilms)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), discoverTimeout)
	defer cancel()
	res, err := s.Discover.Collection(ctx, u, id, pageAccess(u))
	if err != nil {
		s.fail(w, r, "load the collection", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// GetAddOptions implements GET /requests/add-options: what the "Add with…"
// dialog offers the caller. Folders, people and the last choice's folder
// are the owner's and admins' alone.
func (s *Server) GetAddOptions(w http.ResponseWriter, r *http.Request, params apigen.GetAddOptionsParams) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover, users.PageRequests, users.PageFilms, users.PageSeries)
	if !ok {
		return
	}
	ctx := r.Context()
	kind := string(params.Kind)
	out := apigen.AddOptions{Kind: apigen.AddOptionsKind(kind), Admin: u.IsAdmin(), Profiles: []apigen.NamedProfile{},
		Folders: []apigen.AddFolder{}, People: []apigen.Person{}, DefaultProfileId: s.Requests.OneClickProfile(ctx, u, kind)}
	if ps, err := s.DB.Q.ListQualityProfiles(ctx); err == nil {
		for _, p := range ps {
			if p.Kind != "music" && u.AllowsProfile(p.ID) {
				out.Profiles = append(out.Profiles, apigen.NamedProfile{Id: p.ID, Name: p.Name})
			}
		}
	}
	if u.IsAdmin() {
		want := map[string]string{"film": "film", "series": "tv"}[kind]
		if rows, err := s.DB.Q.ListRootFolders(ctx); err == nil {
			for _, rf := range rows {
				if rf.Kind != want {
					continue
				}
				// Read only: a page never writes a test file (item 61).
				c := s.Folders.Peek(rf.Path)
				free := c.FreeBytes
				if !c.Exists {
					free = -1
				}
				out.Folders = append(out.Folders, apigen.AddFolder{Id: rf.ID, Path: rf.Path, FreeBytes: free})
			}
		}
		if all, err := s.Users.List(ctx); err == nil {
			// Two accounts can share a name (a local Sam and Plex's Sam):
			// those are told apart by their sign-in name.
			named := map[string]int{}
			for _, p := range all {
				if !p.Suspended {
					named[p.DisplayName]++
				}
			}
			for _, p := range all {
				if p.Suspended {
					continue
				}
				name := p.DisplayName
				if named[name] > 1 && p.Username != "" && p.Username != name {
					name += " (" + p.Username + ")"
				}
				out.People = append(out.People, apigen.Person{Id: p.ID, Name: name})
			}
		}
	}
	if c := s.Requests.LastChoice(ctx, u, kind); c != nil {
		last := apigen.AddChoice{Monitored: c.Monitored, FutureSeasons: c.FutureSeasons, SearchNow: c.SearchNow}
		if c.ProfileID != 0 {
			last.ProfileId = &c.ProfileID
		}
		if c.RootFolderID != 0 && u.IsAdmin() {
			last.RootFolderId = &c.RootFolderID
		}
		out.Last = &last
	}
	writeJSON(w, http.StatusOK, out)
}
