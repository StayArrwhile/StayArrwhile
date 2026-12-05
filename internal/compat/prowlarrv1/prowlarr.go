// Package prowlarrv1 serves the subset of Prowlarr's v1 API that apps
// which read from Prowlarr use (LunaSea/nzb360 and dashboard widgets):
// system/status, indexer and search, under /prowlarr/api/v1. Prowlarr's
// per-indexer feeds (/prowlarr/{id}/api) are served by the feeds package.
package prowlarrv1

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/compat/feeds"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// Version is the Prowlarr version this projection claims.
const Version = "1.28.2.4885"

// Deps are what the API reads through.
type Deps struct {
	Indexers *indexers.Service
	Feeds    *feeds.Handler
	Started  time.Time
	URLBase  string
	Now      func() time.Time
	Instance func(ctx context.Context) string
}

// Handler serves Prowlarr v1.
type Handler struct {
	Deps
	mux *http.ServeMux
}

// New builds the handler; routes are relative to /api/v1.
func New(d Deps) *Handler {
	if d.Now == nil {
		d.Now = time.Now
	}
	h := &Handler{Deps: d, mux: http.NewServeMux()}
	h.mux.HandleFunc("GET /api/v1/system/status", h.status)
	h.mux.HandleFunc("GET /api/v1/indexer", h.list)
	h.mux.HandleFunc("GET /api/v1/indexer/{id}", h.get)
	h.mux.HandleFunc("GET /api/v1/search", h.search)
	h.mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "StayArrwhile's Prowlarr API doesn't include " + r.Method + " " + r.URL.Path})
	})
	return h
}

// ServeHTTP strips everything before /api/v1 (URL base, /prowlarr).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if i := strings.Index(r.URL.Path, "/api/v1"); i > 0 {
		r2 := r.Clone(r.Context())
		r2.URL.Path = r.URL.Path[i:]
		r2.URL.RawPath = ""
		r = r2
	}
	h.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	name := "StayArrwhile"
	if h.Instance != nil {
		if n := h.Instance(r.Context()); n != "" {
			name = n
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"appName": "Prowlarr", "instanceName": name, "version": Version, "buildTime": h.Started.UTC().Format(time.RFC3339),
		"isDebug": false, "isProduction": true, "isAdmin": false, "isUserInteractive": false, "startupPath": "/app",
		"appData": "/config", "osName": runtime.GOOS, "osVersion": "", "isNetCore": true, "isLinux": runtime.GOOS == "linux",
		"isOsx": runtime.GOOS == "darwin", "isWindows": runtime.GOOS == "windows", "isDocker": runtime.GOOS == "linux",
		"mode": "console", "branch": "master", "databaseType": "sqLite", "databaseVersion": "3", "authentication": "external",
		"migrationVersion": 40, "urlBase": h.URLBase, "runtimeVersion": runtime.Version(), "runtimeName": "StayArrwhile",
		"startTime": h.Started.UTC().Format(time.RFC3339), "packageUpdateMechanism": "docker",
	})
}

type catJSON struct {
	ID            int       `json:"id"`
	Name          string    `json:"name"`
	SubCategories []catJSON `json:"subCategories"`
}

func cats(c newznab.Caps, fallback []int) []catJSON {
	out := []catJSON{}
	for _, top := range c.Categories {
		cj := catJSON{ID: top.ID, Name: firstName(top.Name, top.ID), SubCategories: []catJSON{}}
		for _, s := range top.Subs {
			cj.SubCategories = append(cj.SubCategories, catJSON{ID: s.ID, Name: firstName(s.Name, s.ID), SubCategories: []catJSON{}})
		}
		out = append(out, cj)
	}
	if len(out) == 0 {
		seen := map[int]bool{}
		for _, id := range fallback {
			top := id / 1000 * 1000
			if !seen[top] {
				seen[top] = true
				out = append(out, catJSON{ID: top, Name: firstName("", top), SubCategories: []catJSON{}})
			}
		}
	}
	return out
}

