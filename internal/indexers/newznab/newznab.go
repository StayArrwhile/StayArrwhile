// Package newznab is a generic Newznab (usenet) and Torznab (torrent)
// client: capabilities, search and RSS. Both speak the same XML.
package newznab

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// Client talks to one indexer.
type Client struct {
	BaseURL string // e.g. https://indexer.example
	APIPath string // usually /api
	APIKey  string
	// Cookie is sent as the Cookie header (indexers that sign in by cookie).
	Cookie  string
	Torznab bool
	HTTP    *http.Client
	Limiter *httpx.Limiter
	Key     string // limiter key (indexer id)
}

// Caps is what an indexer can do.
type Caps struct {
	Search      bool     `json:"search"`
	MovieSearch bool     `json:"movieSearch"`
	TVSearch    bool     `json:"tvSearch"`
	MovieParams []string `json:"movieParams"` // q, imdbid, tmdbid
	TVParams    []string `json:"tvParams"`
	MusicSearch bool     `json:"musicSearch"`
	MusicParams []string `json:"musicParams"`
	BookSearch  bool     `json:"bookSearch"`
	Categories  []Cat    `json:"categories"`
	Limit       int      `json:"limit"`
	LimitMax    int      `json:"limitMax"`
	Server      string   `json:"server"`
}

// Cat is a category with sub-categories.
type Cat struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Subs []Cat  `json:"subs,omitempty"`
}

// SupportsTV reports whether tv-search accepts a parameter.
func (c Caps) SupportsTV(param string) bool {
	for _, p := range c.TVParams {
		if strings.EqualFold(p, param) {
			return true
		}
	}
	return false
}

// Supports reports whether movie-search accepts a parameter.
func (c Caps) Supports(param string) bool {
	for _, p := range c.MovieParams {
		if strings.EqualFold(p, param) {
			return true
		}
	}
	return false
}

// Release is one item from search or RSS.
type Release struct {
	GUID        string    `json:"guid"`
	Title       string    `json:"title"`
	Link        string    `json:"link"`
	InfoURL     string    `json:"infoUrl"`
	Size        int64     `json:"size"`
	PublishDate time.Time `json:"publishDate"`
	Categories  []int     `json:"categories"`
	Seeders     int       `json:"seeders"`
	Peers       int       `json:"peers"`
	Grabs       int       `json:"grabs"`
	IMDbID      string    `json:"imdbId"`
	TMDbID      int       `json:"tmdbId"`
	TVDbID      int       `json:"tvdbId"`
	InfoHash    string    `json:"infoHash"`
	MagnetURL   string    `json:"magnetUrl"`
	DownloadVol float64   `json:"downloadVolumeFactor"`
	UploadVol   float64   `json:"uploadVolumeFactor"`
	MinRatio    float64   `json:"minimumRatio"`
	Languages   []string  `json:"languages,omitempty"`
	// SizeText is the site's own words for the size, where it gave words
	// (a Cardigann site's cell), for the log when they can't be read.
	SizeText string `json:"-"`
	// SizeStandIn: the size was the definition's stand-in ("512 MB" for
	// every release), not the page's, so it is unknown (0).
	SizeStandIn bool `json:"-"`
}

// APIError is an <error code=… description=…/> response.
type APIError struct {
	Code        int
	Description string
}

func (e *APIError) Error() string {
	switch e.Code {
	case 100, 101, 102:
		return "rejected the API key (" + e.Description + ")"
	case 429, 500:
		return "is rate-limiting us (" + e.Description + ")"
	}
	return fmt.Sprintf("returned error %d: %s", e.Code, e.Description)
}

// IsAuth reports whether err is an API-key problem.
func IsAuth(err error) bool {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Code >= 100 && ae.Code <= 102
	}
	var se *httpx.StatusError
	return errors.As(err, &se) && (se.Code == 401 || se.Code == 403)
}

// IsRateLimit reports whether err means "slow down".
func IsRateLimit(err error) bool {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Code == 429 || ae.Code == 500 && strings.Contains(strings.ToLower(ae.Description), "limit")
	}
	var se *httpx.StatusError
	// A 503 is "slow down" only when it says for how long (v0.2.5).
	return errors.As(err, &se) && (se.Code == 429 || se.Code == 503 && se.RetryGiven)
}

func (c *Client) call(ctx context.Context, params url.Values, dst any) error {
	p := c.APIPath
	if p == "" {
		p = "/api"
	}
	if c.APIKey != "" {
		params.Set("apikey", c.APIKey)
	}
	u := strings.TrimRight(c.BaseURL, "/") + "/" + strings.TrimLeft(p, "/") + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml")
	if c.Cookie != "" {
		req.Header.Set("Cookie", c.Cookie)
	}
	resp, err := httpx.Do(c.HTTP, c.Limiter, c.Key, req)
	if err != nil {
		return redact(err, c.APIKey)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	var e struct {
		XMLName     xml.Name `xml:"error"`
		Code        int      `xml:"code,attr"`
		Description string   `xml:"description,attr"`
	}
	if xml.Unmarshal(body, &e) == nil && e.XMLName.Local == "error" {
		return &APIError{Code: e.Code, Description: e.Description}
	}
	if err := xml.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("the response isn't Newznab/Torznab XML: %w", err)
	}
	return nil
}

