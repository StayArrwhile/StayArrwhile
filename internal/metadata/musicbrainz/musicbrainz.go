// Package musicbrainz is a small, caching client for the MusicBrainz web
// service (ws/2, JSON). MusicBrainz asks every client to send at most one
// request a second, with a User-Agent that names the application, its
// version and a contact URL, and to back off when it answers 503. The
// client enforces that with one process-wide spacer: requests go one at a
// time, and every request (and every retry) waits until a full interval has
// passed since the previous answer arrived, whoever sent it. Only artists
// the owner asks about leave the box.
package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
)

// DefaultBaseURL is musicbrainz.org.
const DefaultBaseURL = "https://musicbrainz.org"

// ErrNotFound means MusicBrainz has no such entity.
var ErrNotFound = errors.New("MusicBrainz has nothing with that id")

// Cache stores raw responses (implemented over metadata_cache).
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Put(ctx context.Context, key string, value []byte, ttl time.Duration)
}

// Client talks to MusicBrainz or a local mirror.
type Client struct {
	// BaseURL returns the server root (musicbrainz.org or a mirror).
	BaseURL func(ctx context.Context) string
	// Interval returns the minimum time between two requests to baseURL:
	// one second for musicbrainz.org.
	Interval  func(baseURL string) time.Duration
	HTTP      *http.Client
	UserAgent func() string
	Cache     Cache
	// MaxAttempts per request when MusicBrainz says 503 or 429 (default 5).
	MaxAttempts int
	// Sleep waits between attempts (tests make it instant; nil = real).
	Sleep func(ctx context.Context, d time.Duration) error

	// Outcome is how the last request went (System health, phase 9).
	Outcome httpx.Outcome

	// slot is held by the one request in flight; last is when the previous
	// answer arrived (or, after a 503, the time a back-off pushes it to).
	init  sync.Once
	slot  chan struct{}
	mu    sync.Mutex
	last  time.Time
	calls atomic.Int64
	waits atomic.Int64
	backs atomic.Int64
}

// New returns a client for base (a fixed URL; use BaseURL for settings).
func New(base string) *Client {
	return &Client{
		BaseURL:   func(context.Context) string { return base },
		Interval:  func(string) time.Duration { return time.Second },
		HTTP:      httpx.NewClient(30*time.Second, true), // the owner types its address: guarded like every typed one
		UserAgent: func() string { return UserAgentFor("dev", "") },
	}
}

// Stats says how hard the client has worked (System and tests).
type Stats struct {
	Requests int64 `json:"requests"`
	Waited   int64 `json:"waited"`   // requests that had to wait for the interval
	BackOffs int64 `json:"backOffs"` // 503/429 answers that made it back off
}

