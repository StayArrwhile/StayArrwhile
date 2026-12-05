// Package downloads manages download clients, sends grabbed releases to
// them, tracks the queue and hands finished downloads to the importer.
package downloads

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/qbittorrent"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/sabnzbd"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
)

// Events.
const (
	EventGrabbed   = "release.grabbed"
	EventProgress  = "download.progress"
	EventCompleted = "download.completed"
	EventFailed    = "download.failed"
	EventClient    = "client.status"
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

// Service is the download manager.
type Service struct {
	DB      *db.DB
	Secrets *secrets.Store
	Clock   clock.Clock
	Bus     *events.Bus
	Log     *slog.Logger
	Jobs    *jobs.Queue
	// HTTP fetches .torrent/.nzb files from indexers (SSRF-guarded).
	HTTP *http.Client
	// ClientHTTP talks to download clients.
	ClientHTTP *http.Client
	// PollActive and PollIdle are the queue poll intervals.
	PollActive, PollIdle time.Duration
	// NewClient builds a client from its config (tests may replace it).
	NewClient func(cfg dbgen.DownloadClient, secret string) client.Client
	// FetchRelease downloads a release through the indexer that listed it
	// (its sign-in, FlareSolverr and grab limit); nil fetches directly.
	FetchRelease func(ctx context.Context, indexerID int64, link string) (data []byte, name, magnet string, err error)
	// AlbumArtist names the artist of an album download's history rows
	// (phase 8).
	AlbumArtist func(ctx context.Context, albumID int64) int64
	// HostPaths are the client machine's names for the folders StayArrwhile
	// sees (config.HostPaths), for mapping suggestions.
	HostPaths []pathmatch.Alias

	// v0.4.0, the autopilot (F8, F15). All optional.
	//
	// PrivateIndexer says whether an indexer is a private site, so a grab
	// from it is marked private ("never for private trackers").
	PrivateIndexer func(ctx context.Context, indexerID int64) bool
	// AfterPoll gets what each client said about each download in the
	// queue, after every poll: the stalled-rescue rules.
	AfterPoll func(ctx context.Context, seen []Seen)
	// AfterAdd runs once a client has taken a new download (the VPN guard
	// pauses it when the VPN is down).
	AfterAdd func(ctx context.Context, cfg dbgen.DownloadClient, id, title string)
	// Annotate adds what the autopilot is doing about a download to its
	// queue item: what the rescue rules wait for, a held-up import it is
	// retrying by itself.
	Annotate func(d dbgen.Download, q *QueueItem)

	mu      sync.Mutex
	clients map[int64]client.Client
	wake    chan struct{}
	speed   int64
	// states is each client's last poll or test (System health, phase 9).
	states map[int64]ClientState
	// imports is the copy progress of imports running now, by download id.
	imports map[int64]*importRun
	// cleanMu makes "Remove after import" take turns: the import job and
	// the poller both get to an imported download.
	cleanMu sync.Mutex
	// left is the last look at the download folders for leftovers (item
	// 124), made at leftAt (0: look again).
	leftMu sync.Mutex
	left   Leftovers
	leftAt int64
}

// ImportProgress is how far an import has got placing a download's files:
// a copy across filesystems can take minutes (field notes item 12).
type ImportProgress struct {
	Bytes    int64  `json:"bytes"`
	Total    int64  `json:"total"`
	SpeedBps int64  `json:"speedBps"`
	EtaS     int64  `json:"etaS"`
	Method   string `json:"method"` // copy | hardlink | move
	File     string `json:"file"`
	Files    int    `json:"files"`
	FileNo   int    `json:"fileNo"`
}

type importRun struct {
	p         ImportProgress
	started   time.Time
	published time.Time
}

// ReportImport records an import's progress and, at most once a second
// (and when it starts or ends), publishes the queue so Activity and the
// item's page update. done ends it.
func (s *Service) ReportImport(ctx context.Context, id int64, p ImportProgress, done bool) {
	now := s.Clock.Now()
	s.mu.Lock()
	if s.imports == nil {
		s.imports = map[int64]*importRun{}
	}
	run := s.imports[id]
	first := run == nil
	if first {
		run = &importRun{started: now}
		s.imports[id] = run
	}
	if el := now.Sub(run.started).Seconds(); el >= 1 && p.Bytes > 0 {
		p.SpeedBps = int64(float64(p.Bytes) / el)
		if p.SpeedBps > 0 && p.Total > p.Bytes {
			p.EtaS = (p.Total - p.Bytes) / p.SpeedBps
		}
	}
	run.p = p
	publish := first || done || now.Sub(run.published) >= time.Second
	if publish {
		run.published = now
	}
	if done {
		delete(s.imports, id)
	}
	s.mu.Unlock()
	if publish {
		s.publishQueue(ctx)
	}
}

func (s *Service) importProgress(id int64) (ImportProgress, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run, ok := s.imports[id]; ok {
		return run.p, true
	}
	return ImportProgress{}, false
}

func (s *Service) publishQueue(ctx context.Context) {
	q, err := s.Queue(ctx)
	if err == nil {
		s.Bus.Publish(EventProgress, events.Admins, ProgressEvent{Items: q, SpeedBps: s.Speed()})
	}
}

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

// New returns a service with default intervals.
func New(d *db.DB, s *secrets.Store, c clock.Clock, bus *events.Bus, log *slog.Logger, q *jobs.Queue) *Service {
	svc := &Service{
		DB: d, Secrets: s, Clock: c, Bus: bus, Log: log, Jobs: q,
		HTTP: httpx.NewClient(60*time.Second, true), ClientHTTP: httpx.NewClient(30*time.Second, true),
		PollActive: 5 * time.Second, PollIdle: 60 * time.Second,
		clients: map[int64]client.Client{}, wake: make(chan struct{}, 1),
	}
	svc.NewClient = svc.defaultClient
	return svc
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

// --- Grabbing ---

// ErrNoClient means no enabled client handles the protocol.
type ErrNoClient struct{ Protocol string }

func (e ErrNoClient) Error() string {
	if e.Protocol == "torrent" {
		return "no torrent client is set up; add qBittorrent under Settings · Connections"
	}
	return "no usenet client is set up; add SABnzbd under Settings · Connections"
}

func (s *Service) pickClient(ctx context.Context, protocol string) (dbgen.DownloadClient, error) {
	rows, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return dbgen.DownloadClient{}, err
	}
	for _, r := range rows {
		if r.Enabled != 0 && protocolOf(r.Kind) == protocol {
			return r, nil
		}
	}
	return dbgen.DownloadClient{}, ErrNoClient{protocol}
}

// HistoryTarget is one history row a download writes.
type HistoryTarget struct {
	Kind     string
	ID       int64
	SeriesID int64
	// ArtistID is set for album rows (phase 8); history.artist_id.
	ArtistID int64
}

// HistoryTargets lists the rows: one per episode for a series download
// (each naming the series), else the item itself.
func HistoryTargets(kind string, id int64, ids []int64) []HistoryTarget {
	if kind != "series" {
		return []HistoryTarget{{Kind: kind, ID: id}}
	}
	out := make([]HistoryTarget, 0, len(ids))
	for _, e := range ids {
		out = append(out, HistoryTarget{Kind: "episode", ID: e, SeriesID: id})
	}
	if len(out) == 0 {
		out = append(out, HistoryTarget{Kind: "series", ID: id, SeriesID: id})
	}
	return out
}

// Targets is HistoryTargets with album rows naming their artist.
func (s *Service) Targets(ctx context.Context, kind string, id int64, ids []int64) []HistoryTarget {
	out := HistoryTargets(kind, id, ids)
	if kind == "album" && s.AlbumArtist != nil {
		for i := range out {
			out[i].ArtistID = s.AlbumArtist(ctx, id)
		}
	}
	return out
}

// DownloadEpisodes reads a series download's episode ids.
func DownloadEpisodes(d dbgen.Download) []int64 {
	var ids []int64
	_ = json.Unmarshal([]byte(d.ItemIdsJson), &ids)
	return ids
}

// searchAgain queues a new automatic search for what a download was for.
func (s *Service) searchAgain(ctx context.Context, d dbgen.Download, trigger string) {
	if s.Jobs == nil {
		return
	}
	switch d.ItemKind {
	case "film":
		_, _, _ = s.Jobs.Enqueue(ctx, "film_search", map[string]any{"filmId": d.ItemID}, jobs.EnqueueOptions{Trigger: trigger})
	case "series":
		_, _, _ = s.Jobs.Enqueue(ctx, "episode_search", map[string]any{"seriesId": d.ItemID, "episodeIds": DownloadEpisodes(d)},
			jobs.EnqueueOptions{Trigger: trigger})
	case "album":
		_, _, _ = s.Jobs.Enqueue(ctx, "album_search", map[string]any{"albumId": d.ItemID}, jobs.EnqueueOptions{Trigger: trigger})
	}
}

// musicCategory is the client category for albums (rows from before
// phase 8 hold the column default).
func musicCategory(r dbgen.DownloadClient) string {
	if r.MusicCategory == "" {
		return "stayarr-music"
	}
	return r.MusicCategory
}

// CategoryFor is the client category a download of kind sits in.
func CategoryFor(r dbgen.DownloadClient, kind string) string {
	switch kind {
	case "series":
		return tvCategory(r)
	case "album":
		return musicCategory(r)
	}
	return r.Category
}

// tvCategory is the client category for series (rows from before phase 4
// or from the importer may hold "").
func tvCategory(r dbgen.DownloadClient) string {
	if r.TvCategory == "" {
		return "stayarr-tv"
	}
	return r.TvCategory
}

// GrabRequest is a release to send for an item. Series grabs use ItemKind
// "series", the series id and ItemIDs for the episodes the release covers.
type GrabRequest struct {
	ItemKind string
	ItemID   int64
	ItemIDs  []int64
	ItemName string
	Decision decision.Decision
	// Manual is true when a person chose the release.
	Manual bool
}

// GrabbedEvent is the payload of release.grabbed.
type GrabbedEvent struct {
	DownloadID int64  `json:"downloadId"`
	ItemKind   string `json:"itemKind"`
	ItemID     int64  `json:"itemId"`
	ItemName   string `json:"itemName"`
	Title      string `json:"title"`
	Quality    string `json:"quality"`
	Score      int    `json:"score"`
	Indexer    string `json:"indexer"`
	Client     string `json:"client"`
	Manual     bool   `json:"manual"`
}

// FetchError is a release its indexer didn't hand over (item 163): the
// indexer's doing, not the download client's.
type FetchError struct {
	Indexer string
	Err     error
}

func (e *FetchError) Error() string {
	return fmt.Sprintf("couldn't fetch the release from %s: %v", e.Indexer, e.Err)
}

func (e *FetchError) Unwrap() error { return e.Err }

// ErrAlreadyQueued means the client's download for this release is already
// recorded: something else grabbed the same release first.
var ErrAlreadyQueued = errors.New("this release is already in the queue")

// InClientError says, in plain words, that a release is already in the
// download client under a category StayArrwhile doesn't follow, and what
// to do about it (field notes item 59).
type InClientError struct {
	Client, Title string
	// Want is the category StayArrwhile follows for this kind.
	Want string
	In   *client.InClient
}

func (e *InClientError) Error() string {
	where := fmt.Sprintf("in the category %q", e.In.Category)
	if e.In.Category == "" {
		where = "with no category"
	}
	return fmt.Sprintf("%s is already in %s, %s: added earlier, by hand or by another app. StayArrwhile follows only its own category, %q. "+
		"Move it to %q in %s and it's imported as usual, or remove it from %s and search again",
		e.Title, e.Client, where, e.Want, e.Want, e.Client, e.Client)
}

func (e *InClientError) Unwrap() error { return e.In }

// Grab sends a release to the right client, records it and publishes
// release.grabbed.
func (s *Service) Grab(ctx context.Context, g GrabRequest) (dbgen.Download, error) {
	c := g.Decision.Candidate
	cfg, err := s.pickClient(ctx, string(c.Protocol))
	if err != nil {
		return dbgen.Download{}, err
	}
	add := client.Add{Title: c.Title, URL: c.DownloadURL, Category: CategoryFor(cfg, g.ItemKind)}
	// A magnet goes through the indexer that listed it too, which counts it
	// as a grab, against its limit (field notes item 132, R8-5).
	magnetLink := strings.HasPrefix(strings.ToLower(c.DownloadURL), "magnet:")
	if !magnetLink || (s.FetchRelease != nil && c.IndexerID > 0) {
		fetch := func() ([]byte, string, string, error) { return s.fetchRelease(ctx, c.DownloadURL) }
		if s.FetchRelease != nil && c.IndexerID > 0 {
			fetch = func() ([]byte, string, string, error) { return s.FetchRelease(ctx, int64(c.IndexerID), c.DownloadURL) }
		}
		data, name, magnet, err := fetch()
		if err != nil {
			return dbgen.Download{}, &FetchError{Indexer: c.Indexer, Err: err}
		}
		if magnet != "" {
			add.URL = magnet
		} else {
			add.Data, add.FileName = data, name
		}
	}
	if err := s.sameFailedTorrent(ctx, g, add); err != nil {
		return dbgen.Download{}, err
	}
	id, err := s.client(ctx, cfg).Add(ctx, add)
	var in *client.InClient
	switch {
	case errors.As(err, &in):
		// Field notes item 59: the client has it already, in a category
		// StayArrwhile doesn't follow. The client itself is fine, and
		// adding it again can never work, so it isn't retried.
		s.Log.Info("release already in the client under another category", "client", cfg.Name, "title", c.Title,
			"client_category", in.Category, "category", add.Category)
		return dbgen.Download{}, jobs.Permanent(&InClientError{Client: cfg.Name, Title: c.Title, Want: add.Category, In: in})
	case errors.Is(err, client.ErrRefused):
		return dbgen.Download{}, jobs.Permanent(fmt.Errorf("%s didn't accept the release: %w", cfg.Name, err))
	case err != nil:
		s.publishClientStatus(cfg, err)
		return dbgen.Download{}, fmt.Errorf("%s didn't accept the release: %w", cfg.Name, err)
	}
	rel, _ := json.Marshal(g.Decision)
	itemIDs := g.ItemIDs
	if len(itemIDs) == 0 {
		itemIDs = []int64{g.ItemID}
	}
	ids, _ := json.Marshal(itemIDs)
	// A private tracker's torrent says so in its info dictionary; a magnet
	// can't, so its indexer's kind is asked too (F8 can leave those alone).
	// It goes in with the row: a poll or a look at the queue between the
	// insert and a later update would see an ordinary torrent.
	var private int64
	if c.Protocol == "torrent" && ((len(add.Data) > 0 && qbittorrent.IsPrivate(add.Data)) ||
		(s.PrivateIndexer != nil && c.IndexerID > 0 && s.PrivateIndexer(ctx, int64(c.IndexerID)))) {
		private = 1
	}
	params := dbgen.CreateDownloadParams{
		ClientID: cfg.ID, DownloadID: id, Protocol: string(c.Protocol), ItemKind: g.ItemKind, ItemID: g.ItemID,
		ItemIdsJson: string(ids), Title: c.Title, Indexer: c.Indexer, IndexerID: int64(c.IndexerID), ReleaseJson: string(rel),
		QualityID: int64(g.Decision.Quality.ID), CfScore: int64(g.Decision.Score), Size: c.Size, Now: s.Clock.Now().UnixMilli(),
		Private: private,
	}
	dl, again, err := s.record(ctx, params)
	if err != nil {
		return dbgen.Download{}, err
	}
	if s.AfterAdd != nil {
		s.AfterAdd(ctx, cfg, id, c.Title)
	}
	hist := map[string]any{
		"indexer": c.Indexer, "client": cfg.Name, "size": c.Size, "score": g.Decision.Score, "protocol": c.Protocol,
		"manual": g.Manual, "formats": g.Decision.Formats,
	}
	if again {
		hist["again"] = true
	}
	data, _ := json.Marshal(hist)
	for _, h := range s.Targets(ctx, g.ItemKind, g.ItemID, itemIDs) {
		if _, err := s.DB.Q.AddHistory(ctx, dbgen.AddHistoryParams{
			At: s.Clock.Now().UnixMilli(), ItemKind: h.Kind, ItemID: h.ID, SeriesID: h.SeriesID, ArtistID: h.ArtistID, Event: "grabbed", SourceTitle: c.Title,
			QualityID: int64(g.Decision.Quality.ID), DataJson: string(data), DownloadID: &dl.ID,
		}); err != nil {
			return dl, fmt.Errorf("write history: %w", err)
		}
		_ = s.DB.Q.ClearPendingForItem(ctx, dbgen.ClearPendingForItemParams{ItemKind: h.Kind, ItemID: h.ID})
	}
	s.Log.Info("release grabbed", "item_kind", g.ItemKind, "item_id", g.ItemID, "title", c.Title,
		"quality", g.Decision.Quality.Name, "score", g.Decision.Score, "indexer", c.Indexer, "client", cfg.Name, "manual", g.Manual, "again", again)
	s.Bus.Publish(EventGrabbed, events.Admins, GrabbedEvent{
		DownloadID: dl.ID, ItemKind: g.ItemKind, ItemID: g.ItemID, ItemName: g.ItemName, Title: c.Title,
		Quality: g.Decision.Quality.Name, Score: g.Decision.Score, Indexer: c.Indexer, Client: cfg.Name, Manual: g.Manual,
	})
	s.Wake()
	return dl, nil
}

// record writes a grab's download row. The client names a download by its
// torrent hash (or usenet id), and one row per client and id is kept. When
// the row already there is finished with (removed, failed or imported),
// its id is freed and this grab gets a row of its own: again is true, and
// History says "grabbed again" (field notes item 69: F8's rescue removes
// and grabs again). A row still in the queue is ErrAlreadyQueued.
func (s *Service) record(ctx context.Context, p dbgen.CreateDownloadParams) (dl dbgen.Download, again bool, err error) {
	dl, err = s.DB.Q.CreateDownload(ctx, p)
	if err == nil {
		return dl, false, nil
	}
	if !strings.Contains(err.Error(), "UNIQUE") {
		return dl, false, fmt.Errorf("record download: %w", err)
	}
	n, ferr := s.DB.Q.FreeDownloadHash(ctx, dbgen.FreeDownloadHashParams{ClientID: p.ClientID, DownloadID: p.DownloadID})
	if ferr != nil {
		return dl, false, fmt.Errorf("record download: %w", ferr)
	}
	if n == 0 {
		return dl, false, ErrAlreadyQueued
	}
	dl, err = s.DB.Q.CreateDownload(ctx, p)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			// Another grab of the same release got there in between.
			return dl, false, ErrAlreadyQueued
		}
		return dl, false, fmt.Errorf("record download: %w", err)
	}
	return dl, true, nil
}

