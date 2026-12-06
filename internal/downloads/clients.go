package downloads

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/qbittorrent"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/sabnzbd"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

// ClientConfig is a download client as the API shows it.
type ClientConfig struct {
	ID              int64  `json:"id"`
	Kind            string `json:"kind"` // qbittorrent | sabnzbd
	Name            string `json:"name"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	UseSSL          bool   `json:"useSsl"`
	URLBase         string `json:"urlBase"`
	Username        string `json:"username"`
	SecretLast4     string `json:"secretLast4"`
	Category        string `json:"category"`
	TVCategory      string `json:"tvCategory"`
	MusicCategory   string `json:"musicCategory"`
	Priority        int    `json:"priority"`
	Enabled         bool   `json:"enabled"`
	RemoveCompleted bool   `json:"removeCompleted"`
	Protocol        string `json:"protocol"`
}

// ClientInput creates or updates a client; Secret "" keeps the stored one.
type ClientInput struct {
	Kind            string `json:"kind"`
	Name            string `json:"name"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	UseSSL          bool   `json:"useSsl"`
	URLBase         string `json:"urlBase"`
	Username        string `json:"username"`
	Secret          string `json:"secret"`
	Category        string `json:"category"`
	TVCategory      string `json:"tvCategory"`
	MusicCategory   string `json:"musicCategory"`
	Priority        int    `json:"priority"`
	Enabled         bool   `json:"enabled"`
	RemoveCompleted bool   `json:"removeCompleted"`
}

// TestFailed is a connection test that failed when a client was saved. It
// is reported as its own problem, not as an error on one field (field notes
// item 8: the field was off screen).
type TestFailed struct{ Err error }

func (e *TestFailed) Error() string { return "the connection test failed: " + e.Err.Error() }

func (e *TestFailed) Unwrap() error { return e.Err }

// FieldError is a plain-words validation problem.
type FieldError struct{ Field, Message string }

func (e *FieldError) Error() string { return e.Field + ": " + e.Message }

// ClientState is how a client answered last.
type ClientState struct {
	OK    bool
	Error string
	At    time.Time
	// Warnings are settings of the client's that will cost downloads, in
	// words (item 113: a share limit that removes finished torrents).
	Warnings []string
}

// ClientStates returns each client's last answer, by client id.
func (s *Service) ClientStates() map[int64]ClientState {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[int64]ClientState, len(s.states))
	for k, v := range s.states {
		out[k] = v
	}
	return out
}

func protocolOf(kind string) string {
	if kind == "sabnzbd" {
		return "usenet"
	}
	return "torrent"
}

func baseURL(cfg dbgen.DownloadClient) string {
	scheme := "http"
	if cfg.UseSsl != 0 {
		scheme = "https"
	}
	b := strings.Trim(cfg.UrlBase, "/")
	u := fmt.Sprintf("%s://%s:%d", scheme, cfg.Host, cfg.Port)
	if b != "" {
		u += "/" + b
	}
	return u
}

func (s *Service) defaultClient(cfg dbgen.DownloadClient, secret string) client.Client {
	switch cfg.Kind {
	case "sabnzbd":
		return &sabnzbd.Client{BaseURL: baseURL(cfg), APIKey: secret, HTTP: s.ClientHTTP}
	default:
		return &qbittorrent.Client{BaseURL: baseURL(cfg), Username: cfg.Username, Password: secret, HTTP: s.ClientHTTP}
	}
}

func secretRef(id int64) string { return "client." + strconv.FormatInt(id, 10) + ".secret" }

func (s *Service) client(ctx context.Context, cfg dbgen.DownloadClient) client.Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.clients[cfg.ID]; ok {
		return c
	}
	secret, _ := s.Secrets.Get(ctx, cfg.SecretRef)
	c := s.NewClient(cfg, secret)
	s.clients[cfg.ID] = c
	return c
}

func (s *Service) forget(id int64) {
	s.mu.Lock()
	delete(s.clients, id)
	s.mu.Unlock()
}

func (s *Service) view(ctx context.Context, r dbgen.DownloadClient) ClientConfig {
	c := ClientConfig{
		ID: r.ID, Kind: r.Kind, Name: r.Name, Host: r.Host, Port: int(r.Port), UseSSL: r.UseSsl != 0, URLBase: r.UrlBase,
		Username: r.Username, Category: r.Category, TVCategory: tvCategory(r), MusicCategory: musicCategory(r), Priority: int(r.Priority), Enabled: r.Enabled != 0,
		RemoveCompleted: r.RemoveCompleted != 0, Protocol: protocolOf(r.Kind),
	}
	if sec, err := s.Secrets.Get(ctx, r.SecretRef); err == nil && len(sec) >= 4 {
		c.SecretLast4 = sec[len(sec)-4:]
	}
	return c
}