// Stats returns the counters since start.
func (c *Client) Stats() Stats {
	return Stats{Requests: c.calls.Load(), Waited: c.waits.Load(), BackOffs: c.backs.Load()}
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// spacingMargin is added to every interval, for timers that fire a little
// early and clocks that tick coarsely.
const spacingMargin = 15 * time.Millisecond

// turn waits for this caller's turn: requests go one at a time, and each
// starts no sooner than interval (plus spacingMargin) after the previous
// answer arrived. It returns the function to call when this request's
// answer (or its failure) is in.
//
// The spacing counts from the answer, not from when the previous request
// left (v0.2.3, hardening F1). A request can be slow to arrive: the first on
// a new connection pays for DNS, TCP and TLS, and the next one, on the same
// connection, doesn't. Spaced by when they left, MusicBrainz could see two
// requests well under a second apart; an answer can't come back before its
// request arrived, so spaced by the answer it never does.
func (c *Client) turn(ctx context.Context, interval time.Duration) (answered func(), err error) {
	c.init.Do(func() { c.slot = make(chan struct{}, 1) })
	select {
	case c.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	c.mu.Lock()
	last := c.last
	c.mu.Unlock()
	if !last.IsZero() {
		if d := time.Until(last.Add(interval + spacingMargin)); d > 0 {
			c.waits.Add(1)
			t := time.NewTimer(d)
			select {
			case <-ctx.Done():
				t.Stop()
				<-c.slot
				return nil, ctx.Err()
			case <-t.C:
			}
		}
	}
	return func() {
		c.mu.Lock()
		if now := time.Now(); now.After(c.last) {
			c.last = now
		}
		c.mu.Unlock()
		<-c.slot
	}, nil
}

// pushBack keeps the next request at least d away (a 503's Retry-After).
func (c *Client) pushBack(d time.Duration, interval time.Duration) {
	c.mu.Lock()
	if next := time.Now().Add(d - interval); next.After(c.last) {
		c.last = next
	}
	c.mu.Unlock()
}

func (c *Client) get(ctx context.Context, path string, q url.Values, ttl time.Duration, dst any) error {
	base := DefaultBaseURL
	if c.BaseURL != nil {
		if b := strings.TrimSpace(c.BaseURL(ctx)); b != "" {
			base = b
		}
	}
	base = strings.TrimRight(base, "/")
	if q == nil {
		q = url.Values{}
	}
	q.Set("fmt", "json")
	cacheKey := "mb:" + base + path + "?" + q.Encode()
	if c.Cache != nil && ttl > 0 {
		if b, ok := c.Cache.Get(ctx, cacheKey); ok {
			return json.Unmarshal(b, dst)
		}
	}
	interval := time.Second
	if c.Interval != nil {
		interval = c.Interval(base)
	}
	attempts := c.MaxAttempts
	if attempts <= 0 {
		attempts = 5
	}
	backoff := 2 * time.Second
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		answered, err := c.turn(ctx, interval)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/ws/2"+path+"?"+q.Encode(), nil)
		if err != nil {
			answered()
			return fmt.Errorf("build MusicBrainz request: %w", err)
		}
		req.Header.Set("Accept", "application/json")
		if c.UserAgent != nil {
			req.Header.Set("User-Agent", c.UserAgent())
		}
		c.calls.Add(1)
		resp, err := httpx.Do(c.HTTP, nil, "", req)
		answered() // the next request counts its interval from here
		if err != nil {
			var se *httpx.StatusError
			if errors.As(err, &se) {
				switch se.Code {
				case http.StatusNotFound:
					c.Outcome.Record(nil, time.Now())
					return ErrNotFound
				case http.StatusServiceUnavailable, http.StatusTooManyRequests:
					c.backs.Add(1)
					wait := max(se.Retry, backoff)
					if se.Retry <= 0 {
						wait = backoff
					}
					backoff = min(backoff*2, 60*time.Second)
					lastErr = fmt.Errorf("%w (%s)", ErrBusy, se.Status)
					c.pushBack(wait, interval)
					if err := c.sleep(ctx, wait); err != nil {
						return err
					}
					continue
				case http.StatusBadRequest:
					c.Outcome.Record(nil, time.Now())
					return fmt.Errorf("MusicBrainz didn't accept the request: %s", strings.TrimSpace(errorText(se.Body)))
				}
			}
			if ctx.Err() == nil {
				c.Outcome.Record(err, time.Now())
			}
			return fmt.Errorf("MusicBrainz %w", err)
		}
		var raw json.RawMessage
		err = json.NewDecoder(resp.Body).Decode(&raw)
		_ = resp.Body.Close()
		if err != nil {
			c.Outcome.Record(err, time.Now())
			return fmt.Errorf("read MusicBrainz response: %w", err)
		}
		c.Outcome.Record(nil, time.Now())
		if c.Cache != nil && ttl > 0 {
			c.Cache.Put(ctx, cacheKey, raw, ttl)
		}
		return json.Unmarshal(raw, dst)
	}
	c.Outcome.Record(lastErr, time.Now())
	return fmt.Errorf("%w; gave up after %d tries, try again later", lastErr, attempts)
}

func errorText(body string) string {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(body), &e) == nil && e.Error != "" {
		return e.Error
	}
	return body
}

// ErrBusy is MusicBrainz answering 503 or 429 to every try: its rate limit
// at a busy hour. The same request can be made again later (item 114).
var ErrBusy = errors.New("MusicBrainz is busy")

// Contact is the project's public page, the contact MusicBrainz sees unless
// the owner set one. It must be reachable: the old one wasn't public (item
// 114).
const Contact = "https://github.com/StayArrwhile/StayArrwhile"

// UserAgentFor builds the User-Agent MusicBrainz asks for: the application,
// its version and a contact (the project page unless the owner set one).
func UserAgentFor(version, contact string) string {
	if version == "" {
		version = "dev"
	}
	if strings.TrimSpace(contact) == "" {
		contact = Contact
	}
	return "StayArrwhile/" + version + " ( " + strings.TrimSpace(contact) + " )"
}

// --- shapes (ws/2 JSON) ---

