// Package indexers is the indexer manager: Newznab, Torznab and Cardigann
// indexers, FlareSolverr per indexer, health with back-off, per-hour
// limits, stats, and parallel searches across them.
package indexers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/fetchguard"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/flaresolverr"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// EventStatus is published when an indexer's health changes.
const EventStatus = "indexer.status"

// Film categories (Newznab standard).
var FilmCategories = []int{2000, 2010, 2020, 2030, 2040, 2045, 2050, 2060, 2070, 2080}

// TVCategories are the Newznab TV categories; 5070 is anime.
var TVCategories = []int{5000, 5010, 5020, 5030, 5040, 5045, 5050, 5060, 5070, 5080}

// tvCats reads an indexer's TV categories. Rows made before phase 4, or by
// the importer, may hold "": they search all of TV.
func tvCats(r dbgen.Indexer) []int {
	var cats []int
	_ = json.Unmarshal([]byte(r.TvCategoriesJson), &cats)
	if len(cats) == 0 {
		return []int{5000}
	}
	return cats
}

// Indexer is an indexer as the API shows it (secrets are never returned).
type Indexer struct {
	ID           int64             `json:"id"`
	Name         string            `json:"name"`
	Kind         string            `json:"kind"` // newznab | torznab | cardigann
	DefinitionID string            `json:"definitionId"`
	Definition   string            `json:"definition"` // its name
	URL          string            `json:"url"`
	APIPath      string            `json:"apiPath"`
	APIKeyLast4  string            `json:"apiKeyLast4"`
	Auth         string            `json:"auth"` // apikey | cookie | login | none
	CookieSet    bool              `json:"cookieSet"`
	Settings     map[string]string `json:"settings"` // non-secret Cardigann settings
	SecretsSet   []string          `json:"secretsSet"`
	Categories   []int             `json:"categories"`
	TVCategories []int             `json:"tvCategories"`
	// MusicCategories are searched for albums (phase 8).
	MusicCategories []int  `json:"musicCategories"`
	Priority        int    `json:"priority"`
	Enabled         bool   `json:"enabled"`
	EnableRSS       bool   `json:"enableRss"`
	EnableSearch    bool   `json:"enableSearch"`
	Protocol        string `json:"protocol"`
	MinSeeders      int    `json:"minSeeders"`
	Tags            []int  `json:"tags"`
	FlareSolverr    bool   `json:"flaresolverr"`
	// SearchTimeoutS is this indexer's own search timeout (0: the default;
	// v0.4.0, item 67).
	SearchTimeoutS int          `json:"searchTimeoutS"`
	QueryLimit     int          `json:"queryLimit"`
	GrabLimit      int          `json:"grabLimit"`
	ResultLimit    int          `json:"resultLimit"`
	RSSInterval    int          `json:"rssIntervalMin"`
	RSSFixed       bool         `json:"rssFixed"` // a storm-warning fix changed the RSS interval
	RSSBefore      int          `json:"rssIntervalBefore"`
	Caps           newznab.Caps `json:"caps"`
	Status         Status       `json:"status"`
	Stats          Stats        `json:"stats"`
	// ThroughProwlarr marks an indexer that reads through Prowlarr's own
	// feed, so it stops working when Prowlarr stops (field notes item 9).
	ThroughProwlarr *ProwlarrRoute `json:"throughProwlarr,omitempty"`
}

// Status is an indexer's health.
type Status struct {
	// State: healthy | slow | backoff | failing | needs_you | limited | disabled.
	State string `json:"state"`
	// Reason for backoff / needs_you: rate_limited | error | login | captcha | challenge | auth.
	Reason        string `json:"reason"`
	DisabledUntil int64  `json:"disabledUntil"`
	Failures      int    `json:"failures"`
	LastError     string `json:"lastError"`
	LastErrorAt   int64  `json:"lastErrorAt"`
	LastOkAt      int64  `json:"lastOkAt"`
	DisabledAt    int64  `json:"disabledAt"` // when the owner switched it off
	AvgMs         int    `json:"avgMs"`
	// LimitResetAt is when a reached query limit frees up (state limited).
	LimitResetAt int64 `json:"limitResetAt"`
}