// fetchRelease downloads a .torrent or .nzb. A redirect to a magnet link
// returns the magnet instead.
func (s *Service) fetchRelease(ctx context.Context, link string) (data []byte, name, magnet string, err error) {
	if link == "" {
		return nil, "", "", errors.New("the release has no download link")
	}
	hc := *s.HTTP
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return nil
	}
	tr := hc.Transport
	hc.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp, err := tr.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		if loc := resp.Header.Get("Location"); resp.StatusCode/100 == 3 && strings.HasPrefix(strings.ToLower(loc), "magnet:") {
			_ = resp.Body.Close()
			return nil, magnetRedirect(loc)
		}
		return resp, nil
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, "", "", err
	}
	resp, err := httpx.Do(&hc, nil, "", req)
	if err != nil {
		var mr magnetRedirect
		var ue *url.Error
		if errors.As(err, &ue) && errors.As(ue.Err, &mr) {
			return nil, "", string(mr), nil
		}
		if errors.As(err, &mr) {
			return nil, "", string(mr), nil
		}
		return nil, "", "", errors.New(redactQuery(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, "", "", err
	}
	name = path.Base(resp.Request.URL.Path)
	if cd := resp.Header.Get("Content-Disposition"); strings.Contains(cd, "filename=") {
		name = strings.Trim(strings.SplitN(cd, "filename=", 2)[1], `"; `)
	}
	return b, name, "", nil
}

type magnetRedirect string

func (m magnetRedirect) Error() string { return "redirected to a magnet link" }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// redactQuery hides query strings (they often carry API keys) in errors.
func redactQuery(s string) string {
	if i := strings.Index(s, "?"); i >= 0 {
		end := strings.IndexAny(s[i:], `" `)
		if end < 0 {
			return s[:i] + "?…"
		}
		return s[:i] + "?…" + s[i+end:]
	}
	return s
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

// --- Queue tracking ---

// Seen is one download in the queue as its client reported it in a poll:
// Found is false when the client no longer lists it.
type Seen struct {
	Client   dbgen.DownloadClient
	Download dbgen.Download
	Item     client.Item
	Found    bool
}

// Wake asks the poller to check the queue now.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run polls clients until ctx ends: every PollActive while anything is
// active, else every PollIdle.
func (s *Service) Run(ctx context.Context) {
	for {
		active, err := s.Poll(ctx)
		if err != nil && ctx.Err() == nil {
			s.Log.Warn("queue poll", "err", err)
		}
		wait := s.PollIdle
		if active > 0 {
			wait = s.PollActive
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.wake:
			t.Stop()
		case <-t.C:
		}
	}
}

// QueueItem is a download as Activity shows it.
type QueueItem struct {
	ID         int64   `json:"id"`
	ItemKind   string  `json:"itemKind"`
	ItemID     int64   `json:"itemId"`
	Label      string  `json:"label,omitempty"`
	EpisodeIDs []int64 `json:"episodeIds,omitempty"`
	Title      string  `json:"title"`
	Quality    string  `json:"quality"`
	Score      int64   `json:"score"`
	Indexer    string  `json:"indexer"`
	Client     string  `json:"client"`
	Protocol   string  `json:"protocol"`
	Status     string  `json:"status"`
	Progress   float64 `json:"progress"`
	Size       int64   `json:"size"`
	SizeLeft   int64   `json:"sizeLeft"`
	EtaS       int64   `json:"etaS"`
	SpeedBps   int64   `json:"speedBps"`
	Seeders    int64   `json:"seeders"`
	Error      string  `json:"error"`
	// Note says, in plain words, what the download is waiting for when that
	// isn't a problem (the client moving finished files, say).
	Note    string          `json:"note,omitempty"`
	Blocked json.RawMessage `json:"blocked,omitempty"`
	// Watch says what the autopilot is waiting for, in words ("No seeders
	// for 40 min: removed and searched again at 60 min", v0.4.0).
	Watch string `json:"watch,omitempty"`
	// Cleanup says what became of an imported download's files (item 124).
	Cleanup string `json:"cleanup,omitempty"`
	// Private: a private tracker's torrent (the stalled rescue can leave
	// those alone).
	Private bool `json:"private,omitempty"`
	// Heal is a held-up import the autopilot is retrying by itself (F13).
	Heal *Heal `json:"heal,omitempty"`
	// Import is the copy's progress while the importer places the files.
	Import *ImportProgress `json:"import,omitempty"`
	// Stalled: the client says the download is stuck (no peers sending,
	// missing files). The Overview's Arrivals board shows it as delayed.
	Stalled bool `json:"-"`
	// State is the harbour's word for it (harbour.go: waiting, inflight,
	// taxiing, delayed, landed, lost) and Reason the plain words behind
	// it, for owners and admins (v0.3.3: one shape everywhere).
	State      string `json:"state"`
	Reason     string `json:"reason,omitempty"`
	GrabbedAt  int64  `json:"grabbedAt"`
	UpdatedAt  int64  `json:"updatedAt"`
	FinishedAt int64  `json:"finishedAt"`
}

// Heal is a held-up import being retried by itself (F13): how many tries,
// the most it makes, when the next is and what was tried, in words.
type Heal struct {
	Tries    int      `json:"tries"`
	MaxTries int      `json:"maxTries"`
	NextAt   int64    `json:"nextAt"`
	Tried    []string `json:"tried"`
}

// ProgressEvent is the payload of download.progress.
type ProgressEvent struct {
	Items    []QueueItem `json:"items"`
	SpeedBps int64       `json:"speedBps"`
}

// Speed returns the last total throughput.
func (s *Service) Speed() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.speed
}

// Poll checks every client once and returns how many downloads are active.
func (s *Service) Poll(ctx context.Context) (int, error) {
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return 0, fmt.Errorf("list queue: %w", err)
	}
	// Imported downloads waiting for "Remove after import" (item 14).
	waiting, err := s.DB.Q.ListCleanupDownloads(ctx)
	if err != nil {
		return 0, fmt.Errorf("list downloads to clean up: %w", err)
	}
	if len(rows) == 0 {
		s.mu.Lock()
		s.speed = 0
		s.mu.Unlock()
		if len(waiting) == 0 {
			return 0, nil
		}
	}
	byClient := map[int64][]dbgen.Download{}
	for _, d := range rows {
		byClient[d.ClientID] = append(byClient[d.ClientID], d)
	}
	cleanByClient := map[int64][]dbgen.Download{}
	for _, d := range waiting {
		cleanByClient[d.ClientID] = append(cleanByClient[d.ClientID], d)
		if _, ok := byClient[d.ClientID]; !ok {
			byClient[d.ClientID] = nil
		}
	}
	var total int64
	changed := false
	var seen []Seen
	for cid, dls := range byClient {
		cfg, err := s.DB.Q.GetDownloadClient(ctx, cid)
		if err != nil {
			continue
		}
		// Films, series and albums sit in their own categories.
		cats := []string{cfg.Category}
		for _, d := range append(append([]dbgen.Download{}, dls...), cleanByClient[cid]...) {
			if c := CategoryFor(cfg, d.ItemKind); !slices.Contains(cats, c) {
				cats = append(cats, c)
			}
		}
		var items []client.Item
		for _, cat := range cats {
			var got []client.Item
			got, err = s.client(ctx, cfg).Items(ctx, cat)
			if err != nil {
				break
			}
			items = append(items, got...)
		}
		if err != nil {
			s.Log.Warn("download client unreachable", "client", cfg.Name, "err", err)
			s.publishClientStatus(cfg, err)
			continue
		}
		byID := map[string]client.Item{}
		for _, it := range items {
			byID[strings.ToLower(it.ID)] = it
		}
		// A download missing from its own category is looked for in every
		// category. If that request fails, the client hasn't said it is
		// gone: it is unknown this poll, never "dropped" or "disappeared"
		// (item 157 D-3: its folder was deleted while it still seeded).
		lookup := s.findElsewhere(ctx, cfg, byID, append(append([]dbgen.Download{}, dls...), cleanByClient[cid]...))
		if lookup != nil {
			s.Log.Warn("download client didn't list every category; downloads missing from their own wait for the next poll",
				"client", cfg.Name, "err", lookup)
		}
		for _, d := range dls {
			it, ok := byID[strings.ToLower(d.DownloadID)]
			if !ok && lookup != nil {
				continue
			}
			if s.track(ctx, cfg, d, it, ok) {
				changed = true
			}
			if ok && it.State == client.Downloading {
				total += it.SpeedBps
			}
			if ok && it.Private && d.Private == 0 {
				if err := s.DB.Q.SetDownloadPrivate(ctx, dbgen.SetDownloadPrivateParams{ID: d.ID, Private: 1}); err == nil {
					d.Private = 1
				}
			}
			seen = append(seen, Seen{Client: cfg, Download: d, Item: it, Found: ok})
		}
		for _, d := range cleanByClient[cid] {
			it, ok := byID[strings.ToLower(d.DownloadID)]
			if !ok && lookup != nil {
				continue
			}
			s.cleanUp(ctx, cfg, d, it, ok)
		}
	}
	s.mu.Lock()
	s.speed = total
	s.mu.Unlock()
	if s.AfterPoll != nil && len(seen) > 0 {
		s.AfterPoll(ctx, seen)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	q, err := s.Queue(ctx)
	if err == nil {
		s.Bus.Publish(EventProgress, events.Admins, ProgressEvent{Items: q, SpeedBps: total})
	}
	_ = changed
	return len(rows), nil
}

// blockedGrace is how long a blocked download the client no longer lists,
// with its files gone, waits for a person before it is failed.
const blockedGrace = 30 * time.Minute

// blockedAndGone fails a blocked download the client no longer lists and
// whose files are gone, once it has waited blockedGrace, and searches the
// title again: nothing could ever import it, and it held every release of
// its title (item 113: Pluribus S01E09 stayed "Download folder not found"
// for good). It reports whether it failed it.
func (s *Service) blockedAndGone(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download) bool {
	if s.Clock.Now().UnixMilli()-d.UpdatedAt < int64(blockedGrace/time.Millisecond) {
		return false
	}
	if d.OutputPath != "" && !filesGone(filepath.FromSlash(s.LocalPath(ctx, d.ClientID, d.OutputPath))) {
		return false // the files are there, or it can't be told: a person decides
	}
	s.failFrom(ctx, d, "blocked", cfg.Name+" no longer has this download and its files are gone.", false)
	return true
}

// filesGone says whether a download's files are gone from a place
// StayArrwhile sees (item 113): local isn't there, and its folder is, or
// the one above is. A one-file torrent is named by its file inside a folder
// of its own (qBittorrent's content_path), and removing it took that folder
// too, so only the category folder above is left; it stayed blocked for good
// (item 157 D-5). Neither there, or only a volume's root, is a folder
// StayArrwhile can't see at all (a client elsewhere, no remote path
// mapping), which may still hold the files: that can't be told.
func filesGone(local string) bool {
	if _, err := os.Stat(local); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	for p, up := filepath.Dir(local), 0; up < 2; p, up = filepath.Dir(p), up+1 {
		if filepath.Dir(p) == p {
			return false // a volume's root says nothing of the download's folders
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}

// findElsewhere looks up, by hash in every category, the downloads the
// client didn't list in their own category, and adds those it finds to
// byID. The category may have changed since the grab (in Settings, or in
// the client): a download in flight was read as gone, failed and searched
// again while it kept downloading in the old category (audit R2-5). It
// asks the client only when something is missing. An error means the
// client didn't answer: what is missing is unknown, not gone (item 157
// D-3).
func (s *Service) findElsewhere(ctx context.Context, cfg dbgen.DownloadClient, byID map[string]client.Item, dls []dbgen.Download) error {
	missing := false
	for _, d := range dls {
		if _, ok := byID[strings.ToLower(d.DownloadID)]; !ok {
			missing = true
			break
		}
	}
	if !missing {
		return nil
	}
	all, err := s.client(ctx, cfg).Items(ctx, "")
	if err != nil {
		return fmt.Errorf("list every category: %w", err)
	}
	for _, it := range all {
		if _, ok := byID[strings.ToLower(it.ID)]; !ok {
			byID[strings.ToLower(it.ID)] = it
		}
	}
	return nil
}

// track applies a client's view of one download; it returns true when the
// status changed. The write applies only if the download's status is still
// the one read (d.Status): the importer or a person may have changed it
// since, and the next poll looks again (field notes item 28).
func (s *Service) track(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, it client.Item, found bool) bool {
	return s.trackFrom(ctx, cfg, d, it, found, d.Status)
}

// trackFrom is track with the status the row must still have for the write
// to apply (Refresh tracks a download as downloading while it is stored as
// completed or blocked).
func (s *Service) trackFrom(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, it client.Item, found bool, from string) bool {
	now := s.Clock.Now().UnixMilli()
	switch d.Status {
	case "importing":
		// The importer owns it now.
		return false
	case "blocked", "completed":
		// A person or the import job owns it, but the client may still move
		// the files (qBittorrent moves finished torrents out of its
		// incomplete folder; a person can "Set location"). Keep the path
		// current so Inspect and Try again look in the right place.
		if found {
			s.refreshPath(ctx, d, it)
			return false
		}
		if d.Status == "blocked" {
			return s.blockedAndGone(ctx, cfg, d)
		}
	}
	if !found {
		// Gone from the client before we imported it.
		if d.Status == "completed" {
			return false
		}
		if now-d.GrabbedAt < int64(2*time.Minute/time.Millisecond) {
			return false // the client may not list it yet
		}
		s.failFrom(ctx, d, from, "The download disappeared from "+cfg.Name+" before it finished.", false)
		return true
	}
	status := d.Status
	errMsg := ""
	switch it.State {
	case client.Queued:
		status = "queued"
	case client.Downloading:
		status = "downloading"
	case client.Paused:
		status = "paused"
	case client.Warning:
		status = "downloading"
		errMsg = it.Message
	case client.Moving:
		// Complete, but the client is still moving the files to their
		// final folder: importing now would find nothing (field notes 12).
		status = "downloading"
	case client.Failed:
		s.failFrom(ctx, d, from, cfg.Name+" reports the download failed: "+it.Message, true)
		return true
	case client.Completed:
		status = "completed"
	}
	size := it.Size
	if size == 0 {
		size = d.Size
	}
	n, err := s.DB.Q.UpdateDownloadProgress(ctx, dbgen.UpdateDownloadProgressParams{
		ID: d.ID, Status: status, Progress: it.Progress, Size: size, SizeLeft: it.Left, EtaS: int64(it.ETA / time.Second),
		SpeedBps: it.SpeedBps, Seeders: int64(it.Seeders), OutputPath: it.OutputPath, ClientState: string(it.State),
		Error: errMsg, Now: now, FromStatus: from,
	})
	if err != nil {
		s.Log.Warn("record download progress", "download_id", d.ID, "err", err)
		return false
	}
	if n == 0 {
		// Blocked, claimed for import or removed since this poll read it.
		s.Log.Debug("download changed during the poll; left for the next one", "download_id", d.ID, "read_as", from)
		return false
	}
	if status == "completed" && d.Status != "completed" {
		s.Log.Info("download finished", "download_id", d.ID, "title", d.Title, "path", it.OutputPath)
		s.Bus.Publish(EventCompleted, events.Admins, map[string]any{"downloadId": d.ID, "title": d.Title, "itemKind": d.ItemKind, "itemId": d.ItemID})
		if s.Jobs != nil {
			if _, _, err := s.Jobs.Enqueue(ctx, "import", map[string]any{"downloadId": d.ID}, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: 5}); err != nil {
				s.Log.Warn("queue import", "download_id", d.ID, "err", err)
			}
		}
		return true
	}
	return status != d.Status
}

// failFrom marks a download failed (if its status is still from), writes
// history, optionally blocklists the release and asks for a new search.
func (s *Service) failFrom(ctx context.Context, d dbgen.Download, from, reason string, blocklist bool) {
	s.failWith(ctx, d, from, reason, blocklist, nil)
}

// Rescue removes a stuck download (F8): it is marked failed with the
// reason, if its status is still the one read (d.Status), then removed from
// its client with its data, the release is blocklisted and a new search is
// queued. History says it was rescued. false means the download had changed
// meanwhile (finished, removed by a person) and nothing was done.
func (s *Service) Rescue(ctx context.Context, d dbgen.Download, reason string) (bool, error) {
	if d.Status != "queued" && d.Status != "downloading" && d.Status != "paused" {
		return false, nil
	}
	if !s.failWith(ctx, d, d.Status, reason, true, map[string]any{"rescue": true}) {
		return false, nil
	}
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil {
		return true, fmt.Errorf("find the download's client: %w", err)
	}
	if err := s.client(ctx, cfg).Remove(ctx, d.DownloadID, true); err != nil {
		s.Log.Warn("remove a rescued download from the client", "download_id", d.ID, "client", cfg.Name, "err", err)
		return true, fmt.Errorf("%s didn't remove it: %w", cfg.Name, err)
	}
	return true, nil
}

// failWith is failFrom with extra history data; it returns whether the
// download was marked failed.
func (s *Service) failWith(ctx context.Context, d dbgen.Download, from, reason string, blocklist bool, extra map[string]any) bool {
	n, err := s.DB.Q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: d.ID, Status: "failed", Error: reason,
		Now: s.Clock.Now().UnixMilli(), FinishedAt: s.Clock.Now().UnixMilli(), FromStatus: from})
	if err != nil || n == 0 {
		// Changed meanwhile (removed by a person, say): nothing to fail.
		return false
	}
	hist := map[string]any{"reason": reason, "indexer": d.Indexer}
	for k, v := range extra {
		hist[k] = v
	}
	data, _ := json.Marshal(hist)
	for _, h := range s.Targets(ctx, d.ItemKind, d.ItemID, DownloadEpisodes(d)) {
		_, _ = s.DB.Q.AddHistory(ctx, dbgen.AddHistoryParams{
			At: s.Clock.Now().UnixMilli(), ItemKind: h.Kind, ItemID: h.ID, SeriesID: h.SeriesID, ArtistID: h.ArtistID, Event: "failed", SourceTitle: d.Title,
			QualityID: d.QualityID, DataJson: string(data), DownloadID: &d.ID,
		})
	}
	if blocklist {
		// A rescued (stalled) torrent is the same swarm on every indexer
		// that lists it, so its release is blocked on all of them (audit
		// R2-3).
		s.blocklist(ctx, d, reason, extra["rescue"] == true)
	}
	s.Log.Warn("download failed", "download_id", d.ID, "title", d.Title, "reason", reason, "rescue", extra["rescue"] == true)
	s.Bus.Publish(EventFailed, events.Admins, map[string]any{"downloadId": d.ID, "title": d.Title, "reason": reason})
	s.searchAgain(ctx, d, jobs.TriggerSystem)
	return true
}

