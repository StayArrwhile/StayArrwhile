package api

import (
	"context"
	"net/http"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// discoverTimeout bounds a Discover answer: a cold row may ask TMDB for a
// few pages, and a kids account's row for each title's certification.
const discoverTimeout = 20 * time.Second

// GetDiscover implements GET /discover (F2): the rows of a tab.
func (s *Server) GetDiscover(w http.ResponseWriter, r *http.Request, params apigen.GetDiscoverParams) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover)
	if !ok {
		return
	}
	kind := ""
	if params.Kind != nil {
		kind = string(*params.Kind)
	}
	ctx, cancel := context.WithTimeout(r.Context(), discoverTimeout)
	defer cancel()
	idx, err := s.Discover.Index(ctx, u, kind)
	if err != nil {
		s.fail(w, r, "list Discover's rows", err)
		return
	}
	writeJSON(w, http.StatusOK, idx)
}

// GetDiscoverRow implements GET /discover/rows/{row}.
func (s *Server) GetDiscoverRow(w http.ResponseWriter, r *http.Request, row string, params apigen.GetDiscoverRowParams) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover)
	if !ok {
		return
	}
	page := 1
	if params.Page != nil {
		page = *params.Page
	}
	ctx, cancel := context.WithTimeout(r.Context(), discoverTimeout)
	defer cancel()
	res, err := s.Discover.RowPage(ctx, u, row, page)
	if err != nil {
		s.fail(w, r, "load a Discover row", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// GetDiscoverTitle implements GET /discover/titles/{kind}/{tmdbId}.
func (s *Server) GetDiscoverTitle(w http.ResponseWriter, r *http.Request, kind string, tmdbID int) {
	u, ok := s.requestActorFor(w, r, users.PageDiscover)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), discoverTimeout)
	defer cancel()
	res, err := s.Discover.Title(ctx, u, kind, tmdbID)
	if err != nil {
		s.fail(w, r, "load the title", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
