// Package opensubtitles is the OpenSubtitles.com REST API (v1) as a
// subtitle provider: an API key plus a user sign-in, searches by TMDB/IMDb
// id and file hash, and downloads counted against the account's daily
// quota. https://opensubtitles.stoplight.io/docs/opensubtitles-api
package opensubtitles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
)

// Name is the provider's name in settings and history.
const Name = "opensubtitles"

// DefaultBaseURL is the public API.
const DefaultBaseURL = "https://api.opensubtitles.com/api/v1"

// Client talks to OpenSubtitles.com.
type Client struct {
	BaseURL   string
	APIKey    string
	Username  string
	Password  string
	UserAgent string // "StayArrwhile v1.0": OpenSubtitles asks for the app name and version
	HTTP      *http.Client
	Limiter   *httpx.Limiter
	Now       func() time.Time
	// Log notes a fall-back from the host sign-in handed back (nil: quiet).
	Log *slog.Logger

	mu      sync.Mutex
	token   string
	tokenAt time.Time
	base    string // the base_url sign-in hands back (VIP accounts get their own host)
}

// New returns a client with the shared limits: OpenSubtitles allows 5
// requests a second per address; StayArrwhile stays at 2.
func New(baseURL, apiKey, username, password, version string, hc *http.Client) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if version == "" {
		version = "dev"
	}
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), APIKey: apiKey, Username: username, Password: password,
		UserAgent: "StayArrwhile v" + version, HTTP: hc, Limiter: limiter, Now: time.Now}
}

// One limiter for every client, so a settings change doesn't reset it.
// Its bucket is the configured server's (limitKey): the owner's one
// OpenSubtitles keeps one bucket, and the test package's many fake servers
// don't wait behind each other's requests.
var limiter = httpx.NewLimiter(2, 1)

// Name implements subtitles.Provider.
func (c *Client) Name() string { return Name }

type apiError struct {
	Message string   `json:"message"`
	Errors  []string `json:"errors"`
	Status  int      `json:"status"`
}

func (c *Client) apiBase() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.base != "" {
		return c.base
	}
	return c.BaseURL
}

// answer is one call's reply: its status, raw body and the host that
// answered (after any redirect), for error words.
type answer struct {
	st   int
	raw  []byte
	host string
}

// where says which host answered, and where it was sent from if it was
// redirected: "vip.example.org (sent on from api.opensubtitles.com)".
func where(asked, answered string) string {
	if answered == "" || strings.EqualFold(asked, answered) {
		return asked
	}
	return answered + " (sent on from " + asked + ")"
}

// refused is a 401 or 403 in words, with the call and the host, never the
// key (field notes item 68: "Invalid domain" for one title).
func refused(what, call string, a answer) *subtitles.AuthError {
	return &subtitles.AuthError{Message: fmt.Sprintf("OpenSubtitles refused %s (%s) on the %s at %s", what, message(a.raw, strconv.Itoa(a.st)), call, a.host),
		Call: call}
}

// call is do for the callers that want the answer's host as well.
func (c *Client) call(ctx context.Context, method, path string, query url.Values, body any, auth bool, out any) (answer, error) {
	asked := ""
	if u, err := url.Parse(c.apiBase()); err == nil {
		asked = u.Host
	}
	var host string
	st, raw, err := c.doAt(ctx, method, path, query, body, auth, out, &host)
	return answer{st: st, raw: raw, host: where(asked, host)}, err
}

// doAt sends one request and decodes a JSON answer into out. It returns
// the status and raw body for the caller's error handling, and the host
// that answered.
func (c *Client) doAt(ctx context.Context, method, path string, query url.Values, body any, auth bool, out any, host *string) (int, []byte, error) {
	if err := c.Limiter.Wait(ctx, c.limitKey()); err != nil {
		return 0, nil, err
	}
	u := c.apiBase() + path
	if len(query) > 0 {
		u += "?" + sortedQuery(query)
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Api-Key", c.APIKey)
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth {
		c.mu.Lock()
		tok := c.token
		c.mu.Unlock()
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("couldn't reach OpenSubtitles: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if host != nil && resp.Request != nil && resp.Request.URL != nil {
		*host = resp.Request.URL.Host
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read OpenSubtitles' answer: %w", err)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		wait := httpx.RetryAfter(resp.Header, 10*time.Second)
		c.Limiter.BackOff(c.limitKey(), time.Now().Add(wait))
		return resp.StatusCode, raw, fmt.Errorf("OpenSubtitles asked StayArrwhile to slow down; trying again in %s", wait.Round(time.Second))
	}
	if resp.StatusCode/100 == 2 && out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, raw, fmt.Errorf("OpenSubtitles answered with something StayArrwhile can't read: %w", err)
		}
	}
	return resp.StatusCode, raw, nil
}

