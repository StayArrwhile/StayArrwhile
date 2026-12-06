// Package api serves the native /api/v1 HTTP API, the SSE stream and the
// embedded web app. Handlers are thin: they decode, authorise, call a
// service and encode. The contract is openapi.yaml.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/bulk"
	"github.com/stayarrwhile/stayarrwhile/internal/found"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/autopilot"
	"github.com/stayarrwhile/stayarrwhile/internal/backup"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/config"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/discover"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/filefacts"
	"github.com/stayarrwhile/stayarrwhile/internal/forecast"
	"github.com/stayarrwhile/stayarrwhile/internal/health"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/images"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate"
	"github.com/stayarrwhile/stayarrwhile/internal/notify"
	"github.com/stayarrwhile/stayarrwhile/internal/postercolour"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/scheduler"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
	"github.com/stayarrwhile/stayarrwhile/internal/update"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// CookieName is the session cookie.
const CookieName = "stayarr_session"

// Deps are the services the API needs.
type Deps struct {
	Config    config.Config
	Log       *slog.Logger
	DB        *db.DB
	Auth      *auth.Service
	Settings  *settings.Store
	Jobs      *jobs.Queue
	Scheduler *scheduler.Scheduler
	Bus       *events.Bus
	Clock     clock.Clock
	Version   string
	Commit    string
	// Web is the built web app (nil serves a "not built" page).
	Web fs.FS
	// Heartbeat is the SSE keep-alive interval (default 25 s).
	Heartbeat time.Duration

	// Phase 2 services.
	Secrets    *secrets.Store
	Profiles   *library.Profiles
	Films      *library.Films
	Images     *images.Cache
	Indexers   *indexers.Service
	Downloads  *downloads.Service
	Importer   *importer.Importer
	Acquire    *acquire.Service
	TMDB       *tmdb.Client
	TMDBKeyRef string
	// Radarr serves the Radarr v3 compat API (nil: not mounted).
	Radarr http.Handler
	// Migrate imports an existing *arr stack (phase 3).
	Migrate *migrate.Service

	// Phase 4: series, the Forecast and the Sonarr v3 compat API.
	Series   *library.Series
	Forecast *forecast.Service
	Sonarr   http.Handler

	// Phase 5: outbound Torznab/Newznab feeds and the Prowlarr v1 compat API.
	Feeds    http.Handler
	Prowlarr http.Handler

	// Phase 6: household users, requests, media servers and notifications.
	Users    *users.Service
	Requests *requests.Service
	Media    *mediaserver.Service
	Notify   *notify.Service

	// Phase 7: subtitles.
	Subtitles *subtitles.Service
	// Phase 8: music.
	Music *library.Music

	// Phase 9: backups, health checks, the update check, CPU readings,
	// the log ring and restarts.
	Backups *backup.Service
	Health  *health.Registry
	Updates *update.Checker
	Sampler *system.Sampler
	Logs    *logging.Logging
	Restart func()
	// Restored is the backup restored at this start (nil if none).
	Restored *backup.Manifest

	// F2: Discover.
	Discover *discover.Service
	// PosterColours tints the Overview from the latest arrival (F3, v0.2.2).
	PosterColours *postercolour.Service
	// Folders checks root folders and the recycle bin, writing only when it
	// must (field notes item 61). Nil reads only.
	Folders *system.Folders
	// Autopilot rescues stalled downloads, heals held-up imports and guards
	// the VPN (v0.4.0).
	Autopilot *autopilot.Service
	// FileFacts reads what library files are and runs "Read file details"
	// (v0.3.2). Nil: its status isn't served.
	FileFacts *filefacts.Service
	// Bulk changes many titles at once (F29, v0.4.1).
	Bulk *bulk.Service
	// Found lists what no title owns in the root folders (item 97, v0.4.1).
	Found *found.Service
	// Inbox is the music inbox (#93); nil unless it's switched on.
	Inbox *inbox.Service
}

// Server implements apigen.ServerInterface.
type Server struct {
	Deps
	cfg     config.Config
	log     *slog.Logger
	started time.Time

	streamsDone chan struct{}
	closeOnce   sync.Once
	access      accessSignal // someone's access changed: open streams check theirs
}

var _ apigen.ServerInterface = (*Server)(nil)

// New returns a server.
func New(d Deps) *Server {
	if d.Heartbeat == 0 {
		d.Heartbeat = 25 * time.Second
	}
	return &Server{Deps: d, cfg: d.Config, log: d.Log, started: d.Clock.Now(), streamsDone: make(chan struct{})}
}

type ctxKey int

const principalKey ctxKey = 1

