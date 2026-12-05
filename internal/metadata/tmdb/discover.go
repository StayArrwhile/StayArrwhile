package tmdb

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// Discover (F2): TMDB's lists of trending, popular, upcoming and airing
// titles, discover by genre or release, genres, credits and
// recommendations. Every list is cached (metadata_cache) so a Discover
// page costs no TMDB calls most of the time and the limiter stays in
// charge of the rest.

// How long each list is kept.
const (
	TTLTrending = time.Hour
	TTLLists    = 6 * time.Hour
	TTLGenres   = 7 * 24 * time.Hour
	TTLCredits  = 7 * 24 * time.Hour
	TTLRecs     = 24 * time.Hour
)

// MaxPage is the last page TMDB serves for any list.
const MaxPage = 500

// ListItem is one title in a TMDB list. Films carry Title and
// ReleaseDate, series Name and FirstAirDate; mixed lists (trending/all,
// recommendations) say which in MediaType.
type ListItem struct {
	ID               int     `json:"id"`
	MediaType        string  `json:"media_type"` // movie | tv | person, in mixed lists
	Adult            bool    `json:"adult"`
	Title            string  `json:"title"`
	OriginalTitle    string  `json:"original_title"`
	Name             string  `json:"name"`
	OriginalName     string  `json:"original_name"`
	OriginalLanguage string  `json:"original_language"`
	ReleaseDate      string  `json:"release_date"`
	FirstAirDate     string  `json:"first_air_date"`
	Overview         string  `json:"overview"`
	PosterPath       string  `json:"poster_path"`
	BackdropPath     string  `json:"backdrop_path"`
	GenreIDs         []int   `json:"genre_ids"`
	Popularity       float64 `json:"popularity"`
	VoteAverage      float64 `json:"vote_average"`
	VoteCount        int     `json:"vote_count"`
}

// Kind is "film" or "series" ("" for a person). def is the kind of a
// list that doesn't say (movie or tv lists).
func (i ListItem) Kind(def string) string {
	switch i.MediaType {
	case "movie":
		return "film"
	case "tv":
		return "series"
	case "":
		return def
	}
	return ""
}

// DisplayTitle is the title or the series name.
func (i ListItem) DisplayTitle() string {
	if i.Title != "" {
		return i.Title
	}
	return i.Name
}

// Date is the release or first air date (YYYY-MM-DD, or "").
func (i ListItem) Date() string {
	if i.ReleaseDate != "" {
		return i.ReleaseDate
	}
	return i.FirstAirDate
}

// Year of the release or first air date (0 if unknown).
func (i ListItem) Year() int { return yearOf(i.Date()) }

// Page is one page of a list.
type Page struct {
	Page         int        `json:"page"`
	Results      []ListItem `json:"results"`
	TotalPages   int        `json:"total_pages"`
	TotalResults int        `json:"total_results"`
}

func pageParam(q url.Values, page int) (url.Values, error) {
	if page < 1 || page > MaxPage {
		return nil, fmt.Errorf("TMDB pages run from 1 to %d, not %d", MaxPage, page)
	}
	if q == nil {
		q = url.Values{}
	}
	q.Set("page", strconv.Itoa(page))
	return q, nil
}

func (c *Client) list(ctx context.Context, path string, q url.Values, page int, ttl time.Duration) (Page, error) {
	q, err := pageParam(q, page)
	if err != nil {
		return Page{}, err
	}
	var out Page
	if err := c.get(ctx, path, q, ttl, &out); err != nil {
		return Page{}, err
	}
	if out.Results == nil {
		out.Results = []ListItem{}
	}
	return out, nil
}

func (c *Client) region(ctx context.Context) string {
	if c.Region != nil {
		return c.Region(ctx)
	}
	return ""
}

// Trending lists this week's trending titles: media is all, movie or tv.
func (c *Client) Trending(ctx context.Context, media string, page int) (Page, error) {
	switch media {
	case "all", "movie", "tv":
	default:
		return Page{}, fmt.Errorf("trending: unknown media %q", media)
	}
	return c.list(ctx, "/trending/"+media+"/week", nil, page, TTLTrending)
}

// MovieList is one of TMDB's film lists: popular, now_playing, upcoming
// or top_rated. now_playing and upcoming follow the household's region.
func (c *Client) MovieList(ctx context.Context, list string, page int) (Page, error) {
	q := url.Values{}
	switch list {
	case "popular", "top_rated":
	case "now_playing", "upcoming":
		if r := c.region(ctx); r != "" {
			q.Set("region", r)
		}
	default:
		return Page{}, fmt.Errorf("film list: unknown list %q", list)
	}
	return c.list(ctx, "/movie/"+list, q, page, TTLLists)
}