// Blocklist adds a download's release to the blocklist.
func (s *Service) Blocklist(ctx context.Context, d dbgen.Download, reason string) {
	s.blocklist(ctx, d, reason, false)
}

// blocklist adds a download's release to the blocklist: for its own
// indexer, or for any indexer (indexer id 0) when anyIndexer.
func (s *Service) blocklist(ctx context.Context, d dbgen.Download, reason string, anyIndexer bool) {
	var dec decision.Decision
	_ = json.Unmarshal([]byte(d.ReleaseJson), &dec)
	indexerID := d.IndexerID
	if anyIndexer {
		indexerID = 0
	}
	_, err := s.DB.Q.AddBlocklist(ctx, dbgen.AddBlocklistParams{
		ItemKind: d.ItemKind, ItemID: d.ItemID, SourceTitle: d.Title, IndexerID: indexerID, Indexer: d.Indexer,
		Protocol: d.Protocol, QualityID: d.QualityID, Size: d.Size, Guid: dec.Candidate.GUID, Reason: reason,
		AddedAt: s.Clock.Now().UnixMilli(),
	})
	if err != nil {
		s.Log.Warn("blocklist", "download_id", d.ID, "err", err)
	}
}

// Queue lists active downloads plus the last few finished ones.
func (s *Service) Queue(ctx context.Context) ([]QueueItem, error) {
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	cl, _ := s.DB.Q.ListDownloadClients(ctx)
	for _, c := range cl {
		names[c.ID] = c.Name
	}
	out := make([]QueueItem, 0, len(rows))
	for _, d := range rows {
		out = append(out, s.item(d, names))
	}
	return out, nil
}