// Input creates or updates an indexer. Empty secrets keep the stored ones.
type Input struct {
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	DefinitionID string `json:"definitionId"`
	URL          string `json:"url"`
	APIPath      string `json:"apiPath"`
	APIKey       string `json:"apiKey"`
	// Auth for Newznab/Torznab: apikey (default) or cookie.
	Auth   string `json:"auth"`
	Cookie string `json:"cookie"`
	// Settings are a Cardigann definition's settings (secret ones included).
	Settings   map[string]string `json:"settings"`
	Categories []int             `json:"categories"`
	// TVCategories are searched for series; nil keeps the stored ones.
	TVCategories []int `json:"tvCategories"`
	// MusicCategories are searched for albums; nil keeps the stored ones.
	MusicCategories []int `json:"musicCategories"`
	Priority        int   `json:"priority"`
	Enabled         bool  `json:"enabled"`
	EnableRSS       bool  `json:"enableRss"`
	EnableSearch    bool  `json:"enableSearch"`
	MinSeeders      int   `json:"minSeeders"`
	Tags            []int `json:"tags"`
	FlareSolverr    bool  `json:"flaresolverr"`
	SearchTimeoutS  int   `json:"searchTimeoutS"`
	QueryLimit      int   `json:"queryLimit"`
	GrabLimit       int   `json:"grabLimit"`
	ResultLimit     int   `json:"resultLimit"`
	RSSInterval     int   `json:"rssIntervalMin"`
	// SkipTest saves a new indexer without its test, which is allowed only
	// switched off: the owner mends FlareSolverr or the VPN and comes back
	// (item 62). Create only.
	SkipTest bool `json:"skipTest"`
}

// Service manages indexers.
type Service struct {
	// MusicWanted reports whether RSS should read audio categories too
	// (the library has artists; phase 8).
	MusicWanted func(ctx context.Context) bool
	DB          *db.DB
	Secrets     *secrets.Store
	Settings    *settings.Store
	Clock       clock.Clock
	Bus         *events.Bus
	Log         *slog.Logger
	HTTP        *http.Client
	Limiter     *httpx.Limiter
	// Timeout per indexer per search; Options.SearchTimeoutS overrides it
	// when set (default 20 s).
	Timeout time.Duration
	// FlareSolverr solves browser challenges for indexers that use it.
	FlareSolverr *flaresolverr.Solver
	// DefinitionsDir holds the owner's Cardigann YAML (/config/definitions); BundledDir, those that ship beside the program.
	DefinitionsDir, BundledDir string
	// ProwlarrRoutes says which indexers read through Prowlarr's feed, by id
	// (the *arr import knows; nil: none).
	ProwlarrRoutes func(ctx context.Context, list []Indexer) map[int64]ProwlarrRoute

	mu      sync.Mutex
	defsMu  sync.RWMutex
	defs    *cardigann.Library
	engines map[int64]*engineEntry
	ping    pingCache
	sizes   sizeNotes             // sizeguard.go
	guards  fetchguard.Transports // guard.go: each indexer's own transport
}

// New returns a service with the SSRF-guarded client.
func New(d *db.DB, s *secrets.Store, c clock.Clock, bus *events.Bus, log *slog.Logger) *Service {
	svc := &Service{DB: d, Secrets: s, Clock: c, Bus: bus, Log: log, HTTP: httpx.NewClient(30*time.Second, true),
		Limiter: httpx.NewLimiter(1, 2), Timeout: 20 * time.Second}
	svc.FlareSolverr = &flaresolverr.Solver{HTTP: httpx.NewClient(0, true), Now: c.Now, Config: svc.flareConfig}
	return svc
}

// ValidationError is a plain-words field problem.
type ValidationError struct {
	Field, Message string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }

func (s *Service) validate(in *Input) (*cardigann.Definition, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.URL = strings.TrimRight(strings.TrimSpace(in.URL), "/")
	if in.Name == "" || len(in.Name) > 60 {
		return nil, &ValidationError{"name", "Give the indexer a name of 1 to 60 characters."}
	}
	var def *cardigann.Definition
	switch in.Kind {
	case "newznab", "torznab":
		if in.Auth == "" {
			in.Auth = "apikey"
		}
		if in.Auth != "apikey" && in.Auth != "cookie" {
			return nil, &ValidationError{"auth", "Sign in with an API key or a cookie."}
		}
	case "cardigann":
		d, ok := s.Definitions().Get(in.DefinitionID)
		if !ok {
			return nil, &ValidationError{"definitionId", "Pick a definition from the list; this one isn't loaded."}
		}
		def = d
		if in.URL == "" && len(d.Links) > 0 {
			in.URL = strings.TrimRight(d.Links[0], "/")
		}
		in.Auth = "none"
		if d.Login != nil {
			in.Auth = "login"
			if d.Login.Method == "cookie" {
				in.Auth = "cookie"
			}
		}
	default:
		return nil, &ValidationError{"kind", "Pick Newznab (usenet), Torznab (torrents) or a Cardigann definition."}
	}
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, &ValidationError{"url", "Use the indexer's full address, e.g. https://indexer.example."}
	}
	if in.APIPath == "" {
		in.APIPath = "/api"
	}
	if !strings.HasPrefix(in.APIPath, "/") {
		in.APIPath = "/" + in.APIPath
	}
	if len(in.Categories) == 0 {
		in.Categories = []int{2000}
	}
	if in.Priority == 0 {
		in.Priority = 25
	}
	if in.Priority < 1 || in.Priority > 50 {
		return nil, &ValidationError{"priority", "Use a priority from 1 (preferred) to 50."}
	}
	if in.MinSeeders < 0 {
		return nil, &ValidationError{"minSeeders", "Seeders can't be negative."}
	}
	if in.QueryLimit < 0 || in.GrabLimit < 0 || in.QueryLimit > 100000 || in.GrabLimit > 100000 {
		return nil, &ValidationError{"queryLimit", "Limits are a number of calls an hour; 0 means no limit."}
	}
	if in.ResultLimit == 0 {
		in.ResultLimit = 100
	}
	if in.ResultLimit < 1 || in.ResultLimit > 1000 {
		return nil, &ValidationError{"resultLimit", "Keep between 1 and 1,000 results a search."}
	}
	if in.SearchTimeoutS != 0 && (in.SearchTimeoutS < 2 || in.SearchTimeoutS > 300) {
		return nil, &ValidationError{"searchTimeoutS", "Give it 2 to 300 seconds, or 0 for the default."}
	}
	if in.RSSInterval < 0 || in.RSSInterval > 1440 {
		return nil, &ValidationError{"rssIntervalMin", "Use 0 (every RSS sync) up to 1,440 minutes."}
	}
	return def, nil
}

