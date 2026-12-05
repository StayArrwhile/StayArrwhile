// Package tmdb is a small, rate-limited, caching client for The Movie
// Database (films). The owner supplies the API key: either a v3 key or a
// v4 read access token. Only titles the owner asks about leave the box.
package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// DefaultBaseURL is TMDB's API root.
const DefaultBaseURL = "https://api.themoviedb.org/3"

// ImageBaseURL serves posters and backdrops.
const ImageBaseURL = "https://image.tmdb.org/t/p"

// ErrNoKey means the owner hasn't entered a TMDB API key yet.
var ErrNoKey = errors.New("no TMDB API key yet: add one in Settings · General · Metadata")

// ErrNotFound means TMDB has no such film.
var ErrNotFound = errors.New("TMDB has no film with that id")

// Cache stores raw responses (implemented over metadata_cache).
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Put(ctx context.Context, key string, value []byte, ttl time.Duration)
}

// Client talks to TMDB.
type Client struct {
	BaseURL string
	// Key returns the current API key ("" if none).
	Key      func(ctx context.Context) string
	HTTP     *http.Client
	Limiter  *httpx.Limiter
	Cache    Cache
	Language func(ctx context.Context) string // e.g. "en-GB"
	Region   func(ctx context.Context) string // certification country, e.g. "GB"
	// Outcome is how the last request went (System health, phase 9);
	// copies of the client share it.
	Outcome *httpx.Outcome
}

func (c *Client) record(err error) {
	if c.Outcome != nil {
		c.Outcome.Record(err, time.Now())
	}
}

// New returns a client with TMDB's documented limits (about 40 requests a
// second; we stay well below at 20).
func New(key func(ctx context.Context) string, cache Cache) *Client {
	return &Client{
		BaseURL: DefaultBaseURL, Key: key, Cache: cache,
		HTTP:    httpx.NewClient(15*time.Second, false),
		Limiter: httpx.NewLimiter(20, 10),
		Outcome: &httpx.Outcome{},
	}
}

func (c *Client) get(ctx context.Context, path string, q url.Values, ttl time.Duration, dst any) error {
	key := ""
	if c.Key != nil {
		key = strings.TrimSpace(c.Key(ctx))
	}
	if key == "" {
		return ErrNoKey
	}
	if q == nil {
		q = url.Values{}
	}
	if c.Language != nil && q.Get("language") == "" {
		if l := c.Language(ctx); l != "" {
			q.Set("language", l)
		}
	}
	cacheKey := "tmdb:" + path + "?" + q.Encode()
	if c.Cache != nil && ttl > 0 {
		if b, ok := c.Cache.Get(ctx, cacheKey); ok {
			return json.Unmarshal(b, dst)
		}
	}
	// v4 read tokens are JWTs and go in the header; v3 keys go in the query.
	bearer := strings.HasPrefix(key, "eyJ")
	if !bearer {
		q.Set("api_key", key)
	}
	u := strings.TrimRight(c.BaseURL, "/") + path + "?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("build TMDB request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if bearer {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := httpx.Do(c.HTTP, c.Limiter, "tmdb", req)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound {
			c.record(nil)
			return ErrNotFound
		}
		if ctx.Err() == nil {
			c.record(errors.New(redactErr(err, key)))
		}
		// Never echo the URL: it may carry the key.
		return fmt.Errorf("TMDB %s", redactErr(err, key))
	}
	defer func() { _ = resp.Body.Close() }()
	var raw json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		c.Outcome.Record(err, time.Now())
		return fmt.Errorf("read TMDB response: %w", err)
	}
	c.record(nil)
	if c.Cache != nil && ttl > 0 {
		c.Cache.Put(ctx, cacheKey, raw, ttl)
	}
	return json.Unmarshal(raw, dst)
}

func redactErr(err error, key string) string {
	s := err.Error()
	if key != "" {
		s = strings.ReplaceAll(s, key, "••••")
	}
	return s
}

// SearchResult is one film from a search.
type SearchResult struct {
	ID               int     `json:"id"`
	Title            string  `json:"title"`
	OriginalTitle    string  `json:"original_title"`
	OriginalLanguage string  `json:"original_language"`
	ReleaseDate      string  `json:"release_date"`
	Overview         string  `json:"overview"`
	PosterPath       string  `json:"poster_path"`
	BackdropPath     string  `json:"backdrop_path"`
	Popularity       float64 `json:"popularity"`
	VoteAverage      float64 `json:"vote_average"`
}

// Year of the result (0 if unknown).
func (r SearchResult) Year() int { return yearOf(r.ReleaseDate) }

func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