// Recent lists finished downloads, newest first.
func (s *Service) Recent(ctx context.Context, n int) ([]QueueItem, error) {
	rows, err := s.DB.Q.ListRecentFinishedDownloads(ctx, int64(n))
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	cl, _ := s.DB.Q.ListDownloadClients(ctx)
	for _, c := range cl {
		names[c.ID] = c.Name
	}
	out := make([]QueueItem, 0, len(rows))
	for _, d := range rows {
		out = append(out, s.item(d, names))
	}
	return out, nil
}

func (s *Service) item(d dbgen.Download, names map[int64]string) QueueItem {
	q := QueueItem{
		ID: d.ID, ItemKind: d.ItemKind, ItemID: d.ItemID, Title: d.Title, Score: d.CfScore, Indexer: d.Indexer,
		Client: names[d.ClientID], Protocol: d.Protocol, Status: d.Status, Progress: d.Progress, Size: d.Size,
		SizeLeft: d.SizeLeft, EtaS: d.EtaS, SpeedBps: d.SpeedBps, Seeders: d.Seeders, Error: d.Error,
		GrabbedAt: d.GrabbedAt, UpdatedAt: d.UpdatedAt, FinishedAt: d.FinishedAt, Cleanup: d.CleanupNote,
	}
	if qq, ok := qualityName(d.QualityID); ok {
		q.Quality = qq
	}
	if d.BlockedJson != "" {
		q.Blocked = json.RawMessage(d.BlockedJson)
	}
	// Completed too: the client reports a finished torrent before it moves
	// the files, so the download is often completed (its import queued)
	// while the move runs (field notes item 27).
	if d.ClientState == string(client.Moving) && (d.Status == "downloading" || d.Status == "queued" || d.Status == "completed") {
		name := names[d.ClientID]
		if name == "" {
			name = "The client"
		}
		q.Note = name + " is moving the finished files to its save folder; the import starts once they're there."
	}
	q.Stalled = d.ClientState == string(client.Warning) && (d.Status == "downloading" || d.Status == "queued")
	q.Private = d.Private != 0
	if s.Annotate != nil {
		s.Annotate(d, &q)
	}
	if p, ok := s.importProgress(d.ID); ok {
		q.Import = &p
	}
	if d.ItemKind == "series" {
		q.EpisodeIDs = DownloadEpisodes(d)
		var dec struct {
			Label string `json:"label"`
		}
		_ = json.Unmarshal([]byte(d.ReleaseJson), &dec)
		q.Label = dec.Label
	}
	harbour(&q)
	return q
}