func firstName(n string, id int) string {
	if n != "" {
		return n
	}
	if s := cardigann.CategoryName(id); s != "" {
		return s
	}
	return strconv.Itoa(id)
}

func params(ps []string, def ...string) []string {
	if len(ps) == 0 {
		return def
	}
	return ps
}

func (h *Handler) indexerJSON(ix indexers.Indexer) map[string]any {
	impl, contract := "Torznab", "TorznabSettings"
	switch ix.Kind {
	case "newznab":
		impl, contract = "Newznab", "NewznabSettings"
	case "cardigann":
		impl, contract = "Cardigann", "CardigannSettings"
	}
	privacy := "public"
	if ix.Kind == "cardigann" {
		if d, ok := h.Indexers.Definitions().Get(ix.DefinitionID); ok {
			switch d.Type {
			case "private":
				privacy = "private"
			case "semi-private":
				privacy = "semiPrivate"
			}
		}
	} else {
		privacy = "private"
	}
	c := ix.Caps
	fields := []map[string]any{
		{"order": 0, "name": "baseUrl", "label": "URL", "value": ix.URL, "type": "textbox", "advanced": false, "privacy": "normal"},
		{"order": 1, "name": "apiPath", "label": "API Path", "value": ix.APIPath, "type": "textbox", "advanced": true, "privacy": "normal"},
		{"order": 2, "name": "apiKey", "label": "API Key", "value": "********", "type": "textbox", "advanced": false, "privacy": "apiKey"},
	}
	return map[string]any{
		"id": ix.ID, "name": ix.Name, "sortName": strings.ToLower(ix.Name), "implementation": impl, "implementationName": impl,
		"configContract": contract, "infoLink": "https://wiki.servarr.com/prowlarr/supported-indexers", "definitionName": firstNonEmpty(ix.DefinitionID, impl),
		"description": ix.Definition, "language": "en-US", "encoding": "Unicode (UTF-8)", "enable": ix.Enabled, "redirect": false,
		"supportsRss": ix.EnableRSS, "supportsSearch": ix.EnableSearch, "supportsRedirect": false, "supportsPagination": ix.Kind != "cardigann",
		"appProfileId": 1, "protocol": ix.Protocol, "privacy": privacy, "priority": ix.Priority, "downloadClientId": 0,
		"indexerUrls": []string{ix.URL}, "legacyUrls": []string{}, "tags": ix.Tags, "fields": fields,
		"added": time.UnixMilli(0).UTC().Format(time.RFC3339),
		"capabilities": map[string]any{
			"id": 0, "limitsMax": max(c.LimitMax, 100), "limitsDefault": max(c.Limit, 100), "supportsRawSearch": false,
			"categories":        cats(c, append(append([]int{}, ix.Categories...), ix.TVCategories...)),
			"searchParams":      []string{"q"},
			"tvSearchParams":    params(c.TVParams),
			"movieSearchParams": params(c.MovieParams),
			"musicSearchParams": params(c.MusicParams),
			"bookSearchParams":  []string{},
		},
	}
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	ixs, err := h.Indexers.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "Couldn't list the indexers"})
		return
	}
	out := make([]map[string]any, 0, len(ixs))
	for _, ix := range ixs {
		out = append(out, h.indexerJSON(ix))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No such indexer"})
		return
	}
	ix, err := h.Indexers.Get(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No such indexer"})
		return
	}
	writeJSON(w, http.StatusOK, h.indexerJSON(ix))
}

var tokenRe = regexp.MustCompile(`\{(\w+):([^}]*)\}`)

