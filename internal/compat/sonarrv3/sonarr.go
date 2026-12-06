// Package sonarrv3 serves the subset of Sonarr's v3 API that common tools
// use (LunaSea, nzb360, Home Assistant, Overseerr-style request apps and
// Recyclarr's profile sync), projected from StayArrwhile's series. It is
// mounted at /sonarr/api/v3 (and the series paths at the /api/v3 root);
// authentication is the caller's API key, as a header or ?apikey=.
package sonarrv3

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
)

// Version is the Sonarr version this projection claims (tools gate
// features on it; Recyclarr needs v4).
const Version = "4.0.14.2939"

// Deps are the services the compat layer reads and writes through.
type Deps struct {
	DB        *db.DB
	Clock     clock.Clock
	Log       *slog.Logger
	Series    *library.Series
	Profiles  *library.Profiles
	Downloads *downloads.Service
	Acquire   *acquire.Service
	Jobs      *jobs.Queue
	Settings  *settings.Store
	// Radarr serves the endpoints both apps share (profiles, formats,
	// tags, languages, disk space); answers are translated to Sonarr's
	// quality numbering.
	Radarr   http.Handler
	Started  time.Time
	URLBase  string
	Instance func(ctx context.Context) string
	IsAdmin  func(r *http.Request) bool
	// Zone is the household zone (calendar days); nil means Local.
	Zone *time.Location
	// Folders reads root folders without writing test files (item 61).
	Folders *system.Folders
}

// Handler serves Sonarr v3 under any prefix ending in /api/v3.
type Handler struct {
	Deps
	mux *http.ServeMux

	mu       sync.Mutex
	released map[string]int64 // release guid → series, for POST /release
}

// New builds the handler. Routes are registered relative to "/api/v3".
func New(d Deps) *Handler {
	h := &Handler{Deps: d, mux: http.NewServeMux(), released: map[string]int64{}}
	m := h.mux
	m.HandleFunc("GET /api/v3/system/status", h.systemStatus)
	m.HandleFunc("GET /api/v3/health", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, []any{}) })

	m.HandleFunc("GET /api/v3/series", h.listSeries)
	m.HandleFunc("GET /api/v3/series/{id}", h.getSeries)
	m.HandleFunc("POST /api/v3/series", h.admin(h.addSeries))
	m.HandleFunc("PUT /api/v3/series/{id}", h.admin(h.updateSeries))
	m.HandleFunc("PUT /api/v3/series", h.admin(h.updateSeries))
	m.HandleFunc("DELETE /api/v3/series/{id}", h.admin(h.deleteSeries))
	m.HandleFunc("GET /api/v3/series/lookup", h.lookup)

	m.HandleFunc("GET /api/v3/episode", h.listEpisodes)
	m.HandleFunc("GET /api/v3/episode/{id}", h.getEpisode)
	m.HandleFunc("PUT /api/v3/episode/{id}", h.admin(h.updateEpisode))
	m.HandleFunc("PUT /api/v3/episode/monitor", h.admin(h.monitorEpisodes))
	m.HandleFunc("GET /api/v3/episodefile", h.listEpisodeFiles)
	m.HandleFunc("GET /api/v3/episodefile/{id}", h.getEpisodeFile)
	m.HandleFunc("DELETE /api/v3/episodefile/{id}", h.admin(h.deleteEpisodeFile))

	m.HandleFunc("GET /api/v3/calendar", h.calendar)
	m.HandleFunc("GET /api/v3/queue", h.queue)
	m.HandleFunc("GET /api/v3/queue/details", h.queueDetails)
	m.HandleFunc("DELETE /api/v3/queue/{id}", h.admin(h.deleteQueue))
	m.HandleFunc("GET /api/v3/history", h.history)
	m.HandleFunc("GET /api/v3/history/series", h.historySeries)
	m.HandleFunc("GET /api/v3/wanted/missing", h.wantedMissing)
	m.HandleFunc("POST /api/v3/command", h.admin(h.command))
	m.HandleFunc("GET /api/v3/command/{id}", h.getCommand)
	m.HandleFunc("GET /api/v3/command", h.listCommands)
	m.HandleFunc("GET /api/v3/release", h.releases)
	m.HandleFunc("POST /api/v3/release", h.admin(h.grabRelease))

	m.HandleFunc("GET /api/v3/rootfolder", h.listRootFolders)
	m.HandleFunc("POST /api/v3/rootfolder", h.admin(h.addRootFolder))
	m.HandleFunc("DELETE /api/v3/rootfolder/{id}", h.admin(h.deleteRootFolder))
	m.HandleFunc("GET /api/v3/config/naming", h.getNaming)
	m.HandleFunc("PUT /api/v3/config/naming", h.admin(h.putNaming))
	m.HandleFunc("PUT /api/v3/config/naming/{id}", h.admin(h.putNaming))
	m.HandleFunc("GET /api/v3/qualitydefinition", h.listDefinitions)
	m.HandleFunc("GET /api/v3/qualitydefinition/{id}", h.getDefinition)
	m.HandleFunc("PUT /api/v3/qualitydefinition/update", h.admin(h.updateDefinitions))
	m.HandleFunc("PUT /api/v3/qualitydefinition/{id}", h.admin(h.updateDefinition))
	// Shared with Radarr, in Sonarr's numbering.
	for _, p := range []string{"qualityprofile", "customformat", "tag", "language", "diskspace"} {
		m.HandleFunc("/api/v3/"+p, h.forward)
		m.HandleFunc("/api/v3/"+p+"/", h.forward)
	}
	m.HandleFunc("GET /api/v3/languageprofile", h.languageProfiles)
	m.HandleFunc("/api/v3/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "StayArrwhile's Sonarr API doesn't include "+r.Method+" "+r.URL.Path)
	})
	return h
}