// Remove removes a queue item: from the client (optionally deleting data),
// optionally blocklisting it and searching again. The download is marked
// removed before the client is asked: a poll that finds it gone from the
// client must not take it for one that disappeared, mark it failed and
// search again (v0.2.3, hardening D2). A person's Remove wins over any
// status, so this write is unconditional.
func (s *Service) Remove(ctx context.Context, id int64, fromClient, blocklist, search bool) error {
	d, err := s.DB.Q.GetDownload(ctx, id)
	if err != nil {
		return err
	}
	if err := s.DB.Q.SetDownloadStatus(ctx, dbgen.SetDownloadStatusParams{ID: id, Status: "removed", Error: "Removed from the queue", Now: s.Clock.Now().UnixMilli(), FinishedAt: s.Clock.Now().UnixMilli()}); err != nil {
		return err
	}
	if fromClient {
		if cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID); err == nil {
			if err := s.client(ctx, cfg).Remove(ctx, d.DownloadID, true); err != nil {
				s.Log.Warn("remove from client", "download_id", id, "err", err)
			} else if d.Protocol == "usenet" && d.OutputPath != "" {
				if kept := s.removeOwnFolder(ctx, d, d.OutputPath); kept != "" {
					s.Log.Info("removed a download; its folder was kept", "download_id", id, "reason", kept)
				}
			}
		}
	}
	if blocklist {
		s.Blocklist(ctx, d, "Removed and blocklisted by a person")
	}
	if search {
		s.searchAgain(ctx, d, jobs.TriggerManual)
	}
	s.Wake()
	return nil
}

// AfterImport handles "Remove after import" for a download just imported:
// once the client is done with it (usenet at once; a torrent when seeding
// stops, which needs seeding limits set in the client), it is removed from
// the client with its files. A torrent still seeding is looked at again on
// every poll until then (field notes item 14).
func (s *Service) AfterImport(ctx context.Context, d dbgen.Download, seedingDone bool) {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil || cfg.RemoveCompleted == 0 {
		return
	}
	s.cleanMu.Lock()
	defer s.cleanMu.Unlock()
	if err := s.DB.Q.SetDownloadCleanup(ctx, dbgen.SetDownloadCleanupParams{ID: d.ID, Cleanup: "waiting"}); err != nil {
		s.Log.Warn("mark download for clean-up", "download_id", d.ID, "err", err)
		return
	}
	if d.Protocol == "torrent" && !seedingDone {
		s.Log.Info("imported; removing from the client once seeding stops", "download_id", d.ID, "title", d.Title, "client", cfg.Name)
		return
	}
	if s.pausedByGuard(ctx, d) {
		s.Log.Info("imported; the VPN guard paused it, so it is removed once it has seeded after the VPN is back", "download_id", d.ID, "title", d.Title, "client", cfg.Name)
		return
	}
	s.removeImported(ctx, cfg, d, "")
}

// pausedByGuard reports whether the VPN guard paused this torrent. A
// finished torrent it paused reads as stopped (stoppedUP), exactly like
// one whose seeding limit stopped it, so "seeding done" can't be trusted
// for it until the guard resumes it (audit R2-2). The guard records a
// torrent before pausing it, so a poll can't see the pause without the
// record.
func (s *Service) pausedByGuard(ctx context.Context, d dbgen.Download) bool {
	if d.Protocol != "torrent" {
		return false
	}
	n, err := s.DB.Q.IsVPNPaused(ctx, dbgen.IsVPNPausedParams{ClientID: d.ClientID, Hash: d.DownloadID})
	return err != nil || n > 0 // unsure: keep it, and look again next poll
}

// cleanUp looks at imported downloads still waiting to be removed: the
// ones the client has stopped seeding go, with their files; the ones it no
// longer lists are done.
func (s *Service) cleanUp(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, it client.Item, found bool) {
	// The import job (AfterImport) may be removing this one right now, and
	// the poll listed it a moment ago: take turns, and look again (v0.2.3,
	// hardening D7).
	s.cleanMu.Lock()
	defer s.cleanMu.Unlock()
	cur, err := s.DB.Q.GetDownload(ctx, d.ID)
	if err != nil || cur.Cleanup != "waiting" {
		return
	}
	if strings.Contains(cur.DownloadID, "#") {
		// The same release was grabbed again: FreeDownloadHash gave this
		// one's hash to the new grab (item 69), so the torrent and its
		// folder are that download's now. Not finding it under the old id
		// doesn't mean the client dropped it, and nothing of it is this
		// one's to remove (v0.4.3, item 124).
		s.setCleanup(ctx, d, "", "The same release was grabbed again; that download looks after these files now")
		return
	}
	if cfg.RemoveCompleted == 0 {
		_ = s.DB.Q.SetDownloadCleanup(ctx, dbgen.SetDownloadCleanupParams{ID: d.ID, Cleanup: "", CleanupNote: "Remove after import was turned off"})
		return
	}
	if !found {
		// The client removed it by itself (its share limit), and only the
		// torrent: the files stayed in the download folder for ever (item
		// 124). They go now, with the same guards as a removal.
		left, later := s.removeLeftFiles(ctx, cfg, d)
		if later {
			return // the client didn't say what it has: a later poll looks again
		}
		note := "Removed in " + cfg.Name
		if left != "" {
			note += "; " + left
		}
		s.setCleanup(ctx, d, "removed", note)
		return
	}
	if d.Protocol == "torrent" && (!it.SeedingDone || s.pausedByGuard(ctx, d)) {
		return
	}
	s.removeImported(ctx, cfg, d, it.OutputPath)
}