func withPrincipal(ctx context.Context, p auth.Principal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

// principal returns the caller, if authenticated.
func principal(r *http.Request) (auth.Principal, bool) {
	p, ok := r.Context().Value(principalKey).(auth.Principal)
	return p, ok
}

// requireUser writes 401 and returns false if nobody is signed in.
func requireUser(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := principal(r)
	if !ok {
		problem(w, http.StatusUnauthorized, "Please sign in", "This needs a signed-in user or an API key.",
			"Sign in, or send your API key in the X-Api-Key header.")
		return p, false
	}
	return p, true
}

// requireAdmin writes 401/403 and returns false unless the caller is owner or admin.
func requireAdmin(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := requireUser(w, r)
	if !ok {
		return p, false
	}
	if !p.IsAdmin() {
		problem(w, http.StatusForbidden, "Not available to your account", "Only the owner and admins can open this.",
			"Ask the owner if you need this changed.")
		return p, false
	}
	return p, true
}

// Handler builds the full HTTP handler (API, SSE, web app) with middleware.
func (s *Server) Handler() http.Handler {
	base := s.cfg.URLBase
	mux := http.NewServeMux()
	apigen.HandlerWithOptions(s, apigen.StdHTTPServerOptions{
		BaseURL:    base + "/api/v1",
		BaseRouter: mux,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			problem(w, http.StatusBadRequest, "That request couldn't be read", err.Error(),
				"Check the request parameters against openapi.yaml.")
		},
	})
	if s.Radarr != nil {
		compat := s.requireCompatUser(s.Radarr)
		root := compat
		if s.Sonarr != nil {
			sonarr := s.requireCompatUser(s.Sonarr)
			mux.Handle(base+"/sonarr/api/v3/", sonarr)
			// At the root, series paths are Sonarr's and the rest Radarr's.
			root = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seg, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, base+"/api/v3/"), "/")
				switch seg {
				case "series", "episode", "episodefile", "seasonpass":
					sonarr.ServeHTTP(w, r)
				default:
					compat.ServeHTTP(w, r)
				}
			})
		}
		mux.Handle(base+"/api/v3/", root)
		mux.Handle(base+"/radarr/api/v3/", compat)
	}
	if s.Forecast != nil {
		mux.HandleFunc(base+"/feeds/calendar.ics", s.serveCalendar)
	}
	if s.Feeds != nil {
		mux.Handle(base+"/feeds/", s.Feeds)
		mux.Handle(base+"/prowlarr/", s.Feeds) // Prowlarr-style /prowlarr/{id}/api feeds
	}
	if s.Prowlarr != nil {
		mux.Handle(base+"/prowlarr/api/v1/", s.requireCompatUser(s.Prowlarr))
	}
	mux.HandleFunc(base+"/api/", func(w http.ResponseWriter, r *http.Request) {
		problem(w, http.StatusNotFound, "No such endpoint", r.Method+" "+r.URL.Path+" isn't part of the API.",
			"Check the path against openapi.yaml.")
	})
	mux.Handle(base+"/", s.webHandler())
	if base != "" {
		mux.Handle("/", http.RedirectHandler(base+"/", http.StatusFound))
	}

	var h http.Handler = mux
	h = s.finishWrites(h)
	h = s.authenticate(h)
	h = s.csrf(h)
	h = securityHeaders(h)
	h = s.accessLog(h)
	h = s.recoverer(h)
	return h
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(v)
				}
				s.log.Error("handler panic", "panic", v, "method", r.Method, "path", r.URL.Path, "stack", string(debug.Stack()))
				problem(w, http.StatusInternalServerError, "Something went wrong", "StayArrwhile hit an unexpected error.",
					"Try again. The logs at /config/logs have the details.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		reqID := r.Header.Get("X-Request-Id")
		if reqID == "" {
			b := make([]byte, 6)
			_, _ = rand.Read(b)
			reqID = hex.EncodeToString(b)
		}
		sw.Header().Set("X-Request-Id", reqID)
		next.ServeHTTP(sw, r)
		if !strings.Contains(r.URL.Path, "/api/") {
			return
		}
		lvl := slog.LevelDebug
		switch {
		case sw.status == statusClientWentAway:
			// Not an error, and nothing the owner needs to see (item 120).
		case sw.status >= 500:
			lvl = slog.LevelError
		case sw.status >= 400 || r.Method != http.MethodGet:
			lvl = slog.LevelInfo
		}
		s.log.Log(r.Context(), lvl, "http request", "method", r.Method, "path", r.URL.Path,
			"status", sw.status, "took", time.Since(start).Round(time.Microsecond), "ip", s.clientIP(r), "request_id", reqID)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; "+
			"font-src 'self'; connect-src 'self'; script-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

// clientIP returns the caller's address. X-Forwarded-For is only trusted
// when the owner enabled it and the request comes from loopback.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" && s.trustProxy(r.Context()) {
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			parts := strings.Split(fwd, ",")
			if cand := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(cand) != nil {
				return cand
			}
		}
	}
	return host
}

func (s *Server) trustProxy(ctx context.Context) bool {
	g, err := s.Settings.General(ctx)
	return err == nil && g.Security.TrustProxyHeaders
}