func redact(err error, key string) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err // the request URL carries the key; keep the cause (and its type)
	}
	if key == "" || !strings.Contains(err.Error(), key) {
		return err
	}
	var se *httpx.StatusError
	if errors.As(err, &se) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "••••"))
}

type capsXML struct {
	Server struct {
		Title string `xml:"title,attr"`
	} `xml:"server"`
	Limits struct {
		Max     int `xml:"max,attr"`
		Default int `xml:"default,attr"`
	} `xml:"limits"`
	Searching struct {
		Search      searchingXML `xml:"search"`
		TVSearch    searchingXML `xml:"tv-search"`
		MovieSearch searchingXML `xml:"movie-search"`
		MusicSearch searchingXML `xml:"music-search"`
		AudioSearch searchingXML `xml:"audio-search"`
		BookSearch  searchingXML `xml:"book-search"`
	} `xml:"searching"`
	Categories struct {
		Category []struct {
			ID     int    `xml:"id,attr"`
			Name   string `xml:"name,attr"`
			Subcat []struct {
				ID   int    `xml:"id,attr"`
				Name string `xml:"name,attr"`
			} `xml:"subcat"`
		} `xml:"category"`
	} `xml:"categories"`
}

type searchingXML struct {
	Available       string `xml:"available,attr"`
	SupportedParams string `xml:"supportedParams,attr"`
}

func (s searchingXML) ok() bool { return strings.EqualFold(s.Available, "yes") }