// sortedQuery encodes q with keys in alphabetical order and lower-case
// values, the form OpenSubtitles serves without a redirect.
func sortedQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		for _, v := range q[k] {
			parts = append(parts, url.QueryEscape(k)+"="+strings.ReplaceAll(url.QueryEscape(strings.ToLower(v)), "%2C", ","))
		}
	}
	return strings.Join(parts, "&")
}

func message(raw []byte, fallback string) string {
	var e apiError
	if json.Unmarshal(raw, &e) == nil {
		if e.Message != "" {
			return strings.TrimSpace(e.Message)
		}
		if len(e.Errors) > 0 {
			return strings.Join(e.Errors, "; ")
		}
	}
	return fallback
}

type loginReply struct {
	User struct {
		AllowedDownloads int    `json:"allowed_downloads"`
		Level            string `json:"level"`
		VIP              bool   `json:"vip"`
	} `json:"user"`
	BaseURL string `json:"base_url"`
	Token   string `json:"token"`
}

// login signs in (tokens last a day; StayArrwhile renews them after 12 h).
func (c *Client) login(ctx context.Context, force bool) (loginReply, error) {
	c.mu.Lock()
	fresh := c.token != "" && c.Now().Sub(c.tokenAt) < 12*time.Hour
	c.mu.Unlock()
	if fresh && !force {
		return loginReply{}, nil
	}
	if c.APIKey == "" {
		return loginReply{}, &subtitles.AuthError{Message: "OpenSubtitles needs an API key: create one under your account's API consumers"}
	}
	if c.Username == "" || c.Password == "" {
		return loginReply{}, &subtitles.AuthError{Message: "OpenSubtitles needs your username and password to download subtitles"}
	}
	var r loginReply
	// Sign-in always goes to the configured address; base_url is for the
	// calls after it.
	c.mu.Lock()
	c.base = ""
	c.mu.Unlock()
	a, err := c.call(ctx, http.MethodPost, "/login", nil, map[string]string{"username": c.Username, "password": c.Password}, false, &r)
	if err != nil {
		return r, err
	}
	switch {
	case a.st == http.StatusUnauthorized:
		return r, refused("the username or password", "sign-in", a)
	case a.st == http.StatusForbidden:
		return r, refused("the API key", "sign-in", a)
	case a.st/100 != 2 || r.Token == "":
		return r, fmt.Errorf("OpenSubtitles sign-in failed: %s", message(a.raw, http.StatusText(a.st)))
	}
	c.mu.Lock()
	c.token, c.tokenAt = r.Token, c.Now()
	c.base = apiHost(c.BaseURL, r.BaseURL)
	c.mu.Unlock()
	return r, nil
}

func refusedStatus(st int) bool { return st == http.StatusUnauthorized || st == http.StatusForbidden }

func (c *Client) hasAccount() bool { return c.Username != "" && c.Password != "" }