func (s *Server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if !s.trustProxy(r.Context()) {
		return false
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	// Secure is set whenever the request arrived over HTTPS (directly or via a
	// trusted proxy); plain HTTP on the LAN must keep working.
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // see above
		Name: CookieName, Value: token, Path: s.cfg.URLBase + "/",
		MaxAge: int(auth.SessionTTL / time.Second), HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.isHTTPS(r),
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure as above
		Name: CookieName, Value: "", Path: s.cfg.URLBase + "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.isHTTPS(r),
	})
}

// authenticate resolves the caller from an API key (header, then query) or
// the session cookie. A wrong API key is rejected outright; a stale cookie
// just means "not signed in".
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, s.cfg.URLBase+"/api/") && !strings.HasPrefix(r.URL.Path, s.cfg.URLBase+"/radarr/api/") &&
			!strings.HasPrefix(r.URL.Path, s.cfg.URLBase+"/sonarr/api/") && !strings.HasPrefix(r.URL.Path, s.cfg.URLBase+"/feeds/") &&
			!strings.HasPrefix(r.URL.Path, s.cfg.URLBase+"/prowlarr/") {
			next.ServeHTTP(w, r)
			return
		}
		key := r.Header.Get("X-Api-Key")
		if key == "" {
			key = r.URL.Query().Get("apikey")
		}
		if key != "" {
			p, err := s.Auth.FromAPIKey(r.Context(), key)
			if errors.Is(err, auth.ErrBadAPIKey) {
				s.log.Info("rejected API key", "ip", s.clientIP(r), "path", r.URL.Path)
				if s.isFeedPath(r.URL.Path) {
					writeNewznabError(w, 100, "Incorrect user credentials: that API key doesn't match this install")
					return
				}
				problem(w, http.StatusUnauthorized, "API key not accepted", "That API key doesn't match this install.",
					"Copy the current key from Settings · General. Regenerating it invalidates the old one.")
				return
			}
			if err != nil {
				s.serverError(w, r, "check the API key", err)
				return
			}
			next.ServeHTTP(w, r.WithContext(withPrincipal(r.Context(), p)))
			return
		}
		if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
			p, err := s.Auth.FromSession(r.Context(), c.Value)
			if err == nil {
				next.ServeHTTP(w, r.WithContext(withPrincipal(r.Context(), p)))
				return
			}
			if !errors.Is(err, auth.ErrNoSession) {
				s.serverError(w, r, "check your session", err)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// csrf rejects cross-site state-changing requests that rely on the cookie.
// API-key requests are exempt (they can't be forged by a browser).
func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("X-Api-Key") != "" || r.URL.Query().Get("apikey") != "" {
			next.ServeHTTP(w, r)
			return
		}
		origin := r.Header.Get("Origin")
		if origin == "" {
			origin = r.Header.Get("Referer")
		}
		if origin == "" || !s.sameOrigin(r, origin) {
			s.log.Warn("blocked cross-site request", "origin", origin, "path", r.URL.Path, "ip", s.clientIP(r))
			problem(w, http.StatusForbidden, "Request blocked", "This change came from another site, so it was refused.",
				"Make the change from StayArrwhile itself. Scripts should use an API key.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) sameOrigin(r *http.Request, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if s.trustProxy(r.Context()) {
		if fh := r.Header.Get("X-Forwarded-Host"); fh != "" && strings.EqualFold(u.Host, fh) {
			return true
		}
	}
	if g, err := s.Settings.General(r.Context()); err == nil && g.Server.PublicURL != "" {
		if pu, err := url.Parse(g.Server.PublicURL); err == nil && strings.EqualFold(pu.Host, u.Host) {
			return true
		}
	}
	return false
}

// requireCompatUser guards the *arr compat APIs: an API key or session is
// required, and the answer is the *arr-style 401.
func (s *Server) requireCompatUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := principal(r)
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"Not signed in: send your StayArrwhile API key in X-Api-Key"}`))
			return
		}
		if !p.IsAdmin() {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"Only the owner and admins can use the compatibility APIs"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// IsAdmin reports whether the request's caller is the owner, an admin or
// the API key.
func IsAdmin(r *http.Request) bool {
	p, ok := principal(r)
	return ok && p.IsAdmin()
}

// isFeedPath reports Torznab/Newznab feed paths, which answer in XML.
func (s *Server) isFeedPath(p string) bool {
	p = strings.TrimPrefix(p, s.cfg.URLBase)
	if strings.HasPrefix(p, "/prowlarr/api/") || p == "/feeds/calendar.ics" {
		return false
	}
	return strings.HasPrefix(p, "/feeds/") || strings.HasPrefix(p, "/prowlarr/")
}

func writeNewznabError(w http.ResponseWriter, code int, desc string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(desc))
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<error code="` + strconv.Itoa(code) + `" description="` + b.String() + `"/>`))
}

// BaseURL is how other apps reach this server (for feed links).
func (s *Server) BaseURL(r *http.Request) string { return s.baseURL(r) }
