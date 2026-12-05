package testfakes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// The TMDB lists behind Discover (F2): trending, popular, now playing,
// upcoming, on the air, discover by genre or release type, genres,
// credits and recommendations. Every answer has the fields TMDB's own
// answers have (testdata/tmdb/tmdb-shapes.json); the data is the
// invented fixture library.

// MovieGenres are TMDB's film genres (GET /genre/movie/list).
var MovieGenres = []Genre{
	{28, "Action"}, {12, "Adventure"}, {16, "Animation"}, {35, "Comedy"}, {80, "Crime"}, {99, "Documentary"},
	{18, "Drama"}, {10751, "Family"}, {14, "Fantasy"}, {36, "History"}, {27, "Horror"}, {10402, "Music"},
	{9648, "Mystery"}, {10749, "Romance"}, {878, "Science Fiction"}, {10770, "TV Movie"}, {53, "Thriller"},
	{10752, "War"}, {37, "Western"},
}

// TVGenres are TMDB's series genres (GET /genre/tv/list).
var TVGenres = []Genre{
	{10759, "Action & Adventure"}, {16, "Animation"}, {35, "Comedy"}, {80, "Crime"}, {99, "Documentary"},
	{18, "Drama"}, {10751, "Family"}, {10762, "Kids"}, {9648, "Mystery"}, {10763, "News"}, {10764, "Reality"},
	{10765, "Sci-Fi & Fantasy"}, {10766, "Soap"}, {10767, "Talk"}, {10768, "War & Politics"}, {37, "Western"},
}

// Genre is one TMDB genre.
type Genre struct {
	ID   int
	Name string
}

// filmGenres are the fixture films' genres (Drama when not listed).
var filmGenres = map[int][]int{
	812003: {18, 12},
	812004: {18, 10749},
	812005: {35, 18},
	812006: {878, 12},
	812007: {99, 10751},
	812008: {878, 53},
	812010: {9648, 18},
	812011: {16, 10751, 35},
	812012: {18, 36},
	812013: {10751, 35},
}

// tvGenreIDs maps the fixture series' genre names to TMDB's ids.
var tvGenreIDs = map[string]int{
	"Drama": 18, "Mystery": 9648, "Comedy": 35, "Science Fiction": 10765, "Talk": 10767, "Animation": 16,
	"Action & Adventure": 10759, "Kids": 10762, "Crime": 80, "Documentary": 99, "Family": 10751,
}

func (f Film) genreIDs() []int {
	if g, ok := filmGenres[f.ID]; ok {
		return g
	}
	return []int{18}
}

func (sh Show) genreIDs() []int {
	out := []int{}
	for _, g := range sh.Genres {
		if id, ok := tvGenreIDs[g]; ok {
			out = append(out, id)
		}
	}
	return out
}

func genreName(list []Genre, id int) string {
	for _, g := range list {
		if g.ID == id {
			return g.Name
		}
	}
	return ""
}

func genreObjects(list []Genre, ids []int) []map[string]any {
	out := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, map[string]any{"id": id, "name": genreName(list, id)})
	}
	return out
}

// filmListItem is a film as TMDB's lists show it.
func (t *TMDB) filmListItem(f Film, i int, withType bool) map[string]any {
	m := map[string]any{
		"adult": false, "backdrop_path": fmt.Sprintf("/b%d.jpg", f.ID), "genre_ids": f.genreIDs(), "id": f.ID,
		"original_language": f.Language, "original_title": f.Title, "overview": f.Overview,
		"popularity": 120.0 - float64(i)*3.5, "poster_path": fmt.Sprintf("/p%d.jpg", f.ID),
		"release_date": fmt.Sprintf("%d-03-01", f.Year), "title": f.Title, "video": false,
		"vote_average": 6.1 + float64(f.ID%17)/10, "vote_count": 400 + f.ID%900,
	}
	if withType {
		m["media_type"] = "movie"
	}
	return m
}

// showListItem is a series as TMDB's lists show it.
func (sh Show) listItem(i int, withType bool) map[string]any {
	m := map[string]any{
		"adult": false, "backdrop_path": fmt.Sprintf("/tvb%d.jpg", sh.ID), "genre_ids": sh.genreIDs(), "id": sh.ID,
		"origin_country": []string{sh.Country}, "original_language": sh.Language, "original_name": sh.Name,
		"overview": sh.Overview, "popularity": 110.0 - float64(i)*3.1, "poster_path": fmt.Sprintf("/tvp%d.jpg", sh.ID),
		"first_air_date": sh.First, "name": sh.Name, "vote_average": 6.4 + float64(sh.ID%13)/10, "vote_count": 200 + sh.ID%700,
	}
	if withType {
		m["media_type"] = "tv"
	}
	return m
}

