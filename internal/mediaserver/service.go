// Package mediaserver connects StayArrwhile to the household's media
// servers (Jellyfin and Plex first-class, Emby as a stub): libraries mapped
// to root folders, a path-scoped refresh after each import, "Play" links,
// sign-in with server accounts, linked accounts and the Plex watchlist.
//
// StayArrwhile manages; the servers play. Nothing here moves, renames or
// deletes media: the only write a server ever receives is "this folder
// changed, rescan it".
package mediaserver

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver/emby"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver/jellyfin"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver/plex"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// Events published by this package.
const (
	EventRefreshed = "mediaserver.refreshed"
	EventChanged   = "mediaserver.changed"
)

// Kinds.
const (
	Jellyfin = "jellyfin"
	Plex     = "plex"
	Emby     = "emby"
)

// Service manages media server connections.
type Service struct {
	DB       *db.DB
	Secrets  *secrets.Store
	Settings *settings.Store
	Clock    clock.Clock
	Bus      *events.Bus
	Log      *slog.Logger
	// HTTP is the SSRF-guarded client for owner-entered server addresses.
	HTTP *http.Client
	// PlexTV is plex.tv (overridden by tests and the dev fakes).
	PlexTV *plex.TV
	// PlexWebURL is app.plex.tv/desktop (for Play links).
	PlexWebURL string
	// HostPaths are the names the media share has on other machines
	// (STAYARR_MEDIA_SOURCE and the mapped drives, v0.1.3). A library's
	// folders, as a Windows server reports them, translate through them
	// before they are matched to root folders (field-notes item 21).
	HostPaths []pathmatch.Alias
	Version   string

	mu    sync.Mutex
	flows map[string]*PinFlow
}

func (s *Service) problem(status int, title, detail, fix string) error {
	return &library.Problem{Status: status, Title: title, Detail: detail, Fix: fix}
}

// --- views ---

// Library is a server library and its mapping.
type Library struct {
	Key            string   `json:"key"`
	Title          string   `json:"title"`
	Kind           string   `json:"kind"` // film | tv | music | other
	Locations      []string `json:"locations"`
	RootFolderID   *int64   `json:"rootFolderId"`
	RootFolderPath string   `json:"rootFolderPath"`
	ServerPath     string   `json:"serverPath"`
	ItemCount      int64    `json:"itemCount"`
	// Warning says when the library's folders clearly belong to another
	// root folder than the one it is mapped to ("" when they agree).
	Warning string `json:"warning"`
}

// Status is the last test.
type Status struct {
	State     string `json:"state"` // ok | error | unknown
	CheckedAt int64  `json:"checkedAt"`
	LatencyMs int64  `json:"latencyMs"`
	Error     string `json:"error"`
}

// Server is a connection as the API shows it (no token).
type Server struct {
	ID              int64             `json:"id"`
	Kind            string            `json:"kind"`
	Name            string            `json:"name"`
	URL             string            `json:"url"`
	MachineID       string            `json:"machineId"`
	Version         string            `json:"version"`
	Auth            string            `json:"auth"`
	TokenLast4      string            `json:"tokenLast4"`
	Enabled         bool              `json:"enabled"`
	RefreshOnImport bool              `json:"refreshOnImport"`
	SignIn          bool              `json:"signIn"`
	WatchlistSync   bool              `json:"watchlistSync"`
	Connections     []plex.Connection `json:"connections"`
	Status          Status            `json:"status"`
	LastRefreshAt   int64             `json:"lastRefreshAt"`
	LastRefreshNote string            `json:"lastRefreshNote"`
	Libraries       []Library         `json:"libraries"`
	LinkedUsers     int               `json:"linkedUsers"`
}

func libKind(t string) string {
	switch strings.ToLower(t) {
	case "movies", "movie":
		return "film"
	case "tvshows", "show":
		return "tv"
	case "music", "artist":
		return "music"
	}
	return "other"
}

func (s *Service) view(ctx context.Context, m dbgen.MediaServer) (Server, error) {
	v := Server{ID: m.ID, Kind: m.Kind, Name: m.Name, URL: m.Url, MachineID: m.MachineID, Version: m.Version, Auth: m.Auth,
		TokenLast4: m.TokenLast4, Enabled: m.Enabled != 0, RefreshOnImport: m.RefreshOnImport != 0, SignIn: m.SignIn != 0,
		WatchlistSync: m.WatchlistSync != 0, Connections: []plex.Connection{}, LastRefreshAt: m.LastRefreshAt,
		LastRefreshNote: m.LastRefreshNote, Libraries: []Library{}}
	_ = json.Unmarshal([]byte(m.ConnectionsJson), &v.Connections)
	if v.Connections == nil {
		v.Connections = []plex.Connection{}
	}
	v.Status = Status{State: "unknown", CheckedAt: m.LastCheckedAt, LatencyMs: m.LastLatencyMs, Error: m.LastError}
	if m.LastCheckedAt > 0 {
		v.Status.State = "error"
		if m.LastOk != 0 {
			v.Status.State = "ok"
		}
	}
	libs, err := s.DB.Q.ListServerLibraries(ctx, m.ID)
	if err != nil {
		return v, fmt.Errorf("list libraries: %w", err)
	}
	roots, _ := s.rootPaths(ctx)
	for _, l := range libs {
		lv := Library{Key: l.LibraryKey, Title: l.Title, Kind: l.Kind, RootFolderID: l.RootFolderID, ServerPath: l.ServerPath, ItemCount: l.ItemCount}
		_ = json.Unmarshal([]byte(l.LocationsJson), &lv.Locations)
		if lv.Locations == nil {
			lv.Locations = []string{}
		}
		if l.RootFolderID != nil {
			lv.RootFolderPath = roots[*l.RootFolderID].Path
			lv.Warning = s.mappingWarning(l.Kind, lv.Locations, roots[*l.RootFolderID], roots)
		}
		v.Libraries = append(v.Libraries, lv)
	}
	if links, err := s.DB.Q.ListServerLinks(ctx, m.ID); err == nil {
		v.LinkedUsers = len(links)
	}
	return v, nil
}

func (s *Service) rootPaths(ctx context.Context) (map[int64]dbgen.RootFolder, error) {
	rs, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]dbgen.RootFolder, len(rs))
	for _, r := range rs {
		out[r.ID] = r
	}
	return out, nil
}

// List returns every connection.
func (s *Service) List(ctx context.Context) ([]Server, error) {
	rows, err := s.DB.Q.ListMediaServers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list media servers: %w", err)
	}
	out := make([]Server, 0, len(rows))
	for _, m := range rows {
		v, err := s.view(ctx, m)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Get returns one connection.
func (s *Service) Get(ctx context.Context, id int64) (Server, error) {
	m, err := s.DB.Q.GetMediaServer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Server{}, library.ErrNotFound
	}
	if err != nil {
		return Server{}, err
	}
	return s.view(ctx, m)
}

func (s *Service) token(ctx context.Context, m dbgen.MediaServer) string {
	if m.TokenSecretRef == "" {
		return ""
	}
	t, _ := s.Secrets.Get(ctx, m.TokenSecretRef)
	return t
}

func (s *Service) deviceID(ctx context.Context) string { return s.identity(ctx).ClientID }

func (s *Service) jellyfin(ctx context.Context, m dbgen.MediaServer) *jellyfin.Client {
	return &jellyfin.Client{BaseURL: m.Url, Token: s.token(ctx, m), DeviceID: s.deviceID(ctx), Version: s.Version, HTTP: s.HTTP}
}

func (s *Service) plexServer(ctx context.Context, m dbgen.MediaServer) *plex.Server {
	return &plex.Server{BaseURL: m.Url, Token: s.token(ctx, m), ID: s.identity(ctx), HTTP: s.HTTP}
}

func (s *Service) tv(ctx context.Context) *plex.TV {
	t := *s.PlexTV
	t.ID = s.identity(ctx)
	return &t
}

func last4(t string) string {
	if len(t) <= 4 {
		return t
	}
	return t[len(t)-4:]
}

func cleanURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("bad")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// --- Jellyfin ---

// JellyfinInput connects a Jellyfin server with an API key, or with an
// administrator's username and password (the access token is kept).
type JellyfinInput struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	APIKey   string `json:"apiKey"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// ConnectJellyfin tests and saves a Jellyfin connection, then reads and
// maps its libraries.
func (s *Service) ConnectJellyfin(ctx context.Context, in JellyfinInput) (Server, error) {
	u, err := cleanURL(in.URL)
	if err != nil {
		return Server{}, &library.Problem{Status: 422, Title: "Check the address", Detail: "Enter the Jellyfin address, like http://192.0.2.10:8096.",
			Fix: "Copy it from Jellyfin's Dashboard · Networking.", Field: "url"}
	}
	c := &jellyfin.Client{BaseURL: u, Token: strings.TrimSpace(in.APIKey), DeviceID: s.deviceID(ctx), Version: s.Version, HTTP: s.HTTP}
	auth := "apikey"
	if c.Token == "" {
		if in.Username == "" || in.Password == "" {
			return Server{}, &library.Problem{Status: 422, Title: "Add an API key", Detail: "Jellyfin needs an API key, or an administrator's username and password.",
				Fix: "Create a key in Jellyfin under Dashboard · API Keys.", Field: "apiKey"}
		}
		res, err := c.Authenticate(ctx, in.Username, in.Password)
		if err != nil {
			return Server{}, s.jellyfinProblem(err, u)
		}
		if !res.User.Policy.IsAdministrator {
			return Server{}, s.problem(422, "Not an administrator", "That Jellyfin account isn't an administrator, so it can't list libraries or refresh them.",
				"Sign in with an administrator, or use an API key.")
		}
		c.Token, auth = res.AccessToken, "user"
	}
	start := time.Now()
	info, err := c.Info(ctx)
	if err != nil {
		return Server{}, s.jellyfinProblem(err, u)
	}
	if _, err := c.Libraries(ctx); err != nil {
		return Server{}, s.jellyfinProblem(err, u)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = info.ServerName
	}
	if existing, err := s.DB.Q.GetMediaServerByMachine(ctx, dbgen.GetMediaServerByMachineParams{Kind: Jellyfin, MachineID: info.ID}); err == nil {
		return Server{}, s.problem(409, "Already connected", fmt.Sprintf("%s is already connected as “%s”.", info.ServerName, existing.Name),
			"Edit that connection instead.")
	}
	ref := "mediaserver:" + randomRef()
	now := s.Clock.Now().UnixMilli()
	var row dbgen.MediaServer
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if err := s.Secrets.PutTx(ctx, q, ref, c.Token); err != nil {
			return err
		}
		var err error
		row, err = q.CreateMediaServer(ctx, dbgen.CreateMediaServerParams{Kind: Jellyfin, Name: name, Url: u, MachineID: info.ID,
			Version: info.Version, Auth: auth, TokenSecretRef: ref, TokenLast4: last4(c.Token), Enabled: 1, RefreshOnImport: 1,
			SignIn: 1, WatchlistSync: 0, ConnectionsJson: "[]", Now: now})
		return err
	})
	if err != nil {
		return Server{}, fmt.Errorf("save jellyfin: %w", err)
	}
	_ = s.DB.Q.SetMediaServerCheck(ctx, dbgen.SetMediaServerCheckParams{Now: now, Ok: 1, LatencyMs: time.Since(start).Milliseconds(), Version: info.Version, ID: row.ID})
	s.Log.Info("jellyfin connected", "server_id", row.ID, "name", name, "url", u, "version", info.Version, "auth", auth)
	if err := s.SyncLibraries(ctx, row.ID); err != nil {
		s.Log.Warn("jellyfin libraries", "server_id", row.ID, "err", err)
	}
	s.changed(row.ID)
	return s.Get(ctx, row.ID)
}

func (s *Service) jellyfinProblem(err error, u string) error {
	switch {
	case errors.Is(err, jellyfin.ErrUnauthorized):
		return s.problem(422, "Jellyfin said no", "Jellyfin refused that API key, username or password.",
			"Check the key under Dashboard · API Keys (or the password), then try again.")
	}
	var je *jellyfin.Error
	if errors.As(err, &je) {
		return s.problem(502, "Not Jellyfin", je.Msg, "Check the address: it's usually http://<server>:8096.")
	}
	return s.problem(502, "Can't reach Jellyfin", fmt.Sprintf("Nothing answered at %s.", u),
		"Check the address and that Jellyfin is running, then try again.")
}

func randomRef() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// --- Emby (stub) ---

// ConnectEmby is the stub: the Emby connector arrives later.
func (s *Service) ConnectEmby(ctx context.Context, rawURL, key string) (Server, error) {
	if _, err := cleanURL(rawURL); err != nil {
		return Server{}, &library.Problem{Status: 422, Title: "Check the address", Detail: "Enter the Emby address, like http://192.0.2.10:8096.",
			Fix: "Copy it from Emby's dashboard.", Field: "url"}
	}
	c := &emby.Client{BaseURL: rawURL, Token: key}
	if _, _, _, err := c.Info(ctx); err != nil {
		return Server{}, s.problem(501, "Emby isn't supported yet", "The Emby connector isn't built yet. The card and mapping are ready for it.",
			"Connect Jellyfin or Plex for now; Emby arrives with a later release.")
	}
	return Server{}, nil
}

// --- update, delete, test ---

// Patch changes a connection. Nil fields are left as they are.
type Patch struct {
	Name            *string `json:"name"`
	URL             *string `json:"url"`
	Token           *string `json:"token"`
	Enabled         *bool   `json:"enabled"`
	RefreshOnImport *bool   `json:"refreshOnImport"`
	SignIn          *bool   `json:"signIn"`
	WatchlistSync   *bool   `json:"watchlistSync"`
}

// Update applies a patch. A new address or token is tested first.
func (s *Service) Update(ctx context.Context, id int64, p Patch) (Server, error) {
	m, err := s.DB.Q.GetMediaServer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Server{}, library.ErrNotFound
	}
	if err != nil {
		return Server{}, err
	}
	params := dbgen.UpdateMediaServerParams{ID: m.ID, Name: m.Name, Url: m.Url, MachineID: m.MachineID, Version: m.Version,
		Auth: m.Auth, TokenSecretRef: m.TokenSecretRef, TokenLast4: m.TokenLast4, Enabled: m.Enabled,
		RefreshOnImport: m.RefreshOnImport, SignIn: m.SignIn, WatchlistSync: m.WatchlistSync,
		ConnectionsJson: m.ConnectionsJson, Now: s.Clock.Now().UnixMilli()}
	if p.Name != nil && strings.TrimSpace(*p.Name) != "" {
		params.Name = strings.TrimSpace(*p.Name)
	}
	newToken := ""
	if p.URL != nil || (p.Token != nil && *p.Token != "") {
		if p.URL != nil {
			u, err := cleanURL(*p.URL)
			if err != nil {
				return Server{}, &library.Problem{Status: 422, Title: "Check the address", Detail: "Enter the server address, like http://192.0.2.10:8096.", Fix: "", Field: "url"}
			}
			params.Url = u
		}
		test := m
		test.Url = params.Url
		tok := s.token(ctx, m)
		if p.Token != nil && *p.Token != "" {
			tok, newToken = strings.TrimSpace(*p.Token), strings.TrimSpace(*p.Token)
		}
		if err := s.probe(ctx, test, tok); err != nil {
			return Server{}, err
		}
	}
	if p.Enabled != nil {
		params.Enabled = b2i(*p.Enabled)
	}
	if p.RefreshOnImport != nil {
		params.RefreshOnImport = b2i(*p.RefreshOnImport)
	}
	if p.SignIn != nil {
		params.SignIn = b2i(*p.SignIn)
	}
	if p.WatchlistSync != nil {
		params.WatchlistSync = b2i(*p.WatchlistSync)
	}
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if newToken != "" {
			if params.TokenSecretRef == "" {
				params.TokenSecretRef = "mediaserver:" + randomRef()
			}
			if err := s.Secrets.PutTx(ctx, q, params.TokenSecretRef, newToken); err != nil {
				return err
			}
			params.TokenLast4 = last4(newToken)
		}
		return q.UpdateMediaServer(ctx, params)
	})
	if err != nil {
		return Server{}, fmt.Errorf("save media server: %w", err)
	}
	s.changed(id)
	return s.Get(ctx, id)
}

// probe checks that the server answers with token.
func (s *Service) probe(ctx context.Context, m dbgen.MediaServer, token string) error {
	switch m.Kind {
	case Jellyfin:
		c := &jellyfin.Client{BaseURL: m.Url, Token: token, DeviceID: s.deviceID(ctx), Version: s.Version, HTTP: s.HTTP}
		if _, err := c.Info(ctx); err != nil {
			return s.jellyfinProblem(err, m.Url)
		}
		if _, err := c.Libraries(ctx); err != nil {
			return s.jellyfinProblem(err, m.Url)
		}
	case Plex:
		c := &plex.Server{BaseURL: m.Url, Token: token, ID: s.identity(ctx), HTTP: s.HTTP}
		if _, err := c.Identity(ctx); err != nil {
			return s.plexProblem(err, m.Url)
		}
		if _, err := c.Sections(ctx); err != nil {
			return s.plexProblem(err, m.Url)
		}
	default:
		return s.problem(501, "Emby isn't supported yet", "The Emby connector isn't built yet.", "Connect Jellyfin or Plex for now.")
	}
	return nil
}

// Delete removes a connection, its mappings and linked accounts (the
// accounts on the server itself are not touched).
func (s *Service) Delete(ctx context.Context, id int64) error {
	m, err := s.DB.Q.GetMediaServer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return library.ErrNotFound
	}
	if err != nil {
		return err
	}
	links, _ := s.DB.Q.ListServerLinks(ctx, id)
	if err := s.DB.Q.DeleteMediaServer(ctx, id); err != nil {
		return fmt.Errorf("delete media server: %w", err)
	}
	if m.TokenSecretRef != "" {
		_ = s.Secrets.Delete(ctx, m.TokenSecretRef)
	}
	for _, l := range links {
		if l.TokenSecretRef != "" {
			_ = s.Secrets.Delete(ctx, l.TokenSecretRef)
		}
	}
	s.Log.Info("media server removed", "server_id", id, "name", m.Name)
	s.changed(id)
	return nil
}

// TestResult is a connection test.
type TestResult struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Libraries int    `json:"libraries"`
	Version   string `json:"version"`
	Message   string `json:"message"`
}

// Test checks a saved connection and refreshes its library list.
func (s *Service) Test(ctx context.Context, id int64) (TestResult, error) {
	m, err := s.DB.Q.GetMediaServer(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return TestResult{}, library.ErrNotFound
	}
	if err != nil {
		return TestResult{}, err
	}
	start := time.Now()
	perr := s.probe(ctx, m, s.token(ctx, m))
	res := TestResult{OK: perr == nil, LatencyMs: time.Since(start).Milliseconds()}
	now := s.Clock.Now().UnixMilli()
	msg := ""
	if perr != nil {
		var p *library.Problem
		if errors.As(perr, &p) {
			msg = p.Detail
		} else {
			msg = perr.Error()
		}
		res.Message = msg
	}
	if perr == nil {
		if err := s.SyncLibraries(ctx, id); err != nil {
			res.Message = "Reached, but the libraries couldn't be read: " + err.Error()
		}
		libs, _ := s.DB.Q.ListServerLibraries(ctx, id)
		res.Libraries = len(libs)
		m2, _ := s.DB.Q.GetMediaServer(ctx, id)
		res.Version = m2.Version
	}
	_ = s.DB.Q.SetMediaServerCheck(ctx, dbgen.SetMediaServerCheckParams{Now: now, Ok: b2i(perr == nil), LatencyMs: res.LatencyMs,
		Error: msg, Version: res.Version, ID: id})
	s.changed(id)
	return res, nil
}

func (s *Service) changed(id int64) {
	if s.Bus != nil {
		s.Bus.Publish(EventChanged, events.Admins, map[string]any{"id": id})
	}
}

// --- libraries and mapping ---

type rawLib struct {
	key, title, kind string
	locations        []string
	count            int
}

func (s *Service) fetchLibraries(ctx context.Context, m dbgen.MediaServer) ([]rawLib, string, error) {
	switch m.Kind {
	case Jellyfin:
		c := s.jellyfin(ctx, m)
		info, err := c.Info(ctx)
		if err != nil {
			return nil, "", err
		}
		libs, err := c.Libraries(ctx)
		if err != nil {
			return nil, "", err
		}
		out := make([]rawLib, 0, len(libs))
		for _, l := range libs {
			n, _ := c.Count(ctx, l)
			out = append(out, rawLib{key: or(l.ItemID, l.Name), title: l.Name, kind: libKind(l.CollectionType), locations: l.Locations, count: n})
		}
		return out, info.Version, nil
	case Plex:
		c := s.plexServer(ctx, m)
		id, err := c.Identity(ctx)
		if err != nil {
			return nil, "", err
		}
		secs, err := c.Sections(ctx)
		if err != nil {
			return nil, "", err
		}
		out := make([]rawLib, 0, len(secs))
		for _, sec := range secs {
			n, _ := c.Count(ctx, sec.Key)
			out = append(out, rawLib{key: sec.Key, title: sec.Title, kind: libKind(sec.Type), locations: sec.Paths(), count: n})
		}
		return out, id.Version, nil
	}
	return nil, "", emby.ErrNotBuilt
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// SyncLibraries reads the server's libraries, keeps existing mappings and
// maps new libraries to root folders by matching folders. Libraries the
// server no longer reports are dropped.
func (s *Service) SyncLibraries(ctx context.Context, id int64) error {
	return s.syncLibraries(ctx, id, true)
}

// syncLibraries is SyncLibraries; with prune false (the automatic re-read)
// it only adds and updates, so a server that answers with no libraries for
// a moment (starting up, a library being rescanned) never costs the owner
// a mapping. Test still prunes.
func (s *Service) syncLibraries(ctx context.Context, id int64, prune bool) error {
	m, err := s.DB.Q.GetMediaServer(ctx, id)
	if err != nil {
		return err
	}
	libs, _, err := s.fetchLibraries(ctx, m)
	if err != nil {
		return err
	}
	roots, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return err
	}
	existing, _ := s.DB.Q.ListServerLibraries(ctx, id)
	had := map[string]dbgen.MediaServerLibrary{}
	for _, l := range existing {
		had[l.LibraryKey] = l
	}
	keys := make([]string, 0, len(libs))
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		for _, l := range libs {
			keys = append(keys, l.key)
			locs, _ := json.Marshal(nonNil(l.locations))
			old, ok := had[l.key]
			rootID, serverPath := old.RootFolderID, old.ServerPath
			if !ok || rootID == nil {
				if r, sp, found := AutoMap(l.kind, l.locations, roots, s.HostPaths); found {
					rootID, serverPath = &r, sp
				}
			} else if !slices.Contains(l.locations, serverPath) {
				// The library's folder changed on the server: find the one
				// that matches the same root folder now, or every refresh went
				// to a folder the server no longer has (item 134, R10-8).
				for _, r := range roots {
					if r.ID != *rootID {
						continue
					}
					if _, sp, found := AutoMap("other", l.locations, []dbgen.RootFolder{r}, s.HostPaths); found {
						serverPath = sp
					}
				}
			}
			if err := q.PutServerLibrary(ctx, dbgen.PutServerLibraryParams{ServerID: id, LibraryKey: l.key, Title: l.title, Kind: l.kind,
				LocationsJson: string(locs), RootFolderID: rootID, ServerPath: serverPath, ItemCount: int64(l.count)}); err != nil {
				return err
			}
			if err := q.MapServerLibrary(ctx, dbgen.MapServerLibraryParams{RootFolderID: rootID, ServerPath: serverPath, ServerID: id, LibraryKey: l.key}); err != nil {
				return err
			}
		}
		if !prune {
			return nil
		}
		if len(keys) == 0 {
			keys = []string{"\x00none"}
		}
		return q.DeleteServerLibrariesExcept(ctx, dbgen.DeleteServerLibrariesExceptParams{ServerID: id, Keys: keys})
	})
	if err != nil {
		return fmt.Errorf("save libraries: %w", err)
	}
	return nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// AutoMap picks the root folder a library's folders correspond to: the
// same folder (after translating the server's name for the share through
// aliases), else the same last folder name, among root folders of the
// library's kind. It returns the root folder id and the library folder
// that matches it. A library whose folders match no root folder is left
// unmapped for the owner: it used to go to the only root folder of its
// kind whatever its folder was (field-notes item 21).
func AutoMap(kind string, locations []string, roots []dbgen.RootFolder, aliases []pathmatch.Alias) (int64, string, bool) {
	best, bestScore, bestLoc := int64(0), 0, ""
	for _, r := range roots {
		if kind != "other" && r.Kind != kind {
			continue
		}
		for _, loc := range locations {
			if score := folderScore(loc, r.Path, aliases); score > bestScore {
				best, bestScore, bestLoc = r.ID, score, loc
			}
		}
	}
	return best, bestLoc, bestScore > 0
}

// folderScore says how well a server's library folder matches a root
// folder: 3 when it is the root (or inside it) once translated, 2 when
// only the last folder names agree, 0 otherwise.
func folderScore(loc, root string, aliases []pathmatch.Alias) int {
	lp := normPath(loc)
	if t, ok := pathmatch.Translate(aliases, loc); ok {
		lp = t
	}
	rp := normPath(root)
	if _, ok := pathmatch.Within(lp, rp); ok {
		return 3
	}
	if b := baseName(lp); b != "" && strings.EqualFold(b, baseName(rp)) {
		return 2
	}
	return 0
}

var kindWord = map[string]string{"film": "films", "tv": "TV", "music": "music"}

// mappingWarning says when a library is mapped to a root folder its
// folders clearly don't belong to: they match another root folder, or the
// library holds another kind (a Movies library mapped to /media/TV).
func (s *Service) mappingWarning(kind string, locations []string, mapped dbgen.RootFolder, roots map[int64]dbgen.RootFolder) string {
	for _, loc := range locations {
		if folderScore(loc, mapped.Path, s.HostPaths) > 0 {
			return ""
		}
	}
	best, bestScore, bestLoc := dbgen.RootFolder{}, 0, ""
	for _, r := range roots {
		if r.ID == mapped.ID {
			continue
		}
		for _, loc := range locations {
			if sc := folderScore(loc, r.Path, s.HostPaths); sc > bestScore || (sc == bestScore && sc > 0 && r.Path < best.Path) {
				best, bestScore, bestLoc = r, sc, loc
			}
		}
	}
	if bestScore > 0 {
		return fmt.Sprintf("Its folder %s looks like %s, not %s. Check the mapping.", bestLoc, best.Path, mapped.Path)
	}
	if kw, ok := kindWord[kind]; ok && mapped.Kind != kind {
		return fmt.Sprintf("A %s library mapped to a %s folder (%s). Check the mapping.", kw, kindWord[mapped.Kind], mapped.Path)
	}
	return ""
}

func normPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func baseName(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// MapLibrary sets (or clears, with rootFolderID nil) a library's root
// folder. serverPath picks which of the library's folders matches it ("" =
// the best match).
func (s *Service) MapLibrary(ctx context.Context, id int64, key string, rootFolderID *int64, serverPath string) (Server, error) {
	libs, err := s.DB.Q.ListServerLibraries(ctx, id)
	if err != nil {
		return Server{}, err
	}
	var lib *dbgen.MediaServerLibrary
	for i := range libs {
		if libs[i].LibraryKey == key {
			lib = &libs[i]
		}
	}
	if lib == nil {
		return Server{}, library.ErrNotFound
	}
	var locs []string
	_ = json.Unmarshal([]byte(lib.LocationsJson), &locs)
	if rootFolderID != nil {
		roots, _ := s.DB.Q.ListRootFolders(ctx)
		var root *dbgen.RootFolder
		for i := range roots {
			if roots[i].ID == *rootFolderID {
				root = &roots[i]
			}
		}
		if root == nil {
			return Server{}, &library.Problem{Status: 422, Title: "Unknown root folder", Detail: "That root folder doesn't exist.", Fix: "Pick one from the list.", Field: "rootFolderId"}
		}
		if serverPath == "" {
			if _, sp, ok := AutoMap("other", locs, []dbgen.RootFolder{*root}, s.HostPaths); ok {
				serverPath = sp
			} else if len(locs) > 0 {
				serverPath = locs[0]
			}
		} else if !containsStr(locs, serverPath) {
			return Server{}, &library.Problem{Status: 422, Title: "Not one of the library's folders", Detail: "Pick one of the folders the server reported for this library.", Fix: "", Field: "serverPath"}
		}
	} else {
		serverPath = ""
	}
	if err := s.DB.Q.MapServerLibrary(ctx, dbgen.MapServerLibraryParams{RootFolderID: rootFolderID, ServerPath: serverPath, ServerID: id, LibraryKey: key}); err != nil {
		return Server{}, fmt.Errorf("map library: %w", err)
	}
	s.changed(id)
	return s.Get(ctx, id)
}

func containsStr(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// --- refresh after import ---

// Run refreshes the affected folder on every server after each import
// until ctx ends.
func (s *Service) Run(ctx context.Context) {
	// Queued: every import must reach the servers, however slow they are to
	// answer (v0.2.3, hardening E3).
	sub := s.Bus.SubscribeQueued(func(e events.Event) bool { return e.Type == "import.done" || e.Type == "upgrade.done" })
	defer sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-sub.C:
			if !ok {
				return
			}
			data, _ := e.Data.(map[string]any)
			var files []string
			if ps, ok := data["paths"].([]string); ok {
				files = ps
			} else if p, ok := data["path"].(string); ok && p != "" {
				files = []string{p}
			}
			title, _ := data["title"].(string)
			if len(files) > 0 {
				s.RefreshFiles(ctx, title, files)
			}
		}
	}
}

// Refreshed is one server's refresh after an import.
type Refreshed struct {
	ServerID int64  `json:"serverId"`
	Server   string `json:"server"`
	Library  string `json:"library"`
	Path     string `json:"path"`
	Error    string `json:"error,omitempty"`
}

// Target translates a file StayArrwhile imported into the folder a
// server should rescan: the library mapped to the file's root folder,
// with the root folder swapped for the library's own folder.
func Target(file string, rootPath, serverPath string) (string, bool) {
	f, r := normPath(file), normPath(rootPath)
	if r == "" || serverPath == "" {
		return "", false
	}
	if !strings.EqualFold(f, r) && !strings.HasPrefix(strings.ToLower(f), strings.ToLower(r)+"/") {
		return "", false
	}
	rel := strings.TrimPrefix(f[len(r):], "/")
	dir := path.Dir(rel)
	if dir == "." {
		dir = ""
	}
	sp := strings.TrimRight(serverPath, `/\`)
	if strings.Contains(sp, `\`) && !strings.Contains(sp, "/") {
		if dir == "" {
			return sp, true
		}
		return sp + `\` + strings.ReplaceAll(dir, "/", `\`), true
	}
	if dir == "" {
		return sp, true
	}
	return sp + "/" + dir, true
}

// libraryFolder is one of a library's folders on the server and the root
// folder it corresponds to here.
type libraryFolder struct{ root, server string }

// libraryFolders are the folders a library covers: the one it's mapped to
// first, then each of its other folders that matches another root folder
// of its kind (as the mapping itself does: the same folder, or the same
// folder name). A library with two folders (/data/films and
// /data/films-4k) was mapped to one root only, so imports into the other
// never refreshed the server (item 134, R10-7).
func (s *Service) libraryFolders(l dbgen.MediaServerLibrary, roots map[int64]dbgen.RootFolder) []libraryFolder {
	if l.RootFolderID == nil {
		return nil
	}
	out := []libraryFolder{{roots[*l.RootFolderID].Path, l.ServerPath}}
	var locs []string
	_ = json.Unmarshal([]byte(l.LocationsJson), &locs)
	var others []dbgen.RootFolder
	for _, r := range roots {
		if r.ID != *l.RootFolderID {
			others = append(others, r)
		}
	}
	for _, loc := range locs {
		if loc == l.ServerPath {
			continue
		}
		if id, sp, found := AutoMap(l.Kind, []string{loc}, others, s.HostPaths); found {
			out = append(out, libraryFolder{roots[id].Path, sp})
		}
	}
	return out
}

// RefreshFiles asks each server to rescan only the folders holding files.
func (s *Service) RefreshFiles(ctx context.Context, title string, files []string) []Refreshed {
	servers, err := s.DB.Q.ListMediaServers(ctx)
	if err != nil {
		s.Log.Warn("media servers for refresh", "err", err)
		return nil
	}
	roots, _ := s.rootPaths(ctx)
	var out []Refreshed
	for _, m := range servers {
		if m.Enabled == 0 || m.RefreshOnImport == 0 || m.Kind == Emby {
			continue
		}
		libs, err := s.DB.Q.ListServerLibraries(ctx, m.ID)
		if err != nil {
			continue
		}
		// Every library holding a file's folder is refreshed, the one mapped
		// to its root first: an extra folder (R10-7) took the refresh from
		// the library mapped there (item 158 Q-6). Plex scans per library,
		// so once per library and folder; Jellyfin scans a path, so once per
		// folder, named for the first library.
		type target struct{ key, title, folder string }
		var targets []target
		seen := map[string]bool{}
		add := func(l dbgen.MediaServerLibrary, dir string) {
			k := dir
			if m.Kind == Plex {
				k = l.LibraryKey + "\x00" + dir
			}
			if !seen[k] {
				seen[k] = true
				targets = append(targets, target{l.LibraryKey, l.Title, dir})
			}
		}
		for _, f := range files {
			for _, extra := range []bool{false, true} {
				for _, l := range libs {
					for i, fo := range s.libraryFolders(l, roots) {
						if (i > 0) != extra {
							continue
						}
						if dir, ok := Target(f, fo.root, fo.server); ok {
							add(l, dir)
							break
						}
					}
				}
			}
		}
		if len(targets) == 0 {
			continue
		}
		var errs []string
		for _, t := range targets {
			var err error
			switch m.Kind {
			case Jellyfin:
				err = s.jellyfin(ctx, m).Refresh(ctx, t.folder)
			case Plex:
				err = s.plexServer(ctx, m).Refresh(ctx, t.key, t.folder)
			}
			r := Refreshed{ServerID: m.ID, Server: m.Name, Library: t.title, Path: t.folder}
			if err != nil {
				r.Error = err.Error()
				errs = append(errs, err.Error())
				s.Log.Warn("media server refresh failed", "server_id", m.ID, "server", m.Name, "library", t.title, "err", err)
			} else {
				s.Log.Info("media server refreshed", "server_id", m.ID, "server", m.Name, "library", t.title, "folder", t.folder)
			}
			out = append(out, r)
		}
		note := title
		if len(errs) > 0 {
			note = "▲ " + title + " · " + errs[0]
		}
		_ = s.DB.Q.SetMediaServerRefresh(ctx, dbgen.SetMediaServerRefreshParams{Now: s.Clock.Now().UnixMilli(), Note: note, ID: m.ID})
	}
	if len(out) > 0 && s.Bus != nil {
		s.Bus.Publish(EventRefreshed, events.Admins, map[string]any{"title": title, "refreshed": out})
	}
	return out
}

// --- Play links ---

// PlayLink opens a title on a server.
type PlayLink struct {
	ServerID int64  `json:"serverId"`
	Kind     string `json:"kind"`
	Server   string `json:"server"`
	URL      string `json:"url"`
}

// Item describes a title for Play links: a library title, or (ID 0) one
// that isn't in the library, by its TMDB id (the title page's "● On Plex",
// item 105).
type Item struct {
	Kind   string // film | series
	ID     int64
	TMDbID int
	Title  string
	Year   int
}

// PlayLinks returns where a title can be played, looking it up on each
// server (cached for a day once found).
func (s *Service) PlayLinks(ctx context.Context, it Item) []PlayLink {
	servers, err := s.DB.Q.ListMediaServers(ctx)
	if err != nil {
		return []PlayLink{}
	}
	out := []PlayLink{}
	now := s.Clock.Now()
	// The cache key: the library title, or the TMDB id of one that isn't.
	ck, cid := it.Kind, it.ID
	if cid == 0 {
		ck, cid = "tmdb-"+it.Kind, int64(it.TMDbID)
	}
	for _, m := range servers {
		if m.Enabled == 0 || m.Kind == Emby {
			continue
		}
		ext := ""
		if c, err := s.DB.Q.GetServerItem(ctx, dbgen.GetServerItemParams{ServerID: m.ID, ItemKind: ck, ItemID: cid}); err == nil &&
			now.Sub(time.UnixMilli(c.CheckedAt)) < 24*time.Hour {
			ext = c.ExternalID
		} else {
			ext = s.find(ctx, m, it)
			if ext != "" {
				_ = s.DB.Q.PutServerItem(ctx, dbgen.PutServerItemParams{ServerID: m.ID, ItemKind: ck, ItemID: cid, ExternalID: ext, Now: now.UnixMilli()})
			}
		}
		if ext == "" {
			continue
		}
		link := PlayLink{ServerID: m.ID, Kind: m.Kind, Server: m.Name}
		switch m.Kind {
		case Jellyfin:
			link.URL = jellyfin.PlayURL(m.Url, m.MachineID, ext)
		case Plex:
			link.URL = plex.PlayURL(s.PlexWebURL, m.MachineID, ext)
		}
		out = append(out, link)
	}
	return out
}

func (s *Service) find(ctx context.Context, m dbgen.MediaServer, it Item) string {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	switch m.Kind {
	case Jellyfin:
		typ := "Movie"
		if it.Kind == "series" {
			typ = "Series"
		}
		item, ok, err := s.jellyfin(ctx, m).Find(ctx, typ, it.TMDbID, it.Title, it.Year)
		if err != nil || !ok {
			return ""
		}
		return item.ID
	case Plex:
		want, plexType := "film", 1
		if it.Kind == "series" {
			want, plexType = "tv", 2
		}
		libs, _ := s.DB.Q.ListServerLibraries(ctx, m.ID)
		c := s.plexServer(ctx, m)
		for _, l := range libs {
			if l.Kind != want {
				continue
			}
			if key, ok, err := c.Find(ctx, l.LibraryKey, plexType, it.TMDbID, it.Title, it.Year); err == nil && ok {
				return key
			}
		}
	}
	return ""
}

// --- Plex PIN sign-in ---

// Pin purposes.
const (
	PurposeConnect = "connect" // the owner connects a Plex server
	PurposeSignIn  = "signin"  // someone signs in with Plex
	PurposeLink    = "link"    // a signed-in user links their Plex account
)

// PinFlow is one plex.tv PIN sign-in in progress. The account token stays
// on the server; the browser only holds the flow's random id.
type PinFlow struct {
	ID        string          `json:"id"`
	Purpose   string          `json:"purpose"`
	Code      string          `json:"code"`
	AuthURL   string          `json:"authUrl"`
	ExpiresAt int64           `json:"expiresAt"`
	Done      bool            `json:"done"`
	Account   string          `json:"account"`
	Servers   []PlexServerOpt `json:"servers"`

	pinID   int64
	userID  int64
	token   string
	acct    plex.Account
	res     []plex.Resource
	created time.Time
	checked time.Time
}

// PlexServerOpt is a server the account can connect, with its connections
// local first.
type PlexServerOpt struct {
	MachineID   string            `json:"machineId"`
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Owned       bool              `json:"owned"`
	Connected   bool              `json:"connected"`
	Connections []plex.Connection `json:"connections"`
}

const flowTTL = 30 * time.Minute

// StartPin begins a plex.tv PIN sign-in for purpose. userID is the
// signed-in user for "connect" and "link" (0 for "signin").
func (s *Service) StartPin(ctx context.Context, purpose string, userID int64) (PinFlow, error) {
	if s.PlexTV == nil {
		return PinFlow{}, s.problem(503, "Plex sign-in is off", "plex.tv isn't configured.", "")
	}
	tv := s.tv(ctx)
	pin, err := tv.CreatePin(ctx)
	if err != nil {
		return PinFlow{}, s.problem(502, "Can't reach plex.tv", "plex.tv didn't start a sign-in: "+err.Error(),
			"Check this machine can reach plex.tv, then try again.")
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	now := s.Clock.Now()
	f := &PinFlow{ID: hex.EncodeToString(b), Purpose: purpose, Code: pin.Code, AuthURL: tv.AuthLink(pin),
		ExpiresAt: now.Add(flowTTL).UnixMilli(), pinID: pin.ID, userID: userID, created: now, Servers: []PlexServerOpt{}}
	s.mu.Lock()
	if s.flows == nil {
		s.flows = map[string]*PinFlow{}
	}
	for k, v := range s.flows {
		if now.Sub(v.created) > flowTTL {
			delete(s.flows, k)
		}
	}
	s.flows[f.ID] = f
	s.mu.Unlock()
	return f.public(), nil
}

func (f *PinFlow) public() PinFlow {
	c := *f
	c.token, c.res = "", nil
	return c
}

// ErrFlowGone means the flow expired or never existed.
var ErrFlowGone = errors.New("that plex.tv sign-in has expired")

// flow returns the flow for id. Callers that only read a finished flow
// may use it without the lock: a done flow is never changed again.
func (s *Service) flow(id string, purpose string, userID int64) (*PinFlow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.flows[id]
	if !ok || s.Clock.Now().Sub(f.created) > flowTTL || f.Purpose != purpose || (purpose != PurposeSignIn && f.userID != userID) {
		return nil, s.problem(410, "Sign-in expired", "That plex.tv sign-in has expired.", "Start again.")
	}
	return f, nil
}

// finished reports whether the flow is done (under the lock).
func (s *Service) finished(f *PinFlow) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return f.Done
}

func (s *Service) dropFlow(id string) {
	s.mu.Lock()
	delete(s.flows, id)
	s.mu.Unlock()
}

// CheckPin asks plex.tv whether the person approved the PIN yet. Once
// they have, it reads the account (and, for "connect", its servers).
func (s *Service) CheckPin(ctx context.Context, id, purpose string, userID int64) (PinFlow, error) {
	f, err := s.flow(id, purpose, userID)
	if err != nil {
		return PinFlow{}, err
	}
	now := s.Clock.Now()
	s.mu.Lock()
	if f.Done || now.Sub(f.checked) < 900*time.Millisecond {
		out := f.public()
		s.mu.Unlock()
		return out, nil
	}
	f.checked = now
	pinID, code := f.pinID, f.Code
	s.mu.Unlock()
	tv := s.tv(ctx)
	tok, err := tv.CheckPin(ctx, pinID, code)
	if err != nil {
		var pe *plex.Error
		if errors.As(err, &pe) && pe.Status == 404 {
			s.dropFlow(id)
			return PinFlow{}, s.problem(410, "Sign-in expired", "plex.tv says that sign-in code has expired.", "Start again.")
		}
		return PinFlow{}, s.problem(502, "Can't reach plex.tv", err.Error(), "Try again in a moment.")
	}
	if tok == "" {
		s.mu.Lock()
		out := f.public()
		s.mu.Unlock()
		return out, nil
	}
	acct, err := tv.Account(ctx, tok)
	if err != nil {
		return PinFlow{}, s.problem(502, "plex.tv didn't answer", "Signed in, but plex.tv didn't say who you are: "+err.Error(), "Try again.")
	}
	res, err := tv.Servers(ctx, tok)
	if err != nil {
		return PinFlow{}, s.problem(502, "plex.tv didn't answer", "Signed in, but plex.tv didn't list your servers: "+err.Error(), "Try again.")
	}
	s.mu.Lock()
	f.token, f.acct, f.res, f.Done, f.Account = tok, acct, res, true, acct.Name()
	f.Servers = []PlexServerOpt{}
	for _, r := range res {
		opt := PlexServerOpt{MachineID: r.ClientIdentifier, Name: r.Name, Version: r.ProductVersion, Owned: r.Owned, Connections: r.Connections}
		if opt.Connections == nil {
			opt.Connections = []plex.Connection{}
		}
		if _, err := s.DB.Q.GetMediaServerByMachine(ctx, dbgen.GetMediaServerByMachineParams{Kind: Plex, MachineID: r.ClientIdentifier}); err == nil {
			opt.Connected = true
		}
		f.Servers = append(f.Servers, opt)
	}
	out := f.public()
	s.mu.Unlock()
	s.Log.Info("plex.tv sign-in approved", "purpose", purpose, "plex_user_id", acct.ID, "servers", len(res))
	return out, nil
}

// ConnectPlex saves the server the owner picked from a finished
// "connect" flow. connectionURI "" tries the connections in order (local
// first) and keeps the first that answers. The owner's plex.tv account is
// linked to userID for the watchlist.
func (s *Service) ConnectPlex(ctx context.Context, flowID string, userID int64, machineID, connectionURI string) (Server, error) {
	f, err := s.flow(flowID, PurposeConnect, userID)
	if err != nil {
		return Server{}, err
	}
	if !s.finished(f) {
		return Server{}, s.problem(409, "Not signed in yet", "Finish signing in on plex.tv first.", "Approve StayArrwhile in the plex.tv window.")
	}
	var res *plex.Resource
	for i := range f.res {
		if f.res[i].ClientIdentifier == machineID {
			res = &f.res[i]
		}
	}
	if res == nil {
		return Server{}, s.problem(422, "Unknown server", "Your plex.tv account doesn't list that server.", "Pick one of the servers shown.")
	}
	if _, err := s.DB.Q.GetMediaServerByMachine(ctx, dbgen.GetMediaServerByMachineParams{Kind: Plex, MachineID: machineID}); err == nil {
		return Server{}, s.problem(409, "Already connected", res.Name+" is already connected.", "Edit that connection instead.")
	}
	token := res.AccessToken
	if token == "" {
		token = f.token
	}
	conns := res.Connections
	if connectionURI != "" {
		var picked []plex.Connection
		for _, c := range conns {
			if c.URI == connectionURI {
				picked = append(picked, c)
			}
		}
		if len(picked) == 0 {
			return Server{}, s.problem(422, "Unknown connection", "That address isn't one plex.tv offered for this server.", "Pick one from the list.")
		}
		conns = picked
	}
	var chosen string
	var ident plex.ServerIdentity
	var latency int64
	var lastErr error
	for _, c := range conns {
		if c.Relay && connectionURI == "" {
			continue
		}
		srv := &plex.Server{BaseURL: c.URI, Token: token, ID: s.identity(ctx), HTTP: s.HTTP}
		start := time.Now()
		id, err := srv.Identity(ctx)
		if err == nil && id.MachineID == machineID {
			chosen, ident, latency = c.URI, id, time.Since(start).Milliseconds()
			break
		}
		if err == nil {
			err = errors.New("a different server answered")
		}
		lastErr = err
	}
	if chosen == "" {
		detail := "None of the server's addresses answered from here."
		if lastErr != nil {
			detail += " Last error: " + lastErr.Error()
		}
		return Server{}, s.problem(502, "Can't reach the Plex server", detail, "Check the server is running and on this network, or pick another address.")
	}
	connsJSON, _ := json.Marshal(res.Connections)
	ref := "mediaserver:" + randomRef()
	now := s.Clock.Now().UnixMilli()
	var row dbgen.MediaServer
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		if err := s.Secrets.PutTx(ctx, q, ref, token); err != nil {
			return err
		}
		var err error
		row, err = q.CreateMediaServer(ctx, dbgen.CreateMediaServerParams{Kind: Plex, Name: res.Name, Url: chosen, MachineID: machineID,
			Version: ident.Version, Auth: "plextv", TokenSecretRef: ref, TokenLast4: last4(token), Enabled: 1, RefreshOnImport: 1,
			SignIn: 1, WatchlistSync: 1, ConnectionsJson: string(connsJSON), Now: now})
		if err != nil {
			return err
		}
		return s.linkTx(ctx, q, userID, row.ID, f.acct, f.token)
	})
	if err != nil {
		return Server{}, fmt.Errorf("save plex: %w", err)
	}
	_ = s.DB.Q.SetMediaServerCheck(ctx, dbgen.SetMediaServerCheckParams{Now: now, Ok: 1, LatencyMs: latency, Version: ident.Version, ID: row.ID})
	s.dropFlow(flowID)
	s.Log.Info("plex connected", "server_id", row.ID, "name", res.Name, "url", chosen, "version", ident.Version)
	if err := s.SyncLibraries(ctx, row.ID); err != nil {
		s.Log.Warn("plex libraries", "server_id", row.ID, "err", err)
	}
	s.changed(row.ID)
	return s.Get(ctx, row.ID)
}

func (s *Service) linkTx(ctx context.Context, q *dbgen.Queries, userID, serverID int64, acct plex.Account, token string) error {
	ref := ""
	if token != "" {
		ref = fmt.Sprintf("userlink:%d:%d", userID, serverID)
		if err := s.Secrets.PutTx(ctx, q, ref, token); err != nil {
			return err
		}
	}
	return q.PutUserLink(ctx, dbgen.PutUserLinkParams{UserID: userID, ServerID: serverID, ExternalID: strconv.FormatInt(acct.ID, 10),
		DisplayName: acct.Name(), Email: acct.Email, TokenSecretRef: ref, WatchlistSync: 1, Now: s.Clock.Now().UnixMilli()})
}

// PlexAccess is a finished Plex sign-in: who it is and which connected
// server they may use.
type PlexAccess struct {
	ServerID int64
	Account  plex.Account
	Token    string
}

// FinishPlexSignIn checks a finished "signin" flow: the account must be
// able to use a connected Plex server that allows sign-in.
func (s *Service) FinishPlexSignIn(ctx context.Context, flowID string) (PlexAccess, error) {
	f, err := s.flow(flowID, PurposeSignIn, 0)
	if err != nil {
		return PlexAccess{}, err
	}
	if !s.finished(f) {
		return PlexAccess{}, s.problem(409, "Not signed in yet", "Finish signing in on plex.tv first.", "Approve StayArrwhile in the plex.tv window.")
	}
	defer s.dropFlow(flowID)
	servers, err := s.DB.Q.ListMediaServers(ctx)
	if err != nil {
		return PlexAccess{}, err
	}
	for _, m := range servers {
		if m.Kind != Plex || m.Enabled == 0 {
			continue
		}
		for _, r := range f.res {
			if r.ClientIdentifier == m.MachineID {
				if m.SignIn == 0 {
					// The owner may always sign in with the account that connected the server.
					if l, err := s.DB.Q.GetUserLinkByExternal(ctx, dbgen.GetUserLinkByExternalParams{ServerID: m.ID, ExternalID: strconv.FormatInt(f.acct.ID, 10)}); err != nil || !s.isOwner(ctx, l.UserID) {
						continue
					}
				}
				return PlexAccess{ServerID: m.ID, Account: f.acct, Token: f.token}, nil
			}
		}
	}
	return PlexAccess{}, s.problem(403, "No access to this server", "That Plex account can't use the Plex server connected here.",
		"Ask the owner to share their Plex server with you, or sign in another way.")
}

func (s *Service) isOwner(ctx context.Context, userID int64) bool {
	u, err := s.DB.Q.GetUser(ctx, userID)
	return err == nil && u.Role == "owner"
}

// LinkPlex links the signed-in user's Plex account from a finished "link"
// flow (for the watchlist and Plex sign-in).
func (s *Service) LinkPlex(ctx context.Context, flowID string, userID int64) error {
	f, err := s.flow(flowID, PurposeLink, userID)
	if err != nil {
		return err
	}
	if !s.finished(f) {
		return s.problem(409, "Not signed in yet", "Finish signing in on plex.tv first.", "Approve StayArrwhile in the plex.tv window.")
	}
	defer s.dropFlow(flowID)
	servers, _ := s.DB.Q.ListMediaServers(ctx)
	for _, m := range servers {
		if m.Kind != Plex {
			continue
		}
		for _, r := range f.res {
			if r.ClientIdentifier != m.MachineID {
				continue
			}
			if l, err := s.DB.Q.GetUserLinkByExternal(ctx, dbgen.GetUserLinkByExternalParams{ServerID: m.ID, ExternalID: strconv.FormatInt(f.acct.ID, 10)}); err == nil && l.UserID != userID {
				return s.problem(409, "Linked to someone else", "That Plex account is already linked to another StayArrwhile user.", "Unlink it there first.")
			}
			return s.DB.Tx(ctx, func(q *dbgen.Queries) error { return s.linkTx(ctx, q, userID, m.ID, f.acct, f.token) })
		}
	}
	return s.problem(403, "No access to this server", "That Plex account can't use the Plex server connected here.",
		"Ask the owner to share their Plex server with your account.")
}

// SaveLink stores a link to a server account. signedIn records that the
// person just signed in with it (an admin linking an account doesn't).
func (s *Service) SaveLink(ctx context.Context, userID, serverID int64, externalID, name, email, token string, signedIn bool) error {
	return s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		ref := ""
		if token != "" {
			ref = fmt.Sprintf("userlink:%d:%d", userID, serverID)
			if err := s.Secrets.PutTx(ctx, q, ref, token); err != nil {
				return err
			}
		}
		return q.PutUserLink(ctx, dbgen.PutUserLinkParams{UserID: userID, ServerID: serverID, ExternalID: externalID, DisplayName: name,
			Email: email, TokenSecretRef: ref, WatchlistSync: 1, LastSignInAt: map[bool]int64{true: s.Clock.Now().UnixMilli()}[signedIn], Now: s.Clock.Now().UnixMilli()})
	})
}

// Unlink removes a user's link to a server (the server account is untouched).
func (s *Service) Unlink(ctx context.Context, userID, serverID int64) error {
	links, err := s.DB.Q.ListUserLinks(ctx, userID)
	if err != nil {
		return err
	}
	for _, l := range links {
		if l.ServerID == serverID && l.TokenSecretRef != "" {
			_ = s.Secrets.Delete(ctx, l.TokenSecretRef)
		}
	}
	return s.DB.Q.DeleteUserLink(ctx, dbgen.DeleteUserLinkParams{UserID: userID, ServerID: serverID})
}

// --- Jellyfin sign-in and messages ---

// JellyfinAccess is a successful Jellyfin sign-in.
type JellyfinAccess struct {
	ServerID int64
	UserID   string
	Name     string
	Admin    bool
}

// SignInJellyfin checks a household member's Jellyfin username and
// password against each connected Jellyfin server that allows sign-in.
// The session Jellyfin creates is ended straight away.
func (s *Service) SignInJellyfin(ctx context.Context, username, password string) (JellyfinAccess, error) {
	servers, err := s.DB.Q.ListMediaServers(ctx)
	if err != nil {
		return JellyfinAccess{}, err
	}
	tried := false
	var lastErr error
	for _, m := range servers {
		if m.Kind != Jellyfin || m.Enabled == 0 || m.SignIn == 0 {
			continue
		}
		tried = true
		c := s.jellyfin(ctx, m)
		res, err := c.Authenticate(ctx, username, password)
		if err != nil {
			lastErr = err
			continue
		}
		_ = c.Logout(ctx, res.AccessToken)
		if res.User.Policy.IsDisabled {
			return JellyfinAccess{}, ErrSignInRefused
		}
		return JellyfinAccess{ServerID: m.ID, UserID: res.User.ID, Name: res.User.Name, Admin: res.User.Policy.IsAdministrator}, nil
	}
	if !tried {
		return JellyfinAccess{}, ErrNoServer
	}
	if errors.Is(lastErr, jellyfin.ErrUnauthorized) {
		return JellyfinAccess{}, ErrSignInRefused
	}
	return JellyfinAccess{}, fmt.Errorf("jellyfin sign-in: %w", lastErr)
}

// Sign-in errors.
var (
	ErrSignInRefused = errors.New("the media server refused that username or password")
	ErrNoServer      = errors.New("no media server allows sign-in")
)

// ServerUser is an account on a connected server.
type ServerUser struct {
	ServerID   int64  `json:"serverId"`
	Server     string `json:"server"`
	ExternalID string `json:"externalId"`
	Name       string `json:"name"`
	Admin      bool   `json:"admin"`
	LinkedTo   int64  `json:"linkedTo"`
}

// ServerUsers lists the accounts on connected Jellyfin servers (for
// inviting household members).
func (s *Service) ServerUsers(ctx context.Context) ([]ServerUser, error) {
	servers, err := s.DB.Q.ListMediaServers(ctx)
	if err != nil {
		return nil, err
	}
	out := []ServerUser{}
	for _, m := range servers {
		if m.Kind != Jellyfin || m.Enabled == 0 {
			continue
		}
		us, err := s.jellyfin(ctx, m).Users(ctx)
		if err != nil {
			continue
		}
		for _, u := range us {
			su := ServerUser{ServerID: m.ID, Server: m.Name, ExternalID: u.ID, Name: u.Name, Admin: u.Policy.IsAdministrator}
			if l, err := s.DB.Q.GetUserLinkByExternal(ctx, dbgen.GetUserLinkByExternalParams{ServerID: m.ID, ExternalID: u.ID}); err == nil {
				su.LinkedTo = l.UserID
			}
			out = append(out, su)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// MessageUser shows a message in the user's open Jellyfin apps. It
// returns how many sessions received it (0 when none are open).
func (s *Service) MessageUser(ctx context.Context, userID int64, header, text string) (int, error) {
	links, err := s.DB.Q.ListUserLinks(ctx, userID)
	if err != nil {
		return 0, err
	}
	total := 0
	linked := false
	for _, l := range links {
		m, err := s.DB.Q.GetMediaServer(ctx, l.ServerID)
		if err != nil || m.Kind != Jellyfin || m.Enabled == 0 {
			continue
		}
		linked = true
		n, err := s.jellyfin(ctx, m).Message(ctx, l.ExternalID, header, text)
		if err != nil {
			return total, err
		}
		total += n
	}
	if !linked {
		return 0, ErrNotLinked
	}
	return total, nil
}

// ErrNotLinked means the user has no account on that kind of server.
var ErrNotLinked = errors.New("no linked account")

// HasLink reports whether the user is linked to a server of kind.
func (s *Service) HasLink(ctx context.Context, userID int64, kind string) bool {
	links, _ := s.DB.Q.ListUserLinks(ctx, userID)
	for _, l := range links {
		if m, err := s.DB.Q.GetMediaServer(ctx, l.ServerID); err == nil && m.Kind == kind {
			return true
		}
	}
	return false
}

// --- watchlist ---

// WatchlistLink is a linked Plex account whose watchlist is synced.
type WatchlistLink struct {
	UserID   int64
	ServerID int64
	Name     string
}

// WatchlistLinks lists the linked Plex accounts with sync on (on servers
// with watchlist sync on).
func (s *Service) WatchlistLinks(ctx context.Context) ([]WatchlistLink, error) {
	links, err := s.DB.Q.ListAllUserLinks(ctx)
	if err != nil {
		return nil, err
	}
	var out []WatchlistLink
	for _, l := range links {
		if l.WatchlistSync == 0 || l.TokenSecretRef == "" {
			continue
		}
		m, err := s.DB.Q.GetMediaServer(ctx, l.ServerID)
		if err != nil || m.Kind != Plex || m.Enabled == 0 || m.WatchlistSync == 0 {
			continue
		}
		out = append(out, WatchlistLink{UserID: l.UserID, ServerID: l.ServerID, Name: l.DisplayName})
	}
	return out, nil
}

// Watchlist reads a linked user's Plex watchlist.
func (s *Service) Watchlist(ctx context.Context, userID, serverID int64) ([]plex.WatchItem, error) {
	links, err := s.DB.Q.ListUserLinks(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		if l.ServerID != serverID || l.TokenSecretRef == "" {
			continue
		}
		tok, err := s.Secrets.Get(ctx, l.TokenSecretRef)
		if err != nil {
			return nil, fmt.Errorf("plex token: %w", err)
		}
		return s.tv(ctx).Watchlist(ctx, tok)
	}
	return nil, ErrNotLinked
}

// plexProblem turns a Plex error into plain words.
func (s *Service) plexProblem(err error, u string) error {
	if errors.Is(err, plex.ErrUnauthorized) {
		return s.problem(422, "Plex said no", "The Plex server refused StayArrwhile's token.", "Sign in with plex.tv again to get a fresh one.")
	}
	var pe *plex.Error
	if errors.As(err, &pe) {
		return s.problem(502, "Not a Plex server", pe.Msg, "Check the address: it's usually http://<server>:32400.")
	}
	return s.problem(502, "Can't reach Plex", fmt.Sprintf("Nothing answered at %s.", u), "Check the server is running, then try again.")
}

// Ping checks that an enabled server answers and records the result,
// without reading its libraries (System health, phase 9).
func (s *Service) Ping(ctx context.Context, id int64) {
	m, err := s.DB.Q.GetMediaServer(ctx, id)
	if err != nil {
		return
	}
	start := time.Now()
	perr := s.probe(ctx, m, s.token(ctx, m))
	if ctx.Err() != nil {
		return
	}
	msg := ""
	if perr != nil {
		var p *library.Problem
		if errors.As(perr, &p) {
			msg = p.Detail
		} else {
			msg = perr.Error()
		}
	}
	_ = s.DB.Q.SetMediaServerCheck(ctx, dbgen.SetMediaServerCheckParams{Now: s.Clock.Now().UnixMilli(), Ok: b2i(perr == nil),
		LatencyMs: time.Since(start).Milliseconds(), Error: msg, Version: m.Version, ID: id})
	if perr == nil {
		s.rereadLibraries(ctx, id)
	}
}

// rereadLibraries reads a reachable server's libraries again with each
// health check, so a library added on the server shows up (unmapped,
// unless its folder matches a root folder) without pressing Test
// (field-notes item 21). Mappings the owner made are kept, and nothing is
// removed: a library deleted on the server goes when Test is pressed.
func (s *Service) rereadLibraries(ctx context.Context, id int64) {
	before := s.librariesSignature(ctx, id)
	if err := s.syncLibraries(ctx, id, false); err != nil {
		if ctx.Err() == nil {
			s.Log.Warn("media server libraries", "server_id", id, "err", err)
		}
		return
	}
	if s.librariesSignature(ctx, id) != before {
		s.changed(id) // the Connections card and Health update
	}
}

// librariesSignature sums up a server's stored libraries, to tell whether a
// re-read changed anything (pointers compared by value, not address).
func (s *Service) librariesSignature(ctx context.Context, id int64) string {
	libs, _ := s.DB.Q.ListServerLibraries(ctx, id)
	var b strings.Builder
	for _, l := range libs {
		root := int64(0)
		if l.RootFolderID != nil {
			root = *l.RootFolderID
		}
		fmt.Fprintf(&b, "%s|%s|%s|%s|%d|%s|%d\n", l.LibraryKey, l.Title, l.Kind, l.LocationsJson, root, l.ServerPath, l.ItemCount)
	}
	return b.String()
}