func protocolOf(kind string, def *cardigann.Definition) string {
	if kind == "torznab" || kind == "cardigann" {
		return "torrent"
	}
	_ = def
	return "usenet"
}

func secretRef(id int64) string { return "indexer." + strconv.FormatInt(id, 10) + ".apikey" }
func cookieRef(id int64) string { return "indexer." + strconv.FormatInt(id, 10) + ".cookie" }
func sessionRef(id int64) string {
	return "indexer." + strconv.FormatInt(id, 10) + ".session"
}
func settingRef(id int64, name string) string {
	return "indexer." + strconv.FormatInt(id, 10) + ".setting." + name
}

func (s *Service) view(ctx context.Context, r dbgen.Indexer, st *dbgen.IndexerStatus) Indexer {
	ix := Indexer{
		ID: r.ID, Name: r.Name, Kind: r.Kind, DefinitionID: r.DefinitionID, URL: r.Url, APIPath: r.ApiPath, Priority: int(r.Priority),
		Enabled: r.Enabled != 0, EnableRSS: r.EnableRss != 0, EnableSearch: r.EnableSearch != 0, Protocol: r.Protocol,
		MinSeeders: int(r.MinSeeders), Categories: []int{}, Tags: []int{}, TVCategories: tvCats(r), MusicCategories: musicCats(r), Auth: r.Auth,
		FlareSolverr: r.Flaresolverr != 0, QueryLimit: int(r.QueryLimit), GrabLimit: int(r.GrabLimit), ResultLimit: int(r.ResultLimit),
		SearchTimeoutS: int(r.SearchTimeoutS), RSSInterval: int(r.RssIntervalMin), RSSFixed: r.RssIntervalBefore >= 0, RSSBefore: int(r.RssIntervalBefore),
		Settings: map[string]string{}, SecretsSet: []string{},
	}
	_ = json.Unmarshal([]byte(r.CategoriesJson), &ix.Categories)
	_ = json.Unmarshal([]byte(r.TagsJson), &ix.Tags)
	_ = json.Unmarshal([]byte(r.CapsJson), &ix.Caps)
	_ = json.Unmarshal([]byte(r.SettingsJson), &ix.Settings)
	if ix.Auth == "" {
		ix.Auth = "apikey"
	}
	if k, err := s.Secrets.Get(ctx, r.SecretRef); err == nil && len(k) >= 4 {
		ix.APIKeyLast4 = k[len(k)-4:]
	}
	if c, err := s.Secrets.Get(ctx, cookieRef(r.ID)); err == nil && c != "" {
		ix.CookieSet = true
	}
	if r.Kind == "cardigann" {
		if d, ok := s.Definitions().Get(r.DefinitionID); ok {
			ix.Definition = d.Name
			for _, set := range d.Settings {
				if set.Secret() {
					if v, err := s.Secrets.Get(ctx, settingRef(r.ID, set.Name)); err == nil && v != "" {
						ix.SecretsSet = append(ix.SecretsSet, set.Name)
					}
				}
			}
		}
	}
	ix.Status = s.status(ctx, r, st)
	return ix
}

