package users

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// Pages a member or kids account can be given (field notes F7, v0.2.1).
// The owner and admins always see every page.
const (
	PageDiscover = "discover"
	PageRequests = "requests"
	PageOverview = "overview"
	PageFilms    = "films"
	PageSeries   = "series"
	PageMusic    = "music"
	PageForecast = "forecast"
)

// AllPages in the order the user page lists them.
var AllPages = []string{PageDiscover, PageRequests, PageOverview, PageFilms, PageSeries, PageMusic, PageForecast}

// PageLabels name the pages on the user page and in messages.
var PageLabels = map[string]string{
	// v0.3.0 (F25): "overview" is labelled Home and "forecast" Coming up.
	// The codes and the addresses stay as they were.
	PageDiscover: "Discover", PageRequests: "Requests", PageOverview: "Home", PageFilms: "Films",
	PageSeries: "Series", PageMusic: "Music", PageForecast: "Coming up",
}

// DefaultPages are a role's pages until the owner changes them: everything
// for the owner and admins; Discover, Requests and Home for everyone else
// (Home since v0.3.0, F25: every user lands on it).
func DefaultPages(role string) []string {
	if role == RoleOwner || role == RoleAdmin {
		return slices.Clone(AllPages)
	}
	return []string{PageDiscover, PageRequests, PageOverview}
}

// DefaultLanding is where a role arrives: Home (the page "overview") for
// everyone, since v0.3.0. The owner can still pick another landing page
// for one person in People.
func DefaultLanding(string) string {
	return PageOverview
}

// AccessOf works out a user row's pages and landing page.
func AccessOf(u dbgen.User) (pages []string, landing string) {
	if u.Role == RoleOwner || u.Role == RoleAdmin {
		return DefaultPages(u.Role), DefaultLanding(u.Role)
	}
	pages = DefaultPages(u.Role)
	if strings.TrimSpace(u.PagesJson) != "" {
		var stored []string
		if json.Unmarshal([]byte(u.PagesJson), &stored) == nil {
			pages = orderPages(stored)
		}
	}
	landing = u.LandingPage
	if landing == "" {
		landing = DefaultLanding(u.Role)
	}
	if !slices.Contains(pages, landing) {
		landing = ""
		if len(pages) > 0 {
			landing = pages[0]
		}
	}
	return pages, landing
}

// orderPages keeps the known pages, once each, in AllPages order.
func orderPages(in []string) []string {
	out := []string{}
	for _, p := range AllPages {
		if slices.Contains(in, p) {
			out = append(out, p)
		}
	}
	return out
}

// CanSee reports whether the user may open a page.
func (u User) CanSee(page string) bool {
	return u.IsAdmin() || slices.Contains(u.Pages, page)
}

// Access is a user's pages and landing page, read from the user row alone
// (the API checks it on every member request).
func (s *Service) Access(ctx context.Context, id int64) (pages []string, landing string, err error) {
	u, err := s.DB.Q.GetUser(ctx, id)
	if err != nil {
		return nil, "", fmt.Errorf("load user %d: %w", id, err)
	}
	pages, landing = AccessOf(u)
	return pages, landing, nil
}

// pagesPatch validates a change of pages and landing page for a member or
// kids account, and returns what to store.
func pagesPatch(u dbgen.User, pages *[]string, landing *string) (pagesJSON, landingPage string, err error) {
	cur, curLanding := AccessOf(u)
	next := cur
	if pages != nil {
		for _, p := range *pages {
			if PageLabels[p] == "" {
				return "", "", fieldProblem("pages", "Unknown page "+p+".")
			}
		}
		next = orderPages(*pages)
		if len(next) == 0 {
			return "", "", fieldProblem("pages", "Allow at least one page, or they can't open anything but their account.")
		}
	}
	nextLanding := curLanding
	if landing != nil {
		nextLanding = *landing
		if !slices.Contains(next, nextLanding) {
			return "", "", fieldProblem("landingPage", "The landing page must be one of the pages they can open.")
		}
	} else if !slices.Contains(next, nextLanding) {
		nextLanding = next[0] // the old landing page was switched off
	}
	b, _ := json.Marshal(next)
	return string(b), nextLanding, nil
}