// signedIn sends a call with the sign-in token (field notes item 90): a
// VIP account's own host refuses calls without it ("Invalid domain"). It
// signs in first if the token is missing or old. A 401 (the token expired
// early), or a refusal at the host sign-in handed back, signs in again
// once and retries; refused at that host again, the call and the ones
// after it go to the configured address until the next sign-in, and the
// log says so. A 403 at the configured address is the answer as it is.
func (c *Client) signedIn(ctx context.Context, method, path string, query url.Values, body any, out any) (answer, error) {
	if _, err := c.login(ctx, false); err != nil {
		return answer{}, err
	}
	a, err := c.call(ctx, method, path, query, body, true, out)
	if err != nil || !refusedStatus(a.st) {
		return a, err
	}
	c.mu.Lock()
	elsewhere := c.base != ""
	c.mu.Unlock()
	if a.st == http.StatusForbidden && !elsewhere {
		return a, nil
	}
	if _, err := c.login(ctx, true); err != nil {
		return a, err
	}
	a, err = c.call(ctx, method, path, query, body, true, out)
	if err != nil || !refusedStatus(a.st) {
		return a, err
	}
	c.mu.Lock()
	other := c.base
	c.base = ""
	c.mu.Unlock()
	if other == "" {
		return a, nil // refused at the configured address itself
	}
	if c.Log != nil {
		vip, conf := other, c.BaseURL
		if u, err := url.Parse(other); err == nil {
			vip = u.Host
		}
		if u, err := url.Parse(c.BaseURL); err == nil {
			conf = u.Host
		}
		c.Log.Warn("OpenSubtitles refused the call at the host its sign-in gave twice; using the configured address until the next sign-in",
			"call", path, "refused_at", vip, "configured", conf, "answer", message(a.raw, strconv.Itoa(a.st)))
	}
	return c.call(ctx, method, path, query, body, true, out)
}

// apiHost is the API root later calls use after sign-in: the base_url
// OpenSubtitles hands back (a VIP account's own host, sometimes with a
// scheme or the /api/v1 path), on the configured scheme and path; "" keeps
// the configured address (v0.4.0, item 68: a call sent to the wrong host is
// refused with "Invalid domain").
func apiHost(configured, baseURL string) string {
	b := strings.TrimSpace(baseURL)
	if b == "" {
		return ""
	}
	u, err := url.Parse(configured)
	if err != nil {
		return ""
	}
	host := b
	if strings.Contains(b, "://") {
		bu, err := url.Parse(b)
		if err != nil || bu.Host == "" {
			return ""
		}
		host = bu.Host
	} else if i := strings.IndexByte(b, '/'); i >= 0 {
		host = b[:i]
	}
	if host == "" || strings.EqualFold(host, u.Host) {
		return ""
	}
	u.Host = host
	return strings.TrimRight(u.String(), "/")
}

// Check signs in and reads the account's quota.
func (c *Client) Check(ctx context.Context) (subtitles.Quota, error) {
	if c.APIKey != "" && (c.Username == "" || c.Password == "") {
		// Only a key: check it with a read-only call; downloads need the account.
		a, err := c.call(ctx, http.MethodGet, "/infos/formats", nil, nil, false, nil)
		switch {
		case err != nil:
			return subtitles.Quota{Remaining: -1}, err
		case a.st == http.StatusUnauthorized || a.st == http.StatusForbidden:
			return subtitles.Quota{Remaining: -1}, refused("the API key", "key check", a)
		case a.st/100 != 2:
			return subtitles.Quota{Remaining: -1}, fmt.Errorf("OpenSubtitles didn't answer the key check: %s", message(a.raw, http.StatusText(a.st)))
		}
		return subtitles.Quota{Remaining: -1}, &subtitles.AuthError{Message: "The API key works; add your OpenSubtitles username and password to download subtitles"}
	}
	lr, err := c.login(ctx, true)
	if err != nil {
		return subtitles.Quota{Remaining: -1}, err
	}
	var info struct {
		Data struct {
			AllowedDownloads   int `json:"allowed_downloads"`
			RemainingDownloads int `json:"remaining_downloads"`
			DownloadsCount     int `json:"downloads_count"`
		} `json:"data"`
	}
	a, err := c.signedIn(ctx, http.MethodGet, "/infos/user", nil, nil, &info)
	switch {
	case err != nil:
		return subtitles.Quota{Total: lr.User.AllowedDownloads, Remaining: -1}, err
	case refusedStatus(a.st):
		return subtitles.Quota{Total: lr.User.AllowedDownloads, Remaining: -1}, refused("the account", "account check", a)
	case a.st/100 != 2:
		return subtitles.Quota{Total: lr.User.AllowedDownloads, Remaining: -1}, fmt.Errorf("OpenSubtitles account check failed: %s", message(a.raw, http.StatusText(a.st)))
	}
	total := info.Data.AllowedDownloads
	if total == 0 {
		total = lr.User.AllowedDownloads
	}
	return subtitles.Quota{Total: total, Remaining: info.Data.RemainingDownloads}, nil
}