// List returns every indexer with its status and stats.
func (s *Service) List(ctx context.Context) ([]Indexer, error) {
	rows, err := s.DB.Q.ListIndexers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list indexers: %w", err)
	}
	sts, err := s.DB.Q.ListIndexerStatus(ctx)
	if err != nil {
		return nil, fmt.Errorf("list indexer status: %w", err)
	}
	byID := map[int64]*dbgen.IndexerStatus{}
	for i := range sts {
		byID[sts[i].IndexerID] = &sts[i]
	}
	stats, err := s.stats(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Indexer, 0, len(rows))
	for _, r := range rows {
		ix := s.view(ctx, r, byID[r.ID])
		ix.Stats = stats[r.ID]
		if ix.Stats.Bars == nil {
			ix.Stats = emptyStats()
		}
		if ix.Status.State == StateHealthy && ix.Status.AvgMs >= SlowMs {
			ix.Status.State = StateSlow
		}
		out = append(out, ix)
	}
	if s.ProwlarrRoutes != nil {
		routes := s.ProwlarrRoutes(ctx, out)
		for i := range out {
			if r, ok := routes[out[i].ID]; ok {
				out[i].ThroughProwlarr = &r
			}
		}
	}
	return out, nil
}

// Get returns one indexer.
func (s *Service) Get(ctx context.Context, id int64) (Indexer, error) {
	ixs, err := s.List(ctx)
	if err != nil {
		return Indexer{}, err
	}
	for _, ix := range ixs {
		if ix.ID == id {
			return ix, nil
		}
	}
	return Indexer{}, sql.ErrNoRows
}

// Create adds an indexer after testing it. A failed test is a *TestError
// naming the step it stopped at. With SkipTest it is saved untested, which
// is allowed only switched off.
func (s *Service) Create(ctx context.Context, in Input) (Indexer, error) {
	def, err := s.validate(&in)
	if err != nil {
		return Indexer{}, err
	}
	if in.SkipTest && in.Enabled {
		return Indexer{}, &ValidationError{"enabled", "An indexer saved without its test is saved switched off: switch it on once it passes."}
	}
	if in.Kind != "cardigann" && in.Auth == "apikey" && strings.TrimSpace(in.APIKey) == "" && !strings.Contains(in.URL, "127.0.0.1") {
		// Some indexers allow anonymous access; a missing key is only a hint.
		s.Log.Info("indexer added without an API key", "name", in.Name)
	}
	var caps newznab.Caps
	if in.SkipTest {
		if def != nil {
			// What the definition says it can search; a Newznab indexer's
			// capabilities are read at its first test.
			caps = cardigann.New(def, in.Name, in.URL, nil, s.HTTP).Caps()
		}
	} else if caps, err = s.testInput(ctx, in, def); err != nil {
		te := newTestError(err, in, def)
		s.Log.Info("indexer not added: its test failed", "name", in.Name, "kind", in.Kind, "definition", in.DefinitionID,
			"step", te.Step, "err", plain(err))
		return Indexer{}, te
	}
	cj, _ := json.Marshal(caps)
	catj, _ := json.Marshal(in.Categories)
	if len(in.TVCategories) == 0 {
		in.TVCategories = []int{5000}
	}
	tvj, _ := json.Marshal(in.TVCategories)
	tj, _ := json.Marshal(nonNilInts(in.Tags))
	var id int64
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		r, err := q.CreateIndexer(ctx, dbgen.CreateIndexerParams{
			Name: in.Name, Kind: in.Kind, Url: in.URL, ApiPath: in.APIPath, CategoriesJson: string(catj), TvCategoriesJson: string(tvj),
			Priority: int64(in.Priority), Enabled: b2i(in.Enabled), EnableRss: b2i(in.EnableRSS), EnableSearch: b2i(in.EnableSearch),
			Protocol: protocolOf(in.Kind, def), MinSeeders: int64(in.MinSeeders), TagsJson: string(tj), CapsJson: string(cj),
			Now: s.Clock.Now().UnixMilli(), SecretRef: "",
		})
		if err != nil {
			return err
		}
		id = r.ID
		if err := s.Secrets.PutTx(ctx, q, secretRef(r.ID), in.APIKey); err != nil {
			return err
		}
		if err := q.SetIndexerSecretRef(ctx, dbgen.SetIndexerSecretRefParams{SecretRef: secretRef(r.ID), ID: r.ID}); err != nil {
			return err
		}
		if len(in.MusicCategories) > 0 {
			mj, _ := json.Marshal(in.MusicCategories)
			if err := q.SetIndexerMusicCategories(ctx, dbgen.SetIndexerMusicCategoriesParams{ID: r.ID, MusicCategoriesJson: string(mj)}); err != nil {
				return err
			}
		}
		if !in.Enabled {
			// Saved switched off: the health table says by whom and since when.
			if err := q.SetIndexerDisabledByUser(ctx, dbgen.SetIndexerDisabledByUserParams{IndexerID: r.ID, At: s.Clock.Now().UnixMilli()}); err != nil {
				return err
			}
		}
		return s.saveExtras(ctx, q, r.ID, in, def, true)
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Indexer{}, &ValidationError{"name", "An indexer with this name already exists."}
		}
		return Indexer{}, fmt.Errorf("create indexer: %w", err)
	}
	s.Log.Info("indexer added", "indexer_id", id, "name", in.Name, "kind", in.Kind, "definition", in.DefinitionID,
		"enabled", in.Enabled, "untested", in.SkipTest)
	s.publish(id, in.Name)
	return s.Get(ctx, id)
}