// pageOf answers one page of a list, 20 a page as TMDB does.
func pageOf(w http.ResponseWriter, q url.Values, all []map[string]any, extra map[string]any) {
	const per = 20
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pages := (len(all) + per - 1) / per
	if pages == 0 {
		pages = 1
	}
	lo, hi := (page-1)*per, page*per
	if lo > len(all) {
		lo = len(all)
	}
	if hi > len(all) {
		hi = len(all)
	}
	out := map[string]any{"page": page, "results": nonNil(all[lo:hi]), "total_pages": pages, "total_results": len(all)}
	for k, v := range extra {
		out[k] = v
	}
	_ = json.NewEncoder(w).Encode(out)
}

func hasAny(have []int, want string) bool {
	if want == "" {
		return true
	}
	// TMDB: "," means AND, "|" means OR.
	sep := ","
	if strings.Contains(want, "|") {
		sep = "|"
	}
	parts := strings.Split(want, sep)
	matched := 0
	for _, p := range parts {
		id, _ := strconv.Atoi(strings.TrimSpace(p))
		for _, h := range have {
			if h == id {
				matched++
				break
			}
		}
	}
	if sep == "|" {
		return matched > 0
	}
	return matched == len(parts)
}

func (t *TMDB) films(keep func(Film) bool, withType bool) []map[string]any {
	var out []map[string]any
	for i, f := range t.Films {
		if f.Quiet {
			continue
		}
		if keep == nil || keep(f) {
			out = append(out, t.filmListItem(f, i, withType))
		}
	}
	return out
}

func (t *TMDB) shows(keep func(Show) bool, withType bool) []map[string]any {
	var out []map[string]any
	for i, sh := range t.Shows {
		if sh.Quiet {
			continue
		}
		if keep == nil || keep(sh) {
			out = append(out, sh.listItem(i, withType))
		}
	}
	return out
}

// cast is a small invented cast for any title.
func cast(id int, tv bool) []map[string]any {
	names := []string{"Ada Marsh", "Tom Reed", "Ivy Cole", "Owen Hart", "June Vale", "Rex Dunmore"}
	roles := []string{"Keeper", "Harbourmaster", "Navigator", "The Stranger", "Cook", "Radio Operator"}
	var out []map[string]any
	for i, n := range names {
		// One id a person (v0.3.2: a face opens their page).
		m := map[string]any{"adult": false, "gender": 1 + i%2, "id": CastID + i, "known_for_department": "Acting",
			"name": n, "original_name": n, "popularity": 30.0 - float64(i), "profile_path": fmt.Sprintf("/c%d-%d.jpg", id, i),
			"character": roles[i], "credit_id": fmt.Sprintf("5f%06d%02d", id%1000000, i), "order": i}
		if !tv {
			m["cast_id"] = 10 + i
		}
		out = append(out, m)
	}
	return out
}

// crew is the same small crew for any title. The writer comes first, as
// TMDB lists crew in no useful order: the page must put the director first.
func crew(id int) []map[string]any {
	return []map[string]any{
		{"adult": false, "gender": 1, "id": WriterID, "known_for_department": "Writing",
			"name": "Corin Vale", "original_name": "Corin Vale", "popularity": 4.2, "profile_path": "/c-writer.jpg",
			"credit_id": fmt.Sprintf("6b%06d", id%1000000), "department": "Writing", "job": "Screenplay"},
		{"adult": false, "gender": 2, "id": DirectorID, "known_for_department": "Directing",
			"name": "Morgan Quill", "original_name": "Morgan Quill", "popularity": 9.5, "profile_path": nil,
			"credit_id": fmt.Sprintf("6a%06d", id%1000000), "department": "Directing", "job": "Director"},
		{"adult": false, "gender": 2, "id": DirectorID + 7, "known_for_department": "Camera",
			"name": "Petra Lund", "original_name": "Petra Lund", "popularity": 2.1, "profile_path": nil,
			"credit_id": fmt.Sprintf("6c%06d", id%1000000), "department": "Camera", "job": "Director of Photography"},
	}
}