// ServeHTTP strips everything before /api/v3 (URL base, /sonarr).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	i := strings.Index(r.URL.Path, "/api/v3")
	if i > 0 {
		r2 := r.Clone(r.Context())
		r2.URL.Path = r.URL.Path[i:]
		r2.URL.RawPath = ""
		r = r2
	}
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) admin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.IsAdmin != nil && !h.IsAdmin(r) {
			writeErr(w, http.StatusForbidden, "Only the owner and admins can change this")
			return
		}
		next(w, r)
	}
}

func (h *Handler) zone() *time.Location {
	if h.Zone != nil {
		return h.Zone
	}
	return time.Local
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeErr writes Sonarr's error shape: {"message": …}.
func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"message": msg, "description": msg})
}

// validationErr writes Sonarr's validation shape.
func validationErr(w http.ResponseWriter, field, msg string) {
	writeJSON(w, http.StatusBadRequest, []map[string]any{{"propertyName": field, "errorMessage": msg, "severity": "error"}})
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var p *library.Problem
	switch {
	case errors.As(err, &p):
		if p.Status == http.StatusUnprocessableEntity || p.Status == http.StatusConflict {
			validationErr(w, p.Field, p.Detail)
			return
		}
		writeErr(w, p.Status, p.Detail)
	case errors.Is(err, library.ErrNotFound):
		writeErr(w, http.StatusNotFound, "Not found")
	default:
		h.Log.Error("sonarr compat", "err", err, "method", r.Method, "path", r.URL.Path)
		writeErr(w, http.StatusInternalServerError, "StayArrwhile hit an error; see its logs")
	}
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil
}

// badPathID answers an {id} in the address that pathInt can't read.
const badPathID = "The id in the address must be a whole number, such as 3. Use an id from the list."

// pathInt reads the {id} path value as an int, the type quality ids have.
// Atoi reads at an int's own size, so an id too big for one is refused,
// never wrapped round to another id.
func pathInt(r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	return id, err == nil
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(dst); err != nil {
		writeErr(w, http.StatusBadRequest, "The body isn't valid JSON: "+err.Error())
		return false
	}
	return true
}

func isoMs(ms int64) any {
	if ms <= 0 {
		return nil
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05Z")
}

func paging(r *http.Request) (page, size int) {
	page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	size, _ = strconv.Atoi(r.URL.Query().Get("pageSize"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 1000 {
		size = 10
	}
	return page, size
}

func pageOf(recs []map[string]any, page, size int, sortKey, dir string) map[string]any {
	total := len(recs)
	start := min((page-1)*size, total)
	end := min(start+size, total)
	return map[string]any{"page": page, "pageSize": size, "sortKey": sortKey, "sortDirection": dir, "totalRecords": total,
		"records": recs[start:end]}
}

func (h *Handler) systemStatus(w http.ResponseWriter, r *http.Request) {
	name := "StayArrwhile"
	if h.Instance != nil {
		name = h.Instance(r.Context())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"appName": "Sonarr", "instanceName": name, "version": Version, "buildTime": h.Started.UTC().Format(time.RFC3339),
		"isDebug": false, "isProduction": true, "isAdmin": false, "isUserInteractive": false, "startupPath": "/app",
		"appData": "/config", "osName": runtime.GOOS, "osVersion": "", "isNetCore": true, "isLinux": runtime.GOOS == "linux",
		"isOsx": runtime.GOOS == "darwin", "isWindows": runtime.GOOS == "windows", "isDocker": runtime.GOOS == "linux",
		"mode": "console", "branch": "main", "authentication": "forms", "sqliteVersion": "3.46.0", "migrationVersion": 207,
		"urlBase": h.URLBase, "runtimeVersion": runtime.Version(), "runtimeName": "StayArrwhile",
		"startTime": h.Started.UTC().Format(time.RFC3339), "packageUpdateMechanism": "docker", "databaseType": "sqLite",
	})
}

// forward hands a shared endpoint to the Radarr projection, translating
// quality ids (and custom-format sources) between the two numberings.
func (h *Handler) forward(w http.ResponseWriter, r *http.Request) {
	if h.Radarr == nil {
		writeErr(w, http.StatusNotFound, "Not available")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && h.IsAdmin != nil && !h.IsAdmin(r) {
		writeErr(w, http.StatusForbidden, "Only the owner and admins can change this")
		return
	}
	r2 := r.Clone(r.Context())
	if r.Body != nil && r.Method != http.MethodGet {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "The body couldn't be read")
			return
		}
		r2.Body = io.NopCloser(bytes.NewReader(translate(body, true, strings.Contains(r.URL.Path, "customformat"))))
		r2.ContentLength = -1
	}
	rec := httptest.NewRecorder()
	h.Radarr.ServeHTTP(rec, r2)
	for k, v := range rec.Header() {
		w.Header()[k] = v
	}
	w.Header().Del("Content-Length")
	w.WriteHeader(rec.Code)
	_, _ = w.Write(translate(rec.Body.Bytes(), false, strings.Contains(r.URL.Path, "customformat")))
}