// saveExtras stores the phase 5 columns and secrets (in the same tx).
func (s *Service) saveExtras(ctx context.Context, q *dbgen.Queries, id int64, in Input, def *cardigann.Definition, creating bool) error {
	plainSettings := map[string]string{}
	if def != nil {
		for _, set := range def.Settings {
			v, ok := in.Settings[set.Name]
			if set.Type == "info" || strings.HasPrefix(set.Type, "info_") {
				continue
			}
			if set.Secret() {
				if ok && v != "" {
					if err := s.Secrets.PutTx(ctx, q, settingRef(id, set.Name), v); err != nil {
						return err
					}
				}
				continue
			}
			if ok {
				plainSettings[set.Name] = v
			}
		}
	}
	sj, _ := json.Marshal(plainSettings)
	if !creating && !browserSession(def) {
		// New credentials or a new cookie: forget the old sign-in. (A
		// captcha site's session is the owner's cookie: a new one replaces
		// it below, and an edit keeps it.)
		if in.Cookie != "" || len(in.Settings) > 0 {
			if err := q.DeleteSecret(ctx, sessionRef(id)); err != nil {
				return fmt.Errorf("forget the old sign-in: %w", err)
			}
		}
	}
	if in.Cookie != "" {
		ref := cookieRef(id)
		if browserSession(def) {
			// A cookie from the owner's browser stands in for a sign-in
			// with a captcha (item 62): it is the session.
			ref = sessionRef(id)
		}
		if err := s.Secrets.PutTx(ctx, q, ref, strings.TrimSpace(in.Cookie)); err != nil {
			return err
		}
	}
	return q.SetIndexerExtras(ctx, dbgen.SetIndexerExtrasParams{
		ID: id, DefinitionID: in.DefinitionID, SettingsJson: string(sj), Auth: in.Auth, Flaresolverr: b2i(in.FlareSolverr),
		QueryLimit: int64(in.QueryLimit), GrabLimit: int64(in.GrabLimit), ResultLimit: int64(in.ResultLimit),
		RssIntervalMin: int64(in.RSSInterval), SearchTimeoutS: int64(in.SearchTimeoutS), Now: s.Clock.Now().UnixMilli(),
	})
}

// Update changes an indexer; empty secrets keep the stored ones.
func (s *Service) Update(ctx context.Context, id int64, in Input) (Indexer, error) {
	r, err := s.DB.Q.GetIndexer(ctx, id)
	if err != nil {
		return Indexer{}, err
	}
	in.Kind = r.Kind
	if in.DefinitionID == "" {
		in.DefinitionID = r.DefinitionID
	}
	if in.Auth == "" {
		in.Auth = r.Auth
	}
	def, err := s.validate(&in)
	if err != nil {
		return Indexer{}, err
	}
	catj, _ := json.Marshal(in.Categories)
	if len(in.TVCategories) == 0 {
		in.TVCategories = tvCats(r)
	}
	tvj, _ := json.Marshal(in.TVCategories)
	tj, _ := json.Marshal(nonNilInts(in.Tags))
	if in.Settings == nil && r.Kind == "cardigann" {
		in.Settings = map[string]string{}
		_ = json.Unmarshal([]byte(r.SettingsJson), &in.Settings)
	}
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if in.APIKey != "" {
			if err := s.Secrets.PutTx(ctx, q, secretRef(id), in.APIKey); err != nil {
				return err
			}
		}
		if err := q.UpdateIndexer(ctx, dbgen.UpdateIndexerParams{
			ID: id, Name: in.Name, Url: in.URL, ApiPath: in.APIPath, SecretRef: secretRef(id), CategoriesJson: string(catj), TvCategoriesJson: string(tvj),
			Priority: int64(in.Priority), Enabled: b2i(in.Enabled), EnableRss: b2i(in.EnableRSS), EnableSearch: b2i(in.EnableSearch),
			MinSeeders: int64(in.MinSeeders), TagsJson: string(tj),
		}); err != nil {
			return err
		}
		if len(in.MusicCategories) > 0 {
			mj, _ := json.Marshal(in.MusicCategories)
			if err := q.SetIndexerMusicCategories(ctx, dbgen.SetIndexerMusicCategoriesParams{ID: id, MusicCategoriesJson: string(mj)}); err != nil {
				return err
			}
		}
		if err := s.saveExtras(ctx, q, id, in, def, false); err != nil {
			return err
		}
		if r.Enabled != 0 && !in.Enabled {
			return q.SetIndexerDisabledByUser(ctx, dbgen.SetIndexerDisabledByUserParams{IndexerID: id, At: s.Clock.Now().UnixMilli()})
		}
		return nil
	})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Indexer{}, &ValidationError{"name", "An indexer with this name already exists."}
		}
		return Indexer{}, fmt.Errorf("update indexer: %w", err)
	}
	s.forgetEngine(id)
	s.publish(id, in.Name)
	return s.Get(ctx, id)
}