// removeImported removes an imported download from its client and deletes
// its files there. Imports from torrents hardlink or copy, so the library
// has its own copy; but the files are kept (only the torrent goes) when
// they sit inside a library root folder, and nothing is removed while any
// file the import placed is missing from the library. The caller holds
// cleanMu.
func (s *Service) removeImported(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, remote string) {
	if remote == "" {
		remote = d.OutputPath
	}
	if missing := s.missingImports(ctx, d); missing != "" {
		note := "Not removed: the imported file " + missing + " isn't in the library any more, so the download may be the only copy."
		s.setCleanup(ctx, d, "kept", note)
		s.Log.Warn("kept a download after import", "download_id", d.ID, "title", d.Title, "reason", note)
		return
	}
	deleteData := true
	note := "Removed from " + cfg.Name + " with its files"
	local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, d.ClientID, remote)))
	if remote == "" {
		deleteData, note = false, "Removed from "+cfg.Name+"; it didn't say where the files are, so they were kept"
	} else if root := s.insideLibrary(ctx, local); root != "" {
		deleteData, note = false, "Removed from "+cfg.Name+"; its files were kept because they are inside the library folder "+root
	} else if other := s.sharedWith(ctx, d, local); other != "" {
		// The same release grabbed again shares these files: the client
		// would delete them from under it (v0.4.3).
		deleteData, note = false, "Removed from "+cfg.Name+"; its files were kept: the download "+other+" uses the same folder"
	}
	if deleteData {
		// A cross-seeded torrent (another hash, the same files) seeds from
		// them, and the client would delete them from under it (item 157
		// D-2). When the client can't say, the next poll asks again.
		user, err := s.clientUses(ctx, cfg, local, d.DownloadID)
		if err != nil {
			s.Log.Warn("remove imported download from client", "download_id", d.ID, "client", cfg.Name, "err", err)
			return
		}
		if user != "" {
			deleteData, note = false, "Removed from "+cfg.Name+"; its files were kept: "+user+" in "+cfg.Name+" uses them too"
		}
	}
	if err := s.client(ctx, cfg).Remove(ctx, d.DownloadID, deleteData); err != nil {
		s.Log.Warn("remove imported download from client", "download_id", d.ID, "client", cfg.Name, "err", err)
		return // tried again on the next poll
	}
	if deleteData && d.Protocol == "usenet" {
		if kept := s.removeOwnFolder(ctx, d, remote); kept != "" {
			note = "Removed from " + cfg.Name + "; " + kept
		}
	}
	s.setCleanup(ctx, d, "removed", note)
	s.Log.Info("removed an imported download from the client", "download_id", d.ID, "title", d.Title, "client", cfg.Name,
		"files_deleted", deleteData, "path", filepath.ToSlash(local))
}

// setCleanup records what became of a download after its import, on the
// download and on its import's history lines (item 124).
func (s *Service) setCleanup(ctx context.Context, d dbgen.Download, state, note string) {
	_ = s.DB.Q.SetDownloadCleanup(ctx, dbgen.SetDownloadCleanupParams{ID: d.ID, Cleanup: state, CleanupNote: note})
	if note != "" {
		_ = s.DB.Q.SetHistoryCleanup(ctx, dbgen.SetHistoryCleanupParams{Note: note, DownloadID: &d.ID, Since: d.GrabbedAt})
	}
}

// removeLeftFiles deletes what an imported download's client left in the
// download folder when it removed the download by itself (item 124), and
// says what it did, for the clean-up note ("" when nothing was left). Only
// the download's own folder or file goes (removeOwnFolder's guards), only
// when every file its import placed is still in the library, and only once
// the client has said nothing it still has uses them (item 157 D-2). later
// is true when the client couldn't say: nothing is done, and a later poll
// looks again.
func (s *Service) removeLeftFiles(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download) (note string, later bool) {
	if d.OutputPath == "" {
		return "", false
	}
	local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, d.ClientID, d.OutputPath)))
	if _, err := os.Stat(local); errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	if missing := s.missingImports(ctx, d); missing != "" {
		return "its files were kept: the imported file " + missing + " isn't in the library any more, so the download may be the only copy", false
	}
	if _, changed := sizeOf(local); s.recent(changed) {
		// Something wrote there in the last half hour: perhaps the same
		// release grabbed again (v0.4.3). Left in the download folder
		// looks again once it has been quiet.
		return "its folder " + filepath.ToSlash(local) + " changed in the last half hour, so it was kept for now", false
	}
	user, err := s.clientUses(ctx, cfg, local, d.DownloadID)
	if err != nil {
		s.Log.Info("a dropped download's files wait for its client to answer", "download_id", d.ID, "client", cfg.Name, "err", err)
		return "", true
	}
	if user != "" {
		return "its folder " + filepath.ToSlash(local) + " was kept: " + user + " in " + cfg.Name + " still uses it", false
	}
	if kept := s.removeOwnFolder(ctx, d, d.OutputPath); kept != "" {
		return kept, false
	}
	return "StayArrwhile deleted the files it left in " + filepath.ToSlash(filepath.Dir(local)), false
}

// removeOwnFolder deletes a finished download's own folder (usenet; and a
// torrent the client removed by itself, item 124).
// SABnzbd's "delete with files" removes only a job's incomplete folder,
// never the finished one, so it was left behind (audit C1-4); Sonarr deletes
// it itself the same way. It deletes only a folder that exists, isn't in
// (or holding) a library root folder, and is named after the download, as
// SABnzbd names a job's folder. It returns "" when the folder is gone, or
// why it was kept, in words for the clean-up note.
func (s *Service) removeOwnFolder(ctx context.Context, d dbgen.Download, remote string) string {
	if remote == "" {
		return "it didn't say where the files are, so they were kept"
	}
	local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, d.ClientID, remote)))
	if _, err := os.Stat(local); errors.Is(err, os.ErrNotExist) {
		return ""
	} else if err != nil {
		return "its files couldn't be looked at (" + err.Error() + "), so they were kept"
	}
	if root := s.insideLibrary(ctx, local); root != "" {
		return "its files were kept because they are inside the library folder " + root
	}
	if !namedAfter(filepath.Base(local), d.Title) {
		return "its folder " + filepath.ToSlash(local) + " isn't named after the download, so it was kept"
	}
	if other := s.sharedWith(ctx, d, local); other != "" {
		return "its folder " + filepath.ToSlash(local) + " was kept: the download " + other + " uses it now"
	}
	if err := os.RemoveAll(local); err != nil {
		s.Log.Warn("delete a finished download's folder", "download_id", d.ID, "path", filepath.ToSlash(local), "err", err)
		return "its folder " + filepath.ToSlash(local) + " couldn't be deleted: " + err.Error()
	}
	s.Log.Info("deleted a finished download's folder", "download_id", d.ID, "path", filepath.ToSlash(local))
	return ""
}

// sharedWith names another download still on its way whose files are, or
// will be, at local ("" when there is none): the same release grabbed
// again downloads into the old copy's folder, so deleting that folder
// takes the new copy's files (v0.4.3's media run). A new download's row
// doesn't say where its files are until its first poll, so a download
// named after the folder counts too. When the downloads can't be read,
// the folder is kept.
func (s *Service) sharedWith(ctx context.Context, d dbgen.Download, local string) string {
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return "(one StayArrwhile couldn't read)"
	}
	key, sep := pathKey(local), string(filepath.Separator)
	for _, o := range rows {
		if o.ID == d.ID {
			continue
		}
		if o.OutputPath != "" {
			other := pathKey(s.LocalPath(ctx, o.ClientID, o.OutputPath))
			if other == key || strings.HasPrefix(other, key+sep) || strings.HasPrefix(key, other+sep) {
				return o.Title
			}
		}
		if namedAfter(filepath.Base(local), o.Title) {
			return o.Title
		}
	}
	return ""
}

// namedAfter reports whether a folder name is a release's (the client may
// have changed its punctuation or added ".1" for a second copy).
func namedAfter(folder, title string) bool {
	norm := func(x string) string {
		var b strings.Builder
		for _, r := range strings.ToLower(x) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	f, t := norm(folder), norm(title)
	return t != "" && strings.HasPrefix(f, t)
}

// insideLibrary returns the root folder p is in (or is), or "".
func (s *Service) insideLibrary(ctx context.Context, p string) string {
	roots, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return "unknown (the root folders couldn't be read)"
	}
	for _, r := range roots {
		root := filepath.Clean(filepath.FromSlash(r.Path))
		if rel, err := filepath.Rel(root, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return r.Path
		}
		if rel, err := filepath.Rel(p, root); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return r.Path // the download folder holds a root folder
		}
	}
	return ""
}

// missingImports returns a library path the download's import placed that
// is no longer on disk, or "".
func (s *Service) missingImports(ctx context.Context, d dbgen.Download) string {
	rows, err := s.DB.Q.HistoryForDownload(ctx, &d.ID)
	if err != nil {
		return "(history unreadable)"
	}
	for _, h := range rows {
		if h.Event != "imported" && h.Event != "upgraded" {
			continue
		}
		var data struct {
			Path string `json:"path"`
		}
		if json.Unmarshal([]byte(h.DataJson), &data) != nil || data.Path == "" {
			continue
		}
		if _, err := os.Stat(filepath.FromSlash(data.Path)); err != nil {
			return data.Path
		}
	}
	return ""
}

// --- Remote path mappings ---

// Mapping is one remote path mapping.
type Mapping struct {
	ID         int64  `json:"id"`
	Host       string `json:"host"`
	RemotePath string `json:"remotePath"`
	LocalPath  string `json:"localPath"`
}

// Mappings lists remote path mappings.
func (s *Service) Mappings(ctx context.Context) ([]Mapping, error) {
	rows, err := s.DB.Q.ListRemotePathMappings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Mapping, 0, len(rows))
	for _, r := range rows {
		out = append(out, Mapping{ID: r.ID, Host: r.Host, RemotePath: r.RemotePath, LocalPath: r.LocalPath})
	}
	return out, nil
}

// SaveMapping creates (ID 0) or updates a mapping.
func (s *Service) SaveMapping(ctx context.Context, m Mapping) (Mapping, error) {
	m.Host = strings.TrimSpace(m.Host)
	m.RemotePath = strings.TrimSpace(m.RemotePath)
	m.LocalPath = strings.TrimSpace(m.LocalPath)
	if m.Host == "" {
		return m, &FieldError{"host", "Enter the download client's host, as in its connection."}
	}
	if m.RemotePath == "" || m.LocalPath == "" {
		return m, &FieldError{"remotePath", "Enter both the path the client reports and where StayArrwhile sees it."}
	}
	if m.ID == 0 {
		r, err := s.DB.Q.CreateRemotePathMapping(ctx, dbgen.CreateRemotePathMappingParams{Host: m.Host, RemotePath: m.RemotePath, LocalPath: m.LocalPath})
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return m, &FieldError{"remotePath", "This host already maps that remote path."}
			}
			return m, err
		}
		m.ID = r.ID
		return m, nil
	}
	return m, s.DB.Q.UpdateRemotePathMapping(ctx, dbgen.UpdateRemotePathMappingParams{ID: m.ID, Host: m.Host, RemotePath: m.RemotePath, LocalPath: m.LocalPath})
}