// Search finds films by title, optionally narrowed to a year.
func (c *Client) Search(ctx context.Context, query string, year int) ([]SearchResult, error) {
	q := url.Values{"query": {query}, "include_adult": {"false"}}
	if year > 0 {
		q.Set("year", strconv.Itoa(year))
	}
	var out struct {
		Results []SearchResult `json:"results"`
	}
	if err := c.get(ctx, "/search/movie", q, 6*time.Hour, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

// FindByIMDb resolves an IMDb id (tt1234567) to TMDB results.
func (c *Client) FindByIMDb(ctx context.Context, imdbID string) ([]SearchResult, error) {
	var out struct {
		MovieResults []SearchResult `json:"movie_results"`
	}
	if err := c.get(ctx, "/find/"+url.PathEscape(imdbID), url.Values{"external_source": {"imdb_id"}}, 24*time.Hour, &out); err != nil {
		return nil, err
	}
	return out.MovieResults, nil
}

// Movie is a film's details with release dates and alternative titles.
type Movie struct {
	ID               int     `json:"id"`
	IMDbID           string  `json:"imdb_id"`
	Title            string  `json:"title"`
	OriginalTitle    string  `json:"original_title"`
	OriginalLanguage string  `json:"original_language"`
	Overview         string  `json:"overview"`
	Tagline          string  `json:"tagline"`
	Runtime          int     `json:"runtime"`
	Status           string  `json:"status"` // Rumored, Planned, In Production, Post Production, Released, Canceled
	ReleaseDate      string  `json:"release_date"`
	PosterPath       string  `json:"poster_path"`
	BackdropPath     string  `json:"backdrop_path"`
	Popularity       float64 `json:"popularity"`
	VoteAverage      float64 `json:"vote_average"`
	Genres           []struct {
		Name string `json:"name"`
	} `json:"genres"`
	ProductionCompanies []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"production_companies"`
	ReleaseDates struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Dates   []struct {
				Certification string `json:"certification"`
				Date          string `json:"release_date"`
				Type          int    `json:"type"`
			} `json:"release_dates"`
		} `json:"results"`
	} `json:"release_dates"`
	AlternativeTitles struct {
		Titles []struct {
			Title string `json:"title"`
		} `json:"titles"`
	} `json:"alternative_titles"`
	// BelongsToCollection is the film's collection, if it has one (v0.3.2).
	BelongsToCollection *CollectionRef `json:"belongs_to_collection"`
	// SpokenLanguages are the languages spoken in it (item 174); nil when
	// the answer had no list, which isn't "none spoken".
	SpokenLanguages []SpokenLanguage `json:"spoken_languages"`
}

// SpokenLanguage is one of a film's or a series' spoken languages.
type SpokenLanguage struct {
	ISO string `json:"iso_639_1"`
}

// Movie fetches a film's full details.
func (c *Client) Movie(ctx context.Context, id int) (*Movie, error) {
	var m Movie
	q := url.Values{"append_to_response": {"release_dates,alternative_titles"}}
	if err := c.get(ctx, "/movie/"+strconv.Itoa(id), q, 12*time.Hour, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// Dates are the release dates StayArrwhile cares about (YYYY-MM-DD).
type Dates struct {
	Cinema, Digital, Physical, Certification string
}

// Dates picks cinema, digital and physical dates for a country,
// falling back to the earliest date anywhere (TMDB types 3, 4, 5).
func (m *Movie) Dates(country string) Dates {
	pick := func(types ...int) (local, any string) {
		for _, r := range m.ReleaseDates.Results {
			for _, d := range r.Dates {
				for _, t := range types {
					if d.Type != t || len(d.Date) < 10 {
						continue
					}
					day := d.Date[:10]
					if r.Country == country && (local == "" || day < local) {
						local = day
					}
					if any == "" || day < any {
						any = day
					}
				}
			}
		}
		return local, any
	}
	choose := func(local, any string) string {
		if local != "" {
			return local
		}
		return any
	}
	var d Dates
	d.Cinema = choose(pick(3, 2))
	d.Digital = choose(pick(4))
	d.Physical = choose(pick(5))
	if d.Cinema == "" && len(m.ReleaseDate) >= 10 {
		d.Cinema = m.ReleaseDate[:10]
	}
	for _, try := range []string{country, "US"} {
		for _, r := range m.ReleaseDates.Results {
			if r.Country != try {
				continue
			}
			for _, x := range r.Dates {
				if x.Certification != "" {
					d.Certification = x.Certification
					return d
				}
			}
		}
	}
	return d
}

// AltTitles returns the alternative titles, de-duplicated.
func (m *Movie) AltTitles() []string {
	seen := map[string]bool{strings.ToLower(m.Title): true}
	var out []string
	add := func(t string) {
		if t == "" || seen[strings.ToLower(t)] {
			return
		}
		seen[strings.ToLower(t)] = true
		out = append(out, t)
	}
	add(m.OriginalTitle)
	for _, t := range m.AlternativeTitles.Titles {
		add(t.Title)
	}
	sort.Strings(out)
	return out
}

// GenreNames lists the genres.
func (m *Movie) GenreNames() []string {
	out := make([]string, 0, len(m.Genres))
	for _, g := range m.Genres {
		out = append(out, g.Name)
	}
	return out
}

// Studio is the first production company.
func (m *Movie) Studio() string {
	if len(m.ProductionCompanies) > 0 {
		return m.ProductionCompanies[0].Name
	}
	return ""
}

// StudioID is the first production company's TMDB id (0 when none).
func (m *Movie) StudioID() int {
	if len(m.ProductionCompanies) > 0 {
		return m.ProductionCompanies[0].ID
	}
	return 0
}

// Year of the film's primary release.
func (m *Movie) Year() int { return yearOf(m.ReleaseDate) }

// Check verifies the key with a cheap call (GET /configuration).
func (c *Client) Check(ctx context.Context) error {
	var out map[string]any
	return c.get(ctx, "/configuration", nil, 0, &out)
}
