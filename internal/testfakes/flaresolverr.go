package testfakes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Challenge wraps a site so it answers like one behind Cloudflare: until a
// request carries the clearance cookie and the browser's User-Agent, every
// page is a 503 "Just a moment..." challenge.
type Challenge struct {
	Next      http.Handler
	Clearance string // the cf_clearance value FlareSolverr's browser earns
	UserAgent string // the User-Agent the clearance is bound to
	mu        sync.Mutex
	Blocked   int
}

const challengePage = `<!DOCTYPE html><html lang="en-US"><head><title>Just a moment...</title></head>` +
	`<body><div id="challenge-running">Checking your browser before accessing the site.</div></body></html>`

func (c *Challenge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ck, err := r.Cookie("cf_clearance")
	if err == nil && ck.Value == c.Clearance && r.UserAgent() == c.UserAgent {
		c.Next.ServeHTTP(w, r)
		return
	}
	c.mu.Lock()
	c.Blocked++
	c.mu.Unlock()
	w.Header().Set("Server", "cloudflare")
	w.Header().Set("Content-Type", "text/html; charset=UTF-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(challengePage))
}

// FlareSolverr is a fake FlareSolverr v3: request.get "solves" a
// Challenge site after Delay and returns its clearance cookie. A Delay
// longer than the request's maxTimeout fails the way FlareSolverr does.
type FlareSolverr struct {
	*httptest.Server
	Sites map[string]*Challenge // by host
	Delay time.Duration
	// TimesOut answers every solve with FlareSolverr's timeout error at
	// once (a real one waits the whole timeout first).
	TimesOut bool
	// OneAtATime solves one challenge at a time, as one FlareSolverr with
	// one browser does: the others wait inside it (item 67).
	OneAtATime bool
	mu         sync.Mutex
	Calls      []string
	browser    sync.Mutex
	busy, most int
}

// MostAtOnce is the most solves it had going at the same time.
func (f *FlareSolverr) MostAtOnce() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.most
}

// NewFlareSolverr starts the fake.
func NewFlareSolverr(addr ...string) *FlareSolverr {
	f := &FlareSolverr{Sites: map[string]*Challenge{}}
	f.Server = newServer(http.HandlerFunc(f.serve), addr)
	return f
}

// Protect registers a challenge site (by its base URL).
func (f *FlareSolverr) Protect(base string, c *Challenge) {
	u, _ := url.Parse(base)
	f.mu.Lock()
	f.Sites[u.Host] = c
	f.mu.Unlock()
}

// SetDelay changes how long a solve takes.
func (f *FlareSolverr) SetDelay(d time.Duration) {
	f.mu.Lock()
	f.Delay = d
	f.mu.Unlock()
}

func (f *FlareSolverr) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet && r.URL.Path == "/" {
		_, _ = w.Write([]byte(`{"msg":"FlareSolverr is ready!","version":"3.3.21","userAgent":"Mozilla/5.0 (fake)"}`))
		return
	}
	if r.URL.Path != "/v1" || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	var req struct {
		Cmd        string `json:"cmd"`
		URL        string `json:"url"`
		MaxTimeout int64  `json:"maxTimeout"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Cmd != "request.get" {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"status":"error","message":"Error: Request parameter 'cmd' is mandatory."}`))
		return
	}
	f.mu.Lock()
	f.Calls = append(f.Calls, req.URL)
	delay := f.Delay
	timesOut := f.TimesOut
	serial := f.OneAtATime
	u, _ := url.Parse(req.URL)
	site := f.Sites[u.Host]
	f.busy++
	f.most = max(f.most, f.busy)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.busy--
		f.mu.Unlock()
	}()
	if serial {
		f.browser.Lock()
		defer f.browser.Unlock()
	}
	start := time.Now()
	limit := time.Duration(req.MaxTimeout) * time.Millisecond
	if timesOut {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprintf(w, `{"status":"error","message":"Error: Error solving the challenge. Timeout after %.1f seconds.","version":"3.3.21"}`, limit.Seconds())
		return
	}
	if limit > 0 && delay > limit {
		select {
		case <-time.After(limit):
		case <-r.Context().Done():
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprintf(w, `{"status":"error","message":"Error: Error solving the challenge. Timeout after %.1f seconds.","startTimestamp":%d,"endTimestamp":%d,"version":"3.3.21"}`,
			limit.Seconds(), start.UnixMilli(), time.Now().UnixMilli())
		return
	}
	select {
	case <-time.After(delay):
	case <-r.Context().Done():
		return
	}
	if site == nil {
		_, _ = fmt.Fprintf(w, `{"status":"ok","message":"Challenge not detected!","solution":{"url":%q,"status":200,"cookies":[],"userAgent":"Mozilla/5.0 (fake)","response":""},"version":"3.3.21"}`, req.URL)
		return
	}
	resp := map[string]any{
		"status": "ok", "message": "Challenge solved!", "version": "3.3.21",
		"startTimestamp": start.UnixMilli(), "endTimestamp": time.Now().UnixMilli(),
		"solution": map[string]any{
			"url": req.URL, "status": 200, "userAgent": site.UserAgent, "response": "<html></html>",
			"cookies": []map[string]any{{"name": "cf_clearance", "value": site.Clearance, "domain": strings.Split(u.Host, ":")[0], "path": "/", "httpOnly": true}},
		},
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// BlockedCount is how many requests met the challenge.
func (c *Challenge) BlockedCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Blocked
}

// CallCount is how many solves were asked for.
func (f *FlareSolverr) CallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.Calls)
}

// SetTimesOut switches the immediate-timeout mode.
func (f *FlareSolverr) SetTimesOut(on bool) {
	f.mu.Lock()
	f.TimesOut = on
	f.mu.Unlock()
}