// LifeSpan is an artist's active years.
type LifeSpan struct {
	Begin string `json:"begin"`
	End   string `json:"end"`
	Ended bool   `json:"ended"`
}

// Alias is another name.
type Alias struct {
	Name     string `json:"name"`
	SortName string `json:"sort-name"`
	Type     string `json:"type"`
}

// Tag is a genre or tag with its vote count.
type Tag struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Artist is a MusicBrainz artist.
type Artist struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	SortName       string   `json:"sort-name"`
	Type           string   `json:"type"`
	Country        string   `json:"country"`
	Disambiguation string   `json:"disambiguation"`
	Score          int      `json:"score"`
	LifeSpan       LifeSpan `json:"life-span"`
	Aliases        []Alias  `json:"aliases"`
	Genres         []Tag    `json:"genres"`
	Tags           []Tag    `json:"tags"`
}

// ReleaseGroup is an album, EP or single across its editions.
type ReleaseGroup struct {
	ID               string   `json:"id"`
	Title            string   `json:"title"`
	PrimaryType      string   `json:"primary-type"`
	SecondaryTypes   []string `json:"secondary-types"`
	FirstReleaseDate string   `json:"first-release-date"`
	Disambiguation   string   `json:"disambiguation"`
}

// Recording is the recording a track plays.
type Recording struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Length int64  `json:"length"`
}

// Track is one position on a medium.
type Track struct {
	ID        string    `json:"id"`
	Position  int       `json:"position"`
	Number    string    `json:"number"`
	Title     string    `json:"title"`
	Length    int64     `json:"length"`
	Recording Recording `json:"recording"`
}

// Medium is a disc (or side, or file set).
type Medium struct {
	Position   int     `json:"position"`
	Format     string  `json:"format"`
	TrackCount int     `json:"track-count"`
	Tracks     []Track `json:"tracks"`
}

// LabelInfo is a release's label and catalogue number.
type LabelInfo struct {
	CatalogNumber string `json:"catalog-number"`
	Label         *struct {
		Name string `json:"name"`
	} `json:"label"`
}

// Release is one edition of a release group.
type Release struct {
	ID             string        `json:"id"`
	Title          string        `json:"title"`
	Status         string        `json:"status"`
	Date           string        `json:"date"`
	Country        string        `json:"country"`
	Disambiguation string        `json:"disambiguation"`
	ReleaseGroup   *ReleaseGroup `json:"release-group"`
	LabelInfo      []LabelInfo   `json:"label-info"`
	Media          []Medium      `json:"media"`
}

// TrackCount counts the release's tracks.
func (r Release) TrackCount() int {
	n := 0
	for _, m := range r.Media {
		n += max(len(m.Tracks), m.TrackCount)
	}
	return n
}

// Formats names the media: "CD", "2×CD", "Digital Media", "CD + DVD".
func (r Release) Formats() string {
	type cnt struct {
		f string
		n int
	}
	var order []cnt
	for _, m := range r.Media {
		f := m.Format
		if f == "" {
			f = "Unknown"
		}
		found := false
		for i := range order {
			if order[i].f == f {
				order[i].n++
				found = true
			}
		}
		if !found {
			order = append(order, cnt{f, 1})
		}
	}
	parts := make([]string, 0, len(order))
	for _, c := range order {
		if c.n > 1 {
			parts = append(parts, strconv.Itoa(c.n)+"×"+c.f)
		} else {
			parts = append(parts, c.f)
		}
	}
	return strings.Join(parts, " + ")
}

// Duration sums track lengths.
func (r Release) Duration() int64 {
	var d int64
	for _, m := range r.Media {
		for _, t := range m.Tracks {
			l := t.Length
			if l == 0 {
				l = t.Recording.Length
			}
			d += l
		}
	}
	return d
}

// Label is the first label's name.
func (r Release) Label() string {
	for _, li := range r.LabelInfo {
		if li.Label != nil && li.Label.Name != "" {
			return li.Label.Name
		}
	}
	return ""
}

// --- calls ---

// SearchArtists finds artists by name (best first).
func (c *Client) SearchArtists(ctx context.Context, term string, limit int) ([]Artist, error) {
	if limit <= 0 || limit > 25 {
		limit = 10
	}
	var out struct {
		Artists []Artist `json:"artists"`
	}
	q := url.Values{"query": {"artist:" + luceneQuote(term)}, "limit": {strconv.Itoa(limit)}}
	if err := c.get(ctx, "/artist", q, time.Hour, &out); err != nil {
		return nil, err
	}
	return out.Artists, nil
}