// DeleteMapping removes a mapping.
func (s *Service) DeleteMapping(ctx context.Context, id int64) error {
	return s.DB.Q.DeleteRemotePathMapping(ctx, id)
}

// LocalPath translates a client-reported path through the mappings for the
// client's host. Paths are compared with "/" separators.
func (s *Service) LocalPath(ctx context.Context, clientID int64, remote string) string {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, clientID)
	if err != nil {
		return remote
	}
	rows, err := s.DB.Q.ListRemotePathMappings(ctx)
	if err != nil {
		return remote
	}
	return MapPath(rows, cfg.Host, remote)
}

// MapPath applies the longest matching mapping for host. Windows paths
// match without regard to case (field notes item 10), others with it.
func MapPath(rows []dbgen.RemotePathMapping, host, remote string) string {
	best := -1
	out := remote
	for _, r := range rows {
		if !strings.EqualFold(r.Host, host) {
			continue
		}
		root := pathmatch.Norm(r.RemotePath)
		if rest, ok := pathmatch.Within(remote, root); ok && len(root) > best {
			best = len(root)
			out = pathmatch.Join(r.LocalPath, rest)
		}
	}
	return out
}

// FolderRow is one folder a client saves into, checked against what
// StayArrwhile sees (field notes item 10).
type FolderRow struct {
	RemotePath string `json:"remotePath"`
	Role       string `json:"role"` // save | incomplete | category
	Category   string `json:"category,omitempty"`
	// LocalPath is where StayArrwhile sees (or would see) the folder.
	LocalPath string `json:"localPath,omitempty"`
	// Status: mapped (a mapping covers it and the folder is there), visible
	// (the same path works here), suggested (StayArrwhile knows where it is
	// mounted: add this mapping), mapping_broken (a mapping points
	// somewhere StayArrwhile can't see) or unseen (not visible at all).
	Status  string `json:"status"`
	Message string `json:"message"`
}

// Folders asks a client where it saves and checks each folder: whether a
// mapping covers it, whether StayArrwhile sees it as is, or which mapping
// would make it visible (from where the installer mounted the client's
// folder). Clients that can't say return no rows.
func (s *Service) Folders(ctx context.Context, id int64) ([]FolderRow, error) {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, id)
	if err != nil {
		return nil, err
	}
	fc, ok := s.client(ctx, cfg).(client.Folders)
	if !ok {
		return []FolderRow{}, nil
	}
	folders, err := fc.SaveFolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s didn't say where it saves: %w", cfg.Name, err)
	}
	maps, err := s.DB.Q.ListRemotePathMappings(ctx)
	if err != nil {
		return nil, err
	}
	seen := func(p string) bool {
		st, err := os.Stat(filepath.FromSlash(p))
		return err == nil && st.IsDir()
	}
	out := make([]FolderRow, 0, len(folders))
	for _, f := range folders {
		row := FolderRow{RemotePath: f.Path, Role: f.Role, Category: f.Category}
		mapped := MapPath(maps, cfg.Host, f.Path)
		local, known := pathmatch.Translate(s.HostPaths, f.Path)
		switch {
		case mapped != f.Path && seen(mapped):
			row.Status, row.LocalPath = "mapped", mapped
			row.Message = "StayArrwhile sees this folder at " + mapped + "."
		case mapped != f.Path:
			row.Status, row.LocalPath = "mapping_broken", mapped
			row.Message = "A mapping sends this folder to " + mapped + ", which StayArrwhile can't see."
			if known && local != mapped {
				row.Message += " It is mounted at " + local + ": change the mapping to that."
				row.LocalPath = local
			}
		case seen(f.Path):
			row.Status, row.LocalPath = "visible", f.Path
			row.Message = "StayArrwhile sees this folder at the same path; no mapping is needed."
		case known:
			row.Status, row.LocalPath = "suggested", local
			row.Message = "This folder is mounted at " + local + ". Add a mapping so imports find it."
		default:
			row.Status = "unseen"
			row.Message = "StayArrwhile can't see this folder, so it can't import from it. Mount it into the container (the Windows installer asks for the download folder) and add a remote path mapping."
		}
		out = append(out, row)
	}
	return out, nil
}

// GetDownload returns a download row.
func (s *Service) GetDownload(ctx context.Context, id int64) (dbgen.Download, error) {
	d, err := s.DB.Q.GetDownload(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return d, err
	}
	return d, err
}

// refreshPath stores where the client keeps a download's files now.
func (s *Service) refreshPath(ctx context.Context, d dbgen.Download, it client.Item) dbgen.Download {
	if it.OutputPath == "" || (it.OutputPath == d.OutputPath && string(it.State) == d.ClientState) {
		return d
	}
	if err := s.DB.Q.RefreshDownloadPath(ctx, dbgen.RefreshDownloadPathParams{
		ID: d.ID, OutputPath: it.OutputPath, ClientState: string(it.State), Now: s.Clock.Now().UnixMilli(),
	}); err != nil {
		s.Log.Warn("refresh download path", "download_id", d.ID, "err", err)
		return d
	}
	if it.OutputPath != d.OutputPath {
		s.Log.Info("download moved in the client", "download_id", d.ID, "title", d.Title, "from", d.OutputPath, "to", it.OutputPath)
	}
	d.OutputPath, d.ClientState = it.OutputPath, string(it.State)
	return d
}

// Refresh asks the client where a finished download's files are now,
// before an import (Try again included) reads them. ready is false when
// the client says the download isn't finished yet (its files are still
// being moved, say): the download goes back to the queue, and the poller
// queues the import again once the client is done. A client that can't be
// reached, or no longer lists the download, leaves the stored path.
func (s *Service) Refresh(ctx context.Context, d dbgen.Download) (out dbgen.Download, ready bool) {
	it, found, err := s.ClientItem(ctx, d)
	if err != nil {
		s.Log.Info("client unreachable before import; using the stored path", "download_id", d.ID, "err", err)
		return d, true
	}
	if !found {
		return d, true
	}
	d = s.refreshPath(ctx, d, it)
	if it.State == client.Completed {
		return d, true
	}
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil {
		return d, true
	}
	s.Log.Info("download not finished in the client yet; import waits", "download_id", d.ID, "title", d.Title, "client_state", it.State)
	back := d
	back.Status = "downloading" // so track records the client's state and queues the import when it is done
	s.trackFrom(ctx, cfg, back, it, true, d.Status)
	s.Wake()
	return d, false
}

// ClientItem fetches the client's current view of a download.
func (s *Service) ClientItem(ctx context.Context, d dbgen.Download) (client.Item, bool, error) {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil {
		return client.Item{}, false, err
	}
	cat := CategoryFor(cfg, d.ItemKind)
	items, err := s.client(ctx, cfg).Items(ctx, cat)
	if err != nil {
		return client.Item{}, false, err
	}
	for _, it := range items {
		if strings.EqualFold(it.ID, d.DownloadID) {
			return it, true, nil
		}
	}
	// Not in its category now: the category may have changed since the
	// grab (audit R2-5).
	byID := map[string]client.Item{}
	if err := s.findElsewhere(ctx, cfg, byID, []dbgen.Download{d}); err != nil {
		return client.Item{}, false, err
	}
	it, ok := byID[strings.ToLower(d.DownloadID)]
	return it, ok, nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func qualityName(id int64) (string, bool) {
	q, ok := quality.ByID(int(id))
	return q.Name, ok
}

// SetPaused pauses or resumes a download in its client.
func (s *Service) SetPaused(ctx context.Context, id int64, paused bool) error {
	d, err := s.DB.Q.GetDownload(ctx, id)
	if err != nil {
		return err
	}
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil {
		return err
	}
	if err := s.client(ctx, cfg).SetPaused(ctx, d.DownloadID, paused); err != nil {
		return fmt.Errorf("%s didn't %s the download: %w", cfg.Name, map[bool]string{true: "pause", false: "resume"}[paused], err)
	}
	s.Wake()
	return nil
}

// SetAllPaused pauses every active download (or resumes every paused
// one) in its client: Activity's "Pause all" (phase 9). It returns how
// many changed and, in words, any that didn't.
func (s *Service) SetAllPaused(ctx context.Context, paused bool) (int, []string, error) {
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return 0, nil, err
	}
	n := 0
	var failed []string
	for _, d := range rows {
		want := d.Status == "queued" || d.Status == "downloading"
		if !paused {
			want = d.Status == "paused"
		}
		if !want {
			continue
		}
		if err := s.SetPaused(ctx, d.ID, paused); err != nil {
			failed = append(failed, err.Error())
			continue
		}
		n++
	}
	s.Log.Info("queue "+map[bool]string{true: "paused", false: "resumed"}[paused], "changed", n, "failed", len(failed))
	return n, failed, nil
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

// ClaimImport marks a download as being imported, if its status is still
// the one read (d.Status). false means another import job, a person or a
// poll changed it first; the caller leaves it alone (field notes item 28).
//
// Only a completed or blocked download can be claimed (v0.2.3, hardening
// D3): a job that reads "importing" has met another job's claim, and one
// that reads removed, failed or downloading has nothing to import. An
// import cut short by a restart is put back to completed by ResumeImports.
func (s *Service) ClaimImport(ctx context.Context, d dbgen.Download) (bool, error) {
	if d.Status != "completed" && d.Status != "blocked" {
		return false, nil
	}
	n, err := s.DB.Q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: d.ID, Status: "importing",
		Now: s.Clock.Now().UnixMilli(), FromStatus: d.Status})
	if err != nil {
		return false, fmt.Errorf("claim the download for import: %w", err)
	}
	return n == 1, nil
}