// SetEnabled switches an indexer on or off (the health table's switch).
func (s *Service) SetEnabled(ctx context.Context, id int64, on bool) (Indexer, error) {
	r, err := s.DB.Q.GetIndexer(ctx, id)
	if err != nil {
		return Indexer{}, err
	}
	now := s.Clock.Now().UnixMilli()
	if err := s.DB.Q.SetIndexerEnabled(ctx, dbgen.SetIndexerEnabledParams{ID: id, Enabled: b2i(on), Now: now}); err != nil {
		return Indexer{}, err
	}
	at := int64(0)
	if !on {
		at = now
	}
	if err := s.DB.Q.SetIndexerDisabledByUser(ctx, dbgen.SetIndexerDisabledByUserParams{IndexerID: id, At: at}); err != nil {
		return Indexer{}, err
	}
	s.Log.Info("indexer switched", "indexer_id", id, "name", r.Name, "enabled", on)
	s.publish(id, r.Name)
	return s.Get(ctx, id)
}

// Delete removes an indexer and its secrets.
func (s *Service) Delete(ctx context.Context, id int64) error {
	r, _ := s.DB.Q.GetIndexer(ctx, id)
	if err := s.DB.Q.DeleteIndexer(ctx, id); err != nil {
		return err
	}
	s.forgetEngine(id)
	// Its pause (a 429's Retry-After) and pace go too: SQLite gives the next
	// indexer added the same id, which inherited them (item 132, R8-7).
	if s.Limiter != nil {
		s.Limiter.Forget("ix:" + strconv.FormatInt(id, 10))
	}
	for _, ref := range []string{secretRef(id), cookieRef(id), sessionRef(id)} {
		_ = s.Secrets.Delete(ctx, ref)
	}
	if d, ok := s.Definitions().Get(r.DefinitionID); ok {
		for _, set := range d.Settings {
			_ = s.Secrets.Delete(ctx, settingRef(id, set.Name))
		}
	}
	return nil
}

// client is the HTTP client for one indexer: the SSRF-guarded transport, through
// FlareSolverr when the indexer uses it. A link it hands out, or a redirect,
// reaches the local network only at its own addresses (own; guard.go).
func (s *Service) client(fs bool, own ...string) *http.Client {
	base := s.guards.For(s.HTTP.Transport, own...)
	timeout := s.HTTP.Timeout
	if fs {
		// Behind FlareSolverr a request may wait its turn and then for a
		// challenge: the indexer's budget (withBudget) limits it instead.
		timeout = flareCap
	}
	return &http.Client{Timeout: timeout, Transport: s.FlareSolverr.Transport(base, fs)}
}

// searcher is what a search needs from an indexer of any kind.
type searcher interface {
	Caps(ctx context.Context) (newznab.Caps, error)
	Search(ctx context.Context, q newznab.Query) ([]newznab.Release, error)
}

type cardigannSearcher struct{ e *cardigann.Engine }

func (c cardigannSearcher) Caps(context.Context) (newznab.Caps, error) { return c.e.Caps(), nil }
func (c cardigannSearcher) Search(ctx context.Context, q newznab.Query) ([]newznab.Release, error) {
	return c.e.Search(ctx, q)
}

func (s *Service) newznabClient(ctx context.Context, r dbgen.Indexer) *newznab.Client {
	key, _ := s.Secrets.Get(ctx, r.SecretRef)
	c := &newznab.Client{BaseURL: r.Url, APIPath: r.ApiPath, APIKey: key, Torznab: r.Kind == "torznab", HTTP: s.client(r.Flaresolverr != 0, r.Url),
		Limiter: s.Limiter, Key: "ix:" + strconv.FormatInt(r.ID, 10)}
	if r.Auth == "cookie" {
		c.Cookie, _ = s.Secrets.Get(ctx, cookieRef(r.ID))
	}
	return c
}

