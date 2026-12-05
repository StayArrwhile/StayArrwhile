package discover

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// A person's page and a collection's list (v0.3.2, F24). Both are lists of
// titles, described like every other list: a kids account sees only titles
// inside its limit, and an account without Discover sees only what the
// library has, on the library pages it may open.

const (
	// creditsShown is how many of a person's titles their page lists.
	creditsShown = 60
	// bioLength is about how much of a biography the page shows.
	bioLength = 600
)

// PageAccess is what the viewer may open, for a page of mixed titles.
type PageAccess struct {
	Discover bool
	Films    bool
	Series   bool
}

func (a PageAccess) library(kind string) bool {
	if kind == "series" {
		return a.Series
	}
	return a.Films
}

// keep drops what the viewer may not see: without Discover, only titles
// the library has, of a kind whose library page they may open.
func (a PageAccess) keep(it requests.AskResult) bool {
	return a.Discover || (it.ItemID != 0 && a.library(it.Kind))
}

// PersonTitle is one of a person's titles, with what they did on it.
type PersonTitle struct {
	Item
	Role string `json:"role"`
}

// PersonPage is a person: a few lines and their titles, the library's first.
type PersonPage struct {
	ID          int           `json:"id"`
	Name        string        `json:"name"`
	ProfilePath string        `json:"profilePath"`
	KnownFor    string        `json:"knownFor"`
	Biography   string        `json:"biography"`
	Born        string        `json:"born"`
	Died        string        `json:"died"`
	Here        int           `json:"here"`
	Titles      []PersonTitle `json:"titles"`
}

// shortBio is the biography's first paragraph, cut at a sentence when long.
func shortBio(b string) string {
	b = strings.TrimSpace(b)
	if i := strings.IndexByte(b, '\n'); i > 0 {
		b = strings.TrimSpace(b[:i])
	}
	r := []rune(b)
	if len(r) <= bioLength {
		return b
	}
	s := string(r[:bioLength])
	if i := strings.LastIndex(s, ". "); i > bioLength/2 {
		return s[:i+1]
	}
	return strings.TrimSpace(s) + "…"
}

// crewJobs are the jobs worth a line on a person's page, in words.
var crewJobs = map[string]string{
	"Director": "Director", "Creator": "Creator", "Screenplay": "Writer", "Writer": "Writer", "Story": "Writer",
	"Novel": "Writer", "Executive Producer": "Executive producer", "Producer": "Producer",
	"Director of Photography": "Director of photography", "Original Music Composer": "Composer",
}

// Person answers a person's page.
func (s *Service) Person(ctx context.Context, viewer users.User, id int, access PageAccess) (PersonPage, error) {
	if id <= 0 {
		return PersonPage{}, notFound()
	}
	if !access.Discover && !access.Films && !access.Series {
		return PersonPage{}, forbidden()
	}
	if err := s.ready(ctx, viewer); err != nil {
		return PersonPage{}, err
	}
	p, err := s.TMDB.Person(ctx, id)
	if err != nil {
		return PersonPage{}, s.tmdbProblem(viewer, err)
	}
	out := PersonPage{ID: p.ID, Name: p.Name, ProfilePath: p.ProfilePath, KnownFor: p.KnownFor, Biography: shortBio(p.Biography),
		Born: p.Birthday, Died: p.Deathday, Titles: []PersonTitle{}}
	type credit struct {
		it   tmdb.ListItem
		kind string
		role string
	}
	byKey := map[string]*credit{}
	var order []string
	add := func(c tmdb.PersonCredit, role string) {
		kind := c.Kind("")
		if kind == "" || c.Adult || c.PosterPath == "" || c.ID <= 0 || role == "" {
			return
		}
		key := kind + ":" + strconv.Itoa(c.ID)
		if have, ok := byKey[key]; ok {
			if !strings.Contains(have.role, role) {
				have.role += ", " + role
			}
			return
		}
		byKey[key] = &credit{it: c.ListItem, kind: kind, role: role}
		order = append(order, key)
	}
	// What they are known for first, so a director's page says "Director".
	crewFirst := p.KnownFor != "" && p.KnownFor != "Acting"
	addCrew := func() {
		for _, c := range p.Combined.Crew {
			add(c, crewJobs[c.Job])
		}
	}
	if crewFirst {
		addCrew()
	}
	for _, c := range p.Combined.Cast {
		role := c.Character
		if role == "" {
			role = "Cast"
		}
		add(c, role)
	}
	if !crewFirst {
		addCrew()
	}
	// The best known first; talk-show appearances and the like sink.
	sort.SliceStable(order, func(i, j int) bool { return byKey[order[i]].it.Popularity > byKey[order[j]].it.Popularity })
	if len(order) > creditsShown {
		order = order[:creditsShown]
	}
	asks := make([]requests.AskResult, 0, len(order))
	for _, k := range order {
		c := byKey[k]
		asks = append(asks, requests.AskResult{Kind: c.kind, TMDbID: c.it.ID, Title: c.it.DisplayTitle(), Year: c.it.Year(),
			Overview: c.it.Overview, PosterPath: c.it.PosterPath})
	}
	var here, rest []PersonTitle
	for _, a := range s.Requests.Describe(ctx, viewer, asks) {
		if !access.keep(a) {
			continue
		}
		c := byKey[a.Kind+":"+strconv.Itoa(a.TMDbID)]
		t := PersonTitle{Item: Item{AskResult: a, BackdropPath: c.it.BackdropPath, Rating: c.it.VoteAverage, Date: c.it.Date()}, Role: c.role}
		// "In your library" as Discover means it: followed, or with a file.
		if a.InLibrary {
			here = append(here, t)
		} else {
			rest = append(rest, t)
		}
	}
	out.Here = len(here)
	out.Titles = append(append(out.Titles, here...), rest...)
	return out, nil
}

// CollectionPage is a film collection as a simple list.
type CollectionPage struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Overview     string `json:"overview"`
	PosterPath   string `json:"posterPath"`
	BackdropPath string `json:"backdropPath"`
	Here         int    `json:"here"`
	Total        int    `json:"total"`
	Titles       []Item `json:"titles"`
}

// Collection answers a collection's list, in release order.
func (s *Service) Collection(ctx context.Context, viewer users.User, id int, access PageAccess) (CollectionPage, error) {
	if id <= 0 {
		return CollectionPage{}, notFound()
	}
	if !access.Discover && !access.Films {
		return CollectionPage{}, forbidden()
	}
	if err := s.ready(ctx, viewer); err != nil {
		return CollectionPage{}, err
	}
	c, err := s.TMDB.Collection(ctx, id)
	if err != nil {
		return CollectionPage{}, s.tmdbProblem(viewer, err)
	}
	out := CollectionPage{ID: c.ID, Name: library.CollectionName(c.Name), Overview: c.Overview, PosterPath: c.PosterPath,
		BackdropPath: c.BackdropPath, Titles: []Item{}}
	sp := spec{Row: Row{Kind: "film"}, def: "film"}
	for _, it := range s.items(ctx, viewer, sp, c.Parts, map[string]bool{}) {
		if !access.keep(it.AskResult) {
			continue
		}
		if it.InLibrary {
			out.Here++
		}
		out.Titles = append(out.Titles, it)
	}
	out.Total = len(out.Titles)
	if len(out.Titles) == 0 {
		// Nothing of it the viewer may see (a kids account, above its limit).
		return CollectionPage{}, notFound()
	}
	return out, nil
}