// ImportOutcome records how a claimed import ended when it didn't import:
// blocked (it needs a person; blockedJSON holds the choices) or completed
// (it failed and may be tried again; errText says why). It applies only if
// the download is still importing: a person may have removed it while the
// files were being placed, and that stands (v0.2.3, hardening D4). false
// means the status had changed and nothing was written.
func (s *Service) ImportOutcome(ctx context.Context, id int64, status, errText, blockedJSON string) (bool, error) {
	// A busy database must not leave the download "importing" with nothing
	// importing it (only a completed or blocked download can be claimed
	// again): wait it out.
	var n int64
	err := db.RetryBusy(ctx, importOutcomeWait, func() (err error) {
		n, err = s.DB.Q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: id, Status: status, Error: errText,
			BlockedJson: blockedJSON, Now: s.Clock.Now().UnixMilli(), FromStatus: "importing"})
		return err
	})
	if err != nil {
		return false, fmt.Errorf("record the import's outcome: %w", err)
	}
	return n == 1, nil
}

// importOutcomeWait is how long an import's outcome waits for a busy
// database. Past it, the download stays "importing" until the next start
// (ResumeImports).
const importOutcomeWait = 10 * time.Minute

// RetryImport puts a blocked (or failed-and-waiting) download back to
// completed so an import job can claim it: Try again, Import anyway and
// Replace. false means it isn't waiting to be imported any more (it is
// being imported right now, or was removed), so no second import must be
// queued (v0.2.3, hardening D5).
func (s *Service) RetryImport(ctx context.Context, id int64) (bool, error) {
	d, err := s.DB.Q.GetDownload(ctx, id)
	if err != nil {
		return false, err
	}
	if d.Status != "blocked" && d.Status != "completed" {
		return false, nil
	}
	n, err := s.DB.Q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: id, Status: "completed",
		Now: s.Clock.Now().UnixMilli(), FromStatus: d.Status})
	if err != nil {
		return false, fmt.Errorf("queue the import again: %w", err)
	}
	return n == 1, nil
}

// ResumeImports runs once at start, before the job workers: a download
// still marked importing was being imported when the app stopped. It goes
// back to completed and its import is queued again (the interrupted job is
// re-queued as well; whichever starts first claims it). It returns how many
// it found.
func (s *Service) ResumeImports(ctx context.Context) (int, error) {
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return 0, fmt.Errorf("list downloads: %w", err)
	}
	n := 0
	for _, d := range rows {
		if d.Status != "importing" {
			continue
		}
		changed, err := s.DB.Q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: d.ID, Status: "completed",
			Now: s.Clock.Now().UnixMilli(), FromStatus: "importing"})
		if err != nil {
			return n, fmt.Errorf("resume import of download %d: %w", d.ID, err)
		}
		if changed == 0 {
			continue
		}
		n++
		s.Log.Info("import interrupted by a restart; queued again", "download_id", d.ID, "title", d.Title)
		if s.Jobs != nil {
			if _, _, err := s.Jobs.Enqueue(ctx, "import", map[string]any{"downloadId": d.ID}, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: 5}); err != nil {
				s.Log.Warn("queue import", "download_id", d.ID, "err", err)
			}
		}
	}
	return n, nil
}

// --- The VPN guard (v0.4.0, F15) ---

// ClientBinding is one torrent client's network binding. Supported is
// false for a client that can't say (Err is set when asking failed).
type ClientBinding struct {
	Client    string
	Supported bool
	Binding   client.Binding
	Err       error
}

// Bindings asks every enabled torrent client what it is bound to.
func (s *Service) Bindings(ctx context.Context) []ClientBinding {
	rows, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return nil
	}
	var out []ClientBinding
	for _, r := range rows {
		if r.Enabled == 0 || protocolOf(r.Kind) != "torrent" {
			continue
		}
		cb := ClientBinding{Client: r.Name}
		if b, ok := s.client(ctx, r).(client.Bound); ok {
			cb.Supported = true
			cb.Binding, cb.Err = b.Binding(ctx)
		}
		out = append(out, cb)
	}
	return out
}

// sameFailedTorrent refuses an automatic grab of a torrent (by info hash)
// that already failed for the item, under whatever name or indexer: the
// same dead swarm would only stall again (audit R2-3). A person's own
// choice still goes through.
func (s *Service) sameFailedTorrent(ctx context.Context, g GrabRequest, add client.Add) error {
	if g.Manual || g.Decision.Candidate.Protocol != decision.Torrent {
		return nil
	}
	hash := qbittorrent.HashFromMagnet(add.URL)
	if hash == "" && len(add.Data) > 0 {
		hash, _ = qbittorrent.InfoHash(add.Data)
	}
	if hash == "" {
		return nil
	}
	n, err := s.DB.Q.CountFailedWithHash(ctx, dbgen.CountFailedWithHashParams{ItemKind: g.ItemKind, ItemID: g.ItemID, Hash: strings.ToLower(hash)})
	if err != nil || n == 0 {
		return nil
	}
	return jobs.Permanent(fmt.Errorf("%w: %s is the same torrent as one that already failed for %s, so it isn't grabbed again by itself; pick it in a manual search to try it anyway",
		ErrSameFailed, g.Decision.Candidate.Title, g.ItemName))
}

// ErrSameFailed is an automatic grab refused because the torrent already
// failed for the title (audit R2-3): a search moves on to its next release
// (item 157 D-1).
var ErrSameFailed = errors.New("the same torrent already failed")

// ReleaseRefused says whether a grab failed for that one release, so the
// next release may still be grabbed (item 157 D-1): a torrent that already
// failed here, one its indexer didn't hand over, one the client turned
// down. A client that is down, or none, fails them all alike.
func ReleaseRefused(err error) bool {
	var fetch *FetchError
	return errors.Is(err, ErrSameFailed) || errors.As(err, &fetch) || errors.Is(err, client.ErrRefused)
}

// TorrentRef is one torrent in a client.
type TorrentRef struct {
	ClientID int64
	Hash     string
	Title    string
}

// PauseTorrents pauses every torrent the enabled torrent clients have
// going, in every category (another app's too: nothing should leave the
// house without the VPN), and returns the ones it paused. Torrents already
// paused, or finished and stopped, are left as they are, so a resume only
// ever restarts what this paused. failed says, in words, what didn't.
// Each is recorded in vpn_paused before it is paused (audit R2-2: the
// clean-up reads that record, and a poll between the pause and a later
// record would take the pause for seeding done).
func (s *Service) PauseTorrents(ctx context.Context) (paused []TorrentRef, failed []string) {
	rows, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return nil, []string{err.Error()}
	}
	for _, r := range rows {
		if r.Enabled == 0 || protocolOf(r.Kind) != "torrent" {
			continue
		}
		c := s.client(ctx, r)
		items, err := c.Items(ctx, "")
		if err != nil {
			failed = append(failed, r.Name+": "+err.Error())
			continue
		}
		for _, it := range items {
			if it.State == client.Paused || it.SeedingDone {
				continue
			}
			ref := TorrentRef{ClientID: r.ID, Hash: strings.ToLower(it.ID), Title: it.Title}
			if err := s.markGuardPaused(ctx, ref); err != nil {
				failed = append(failed, r.Name+" didn't pause "+it.Title+": "+err.Error())
				continue
			}
			if err := c.SetPaused(ctx, it.ID, true); err != nil {
				_ = s.DB.Q.DeleteVPNPaused(ctx, dbgen.DeleteVPNPausedParams{ClientID: ref.ClientID, Hash: ref.Hash})
				failed = append(failed, r.Name+" didn't pause "+it.Title+": "+err.Error())
				continue
			}
			paused = append(paused, ref)
		}
	}
	s.Wake()
	return paused, failed
}

// PauseTorrent pauses one torrent in its client for the VPN guard (a grab
// while the VPN is down), recording it first as PauseTorrents does.
func (s *Service) PauseTorrent(ctx context.Context, cfg dbgen.DownloadClient, hash, title string) error {
	ref := TorrentRef{ClientID: cfg.ID, Hash: strings.ToLower(hash), Title: title}
	if err := s.markGuardPaused(ctx, ref); err != nil {
		return err
	}
	if err := s.client(ctx, cfg).SetPaused(ctx, hash, true); err != nil {
		_ = s.DB.Q.DeleteVPNPaused(ctx, dbgen.DeleteVPNPausedParams{ClientID: ref.ClientID, Hash: ref.Hash})
		return err
	}
	return nil
}

// markGuardPaused records a torrent the VPN guard is about to pause.
func (s *Service) markGuardPaused(ctx context.Context, t TorrentRef) error {
	if err := s.DB.Q.AddVPNPaused(ctx, dbgen.AddVPNPausedParams{ClientID: t.ClientID, Hash: t.Hash, Title: t.Title, PausedAt: s.Clock.Now().UnixMilli()}); err != nil {
		return fmt.Errorf("record the pause: %w", err)
	}
	return nil
}

// ResumeTorrent starts one torrent again in its client.
func (s *Service) ResumeTorrent(ctx context.Context, t TorrentRef) error {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, t.ClientID)
	if err != nil {
		return err
	}
	if err := s.client(ctx, cfg).SetPaused(ctx, t.Hash, false); err != nil {
		return fmt.Errorf("%s didn't resume %s: %w", cfg.Name, t.Title, err)
	}
	s.Wake()
	return nil
}