// engine returns the (cached) Cardigann engine for an indexer.
func (s *Service) engine(ctx context.Context, r dbgen.Indexer) (*cardigann.Engine, error) {
	def, ok := s.Definitions().Get(r.DefinitionID)
	if !ok {
		return nil, fmt.Errorf("its definition %q isn't loaded (%s)", r.DefinitionID, s.notLoadedWhy())
	}
	stamp := fmt.Sprintf("%d/%d/%s/%p", r.UpdatedAt, r.Flaresolverr, r.Url, def)
	s.mu.Lock()
	if e, ok := s.engines[r.ID]; ok && e.stamp == stamp {
		s.mu.Unlock()
		return e.eng, nil
	}
	s.mu.Unlock()
	cfg := map[string]string{}
	_ = json.Unmarshal([]byte(r.SettingsJson), &cfg)
	for _, set := range def.Settings {
		if set.Secret() {
			if v, err := s.Secrets.Get(ctx, settingRef(r.ID, set.Name)); err == nil {
				cfg[set.Name] = v
			}
		}
	}
	e := cardigann.New(def, r.Name, r.Url, cfg, s.client(r.Flaresolverr != 0, ownAddrs(r.Url, def)...))
	e.Limiter, e.LimitKey, e.Now = s.Limiter, "ix:"+strconv.FormatInt(r.ID, 10), s.Clock.Now
	e.Session, _ = s.Secrets.Get(ctx, sessionRef(r.ID))
	id := r.ID
	e.SaveSession = func(ctx context.Context, cookies string) {
		if err := s.Secrets.Put(context.WithoutCancel(ctx), sessionRef(id), cookies); err != nil {
			s.Log.Warn("indexer session not saved", "indexer_id", id, "err", err)
		}
	}
	s.mu.Lock()
	if s.engines == nil {
		s.engines = map[int64]*engineEntry{}
	}
	s.engines[r.ID] = &engineEntry{stamp: stamp, eng: e}
	s.mu.Unlock()
	return e, nil
}

func (s *Service) forgetEngine(id int64) {
	s.mu.Lock()
	delete(s.engines, id)
	s.mu.Unlock()
}

func (s *Service) searcher(ctx context.Context, r dbgen.Indexer) (searcher, error) {
	if r.Kind == "cardigann" {
		e, err := s.engine(ctx, r)
		if err != nil {
			return nil, err
		}
		return decoding{cardigannSearcher{e}}, nil
	}
	return decoding{s.newznabClient(ctx, r)}, nil
}

// testInput checks an indexer before it is saved: capabilities for
// Newznab/Torznab, sign-in and an empty search for Cardigann.
func (s *Service) testInput(ctx context.Context, in Input, def *cardigann.Definition) (newznab.Caps, error) {
	cctx, cancel, _ := s.withBudget(ctx, dbgen.Indexer{Flaresolverr: b2i(in.FlareSolverr), SearchTimeoutS: int64(in.SearchTimeoutS)}, s.searchTimeout(ctx))
	defer cancel()
	if def != nil {
		e := cardigann.New(def, in.Name, in.URL, in.Settings, s.client(in.FlareSolverr, ownAddrs(in.URL, def)...))
		e.Now = s.Clock.Now
		if browserSession(def) {
			e.Session = strings.TrimSpace(in.Cookie)
		}
		if _, err := e.Test(cctx); err != nil {
			return newznab.Caps{}, err
		}
		return e.Caps(), nil
	}
	c := &newznab.Client{BaseURL: in.URL, APIPath: in.APIPath, APIKey: in.APIKey, Torznab: in.Kind == "torznab", HTTP: s.client(in.FlareSolverr, in.URL),
		Limiter: s.Limiter, Key: "test"}
	if in.Auth == "cookie" {
		c.Cookie = in.Cookie
	}
	return c.Caps(cctx)
}

// browserSession reports a Cardigann site whose sign-in shows a captcha:
// a cookie the owner pastes from their browser is used as its session.
func browserSession(def *cardigann.Definition) bool {
	return def != nil && def.TakesCookie() && def.Login.Method != "cookie"
}

// TestResult is the outcome of testing one indexer.
type TestResult struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped"` // switched off
	Ms      int64  `json:"ms"`
	Results int    `json:"results"`
	Status  int    `json:"status"` // the HTTP status of a failure, if any
	Message string `json:"message"`
}

// Test checks an indexer now: capabilities (Newznab/Torznab) or sign-in
// and an empty search (Cardigann). Success clears a back-off.
func (s *Service) Test(ctx context.Context, id int64) (TestResult, error) {
	return s.test(ctx, id, false)
}