type searchReply struct {
	TotalPages int `json:"total_pages"`
	Data       []struct {
		ID         string `json:"id"`
		Attributes struct {
			Language          string  `json:"language"`
			DownloadCount     int     `json:"download_count"`
			HearingImpaired   bool    `json:"hearing_impaired"`
			ForeignPartsOnly  bool    `json:"foreign_parts_only"`
			FromTrusted       bool    `json:"from_trusted"`
			AITranslated      bool    `json:"ai_translated"`
			MachineTranslated bool    `json:"machine_translated"`
			UploadDate        string  `json:"upload_date"`
			Release           string  `json:"release"`
			MovieHashMatch    bool    `json:"moviehash_match"`
			Ratings           float64 `json:"ratings"`
			Files             []struct {
				FileID   int64  `json:"file_id"`
				FileName string `json:"file_name"`
			} `json:"files"`
		} `json:"attributes"`
	} `json:"data"`
}

// Search implements subtitles.Provider.
func (c *Client) Search(ctx context.Context, q subtitles.Query) ([]subtitles.Candidate, error) {
	if c.APIKey == "" {
		return nil, &subtitles.AuthError{Message: "OpenSubtitles needs an API key"}
	}
	v := url.Values{}
	langs := append([]string(nil), q.Languages...)
	sort.Strings(langs)
	v.Set("languages", strings.Join(langs, ","))
	if q.Hash != "" {
		v.Set("moviehash", q.Hash)
	}
	if q.HI != "" {
		v.Set("hearing_impaired", q.HI)
	}
	if q.ForcedOnly {
		v.Set("foreign_parts_only", "only")
	} else {
		v.Set("foreign_parts_only", "exclude")
	}
	imdb := strings.TrimLeft(strings.TrimPrefix(strings.ToLower(q.IMDbID), "tt"), "0")
	switch q.Kind {
	case "episode":
		v.Set("type", "episode")
		v.Set("season_number", strconv.Itoa(q.Season))
		v.Set("episode_number", strconv.Itoa(q.Episode))
		switch {
		case q.TMDbID > 0:
			v.Set("parent_tmdb_id", strconv.FormatInt(q.TMDbID, 10))
		case imdb != "":
			v.Set("parent_imdb_id", imdb)
		default:
			v.Set("query", q.Title)
		}
	default:
		v.Set("type", "movie")
		switch {
		case q.TMDbID > 0:
			v.Set("tmdb_id", strconv.FormatInt(q.TMDbID, 10))
		case imdb != "":
			v.Set("imdb_id", imdb)
		default:
			v.Set("query", q.Title)
			if q.Year > 0 {
				v.Set("year", strconv.Itoa(q.Year))
			}
		}
	}
	var r searchReply
	var a answer
	var err error
	if c.hasAccount() {
		// Signed in, with the token: a VIP account's host refuses searches
		// without it (item 90).
		a, err = c.signedIn(ctx, http.MethodGet, "/subtitles", v, nil, &r)
	} else {
		a, err = c.call(ctx, http.MethodGet, "/subtitles", v, nil, false, &r)
	}
	if err != nil {
		return nil, err
	}
	switch {
	case a.st == http.StatusUnauthorized || a.st == http.StatusForbidden:
		return nil, refused("the API key", "search", a)
	case a.st/100 != 2:
		return nil, fmt.Errorf("OpenSubtitles search failed: %s", message(a.raw, http.StatusText(a.st)))
	}
	var out []subtitles.Candidate
	for _, d := range r.Data {
		a := d.Attributes
		var up int64
		if t, err := time.Parse(time.RFC3339, a.UploadDate); err == nil {
			up = t.UnixMilli()
		}
		lang := subtitles.Normalize(a.Language)
		if lang == "" {
			continue
		}
		for i, f := range a.Files {
			if i > 0 {
				break // multi-CD subtitles: the first file only
			}
			out = append(out, subtitles.Candidate{
				Provider: Name, ID: strconv.FormatInt(f.FileID, 10), Lang: lang, Release: a.Release, FileName: f.FileName,
				HI: a.HearingImpaired, Forced: a.ForeignPartsOnly, HashMatch: a.MovieHashMatch && q.Hash != "",
				Downloads: a.DownloadCount, FromTrust: a.FromTrusted, AI: a.AITranslated || a.MachineTranslated, Uploaded: up,
			})
		}
	}
	return out, nil
}

