// Package radarrv3 serves the subset of Radarr's v3 API that common tools
// use (Recyclarr, LunaSea/nzb360, Home Assistant, Overseerr-style request
// apps), projected from StayArrwhile's own data. It is mounted at /api/v3
// and /radarr/api/v3; authentication is the caller's API key.
package radarrv3

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
)

// Version is the Radarr version this projection claims (tools gate
// features on it; Recyclarr needs v5).
const Version = "5.14.0.9383"

// Deps are the services the compat layer reads and writes through.
type Deps struct {
	DB        *db.DB
	Clock     clock.Clock
	Log       *slog.Logger
	Films     *library.Films
	Profiles  *library.Profiles
	Downloads *downloads.Service
	Jobs      *jobs.Queue
	Settings  *settings.Store
	Started   time.Time
	URLBase   string
	Instance  func(ctx context.Context) string
	// IsAdmin reports whether the request's caller may change things.
	IsAdmin func(r *http.Request) bool
	// Folders reads root folders without writing test files (item 61).
	Folders *system.Folders
}

// Handler serves Radarr v3 under any prefix ending in /api/v3.
type Handler struct {
	Deps
	mux *http.ServeMux
}

// New builds the handler. Routes are registered relative to "/api/v3".
func New(d Deps) *Handler {
	h := &Handler{Deps: d, mux: http.NewServeMux()}
	m := h.mux
	m.HandleFunc("GET /api/v3/system/status", h.systemStatus)
	m.HandleFunc("GET /api/v3/health", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, []any{}) })
	m.HandleFunc("GET /api/v3/diskspace", h.diskSpace)

	m.HandleFunc("GET /api/v3/movie", h.listMovies)
	m.HandleFunc("GET /api/v3/movie/{id}", h.getMovie)
	m.HandleFunc("POST /api/v3/movie", h.admin(h.addMovie))
	m.HandleFunc("PUT /api/v3/movie/{id}", h.admin(h.updateMovie))
	m.HandleFunc("PUT /api/v3/movie", h.admin(h.updateMovie))
	m.HandleFunc("DELETE /api/v3/movie/{id}", h.admin(h.deleteMovie))
	m.HandleFunc("GET /api/v3/movie/lookup", h.lookup)
	m.HandleFunc("GET /api/v3/movie/lookup/tmdb", h.lookupTMDB)
	m.HandleFunc("GET /api/v3/movie/lookup/imdb", h.lookupIMDB)

	m.HandleFunc("GET /api/v3/moviefile", h.listMovieFiles)
	m.HandleFunc("GET /api/v3/moviefile/{id}", h.getMovieFile)
	m.HandleFunc("DELETE /api/v3/moviefile/{id}", h.admin(h.deleteMovieFile))

	m.HandleFunc("GET /api/v3/qualityprofile", h.listProfiles)
	m.HandleFunc("GET /api/v3/qualityprofile/schema", h.profileSchema)
	m.HandleFunc("GET /api/v3/qualityprofile/{id}", h.getProfile)
	m.HandleFunc("POST /api/v3/qualityprofile", h.admin(h.saveProfile))
	m.HandleFunc("PUT /api/v3/qualityprofile/{id}", h.admin(h.saveProfile))
	m.HandleFunc("DELETE /api/v3/qualityprofile/{id}", h.admin(h.deleteProfile))

	m.HandleFunc("GET /api/v3/qualitydefinition", h.listDefinitions)
	m.HandleFunc("GET /api/v3/qualitydefinition/{id}", h.getDefinition)
	m.HandleFunc("PUT /api/v3/qualitydefinition/update", h.admin(h.updateDefinitions))
	m.HandleFunc("PUT /api/v3/qualitydefinition/{id}", h.admin(h.updateDefinition))

	m.HandleFunc("GET /api/v3/customformat", h.listFormats)
	m.HandleFunc("GET /api/v3/customformat/schema", h.formatSchema)
	m.HandleFunc("GET /api/v3/customformat/{id}", h.getFormat)
	m.HandleFunc("POST /api/v3/customformat", h.admin(h.saveFormat))
	m.HandleFunc("PUT /api/v3/customformat/{id}", h.admin(h.saveFormat))
	m.HandleFunc("DELETE /api/v3/customformat/{id}", h.admin(h.deleteFormat))

	m.HandleFunc("GET /api/v3/rootfolder", h.listRootFolders)
	m.HandleFunc("POST /api/v3/rootfolder", h.admin(h.addRootFolder))
	m.HandleFunc("DELETE /api/v3/rootfolder/{id}", h.admin(h.deleteRootFolder))

	m.HandleFunc("GET /api/v3/tag", h.listTags)
	m.HandleFunc("GET /api/v3/tag/{id}", h.getTag)
	m.HandleFunc("POST /api/v3/tag", h.admin(h.addTag))
	m.HandleFunc("PUT /api/v3/tag/{id}", h.admin(h.updateTag))
	m.HandleFunc("DELETE /api/v3/tag/{id}", h.admin(h.deleteTag))

	m.HandleFunc("GET /api/v3/language", h.languages)
	m.HandleFunc("GET /api/v3/queue", h.queue)
	m.HandleFunc("DELETE /api/v3/queue/{id}", h.admin(h.deleteQueue))
	m.HandleFunc("GET /api/v3/history", h.history)
	m.HandleFunc("GET /api/v3/history/movie", h.historyMovie)
	m.HandleFunc("GET /api/v3/calendar", h.calendar)
	m.HandleFunc("POST /api/v3/command", h.admin(h.command))
	m.HandleFunc("GET /api/v3/command/{id}", h.getCommand)
	m.HandleFunc("GET /api/v3/command", h.listCommands)

	m.HandleFunc("GET /api/v3/config/naming", h.getNaming)
	m.HandleFunc("PUT /api/v3/config/naming", h.admin(h.putNaming))
	m.HandleFunc("PUT /api/v3/config/naming/{id}", h.admin(h.putNaming))
	m.HandleFunc("GET /api/v3/config/mediamanagement", h.getMediaManagement)
	m.HandleFunc("PUT /api/v3/config/mediamanagement", h.admin(h.putMediaManagement))
	m.HandleFunc("PUT /api/v3/config/mediamanagement/{id}", h.admin(h.putMediaManagement))
	m.HandleFunc("/api/v3/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "StayArrwhile's Radarr API doesn't include "+r.Method+" "+r.URL.Path)
	})
	return h
}