// serveLists answers the Discover endpoints; false means "not one of them".
func (t *TMDB) serveLists(w http.ResponseWriter, r *http.Request, p string) bool {
	q := r.URL.Query()
	released := func(f Film) bool { return f.Status == "Released" }
	switch p {
	case "/trending/all/week", "/trending/all/day":
		// Mixed, the way TMDB interleaves films and series.
		fs, ss := t.films(nil, true), t.shows(nil, true)
		var all []map[string]any
		for i := 0; i < len(fs) || i < len(ss); i++ {
			if i < len(fs) {
				all = append(all, fs[i])
			}
			if i < len(ss) {
				all = append(all, ss[i])
			}
		}
		pageOf(w, q, all, nil)
	case "/trending/movie/week", "/trending/movie/day":
		pageOf(w, q, t.films(nil, true), nil)
	case "/trending/tv/week", "/trending/tv/day":
		pageOf(w, q, t.shows(nil, true), nil)
	case "/movie/popular", "/movie/top_rated":
		pageOf(w, q, t.films(nil, false), nil)
	case "/movie/now_playing":
		pageOf(w, q, t.films(func(f Film) bool { return released(f) && f.Year >= 2026 }, false),
			map[string]any{"dates": map[string]any{"maximum": "2026-11-25", "minimum": "2026-10-08"}})
	case "/movie/upcoming":
		pageOf(w, q, t.films(func(f Film) bool { return !released(f) }, false),
			map[string]any{"dates": map[string]any{"maximum": "2026-12-16", "minimum": "2026-11-26"}})
	case "/tv/popular", "/tv/top_rated":
		pageOf(w, q, t.shows(nil, false), nil)
	case "/tv/on_the_air", "/tv/airing_today":
		pageOf(w, q, t.shows(func(sh Show) bool { return sh.Status == "Returning Series" }, false), nil)
	case "/discover/movie":
		gte, lte := q.Get("release_date.gte"), q.Get("release_date.lte")
		pageOf(w, q, t.films(func(f Film) bool {
			// Every fixture film is from the one studio.
			if c := q.Get("with_companies"); c != "" && c != strconv.Itoa(StudioID) {
				return false
			}
			if !hasAny(f.genreIDs(), q.Get("with_genres")) {
				return false
			}
			if q.Get("with_release_type") != "" && (f.Digital == "" || (gte != "" && f.Digital < gte) || (lte != "" && f.Digital > lte)) {
				return false
			}
			return true
		}, false), nil)
	case "/discover/tv":
		pageOf(w, q, t.shows(func(sh Show) bool {
			if n := q.Get("with_networks"); n != "" && n != strconv.Itoa(NetworkID(sh.Network)) {
				return false
			}
			return hasAny(sh.genreIDs(), q.Get("with_genres"))
		}, false), nil)
	case "/genre/movie/list", "/genre/tv/list":
		list := MovieGenres
		if p == "/genre/tv/list" {
			list = TVGenres
		}
		var gs []map[string]any
		for _, g := range list {
			gs = append(gs, map[string]any{"id": g.ID, "name": g.Name})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"genres": gs})
	default:
		return t.serveTitleExtras(w, q, p)
	}
	return true
}

// serveTitleExtras answers /movie/{id}/credits|recommendations and the
// same for /tv/{id}.
func (t *TMDB) serveTitleExtras(w http.ResponseWriter, q url.Values, p string) bool {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) != 3 || (parts[0] != "movie" && parts[0] != "tv") || (parts[2] != "credits" && parts[2] != "recommendations") {
		return false
	}
	id, _ := strconv.Atoi(parts[1])
	tv := parts[0] == "tv"
	var genres []int
	found := false
	if tv {
		for _, sh := range t.Shows {
			if sh.ID == id {
				found, genres = true, sh.genreIDs()
			}
		}
	} else {
		for _, f := range t.Films {
			if f.ID == id {
				found, genres = true, f.genreIDs()
			}
		}
	}
	if !found {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"success":false,"status_code":34,"status_message":"The resource you requested could not be found."}`))
		return true
	}
	if parts[2] == "credits" {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "cast": cast(id, tv), "crew": crew(id)})
		return true
	}
	// Recommendations: other titles sharing a genre, with media_type.
	shares := func(have []int) bool {
		for _, a := range have {
			for _, b := range genres {
				if a == b {
					return true
				}
			}
		}
		return false
	}
	if tv {
		pageOf(w, q, t.shows(func(sh Show) bool { return sh.ID != id && shares(sh.genreIDs()) }, true), nil)
	} else {
		pageOf(w, q, t.films(func(f Film) bool { return f.ID != id && shares(f.genreIDs()) }, true), nil)
	}
	return true
}

// StudioID is the fake TMDB's id for the one studio every fixture film is
// from (Harbour Pictures), for Discover's studios row (v0.3.0).
const StudioID = 9001

// NetworkID is the fake TMDB's id for a fixture network: stable, and
// different for each name.
func NetworkID(name string) int {
	id := 9100
	for _, r := range name {
		id = (id*31 + int(r)) % 90000
	}
	return 9100 + id
}