// Clients lists download clients.
func (s *Service) Clients(ctx context.Context) ([]ClientConfig, error) {
	rows, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return nil, fmt.Errorf("list download clients: %w", err)
	}
	out := make([]ClientConfig, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.view(ctx, r))
	}
	return out, nil
}

func validateClient(in *ClientInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Host = strings.TrimSpace(in.Host)
	in.Category = strings.TrimSpace(in.Category)
	if in.Kind != "qbittorrent" && in.Kind != "sabnzbd" {
		return &FieldError{"kind", "Pick qBittorrent or SABnzbd."}
	}
	if in.Name == "" || len(in.Name) > 60 {
		return &FieldError{"name", "Give the client a name of 1 to 60 characters."}
	}
	if in.Host == "" || strings.ContainsAny(in.Host, "/ ") {
		return &FieldError{"host", "Enter just the host name or address, e.g. 192.0.2.20."}
	}
	if in.Port < 1 || in.Port > 65535 {
		return &FieldError{"port", "Use a port between 1 and 65535."}
	}
	if in.Category == "" {
		in.Category = "stayarr-films"
	}
	if in.TVCategory = strings.TrimSpace(in.TVCategory); in.TVCategory == "" {
		in.TVCategory = "stayarr-tv"
	}
	if in.Priority < 1 || in.Priority > 50 {
		in.Priority = 1
	}
	return nil
}

// TestInput checks a configuration before it is saved.
func (s *Service) TestInput(ctx context.Context, in ClientInput, existingID int64) (string, []string, error) {
	if err := validateClient(&in); err != nil {
		return "", nil, err
	}
	secret := in.Secret
	if secret == "" && existingID != 0 {
		secret, _ = s.Secrets.Get(ctx, secretRef(existingID))
	}
	cfg := dbgen.DownloadClient{Kind: in.Kind, Host: in.Host, Port: int64(in.Port), UseSsl: b2i(in.UseSSL), UrlBase: in.URLBase, Username: in.Username}
	c := s.NewClient(cfg, secret)
	version, err := c.Test(ctx)
	if err != nil {
		return version, nil, err
	}
	if err := missingCategories(ctx, c, in.Category, in.TVCategory, in.MusicCategory); err != nil {
		return version, nil, err
	}
	return version, s.warnings(ctx, c), nil
}

// missingCategories refuses a SABnzbd that lacks a category StayArrwhile
// files grabs in (audit C1-1): checked by the test before saving and after.
func missingCategories(ctx context.Context, c client.Client, cats ...string) error {
	sab, ok := c.(interface {
		MissingCategories(ctx context.Context, cats []string) ([]string, error)
	})
	if !ok {
		return nil
	}
	if missing, err := sab.MissingCategories(ctx, cats); err == nil && len(missing) > 0 {
		return errors.New(sabnzbd.CategoryProblem(missing))
	}
	return nil
}