// ServeHTTP strips everything before /api/v3 (URL base, /radarr).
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

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeErr writes Radarr's error shape: {"message": …}.
func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"message": msg, "description": msg})
}

// validationErr writes Radarr's validation shape: [{propertyName, errorMessage}].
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
		h.Log.Error("radarr compat", "err", err, "method", r.Method, "path", r.URL.Path)
		writeErr(w, http.StatusInternalServerError, "StayArrwhile hit an error; see its logs")
	}
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil
}

// badPathID answers an {id} in the address that pathInt can't read.
const badPathID = "The id in the address must be a whole number, such as 3. Use an id from the list."

// pathInt reads the {id} path value as an int, the type profile, custom
// format and quality definition ids have. Atoi reads at an int's own size,
// so an id too big for one is refused, never wrapped round to another id.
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

func isoMs(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05Z")
}

func isoDate(d string) any {
	if d == "" {
		return nil
	}
	return d + "T00:00:00Z"
}

// --- system ---

func (h *Handler) systemStatus(w http.ResponseWriter, r *http.Request) {
	name := "StayArrwhile"
	if h.Instance != nil {
		name = h.Instance(r.Context())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"appName": "Radarr", "instanceName": name, "version": Version, "buildTime": h.Started.UTC().Format(time.RFC3339),
		"isDebug": false, "isProduction": true, "isAdmin": false, "isUserInteractive": false, "startupPath": "/app",
		"appData": "/config", "osName": runtime.GOOS, "osVersion": "", "isNetCore": true, "isLinux": runtime.GOOS == "linux",
		"isOsx": runtime.GOOS == "darwin", "isWindows": runtime.GOOS == "windows", "isDocker": runtime.GOOS == "linux",
		"mode": "console", "branch": "master", "authentication": "forms", "sqliteVersion": "3.46.0", "migrationVersion": 241,
		"urlBase": h.URLBase, "runtimeVersion": runtime.Version(), "runtimeName": "StayArrwhile",
		"startTime": h.Started.UTC().Format(time.RFC3339), "packageUpdateMechanism": "docker", "databaseType": "sqLite",
	})
}

func (h *Handler) diskSpace(w http.ResponseWriter, r *http.Request) {
	roots, err := h.DB.Q.ListRootFolders(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, rf := range roots {
		c := h.Folders.Peek(rf.Path)
		out = append(out, map[string]any{"path": rf.Path, "label": path.Base(rf.Path), "freeSpace": c.FreeBytes, "totalSpace": c.TotalBytes})
	}
	writeJSON(w, http.StatusOK, out)
}

// --- quality helpers ---

func sourceName(q quality.Quality) string {
	switch q.Source {
	case quality.SourceWebDL:
		return "webdl"
	case quality.SourceWebRip:
		return "webrip"
	case quality.SourceTV:
		return "tv"
	}
	return string(q.Source)
}

func modifierName(q quality.Quality) string {
	if q.Modifier == quality.ModNone {
		return "none"
	}
	return string(q.Modifier)
}

func qualityJSON(q quality.Quality) map[string]any {
	return map[string]any{"id": q.ID, "name": q.Name, "source": sourceName(q), "resolution": q.Resolution, "modifier": modifierName(q)}
}

func qualityModel(qid int64, rev quality.Revision) map[string]any {
	q, _ := quality.ByID(int(qid))
	return map[string]any{"quality": qualityJSON(q), "revision": map[string]any{"version": max(rev.Version, 1), "real": rev.Real, "isRepack": rev.IsRepack}}
}

func languageJSON(name string) map[string]any {
	id := decision.LanguageID(name)
	if name == "" {
		name = "unknown"
	}
	return map[string]any{"id": id, "name": decision.LanguageTitle(name)}
}

func parseLanguage(v any) string {
	switch x := v.(type) {
	case map[string]any:
		if id, ok := x["id"].(float64); ok {
			switch int(id) {
			case -1:
				return "any"
			case -2:
				return "original"
			}
			return decision.LanguageName(int(id))
		}
		if n, ok := x["name"].(string); ok {
			return strings.ToLower(n)
		}
	}
	return "original"
}

func tagIDs(tags []int64) []int64 {
	if tags == nil {
		return []int64{}
	}
	return tags
}

func (h *Handler) itemTags(ctx context.Context) map[int64][]int64 {
	rows, _ := h.DB.Q.AllItemTags(ctx, "film")
	out := map[int64][]int64{}
	for _, r := range rows {
		out[r.ItemID] = append(out[r.ItemID], r.TagID)
	}
	return out
}

func (h *Handler) roots(ctx context.Context) map[int64]string {
	rows, _ := h.DB.Q.ListRootFolders(ctx)
	out := map[int64]string{}
	for _, r := range rows {
		out[r.ID] = r.Path
	}
	return out
}
