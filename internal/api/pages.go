package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Page access (field notes F7, v0.2.1): a member or kids account opens only
// the pages the owner allowed, and the APIs behind the others refuse it.
// The owner, admins and API keys see every page.

// canSee reports whether the caller may open one of pages.
func (s *Server) canSee(ctx context.Context, p auth.Principal, pages ...string) bool {
	if p.IsAdmin() || p.Via == "apikey" || s.Users == nil {
		return true
	}
	allowed, _, err := s.Users.Access(ctx, p.UserID)
	if err != nil {
		return false
	}
	for _, pg := range pages {
		if slices.Contains(allowed, pg) {
			return true
		}
	}
	return false
}

// requirePage writes 401 or 403 and returns false unless the caller may
// open one of pages.
func (s *Server) requirePage(w http.ResponseWriter, r *http.Request, pages ...string) (auth.Principal, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, false
	}
	if !s.canSee(r.Context(), p, pages...) {
		pageForbidden(w, pages)
		return p, false
	}
	return p, true
}

// requestActorFor is requestActor for a page: the household account, if
// it may open one of pages.
func (s *Server) requestActorFor(w http.ResponseWriter, r *http.Request, pages ...string) (users.User, bool) {
	u, ok := s.requestActor(w, r)
	if !ok {
		return u, false
	}
	for _, pg := range pages {
		if u.CanSee(pg) {
			return u, true
		}
	}
	pageForbidden(w, pages)
	return u, false
}

// pageForbidden is the plain-words 403 for a page the account can't open.
func pageForbidden(w http.ResponseWriter, pages []string) {
	names := make([]string, len(pages))
	for i, p := range pages {
		names[i] = users.PageLabels[p]
	}
	problem(w, http.StatusForbidden, "Not available to your account",
		fmt.Sprintf("Your account can't open %s.", strings.Join(names, " or ")),
		"Ask the owner to switch it on for you under Settings · Users.")
}

// bannerPage is the page a banner belongs to.
func bannerPage(kind apigen.GetBannerParamsKind) string {
	if kind == "series" {
		return users.PageSeries
	}
	return users.PageFilms
}