// parseSearch reads Prowlarr's search parameters; the query may carry
// {ImdbId:tt…}, {TmdbId:…}, {TvdbId:…}, {Season:…} and {Episode:…} tokens.
func parseSearch(v url.Values) (newznab.Query, []int64, string) {
	t := strings.ToLower(v.Get("type"))
	q := newznab.Query{Type: "search"}
	switch t {
	case "tvsearch":
		q.Type = "tvsearch"
	case "movie", "moviesearch":
		q.Type = "movie"
	case "music", "audiosearch", "musicsearch":
		q.Type = "music"
	}
	raw := v.Get("query")
	for _, m := range tokenRe.FindAllStringSubmatch(raw, -1) {
		val := strings.TrimSpace(m[2])
		switch strings.ToLower(m[1]) {
		case "imdbid":
			q.IMDbID = "tt" + strings.TrimPrefix(strings.ToLower(val), "tt")
		case "tmdbid":
			q.TMDbID, _ = strconv.Atoi(val)
		case "tvdbid":
			q.TVDbID, _ = strconv.Atoi(val)
		case "season":
			q.Season = strings.TrimLeft(val, "0")
		case "episode":
			q.Ep = strings.TrimLeft(val, "0")
		case "artist":
			q.Artist = val
		case "album":
			q.Album = val
		}
	}
	q.Q = strings.TrimSpace(tokenRe.ReplaceAllString(raw, ""))
	for _, c := range v["categories"] {
		for _, part := range strings.Split(c, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n > 0 {
				q.Categories = append(q.Categories, n)
			}
		}
	}
	var ids []int64
	protocol := ""
	for _, s := range v["indexerIds"] {
		for _, part := range strings.Split(s, ",") {
			n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			switch {
			case err != nil:
			case n == -1:
				protocol = "usenet"
			case n == -2:
				protocol = "torrent"
			case n > 0:
				ids = append(ids, n)
			}
		}
	}
	return q, ids, protocol
}

func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	q, ids, protocol := parseSearch(r.URL.Query())
	found := h.Feeds.Run(r.Context(), true, 0, protocol, ids, q)
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit <= 0 {
		limit = 100
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 || offset > len(found) {
		offset = len(found)
	}
	found = found[offset:min(offset+limit, len(found))]
	now := h.Now()
	out := make([]map[string]any, 0, len(found))
	for _, f := range found {
		rel := f.Release
		age := now.Sub(rel.PublishDate)
		cs := []catJSON{}
		for _, c := range rel.Categories {
			cs = append(cs, catJSON{ID: c, Name: firstName("", c), SubCategories: []catJSON{}})
		}
		imdb := 0
		if rel.IMDbID != "" {
			imdb, _ = strconv.Atoi(strings.TrimPrefix(rel.IMDbID, "tt"))
		}
		item := map[string]any{
			"guid": fmt.Sprintf("stayarr:%d:%s", f.Indexer.ID, rel.GUID), "age": int(age.Hours() / 24), "ageHours": age.Hours(),
			"ageMinutes": age.Minutes(), "size": rel.Size, "grabs": rel.Grabs, "indexerId": f.Indexer.ID, "indexer": f.Indexer.Name,
			"title": rel.Title, "sortTitle": strings.ToLower(rel.Title), "imdbId": imdb, "tmdbId": rel.TMDbID, "tvdbId": rel.TVDbID,
			"tvMazeId": 0, "publishDate": rel.PublishDate.UTC().Format(time.RFC3339), "downloadUrl": h.Feeds.DownloadURL(r, "prowlarr", f),
			"infoUrl": rel.InfoURL, "indexerFlags": []string{}, "categories": cs, "protocol": f.Indexer.Protocol,
			"fileName": rel.Title + map[bool]string{true: ".torrent", false: ".nzb"}[f.Indexer.Protocol == "torrent"],
		}
		if f.Indexer.Protocol == "torrent" {
			item["seeders"] = rel.Seeders
			item["leechers"] = max(rel.Peers-rel.Seeders, 0)
			if rel.MagnetURL != "" {
				item["magnetUrl"] = rel.MagnetURL
			}
			if rel.InfoHash != "" {
				item["infoHash"] = rel.InfoHash
			}
			if rel.DownloadVol == 0 {
				item["indexerFlags"] = []string{"freeleech"}
			}
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, out)
}