// luceneQuote quotes a phrase for MusicBrainz's search syntax.
func luceneQuote(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(strings.TrimSpace(s))
	return `"` + s + `"`
}

// Artist looks an artist up with aliases and genres.
func (c *Client) Artist(ctx context.Context, mbid string) (*Artist, error) {
	if !validMBID(mbid) {
		return nil, ErrNotFound
	}
	var a Artist
	if err := c.get(ctx, "/artist/"+mbid, url.Values{"inc": {"aliases+genres"}}, 6*time.Hour, &a); err != nil {
		return nil, err
	}
	return &a, nil
}

// ReleaseGroups lists every release group of an artist (paged 100 at a time).
func (c *Client) ReleaseGroups(ctx context.Context, artistMBID string) ([]ReleaseGroup, error) {
	var all []ReleaseGroup
	err := c.ReleaseGroupPages(ctx, artistMBID, func(groups []ReleaseGroup, _, _ int) error {
		all = append(all, groups...)
		return nil
	})
	return all, err
}

// ReleaseGroupPages reads an artist's release groups 100 at a time and
// hands each page to each as it arrives, with how many pages have come and
// how many there are, so a caller can show progress and add albums as they
// arrive (field notes item 6: a big discography took several seconds, at
// MusicBrainz's one request a second, before anything showed).
func (c *Client) ReleaseGroupPages(ctx context.Context, artistMBID string, each func(groups []ReleaseGroup, page, pages int) error) error {
	if IsVariousArtists(artistMBID, "") {
		return ErrVariousArtists // item 161: never its whole catalogue
	}
	for offset, page := 0, 1; ; page++ {
		var resp struct {
			Count  int            `json:"release-group-count"`
			Groups []ReleaseGroup `json:"release-groups"`
		}
		q := url.Values{"artist": {artistMBID}, "limit": {"100"}, "offset": {strconv.Itoa(offset)}}
		if err := c.get(ctx, "/release-group", q, 6*time.Hour, &resp); err != nil {
			return err
		}
		offset += len(resp.Groups)
		pages := (min(resp.Count, 2000) + 99) / 100
		if err := each(resp.Groups, page, max(pages, page)); err != nil {
			return err
		}
		if len(resp.Groups) == 0 || offset >= resp.Count || offset >= 2000 {
			return nil
		}
	}
}

// Releases lists an artist's releases with their track lists and release
// groups (paged 100 at a time).
func (c *Client) Releases(ctx context.Context, artistMBID string) ([]Release, error) {
	if IsVariousArtists(artistMBID, "") {
		return nil, ErrVariousArtists // item 161: never its whole catalogue
	}
	var all []Release
	for offset := 0; ; {
		var page struct {
			Count    int       `json:"release-count"`
			Releases []Release `json:"releases"`
		}
		q := url.Values{"artist": {artistMBID}, "inc": {"recordings+release-groups+labels+media"}, "limit": {"100"}, "offset": {strconv.Itoa(offset)}}
		if err := c.get(ctx, "/release", q, 6*time.Hour, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Releases...)
		offset += len(page.Releases)
		if len(page.Releases) == 0 || offset >= page.Count || offset >= 5000 {
			return all, nil
		}
	}
}

// ReleasesOfGroup lists one release group's releases with track lists,
// page by page: MusicBrainz caps a browse with track lists at 500 tracks,
// so one page of a big group held only its first editions (audit C1-5).
func (c *Client) ReleasesOfGroup(ctx context.Context, rgMBID string) ([]Release, error) {
	var all []Release
	for offset := 0; ; {
		var page struct {
			Count    int       `json:"release-count"`
			Releases []Release `json:"releases"`
		}
		q := url.Values{"release-group": {rgMBID}, "inc": {"recordings+release-groups+labels+media"}, "limit": {"100"}, "offset": {strconv.Itoa(offset)}}
		if err := c.get(ctx, "/release", q, 6*time.Hour, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Releases...)
		offset += len(page.Releases)
		if len(page.Releases) == 0 || offset >= page.Count || offset >= 5000 {
			return all, nil
		}
	}
}

func validMBID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return false
			}
		}
	}
	return true
}

// ValidMBID reports whether s looks like a MusicBrainz id.
func ValidMBID(s string) bool { return validMBID(s) }
