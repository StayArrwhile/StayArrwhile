// Package downloads manages download clients, sends grabbed releases to
// them, tracks the queue and hands finished downloads to the importer.
package downloads

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/fetchguard"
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
	// CheckLink holds a release's link that the download client will fetch
	// itself to the rule the indexer's own fetches keep (fetchguard); nil
	// allows no local address at all.
	CheckLink func(ctx context.Context, indexerID int64, link string) error
	guards    fetchguard.Transports // grab.go: fetchRelease's transport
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
	// resumed marks the torrents the VPN guard has resumed, until a stop
	// their client reports can be read as their own again; resumes numbers
	// the resumes (vpn.go). guardMu guards both.
	guardMu sync.Mutex
	resumes uint64
	resumed map[guardKey]resumeMark
	// left is the last look at the download folders for leftovers (item
	// 124), made at leftAt (0: look again).
	leftMu sync.Mutex
	left   Leftovers
	leftAt int64
}

func (s *Service) publishQueue(ctx context.Context) {
	q, err := s.Queue(ctx)
	if err == nil {
		s.Bus.Publish(EventProgress, events.Admins, ProgressEvent{Items: q, SpeedBps: s.Speed()})
	}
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
