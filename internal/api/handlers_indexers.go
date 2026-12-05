package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/health"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
)

// TestIndexer implements POST /indexers/{id}/test: the result, passed or not.
func (s *Server) TestIndexer(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	res, err := s.Indexers.Test(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		s.fail(w, r, "test the indexer", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// TestAllIndexers implements POST /indexers/test-all.
func (s *Server) TestAllIndexers(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	res, err := s.Indexers.TestAll(r.Context())
	if err != nil {
		s.fail(w, r, "test the indexers", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// SetIndexerEnabled implements PUT /indexers/{id}/enabled.
func (s *Server) SetIndexerEnabled(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	ix, err := s.Indexers.SetEnabled(r.Context(), id, in.Enabled)
	if err != nil {
		s.fail(w, r, "switch the indexer", err)
		return
	}
	writeJSON(w, http.StatusOK, ix)
}

// RetryIndexer implements POST /indexers/{id}/retry.
func (s *Server) RetryIndexer(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Indexers.ClearBackoff(r.Context(), id); err != nil {
		s.fail(w, r, "retry the indexer", err)
		return
	}
	res, _ := s.Indexers.Test(r.Context(), id)
	writeJSON(w, http.StatusOK, res)
}

// FixIndexerRateLimit implements PUT /indexers/{id}/rate-fix.
func (s *Server) FixIndexerRateLimit(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in struct {
		Minutes int `json:"minutes"`
	}
	if !decode(w, r, &in) {
		return
	}
	ix, err := s.Indexers.FixRateLimit(r.Context(), id, in.Minutes)
	if err != nil {
		s.fail(w, r, "slow the indexer's RSS sync", err)
		return
	}
	writeJSON(w, http.StatusOK, ix)
}

// UndoIndexerRateFix implements DELETE /indexers/{id}/rate-fix.
func (s *Server) UndoIndexerRateFix(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ix, err := s.Indexers.UndoRateLimitFix(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.fail(w, r, "undo the fix", err)
			return
		}
		problem(w, http.StatusUnprocessableEntity, "Nothing to undo", "This indexer's RSS interval wasn't changed by a fix.", "Refresh the page.")
		return
	}
	writeJSON(w, http.StatusOK, ix)
}

func (s *Server) rssInterval(r *http.Request) time.Duration {
	if sc, err := s.Scheduler.Get(r.Context(), "rss_sync"); err == nil && sc.IntervalS > 0 {
		return time.Duration(sc.IntervalS) * time.Second
	}
	return 15 * time.Minute
}

// ListIndexerAdvice implements GET /indexers/advice.
func (s *Server) ListIndexerAdvice(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	adv, err := s.Indexers.RateAdvice(r.Context(), s.rssInterval(r))
	if err != nil {
		s.fail(w, r, "read the indexer advice", err)
		return
	}
	writeJSON(w, http.StatusOK, adv)
}

// ListIndexerStats implements GET /indexers/stats.
func (s *Server) ListIndexerStats(w http.ResponseWriter, r *http.Request, params apigen.ListIndexerStatsParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	days := 7
	if params.Days != nil && *params.Days >= 1 && *params.Days <= 90 {
		days = *params.Days
	}
	st, err := s.Indexers.DayStats(r.Context(), days)
	if err != nil {
		s.fail(w, r, "read the indexer stats", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

type defSetting struct {
	Name    string      `json:"name"`
	Type    string      `json:"type"`
	Label   string      `json:"label"`
	Default string      `json:"default"`
	Secret  bool        `json:"secret"`
	Options []defOption `json:"options"`
}

type defOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type defView struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Language    string   `json:"language"`
	Type        string   `json:"type"`
	Links       []string `json:"links"`
	Source      string   `json:"source"`
	File        string   `json:"file"`
	Modes       []string `json:"modes"`
	Login       string   `json:"login"`
	Captcha     bool     `json:"captcha"`
	// FlareSolverr: the site is behind a browser challenge (item 63).
	FlareSolverr bool         `json:"flaresolverr"`
	Settings     []defSetting `json:"settings"`
	Categories   []int        `json:"categories"`
}

type defList struct {
	Folder      string                  `json:"folder"`
	Definitions []defView               `json:"definitions"`
	Problems    []cardigann.LoadProblem `json:"problems"`
}

func definitionList(lib *cardigann.Library, folder string) defList {
	out := defList{Folder: folder, Definitions: []defView{}, Problems: append([]cardigann.LoadProblem{}, lib.Problems...)}
	for _, d := range lib.List() {
		v := defView{ID: d.ID, Name: d.Name, Description: d.Description, Language: d.Language, Type: d.Type, Links: d.Links,
			Source: d.Source, File: d.File, Modes: []string{}, Login: "none", Settings: []defSetting{}, Categories: []int{}, FlareSolverr: d.NeedsFlareSolverr()}
		if v.Links == nil {
			v.Links = []string{}
		}
		for m := range d.Modes() {
			v.Modes = append(v.Modes, m)
		}
		sort.Strings(v.Modes)
		if d.Login != nil {
			v.Login = d.Login.Method
			if v.Login == "" {
				v.Login = "post"
			}
			v.Captcha = d.Login.Captcha != nil
		}
		for _, st := range d.Settings {
			ds := defSetting{Name: st.Name, Type: st.Type, Label: st.Label, Default: fmt.Sprint(nilEmpty(st.Default)), Secret: st.Secret(), Options: []defOption{}}
			if ds.Label == "" {
				ds.Label = st.Name
			}
			for _, o := range st.Options {
				ds.Options = append(ds.Options, defOption{Value: o.Key, Label: o.Value})
			}
			v.Settings = append(v.Settings, ds)
		}
		seen := map[int]bool{}
		for _, m := range d.Mappings() {
			if id, ok := cardigann.CategoryID(m.Cat); ok && !seen[id] {
				seen[id] = true
				v.Categories = append(v.Categories, id)
			}
		}
		out.Definitions = append(out.Definitions, v)
	}
	return out
}

func nilEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

// ListDefinitions implements GET /indexers/definitions.
func (s *Server) ListDefinitions(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, definitionList(s.Indexers.Definitions(), s.Indexers.DefinitionsDir))
}

// ReloadDefinitions implements POST /indexers/definitions/reload.
func (s *Server) ReloadDefinitions(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, definitionList(s.Indexers.ReloadDefinitions(), s.Indexers.DefinitionsDir))
}

// GetIndexerOptions implements GET /indexers/options.
func (s *Server) GetIndexerOptions(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.Indexers.Options(r.Context()))
}

// SaveIndexerOptions implements PUT /indexers/options.
func (s *Server) SaveIndexerOptions(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in indexers.Options
	if !decode(w, r, &in) {
		return
	}
	o, err := s.Indexers.SaveOptions(r.Context(), in)
	if err != nil {
		s.fail(w, r, "save the indexer options", err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// GetFlareSolverr implements GET /indexers/flaresolverr.
func (s *Server) GetFlareSolverr(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	st, err := s.Indexers.FlareSolverrStatus(r.Context())
	if err != nil {
		s.fail(w, r, "read FlareSolverr's status", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// TestFlareSolverr implements POST /indexers/flaresolverr/test.
func (s *Server) TestFlareSolverr(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	res, _ := s.Indexers.TestFlareSolverr(r.Context())
	writeJSON(w, http.StatusOK, res)
}

// PingFlareSolverr implements GET /indexers/flaresolverr/ping: whether
// FlareSolverr answers, for the Add indexer screen (item 62).
func (s *Server) PingFlareSolverr(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.Indexers.PingFlareSolverr(r.Context()))
}

// baseURL is how other apps reach this server: the public URL from
// Settings · General if set, else the address this request used.
func (s *Server) baseURL(r *http.Request) string {
	if g, err := s.Settings.General(r.Context()); err == nil && g.Server.PublicURL != "" {
		return strings.TrimRight(g.Server.PublicURL, "/")
	}
	scheme := "http"
	if s.isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host + s.cfg.URLBase
}

type feedIndexer struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

// GetFeedInfo implements GET /indexers/feeds.
func (s *Server) GetFeedInfo(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	info, _ := s.Auth.DefaultAPIKeyInfo(r.Context())
	base := s.baseURL(r)
	out := map[string]any{
		"apiKeyLast4": info.Last4, "all": base + "/feeds/all/api", "torrents": base + "/feeds/torrents/api", "usenet": base + "/feeds/usenet/api",
		"prowlarr": base + "/prowlarr", "indexers": []feedIndexer{},
	}
	ixs, err := s.Indexers.List(r.Context())
	if err != nil {
		s.fail(w, r, "list indexers", err)
		return
	}
	list := []feedIndexer{}
	for _, ix := range ixs {
		kind := "torznab"
		if ix.Protocol == "usenet" {
			kind = "newznab"
		}
		list = append(list, feedIndexer{ID: ix.ID, Name: ix.Name, Kind: kind, URL: fmt.Sprintf("%s/feeds/%d/api", base, ix.ID)})
	}
	out["indexers"] = list
	writeJSON(w, http.StatusOK, out)
}

// ListHealthChecks implements GET /system/health: every check the health
// registry knows (phase 9), problems first.
func (s *Server) ListHealthChecks(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, toAPIHealth(s.Health.Checks(r.Context())))
}

func toAPIHealth(cs []health.Check) []apigen.HealthCheck {
	out := make([]apigen.HealthCheck, len(cs))
	for i, c := range cs {
		h := apigen.HealthCheck{Id: c.ID, Kind: c.Kind, Title: c.Title, Detail: c.Detail, State: c.State, Tone: apigen.HealthCheckTone(c.Tone)}
		if c.Fix != "" {
			fix, href := c.Fix, c.Href
			h.Fix, h.Href = &fix, &href
		}
		if c.RetryIndexerID != 0 {
			id := c.RetryIndexerID
			h.RetryIndexerId = &id
		}
		if c.Resting {
			resting := true
			h.Resting = &resting
		}
		out[i] = h
	}
	return out
}

func (s *Server) at(ms int64) string {
	return time.UnixMilli(ms).In(s.zone()).Format("15:04")
}

func (s *Server) zone() *time.Location {
	if loc, err := time.LoadLocation(s.tz()); err == nil {
		return loc
	}
	return time.Local
}