// CreateClient adds a download client after a successful test.
func (s *Service) CreateClient(ctx context.Context, in ClientInput) (ClientConfig, error) {
	if _, _, err := s.TestInput(ctx, in, 0); err != nil {
		var fe *FieldError
		if errors.As(err, &fe) {
			return ClientConfig{}, err
		}
		return ClientConfig{}, &TestFailed{Err: err}
	}
	_ = validateClient(&in)
	tx, err := s.DB.SQL.BeginTx(ctx, nil)
	if err != nil {
		return ClientConfig{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.DB.Q.WithTx(tx)
	r, err := q.CreateDownloadClient(ctx, dbgen.CreateDownloadClientParams{
		Kind: in.Kind, Name: in.Name, Host: in.Host, Port: int64(in.Port), UseSsl: b2i(in.UseSSL), UrlBase: in.URLBase,
		Username: in.Username, Category: in.Category, TvCategory: in.TVCategory, Priority: int64(in.Priority), Enabled: b2i(in.Enabled),
		RemoveCompleted: b2i(in.RemoveCompleted), Now: s.Clock.Now().UnixMilli(),
	})
	if err == nil && strings.TrimSpace(in.MusicCategory) != "" {
		err = q.SetClientMusicCategory(ctx, dbgen.SetClientMusicCategoryParams{ID: r.ID, MusicCategory: strings.TrimSpace(in.MusicCategory)})
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ClientConfig{}, &FieldError{"name", "A client with this name already exists."}
		}
		return ClientConfig{}, fmt.Errorf("create client: %w", err)
	}
	ref := secretRef(r.ID)
	if err := s.Secrets.PutTx(ctx, q, ref, in.Secret); err != nil {
		return ClientConfig{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE download_clients SET secret_ref = ? WHERE id = ?", ref, r.ID); err != nil {
		return ClientConfig{}, err
	}
	if err := tx.Commit(); err != nil {
		return ClientConfig{}, err
	}
	r.SecretRef = ref
	s.Log.Info("download client added", "client_id", r.ID, "name", r.Name, "kind", r.Kind)
	return s.view(ctx, r), nil
}

// UpdateClient changes a client.
func (s *Service) UpdateClient(ctx context.Context, id int64, in ClientInput) (ClientConfig, error) {
	r, err := s.DB.Q.GetDownloadClient(ctx, id)
	if err != nil {
		return ClientConfig{}, err
	}
	in.Kind = r.Kind
	if err := validateClient(&in); err != nil {
		return ClientConfig{}, err
	}
	if in.Secret != "" {
		if err := s.Secrets.Put(ctx, secretRef(id), in.Secret); err != nil {
			return ClientConfig{}, err
		}
	}
	if err := s.DB.Q.UpdateDownloadClient(ctx, dbgen.UpdateDownloadClientParams{
		ID: id, Name: in.Name, Host: in.Host, Port: int64(in.Port), UseSsl: b2i(in.UseSSL), UrlBase: in.URLBase,
		Username: in.Username, SecretRef: secretRef(id), Category: in.Category, TvCategory: in.TVCategory, Priority: int64(in.Priority),
		Enabled: b2i(in.Enabled), RemoveCompleted: b2i(in.RemoveCompleted),
	}); err != nil {
		return ClientConfig{}, fmt.Errorf("update client: %w", err)
	}
	if mc := strings.TrimSpace(in.MusicCategory); mc != "" {
		if err := s.DB.Q.SetClientMusicCategory(ctx, dbgen.SetClientMusicCategoryParams{ID: id, MusicCategory: mc}); err != nil {
			return ClientConfig{}, fmt.Errorf("update client: %w", err)
		}
	}
	s.forget(id)
	r, err = s.DB.Q.GetDownloadClient(ctx, id)
	if err != nil {
		return ClientConfig{}, err
	}
	return s.view(ctx, r), nil
}

// DeleteClient removes a client (its queue rows go with it).
func (s *Service) DeleteClient(ctx context.Context, id int64) error {
	s.forget(id)
	if err := s.DB.Q.DeleteDownloadClient(ctx, id); err != nil {
		return err
	}
	return s.Secrets.Delete(ctx, secretRef(id))
}

// TestClient tests a saved client.
func (s *Service) TestClient(ctx context.Context, id int64) (string, []string, error) {
	r, err := s.DB.Q.GetDownloadClient(ctx, id)
	if err != nil {
		return "", nil, err
	}
	s.forget(id)
	c := s.client(ctx, r)
	version, err := c.Test(ctx)
	if err != nil {
		return version, nil, err
	}
	// SABnzbd must have the categories StayArrwhile files grabs in (audit
	// C1-1).
	if err := missingCategories(ctx, c, r.Category, r.TvCategory, r.MusicCategory); err != nil {
		return version, nil, err
	}
	return version, s.warnings(ctx, c), nil
}

func (s *Service) publishClientStatus(cfg dbgen.DownloadClient, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	s.mu.Lock()
	if s.states == nil {
		s.states = map[int64]ClientState{}
	}
	s.states[cfg.ID] = ClientState{OK: err == nil, Error: msg, At: s.Clock.Now()}
	s.mu.Unlock()
	s.Bus.Publish(EventClient, events.Admins, map[string]any{"id": cfg.ID, "name": cfg.Name, "ok": err == nil, "error": msg})
}

// ProbeClients asks every enabled client whether it answers (System
// health, phase 9); the answers land in ClientStates.
func (s *Service) ProbeClients(ctx context.Context) {
	rows, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.Enabled == 0 || ctx.Err() != nil {
			continue
		}
		c := s.client(ctx, r)
		_, err := c.Test(ctx)
		s.publishClientStatus(r, err)
		if err == nil {
			w := s.warnings(ctx, c)
			s.mu.Lock()
			if st, ok := s.states[r.ID]; ok {
				st.Warnings = w
				s.states[r.ID] = st
			}
			s.mu.Unlock()
		}
	}
}

// warnings are a client's settings that will cost downloads, in words: a
// qBittorrent share limit that removes finished torrents, maybe before
// they are imported (item 113). The client test and System health say them.
func (s *Service) warnings(ctx context.Context, c client.Client) []string {
	if q, ok := c.(interface {
		ShareLimitRemoval(ctx context.Context) (string, error)
	}); ok {
		if w, err := q.ShareLimitRemoval(ctx); err == nil && w != "" {
			return []string{w}
		}
	}
	return nil
}
