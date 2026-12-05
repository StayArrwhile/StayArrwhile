package testfakes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OSSub is a subtitle the fake OpenSubtitles.com offers.
type OSSub struct {
	FileID   int64
	Language string // "en", "cy", "pt-BR"
	Release  string
	FileName string
	HI       bool
	Forced   bool
	Trusted  bool
	AI       bool
	Count    int // download_count
	// The feature: a film by TMDbID, or an episode by ParentTMDbID,
	// Season and Episode.
	TMDbID       int
	ParentTMDbID int
	Season       int
	Episode      int
	// MovieHash marks the exact file (moviehash_match when searched with it).
	MovieHash string
	// Content is the file served after a download ("" = a generated SRT).
	Content string
}

// OSRequest is one request the fake received.
type OSRequest struct {
	Method, Path, RawQuery, UserAgent, APIKey string
	Auth                                      bool
	// Host is the host the request was sent to.
	Host string
}

// OpenSubtitles fakes the OpenSubtitles.com REST API v1: /login,
// /infos/user, /subtitles and /download (with the daily quota and its 406
// answer), plus the download links it hands out. Field names follow the
// API documentation (testdata/subtitles/opensubtitles-shapes.json).
type OpenSubtitles struct {
	*httptest.Server
	Key   string
	Users map[string]string // username → password
	Subs  []OSSub
	// Allowed is the account's downloads per day (default 20, the free tier).
	Allowed int
	Now     func() time.Time
	// Refuse, when it returns words, answers the call with 403 and them,
	// after the key check: "Invalid domain" for one call or one title
	// (field notes item 68).
	Refuse func(r *http.Request) string
	// LoginBaseURL is the base_url sign-in hands back (default: this
	// server's host), as VIP accounts get their own API host. That host,
	// like the real vip-api.opensubtitles.com, refuses every call without a
	// signed-in token with 403 "Invalid domain" (field notes item 90).
	LoginBaseURL string
	// Answering, when set, runs after the call is recorded and answered but
	// before the answer reaches the app, outside the fake's lock: a test can
	// hold the app there while Requests already shows the call. Set it with
	// SetAnswering.
	Answering func(r *http.Request)

	mu       sync.Mutex
	used     int
	resetAt  time.Time
	requests []OSRequest
	tokens   map[string]string // token → username
	links    map[string]int64  // link id → file id
	seq      int
}

// NewOpenSubtitles starts the fake on addr ("127.0.0.1:0" for a random port).
func NewOpenSubtitles(key string, users map[string]string, subs []OSSub, addr string) *OpenSubtitles {
	o := &OpenSubtitles{Key: key, Users: users, Subs: subs, Allowed: 20, Now: time.Now,
		tokens: map[string]string{}, links: map[string]int64{}}
	var at []string
	if addr != "127.0.0.1:0" {
		at = []string{addr}
	}
	o.Server = newServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.serve(w, r)
		o.mu.Lock()
		hold := o.Answering
		o.mu.Unlock()
		if hold != nil {
			hold(r) // the answer is still in the handler: the app waits for it
		}
	}), at)
	return o
}

// BaseURL is the API root to configure ("…/api/v1").
func (o *OpenSubtitles) BaseURL() string { return o.URL + "/api/v1" }

// Requests returns what the fake received so far.
func (o *OpenSubtitles) Requests() []OSRequest {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]OSRequest(nil), o.requests...)
}

// Downloads counts the quota-counted downloads since the last reset.
func (o *OpenSubtitles) Downloads() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.used
}

// SetUsed sets how many downloads the account has used today.
func (o *OpenSubtitles) SetUsed(n int) {
	o.mu.Lock()
	o.used = n
	o.mu.Unlock()
}

// SetSubs replaces the catalogue.
func (o *OpenSubtitles) SetSubs(subs []OSSub) {
	o.mu.Lock()
	o.Subs = subs
	o.mu.Unlock()
}

func (o *OpenSubtitles) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// reset is when the quota renews: 24 hours after the first download of
// the day (the fake keeps it simple).
func (o *OpenSubtitles) quotaState() (remaining int, reset time.Time) {
	now := o.Now()
	if !o.resetAt.IsZero() && !now.Before(o.resetAt) {
		o.used, o.resetAt = 0, time.Time{}
	}
	if o.resetAt.IsZero() {
		reset = now.Add(24 * time.Hour).Truncate(time.Second)
	} else {
		reset = o.resetAt
	}
	return max(o.Allowed-o.used, 0), reset
}