// TVList is one of TMDB's series lists: popular, on_the_air,
// airing_today or top_rated.
func (c *Client) TVList(ctx context.Context, list string, page int) (Page, error) {
	switch list {
	case "popular", "on_the_air", "airing_today", "top_rated":
	default:
		return Page{}, fmt.Errorf("series list: unknown list %q", list)
	}
	return c.list(ctx, "/tv/"+list, nil, page, TTLLists)
}

// DiscoverQuery narrows TMDB's discover lists.
type DiscoverQuery struct {
	// Genre is a TMDB genre id (0 = any).
	Genre int
	// Digital (films only) keeps films out on digital between From and
	// To (YYYY-MM-DD), in the household's region.
	Digital  bool
	From, To string
	// MinVotes drops titles too obscure to have a rating.
	MinVotes int
	// Company (films) is a TMDB production company id; Network (series) a
	// TMDB network id (0 = any). Discover's studios and networks, v0.3.0.
	Company int
	Network int
}

func (d DiscoverQuery) values() url.Values {
	q := url.Values{"include_adult": {"false"}, "sort_by": {"popularity.desc"}}
	if d.Genre > 0 {
		q.Set("with_genres", strconv.Itoa(d.Genre))
	}
	if d.MinVotes > 0 {
		q.Set("vote_count.gte", strconv.Itoa(d.MinVotes))
	}
	if d.Company > 0 {
		q.Set("with_companies", strconv.Itoa(d.Company))
	}
	if d.Network > 0 {
		q.Set("with_networks", strconv.Itoa(d.Network))
	}
	return q
}

// DiscoverMovies lists films by popularity, narrowed by d.
func (c *Client) DiscoverMovies(ctx context.Context, d DiscoverQuery, page int) (Page, error) {
	q := d.values()
	q.Set("include_video", "false")
	if d.Digital {
		q.Set("with_release_type", "4")
		if d.From != "" {
			q.Set("release_date.gte", d.From)
		}
		if d.To != "" {
			q.Set("release_date.lte", d.To)
		}
		if r := c.region(ctx); r != "" {
			q.Set("region", r)
		}
	}
	return c.list(ctx, "/discover/movie", q, page, TTLLists)
}

// DiscoverTV lists series by popularity, narrowed by d.
func (c *Client) DiscoverTV(ctx context.Context, d DiscoverQuery, page int) (Page, error) {
	if d.Digital {
		return Page{}, fmt.Errorf("discover series: release types are for films")
	}
	return c.list(ctx, "/discover/tv", d.values(), page, TTLLists)
}

// Recommendations lists titles like this one: media is movie or tv.
func (c *Client) Recommendations(ctx context.Context, media string, id, page int) (Page, error) {
	if media != "movie" && media != "tv" {
		return Page{}, fmt.Errorf("recommendations: unknown media %q", media)
	}
	return c.list(ctx, "/"+media+"/"+strconv.Itoa(id)+"/recommendations", nil, page, TTLRecs)
}

// GenreName is one TMDB genre.
type GenreName struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Genres lists TMDB's genres for movie or tv.
func (c *Client) Genres(ctx context.Context, media string) ([]GenreName, error) {
	if media != "movie" && media != "tv" {
		return nil, fmt.Errorf("genres: unknown media %q", media)
	}
	var out struct {
		Genres []GenreName `json:"genres"`
	}
	if err := c.get(ctx, "/genre/"+media+"/list", nil, TTLGenres, &out); err != nil {
		return nil, err
	}
	if out.Genres == nil {
		out.Genres = []GenreName{}
	}
	return out.Genres, nil
}

// CastMember is one person in a title's cast.
type CastMember struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	ProfilePath string `json:"profile_path"`
	Order       int    `json:"order"`
}

// Credits is a title's cast (crew isn't needed).
type Credits struct {
	Cast []CastMember `json:"cast"`
}

// Credits fetches the cast of a movie or tv title.
func (c *Client) Credits(ctx context.Context, media string, id int) (Credits, error) {
	if media != "movie" && media != "tv" {
		return Credits{}, fmt.Errorf("credits: unknown media %q", media)
	}
	var out Credits
	if err := c.get(ctx, "/"+media+"/"+strconv.Itoa(id)+"/credits", nil, TTLCredits, &out); err != nil {
		return Credits{}, err
	}
	if out.Cast == nil {
		out.Cast = []CastMember{}
	}
	return out, nil
}