// test is Test; deep also asks a Newznab/Torznab indexer for its newest
// release. The health check's light test was only t=caps, which Prowlarr
// and Jackett answer without the site behind them, so a tracker that was
// down came back "healthy" every time its rest ended and never rested
// longer (field notes item 132, R8-6).
func (s *Service) test(ctx context.Context, id int64, deep bool) (TestResult, error) {
	r, err := s.DB.Q.GetIndexer(ctx, id)
	if err != nil {
		return TestResult{}, err
	}
	res := TestResult{ID: id, Name: r.Name}
	// The owner asked to test now: don't wait out a 429 back-off in the limiter
	// (if the indexer still refuses, it backs off again).
	s.Limiter.Clear("ix:" + strconv.FormatInt(id, 10))
	cctx, cancel, _ := s.withBudget(ctx, r, s.searchTimeout(ctx))
	defer cancel()
	start := time.Now()
	n := 0
	var caps newznab.Caps
	if r.Kind == "cardigann" {
		var e *cardigann.Engine
		if e, err = s.engine(cctx, r); err == nil {
			n, err = e.Test(cctx)
			caps = e.Caps()
		}
	} else {
		c := s.newznabClient(cctx, r)
		caps, err = c.Caps(cctx)
		if err == nil && deep {
			var rels []newznab.Release
			rels, err = c.Search(cctx, newznab.Query{Type: "search", Limit: 1})
			n = len(rels)
		}
	}
	took := time.Since(start)
	err = timedOut(cctx, err)
	s.record(context.WithoutCancel(ctx), r, "test", took, err, n)
	res.Ms, res.Results = took.Milliseconds(), n
	if err != nil {
		res.Message = plain(err)
		var se *httpx.StatusError
		if errors.As(err, &se) {
			res.Status = se.Code
		}
		var ae *newznab.APIError
		if errors.As(err, &ae) && (ae.Code == 429 || ae.Code == 500) {
			res.Status = 429
		}
		return res, err
	}
	res.OK = true
	cj, _ := json.Marshal(caps)
	if err := s.DB.Q.SetIndexerCaps(ctx, dbgen.SetIndexerCapsParams{ID: id, CapsJson: string(cj)}); err != nil {
		return res, err
	}
	return res, nil
}

// TestAll tests every enabled indexer in parallel.
func (s *Service) TestAll(ctx context.Context) ([]TestResult, error) {
	rows, err := s.DB.Q.ListIndexers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TestResult, len(rows))
	var wg sync.WaitGroup
	for i, r := range rows {
		if r.Enabled == 0 {
			out[i] = TestResult{ID: r.ID, Name: r.Name, Skipped: true, Message: "switched off"}
			continue
		}
		wg.Add(1)
		go func(i int, r dbgen.Indexer) {
			defer wg.Done()
			var res TestResult
			if err := s.recovered(r.Name, func() error { res, _ = s.Test(ctx, r.ID); return nil }); err != nil {
				res = TestResult{ID: r.ID, Name: r.Name, Message: err.Error()}
			}
			out[i] = res
		}(i, r)
	}
	wg.Wait()
	return out, nil
}

// plain turns an error into words for the screen (no URLs or keys).
func plain(err error) string {
	if err == nil {
		return ""
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	msg := err.Error()
	if errors.Is(err, context.DeadlineExceeded) {
		msg = "didn't answer in time"
	}
	return strings.TrimSuffix(msg, ".")
}

func tagsMatch(tagsJSON string, itemTags []int) bool {
	var tags []int
	_ = json.Unmarshal([]byte(tagsJSON), &tags)
	if len(tags) == 0 {
		return true
	}
	for _, t := range tags {
		if slices.Contains(itemTags, t) {
			return true
		}
	}
	return false
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Service) publish(id int64, name string) {
	if s.Bus != nil {
		s.Bus.Publish(EventStatus, events.Admins, map[string]any{"id": id, "name": name})
	}
}

// ProwlarrRoute is how an indexer depends on Prowlarr. The *arr import
// brings an indexer over as Prowlarr's per-indexer feed when Prowlarr hides
// the site's key (field notes item 9); it then works only while Prowlarr
// runs.
type ProwlarrRoute struct {
	ProwlarrURL string `json:"prowlarrUrl"`
	ProwlarrID  int    `json:"prowlarrId"`
	// Replace is the direct connection to add instead, filled in except for
	// the key or sign-in (nil when StayArrwhile has nothing that matches).
	Replace *Replacement `json:"replace,omitempty"`
}

// Replacement is a direct indexer to add in place of a Prowlarr feed.
type Replacement struct {
	Name         string `json:"name"`
	Kind         string `json:"kind"` // newznab | torznab | cardigann
	DefinitionID string `json:"definitionId,omitempty"`
	URL          string `json:"url,omitempty"`
	APIPath      string `json:"apiPath,omitempty"`
}

// recovered runs fn and turns a panic into an error: a page that trips a
// fault in a parser fails that one indexer's answer, not the whole app.
// A search's fan-out had no recover, so one bad page exited the process
// (field notes item 132, R8-1).
func (s *Service) recovered(indexer string, fn func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			if s.Log != nil {
				s.Log.Error("couldn't read an indexer's answer", "indexer", indexer, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
			}
			err = fmt.Errorf("couldn't be read (a fault in StayArrwhile; the log has the details)")
		}
	}()
	return fn()
}