func params(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Caps fetches the indexer's capabilities.
func (c *Client) Caps(ctx context.Context) (Caps, error) {
	var x capsXML
	if err := c.call(ctx, url.Values{"t": {"caps"}}, &x); err != nil {
		return Caps{}, err
	}
	caps := Caps{
		Search: x.Searching.Search.ok(), MovieSearch: x.Searching.MovieSearch.ok(), TVSearch: x.Searching.TVSearch.ok(),
		MovieParams: params(x.Searching.MovieSearch.SupportedParams), TVParams: params(x.Searching.TVSearch.SupportedParams),
		Limit: x.Limits.Default, LimitMax: x.Limits.Max, Server: x.Server.Title,
	}
	music := x.Searching.MusicSearch
	if !music.ok() {
		music = x.Searching.AudioSearch
	}
	caps.MusicSearch, caps.MusicParams, caps.BookSearch = music.ok(), params(music.SupportedParams), x.Searching.BookSearch.ok()
	if caps.LimitMax == 0 {
		caps.LimitMax = caps.Limit
	}
	if caps.TVSearch && len(caps.TVParams) == 0 {
		caps.TVParams = []string{"q", "season", "ep"}
	}
	if caps.MovieSearch && len(caps.MovieParams) == 0 {
		caps.MovieParams = []string{"q"}
	}
	for _, cat := range x.Categories.Category {
		cc := Cat{ID: cat.ID, Name: cat.Name}
		for _, s := range cat.Subcat {
			cc.Subs = append(cc.Subs, Cat{ID: s.ID, Name: s.Name})
		}
		caps.Categories = append(caps.Categories, cc)
	}
	return caps, nil
}

// Query is a search.
type Query struct {
	Type   string // search | movie | tvsearch
	Q      string
	IMDbID string // tt1234567
	TMDbID int
	TVDbID int
	Year   int
	// Season and Ep narrow a tvsearch ("2026" and "11/20" for daily shows).
	Season string
	Ep     string
	// Artist and Album narrow a music search.
	Artist     string
	Album      string
	Categories []int
	Limit      int
	Offset     int
}

type rssXML struct {
	Channel struct {
		Items []itemXML `xml:"item"`
	} `xml:"channel"`
}

type itemXML struct {
	Title     string   `xml:"title"`
	GUID      string   `xml:"guid"`
	Link      string   `xml:"link"`
	Comments  string   `xml:"comments"`
	PubDate   string   `xml:"pubDate"`
	Size      int64    `xml:"size"`
	Category  []string `xml:"category"`
	Enclosure struct {
		URL    string `xml:"url,attr"`
		Length int64  `xml:"length,attr"`
		Type   string `xml:"type,attr"`
	} `xml:"enclosure"`
	Attrs []struct {
		XMLName xml.Name
		Name    string `xml:"name,attr"`
		Value   string `xml:"value,attr"`
	} `xml:",any"`
}

// Search runs a query.
func (c *Client) Search(ctx context.Context, q Query) ([]Release, error) {
	v := url.Values{"t": {q.Type}, "extended": {"1"}}
	if q.Type == "" {
		v.Set("t", "search")
	}
	if q.Q != "" {
		v.Set("q", q.Q)
	}
	if q.IMDbID != "" {
		// Newznab wants the number without "tt"; Torznab accepts both.
		v.Set("imdbid", strings.TrimPrefix(strings.ToLower(q.IMDbID), "tt"))
		if c.Torznab {
			v.Set("imdbid", strings.ToLower(q.IMDbID))
		}
	}
	if q.TMDbID > 0 {
		v.Set("tmdbid", strconv.Itoa(q.TMDbID))
	}
	if q.Year > 0 {
		v.Set("year", strconv.Itoa(q.Year))
	}
	if q.TVDbID > 0 {
		v.Set("tvdbid", strconv.Itoa(q.TVDbID))
	}
	if q.Season != "" {
		v.Set("season", q.Season)
	}
	if q.Ep != "" {
		v.Set("ep", q.Ep)
	}
	if q.Artist != "" {
		v.Set("artist", q.Artist)
	}
	if q.Album != "" {
		v.Set("album", q.Album)
	}
	if len(q.Categories) > 0 {
		cats := make([]string, len(q.Categories))
		for i, cat := range q.Categories {
			cats[i] = strconv.Itoa(cat)
		}
		v.Set("cat", strings.Join(cats, ","))
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Offset > 0 {
		v.Set("offset", strconv.Itoa(q.Offset))
	}
	var x rssXML
	if err := c.call(ctx, v, &x); err != nil {
		return nil, err
	}
	out := make([]Release, 0, len(x.Channel.Items))
	for _, it := range x.Channel.Items {
		out = append(out, c.release(it))
	}
	return out, nil
}

// RSS returns the newest releases in the categories.
func (c *Client) RSS(ctx context.Context, cats []int) ([]Release, error) {
	return c.Search(ctx, Query{Type: "search", Categories: cats, Limit: 100})
}

func (c *Client) release(it itemXML) Release {
	r := Release{
		GUID: strings.TrimSpace(it.GUID), Title: strings.TrimSpace(it.Title), Link: strings.TrimSpace(it.Link),
		InfoURL: strings.TrimSpace(it.Comments), Size: it.Size, DownloadVol: 1, UploadVol: 1,
	}
	if it.Enclosure.URL != "" {
		r.Link = it.Enclosure.URL
		if it.Enclosure.Length > 0 && r.Size == 0 {
			r.Size = it.Enclosure.Length
		}
	}
	if r.GUID == "" {
		r.GUID = r.Link
	}
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", time.RFC3339} {
		if t, err := time.Parse(layout, strings.TrimSpace(it.PubDate)); err == nil {
			r.PublishDate = t.UTC()
			break
		}
	}
	for _, cat := range it.Category {
		if n, err := strconv.Atoi(strings.TrimSpace(cat)); err == nil {
			r.Categories = append(r.Categories, n)
		}
	}
	for _, a := range it.Attrs {
		if a.XMLName.Local != "attr" {
			continue
		}
		val := strings.TrimSpace(a.Value)
		switch strings.ToLower(a.Name) {
		case "size":
			if n, err := strconv.ParseInt(val, 10, 64); err == nil && n > 0 {
				r.Size = n
			}
		case "category":
			if n, err := strconv.Atoi(val); err == nil {
				r.Categories = appendUnique(r.Categories, n)
			}
		case "seeders":
			r.Seeders, _ = strconv.Atoi(val)
		case "peers":
			r.Peers, _ = strconv.Atoi(val)
		case "grabs":
			r.Grabs, _ = strconv.Atoi(val)
		case "imdb", "imdbid":
			if val != "" && val != "0" {
				r.IMDbID = "tt" + strings.TrimPrefix(val, "tt")
				for len(r.IMDbID) < 9 {
					r.IMDbID = "tt0" + strings.TrimPrefix(r.IMDbID, "tt")
				}
			}
		case "tmdbid", "tmdb":
			r.TMDbID, _ = strconv.Atoi(val)
		case "tvdbid", "tvdb":
			r.TVDbID, _ = strconv.Atoi(val)
		case "infohash":
			r.InfoHash = strings.ToLower(val)
		case "magneturl":
			r.MagnetURL = val
		case "downloadvolumefactor":
			r.DownloadVol, _ = strconv.ParseFloat(val, 64)
		case "uploadvolumefactor":
			r.UploadVol, _ = strconv.ParseFloat(val, 64)
		case "minimumratio":
			r.MinRatio, _ = strconv.ParseFloat(val, 64)
		case "language":
			r.Languages = append(r.Languages, strings.ToLower(val))
		}
	}
	if c.Torznab && r.Seeders == 0 && r.Peers > 0 {
		r.Seeders = 0
	}
	return r
}

func appendUnique(s []int, v int) []int {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}