func (o *OpenSubtitles) serve(w http.ResponseWriter, r *http.Request) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.requests = append(o.requests, OSRequest{Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery,
		UserAgent: r.Header.Get("User-Agent"), APIKey: r.Header.Get("Api-Key"), Auth: r.Header.Get("Authorization") != "", Host: r.Host})

	if strings.HasPrefix(r.URL.Path, "/download/") {
		o.serveFile(w, r)
		return
	}
	// The e2e suite uses up the quota with POST /_fake/used?n=20.
	if r.URL.Path == "/_fake/used" && r.Method == http.MethodPost {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		o.used = n
		if n > 0 && o.resetAt.IsZero() {
			_, o.resetAt = o.quotaState()
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
		http.NotFound(w, r)
		return
	}
	// The real API refuses requests without an app User-Agent and key.
	if ua := r.Header.Get("User-Agent"); ua == "" || strings.HasPrefix(ua, "Go-http-client") {
		o.writeJSON(w, http.StatusForbidden, map[string]any{"message": "You must provide a User-Agent with your app name and version", "status": 403})
		return
	}
	if r.Header.Get("Api-Key") != o.Key {
		o.writeJSON(w, http.StatusForbidden, map[string]any{"message": "You cannot consume this service", "status": 403})
		return
	}
	if o.Refuse != nil {
		if msg := o.Refuse(r); msg != "" {
			o.writeJSON(w, http.StatusForbidden, map[string]any{"message": msg, "status": 403})
			return
		}
	}
	user := ""
	if tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); tok != "" {
		user = o.tokens[tok]
	}
	if vip := hostOf(o.LoginBaseURL); vip != "" && strings.EqualFold(r.Host, vip) && user == "" {
		o.writeJSON(w, http.StatusForbidden, map[string]any{"message": "Invalid domain", "status": 403})
		return
	}
	switch path := strings.TrimPrefix(r.URL.Path, "/api/v1"); {
	case path == "/login" && r.Method == http.MethodPost:
		var in struct{ Username, Password string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if pw, ok := o.Users[in.Username]; !ok || pw != in.Password {
			o.writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "Error, invalid username/password", "status": 401})
			return
		}
		o.seq++
		tok := fmt.Sprintf("fake-os-token-%d", o.seq)
		o.tokens[tok] = in.Username
		base := r.Host
		if o.LoginBaseURL != "" {
			base = o.LoginBaseURL
		}
		o.writeJSON(w, http.StatusOK, map[string]any{
			"user": map[string]any{"allowed_downloads": o.Allowed, "allowed_translations": 1, "level": "Sub leecher",
				"user_id": 7001, "ext_installed": false, "vip": false},
			"base_url": base, "token": tok, "status": 200,
		})
	case path == "/logout" && r.Method == http.MethodDelete:
		delete(o.tokens, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		o.writeJSON(w, http.StatusOK, map[string]any{"message": "token successfully destroyed", "status": 200})
	case path == "/infos/user":
		if user == "" {
			o.writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "You must be logged in", "status": 401})
			return
		}
		rem, _ := o.quotaState()
		o.writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
			"allowed_translations": 1, "allowed_downloads": o.Allowed, "level": "Sub leecher", "user_id": 7001,
			"ext_installed": false, "vip": false, "downloads_count": o.used, "remaining_downloads": rem,
		}})
	case path == "/infos/formats":
		o.writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"output_formats": []string{"srt", "sub", "mpl", "webvtt", "dfxp", "txt"}}})
	case path == "/subtitles" && r.Method == http.MethodGet:
		o.search(w, r)
	case path == "/download" && r.Method == http.MethodPost:
		if user == "" {
			o.writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "You must be logged in to download", "status": 401})
			return
		}
		var in struct {
			FileID int64 `json:"file_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		rem, reset := o.quotaState()
		if rem <= 0 {
			if o.resetAt.IsZero() {
				o.resetAt = reset // the day started with the first download
			}
			left := reset.Sub(o.Now())
			o.writeJSON(w, http.StatusNotAcceptable, map[string]any{
				"requests": o.used + 1, "remaining": 0,
				"message": fmt.Sprintf("You have downloaded your allowed %d subtitles for 24h.Your quota will be renewed in %02d hours and %02d minutes (%s UTC) ",
					o.Allowed, int(left.Hours()), int(left.Minutes())%60, reset.UTC().Format("2006-01-02 15:04:05")),
				"reset_time":     fmt.Sprintf("%02d hours and %02d minutes", int(left.Hours()), int(left.Minutes())%60),
				"reset_time_utc": reset.UTC().Format("2006-01-02T15:04:05.000Z"),
			})
			return
		}
		var sub *OSSub
		for i := range o.Subs {
			if o.Subs[i].FileID == in.FileID {
				sub = &o.Subs[i]
			}
		}
		if sub == nil {
			o.writeJSON(w, http.StatusNotFound, map[string]any{"message": "Invalid file_id", "status": 404})
			return
		}
		if o.resetAt.IsZero() {
			o.resetAt = reset
		}
		o.used++
		o.seq++
		id := fmt.Sprintf("dl%d", o.seq)
		o.links[id] = sub.FileID
		name := sub.FileName
		if name == "" {
			name = sub.Release + ".srt"
		}
		left := o.resetAt.Sub(o.Now())
		o.writeJSON(w, http.StatusOK, map[string]any{
			"link":      "http://" + r.Host + "/download/" + id + "/" + url.PathEscape(name),
			"file_name": name, "requests": o.used, "remaining": o.Allowed - o.used,
			"message":        fmt.Sprintf("Your quota will be renewed in %02d hours and %02d minutes (%s UTC) ", int(left.Hours()), int(left.Minutes())%60, o.resetAt.UTC().Format("2006-01-02 15:04:05")),
			"reset_time":     fmt.Sprintf("%02d hours and %02d minutes", int(left.Hours()), int(left.Minutes())%60),
			"reset_time_utc": o.resetAt.UTC().Format("2006-01-02T15:04:05.000Z"),
		})
	default:
		o.writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not found", "status": 404})
	}
}

func (o *OpenSubtitles) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	// The real API redirects unsorted or upper-case queries; the fake
	// refuses them so the client keeps the canonical form.
	keys := make([]string, 0, len(q))
	for _, kv := range strings.Split(r.URL.RawQuery, "&") {
		k, v, _ := strings.Cut(kv, "=")
		keys = append(keys, k)
		if v != strings.ToLower(v) {
			o.writeJSON(w, http.StatusBadRequest, map[string]any{"message": "query values must be lower case", "status": 400})
			return
		}
	}
	if !sort.StringsAreSorted(keys) {
		o.writeJSON(w, http.StatusBadRequest, map[string]any{"message": "query parameters must be sorted", "status": 400})
		return
	}
	langs := map[string]bool{}
	for _, l := range strings.Split(q.Get("languages"), ",") {
		if l != "" {
			langs[strings.ToLower(l)] = true
		}
	}
	num := func(k string) int { n, _ := strconv.Atoi(q.Get(k)); return n }
	var data []any
	for _, s := range o.Subs {
		if len(langs) > 0 && !langs[strings.ToLower(s.Language)] {
			continue
		}
		switch q.Get("type") {
		case "episode":
			if s.ParentTMDbID == 0 || (num("parent_tmdb_id") != 0 && s.ParentTMDbID != num("parent_tmdb_id")) ||
				s.Season != num("season_number") || s.Episode != num("episode_number") {
				continue
			}
		case "movie":
			if s.TMDbID == 0 || (num("tmdb_id") != 0 && s.TMDbID != num("tmdb_id")) {
				continue
			}
		}
		switch q.Get("hearing_impaired") {
		case "exclude":
			if s.HI {
				continue
			}
		case "only":
			if !s.HI {
				continue
			}
		}
		switch q.Get("foreign_parts_only") {
		case "exclude":
			if s.Forced {
				continue
			}
		case "only":
			if !s.Forced {
				continue
			}
		}
		name := s.FileName
		if name == "" {
			name = s.Release + ".srt"
		}
		feature := map[string]any{"feature_id": 5000 + s.TMDbID + s.ParentTMDbID, "feature_type": "Movie", "year": 2025,
			"title": s.Release, "movie_name": s.Release, "imdb_id": 0, "tmdb_id": s.TMDbID}
		if s.ParentTMDbID != 0 {
			feature = map[string]any{"feature_id": 6000 + s.Season*100 + s.Episode, "feature_type": "Episode", "year": 2025,
				"title": s.Release, "movie_name": s.Release, "imdb_id": 0, "tmdb_id": 0, "season_number": s.Season,
				"episode_number": s.Episode, "parent_imdb_id": 0, "parent_title": "", "parent_tmdb_id": s.ParentTMDbID,
				"parent_feature_id": 6000}
		}
		data = append(data, map[string]any{
			"id": strconv.FormatInt(s.FileID+900000, 10), "type": "subtitle",
			"attributes": map[string]any{
				"subtitle_id": strconv.FormatInt(s.FileID+900000, 10), "language": s.Language, "download_count": s.Count,
				"new_download_count": 0, "hearing_impaired": s.HI, "hd": true, "fps": 23.976, "votes": 0, "ratings": 0,
				"from_trusted": s.Trusted, "foreign_parts_only": s.Forced, "upload_date": "2026-11-07T08:12:00Z",
				"ai_translated": s.AI, "machine_translated": false, "release": s.Release, "comments": "",
				"legacy_subtitle_id": 0, "nb_cd": 1, "slug": "fake",
				"uploader":        map[string]any{"uploader_id": 1, "name": "fake", "rank": "trusted"},
				"feature_details": feature,
				"url":             "http://" + r.Host + "/en/subtitles/fake",
				"related_links":   []any{},
				"files":           []any{map[string]any{"file_id": s.FileID, "cd_number": 1, "file_name": name}},
				"moviehash_match": s.MovieHash != "" && q.Get("moviehash") == strings.ToLower(s.MovieHash),
			},
		})
	}
	if data == nil {
		data = []any{}
	}
	o.writeJSON(w, http.StatusOK, map[string]any{"total_pages": 1, "total_count": len(data), "per_page": 60, "page": 1, "data": data})
}

func (o *OpenSubtitles) serveFile(w http.ResponseWriter, r *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/download/"), "/", 2)
	fid, ok := o.links[parts[0]]
	if !ok {
		http.NotFound(w, r)
		return
	}
	for _, s := range o.Subs {
		if s.FileID == fid {
			body := s.Content
			if body == "" {
				body = FakeSRT(s.Release, 0)
			}
			w.Header().Set("Content-Type", "application/x-subrip")
			_, _ = w.Write([]byte(body))
			return
		}
	}
	http.NotFound(w, r)
}

// FakeSRT is a small SRT file: eight cues four seconds apart, starting at
// 2 s plus shift.
func FakeSRT(title string, shift time.Duration) string {
	var b strings.Builder
	for i := 0; i < 8; i++ {
		start := 2*time.Second + time.Duration(i)*4*time.Second + shift
		end := start + 2500*time.Millisecond
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s, line %d\n\n", i+1, srtStamp(start), srtStamp(end), title, i+1)
	}
	return b.String()
}

func srtStamp(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3_600_000, ms/60_000%60, ms/1000%60, ms%1000)
}

// hostOf is the host of a base_url given with or without a scheme or path.
func hostOf(base string) string {
	b := strings.TrimSpace(base)
	if strings.Contains(b, "://") {
		u, err := url.Parse(b)
		if err != nil {
			return ""
		}
		return u.Host
	}
	if i := strings.IndexByte(b, '/'); i >= 0 {
		b = b[:i]
	}
	return b
}

// SetLoginBaseURL changes LoginBaseURL while the fake serves (under its lock).
func (o *OpenSubtitles) SetLoginBaseURL(base string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.LoginBaseURL = base
}

// SetRefuse changes Refuse while the fake serves (under its lock).
func (o *OpenSubtitles) SetRefuse(f func(r *http.Request) string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Refuse = f
}

// SetAnswering changes Answering while the fake serves (under its lock).
func (o *OpenSubtitles) SetAnswering(f func(r *http.Request)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Answering = f
}