type downloadReply struct {
	Link         string `json:"link"`
	FileName     string `json:"file_name"`
	Requests     int    `json:"requests"`
	Remaining    int    `json:"remaining"`
	Message      string `json:"message"`
	ResetTime    string `json:"reset_time"`
	ResetTimeUTC string `json:"reset_time_utc"`
}

func (d downloadReply) reset() time.Time {
	t, _ := time.Parse(time.RFC3339, d.ResetTimeUTC)
	return t
}

// Download implements subtitles.Provider: it asks for a download link
// (which counts against the quota) and fetches the file.
func (c *Client) Download(ctx context.Context, cand subtitles.Candidate) ([]byte, subtitles.Quota, error) {
	q := subtitles.Quota{Remaining: -1}
	id, err := strconv.ParseInt(cand.ID, 10, 64)
	if err != nil {
		return nil, q, fmt.Errorf("not an OpenSubtitles file id: %q", cand.ID)
	}
	body := map[string]any{"file_id": id, "sub_format": "srt"}
	var r downloadReply
	// A token that expired early, or a VIP host's refusal, signs in again
	// once (signedIn).
	a, err := c.signedIn(ctx, http.MethodPost, "/download", nil, body, &r)
	if err != nil {
		return nil, q, err
	}
	st, raw := a.st, a.raw
	if st == http.StatusNotAcceptable || (st/100 == 2 && r.Link == "" && r.Remaining <= 0 && r.ResetTimeUTC != "") {
		var qr downloadReply
		_ = json.Unmarshal(raw, &qr)
		// "requests" counts the refused one too (101 of 100).
		return nil, subtitles.Quota{Total: max(qr.Requests-1, 0) + qr.Remaining, Remaining: 0, ResetAt: qr.reset()},
			&subtitles.QuotaError{Provider: "OpenSubtitles", ResetAt: qr.reset(), Message: strings.TrimSpace(qr.Message)}
	}
	switch {
	case st == http.StatusUnauthorized || st == http.StatusForbidden:
		return nil, q, refused("the download", "download", a)
	case st/100 != 2 || r.Link == "":
		return nil, q, fmt.Errorf("OpenSubtitles download failed: %s", message(raw, http.StatusText(st)))
	}
	q = subtitles.Quota{Total: r.Requests + r.Remaining, Remaining: r.Remaining, ResetAt: r.reset()}
	b, err := c.fetch(ctx, r.Link)
	return b, q, err
}

func (c *Client) fetch(ctx context.Context, link string) ([]byte, error) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("OpenSubtitles gave a download link StayArrwhile can't use")
	}
	if err := c.Limiter.Wait(ctx, c.limitKey()); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("couldn't fetch the subtitle: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("fetching the subtitle failed: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("couldn't fetch the subtitle: %w", err)
	}
	return b, nil
}

func init() {
	subtitles.Factories[Name] = func(s *subtitles.Service, cfg subtitles.ProviderConfig) subtitles.Provider {
		c := New(s.OpenSubtitlesURL, cfg.APIKey, cfg.Username, cfg.Password, s.Version, s.HTTP)
		c.Log = s.Log
		if s.Clock != nil {
			c.Now = s.Clock.Now
		}
		return c
	}
}

// limitKey is the rate-limit bucket: one per configured server (the base
// URL the owner set, not the one a sign-in hands back, so a VIP account's
// own host shares it).
func (c *Client) limitKey() string { return "opensubtitles " + c.BaseURL }
