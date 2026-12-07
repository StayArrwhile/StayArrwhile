// Package app wires StayArrwhile's services together. main uses it to
// serve; integration tests use it to boot the real stack in a temp dir.
package app

import (
	"cmp"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/bulk"
	"github.com/stayarrwhile/stayarrwhile/internal/found"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	"github.com/stayarrwhile/stayarrwhile/internal/api"
	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/autopilot"
	"github.com/stayarrwhile/stayarrwhile/internal/backup"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/compat/feeds"
	"github.com/stayarrwhile/stayarrwhile/internal/compat/prowlarrv1"
	"github.com/stayarrwhile/stayarrwhile/internal/compat/radarrv3"
	"github.com/stayarrwhile/stayarrwhile/internal/compat/sonarrv3"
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
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/coverart"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/images"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate"
	"github.com/stayarrwhile/stayarrwhile/internal/notify"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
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

// Options tune Build beyond the config (mostly for tests).
type Options struct {
	Version, Commit string
	Web             fs.FS
	Stdout          io.Writer // log output; nil means os.Stdout
	Argon           *auth.Argon2Params
	Clock           clock.Clock   // overrides the config clock
	SelfTestStep    time.Duration // 0 = default
	Heartbeat       time.Duration // SSE heartbeat; 0 = default
	// Phase 2 test hooks.
	TMDBBaseURL string
	// IndexerDefinitions overrides the config's folder of shipped indexer definitions.
	IndexerDefinitions string
	ImageBaseURL       string
	FreeSpace          func(path string) (int64, error)
	Link               func(oldname, newname string) error
	// Rename replaces the importer's rename (tests make it fail).
	Rename func(oldpath, newpath string) error
	// HostPaths replaces the configured host path names (v0.1.3 tests).
	HostPaths  []pathmatch.Alias
	PollActive time.Duration
	// ScheduleFirstRun is how long after the first start the schedules first
	// run by themselves (0 = a minute). Tests push it far out, so RSS sync,
	// the missing and upgrade searches and the rest run only when a test
	// asks: a test's app can be a minute old before its body even starts
	// (it waits its turn after t.Parallel), and an automatic grab landing in
	// the middle of a test made TestCrossDeviceImportAndRecycle fail under
	// the stress run (v0.2.3).
	ScheduleFirstRun time.Duration
	UnguardedHTTP    bool
	// Phase 3 test hooks.
	MigrateItemDelay time.Duration // slows each imported item (kill -9 test)
	MigrateFS        migrate.FS    // replaces the disk for file checks
	MigrateRate      float64       // requests per second to the old apps (0 = default)
	// Phase 4 test hooks.
	Zone *time.Location // the household zone for the Forecast (nil = Local)
	// Phase 6 test hooks: plex.tv, its watchlist provider, the PIN approval
	// page and the Plex web app (the fakes), and SMTP roots.
	PlexTVURL, PlexDiscoverURL, PlexAuthURL, PlexWebURL string
	SMTPRootCAs                                         *x509.CertPool
	// Phase 7 test hooks: ffprobe and the sync tool (nil = the real ones on
	// PATH) and the OpenSubtitles.com API root (the fake).
	SubtitleProber   subtitles.Prober
	SubtitleSyncer   subtitles.Syncer
	OpenSubtitlesURL string
	// FileFactsPoll is how often a waiting "Read file details" job looks at
	// the clock, the pause and the imports (0 = a second; v0.3.2 tests
	// shorten it and drive the fake clock).
	FileFactsPoll time.Duration
	// Phase 8 test hooks: MusicBrainz and the Cover Art Archive (the
	// fakes) and the tag reader (nil = ffprobe, else the native reader).
	MusicBrainzURL string
	CoverArtURL    string
	// MusicBrainzTries is how many times one request meets a busy
	// MusicBrainz before it is "busy" (0 = the client's five; v0.4.3 tests).
	MusicBrainzTries int
	// TurnWait is how long a search waits for a title's turn (0 = acquire's
	// default; v0.4.4 tests shorten it, item 157 D-9).
	TurnWait time.Duration
	// SubtitleTurnWait is how long a subtitle write waits for its title's
	// turn before it's left for the next run (0 = 30 s; item 156 M-2).
	SubtitleTurnWait time.Duration
	// CgroupDir is where the container's cgroup files are read (""
	// = /sys/fs/cgroup; v0.4.3 tests give fake ones).
	CgroupDir string
	// MoveDisk is the file work of moving titles to another root folder
	// (item 104; zero = the disk; v0.4.3 tests make it fail or cross disks).
	MoveDisk    bulk.Disk
	AudioReader audio.Reader
	// v0.4.0 test hook: the network interfaces the VPN guard sees (nil =
	// the machine's own).
	NetInterfaces func() ([]autopilot.NetInterface, error)
}

// App is the running set of services.
type App struct {
	Config        config.Config
	Logs          *logging.Logging
	Log           *slog.Logger
	Clock         clock.Clock
	DB            *db.DB
	Secrets       *secrets.Store
	Settings      *settings.Store
	Bus           *events.Bus
	Jobs          *jobs.Queue
	Auth          *auth.Service
	Scheduler     *scheduler.Scheduler
	API           *api.Server
	Profiles      *library.Profiles
	Films         *library.Films
	Series        *library.Series
	TMDB          *tmdb.Client
	Images        *images.Cache
	Indexers      *indexers.Service
	Downloads     *downloads.Service
	Importer      *importer.Importer
	Items         *itemlock.Locks // one turn per title for searches, imports and moves (item 157 D-9)
	Acquire       *acquire.Service
	Migrate       *migrate.Service
	Forecast      *forecast.Service
	Users         *users.Service
	Media         *mediaserver.Service
	Requests      *requests.Service
	Discover      *discover.Service     // F2
	PosterColours *postercolour.Service // F3, v0.2.2
	Notify        *notify.Service
	Subtitles     *subtitles.Service
	// FileFacts reads what film and episode files are, read-only (v0.3.2).
	FileFacts *filefacts.Service
	// Phase 8.
	MusicBrainz *musicbrainz.Client
	Covers      *coverart.Cache
	Music       *library.Music
	// Phase 9: backups, and the backup restored at this start (if any).
	Backups  *backup.Service
	Restored *backup.Manifest
	// PreUpdateBackup names the backup taken because the version changed.
	PreUpdateBackup string
	Health          *health.Registry
	// Autopilot rescues stalled downloads, heals held-up imports and guards
	// the VPN (v0.4.0).
	Autopilot *autopilot.Service
	// Bulk is F29: many titles changed together (v0.4.1).
	Bulk *bulk.Service
	// Found is "Found on disk" (item 97, v0.4.1).
	Found   *found.Service
	Inbox   *inbox.Service // the music inbox (its mode is a setting, Off by default)
	Updates *update.Checker
	Sampler *system.Sampler
	// Folders checks root folders and the bin, writing test files only when
	// due (field notes item 61).
	Folders *system.Folders
	probed  *probed

	opts    Options
	restart chan struct{}
	// droppedSeen is the bus's dropped-event count at the last hourly look.
	droppedSeen atomic.Uint64
	// rescore keeps files' scores in step with format and profile changes.
	rescore rescorer
}

// ErrRestart is returned by Serve when a restart was asked for (a restore,
// or the System screen's Restart button); main builds the app again.
var ErrRestart = errors.New("restart requested")

// RequestRestart asks Serve to stop and return ErrRestart.
func (a *App) RequestRestart() {
	select {
	case a.restart <- struct{}{}:
	default:
	}
}

// Build opens the database, runs migrations and wires every service.
func Build(ctx context.Context, cfg config.Config, o Options) (*App, error) {
	level, err := config.ParseLevel(cfg.LogLevel)
	if err != nil {
		return nil, err
	}
	logs, err := logging.New(logging.Options{Level: level, Format: cfg.LogFormat, LogDir: cfg.LogDir(), Stdout: o.Stdout})
	if err != nil {
		return nil, fmt.Errorf("logging: %w", err)
	}
	a := &App{Config: cfg, Logs: logs, Log: logs.Logger, opts: o}
	fail := func(err error) (*App, error) {
		a.Close()
		return nil, err
	}

	switch {
	case o.Clock != nil:
		a.Clock = o.Clock
	case !cfg.FakeNow.IsZero():
		a.Clock = clock.NewOffset(cfg.FakeNow)
		a.Log.Warn("development clock in use", "starts_at", cfg.FakeNow)
	default:
		a.Clock = clock.Real{}
	}

	a.restart = make(chan struct{}, 1)
	paths := backup.Paths{ConfigDir: cfg.ConfigDir, DB: cfg.DBPath(), Key: cfg.SecretKeyPath(), ConfigFile: filepath.Join(cfg.ConfigDir, "config.yaml")}
	// A restore staged before the last restart is swapped in before the
	// database opens (phase 9).
	if a.Restored, err = backup.ApplyPending(ctx, paths, a.Log); err != nil {
		return fail(err)
	}
	if a.DB, err = db.Open(ctx, cfg.DBPath()); err != nil {
		return fail(err)
	}
	a.Backups = &backup.Service{DB: a.DB, Clock: a.Clock, Log: a.Log, Dir: filepath.Join(cfg.ConfigDir, "backups"), Paths: paths,
		Version: o.Version, Commit: o.Commit, Restart: a.RequestRestart}
	if err := a.preUpdateBackup(ctx); err != nil {
		return fail(err)
	}
	if err := a.DB.Migrate(ctx, a.Log); err != nil {
		return fail(err)
	}
	if err := backup.RecordVersion(ctx, a.DB.SQL, o.Version, a.Clock.Now().UnixMilli()); err != nil {
		return fail(err)
	}
	key, err := secrets.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		return fail(err)
	}
	if a.Secrets, err = secrets.New(a.DB, key, logs.Redactor, a.Clock); err != nil {
		return fail(err)
	}
	if err := a.Secrets.RegisterAll(ctx); err != nil {
		return fail(err)
	}
	hostPaths := cfg.HostPaths()
	if o.HostPaths != nil {
		hostPaths = o.HostPaths
	}
	a.Settings = settings.New(a.DB, a.Clock)
	a.Settings.RecycleDefault = strings.TrimRight(filepath.ToSlash(cfg.MediaDir), "/") + "/_recycle"
	a.Settings.FoundDefault = cfg.FoundOnDisk
	a.Backups.Keep = func(ctx context.Context) int {
		v, _ := a.Settings.System(ctx)
		return v.BackupKeep
	}
	a.Backups.Redact = a.redactSecrets
	// F21: scheduled backups are copied off-site when the owner says so.
	a.Backups.Offsite = func(ctx context.Context) backup.OffsiteConfig {
		v, _ := a.Settings.System(ctx)
		return backup.OffsiteConfig{On: v.OffsiteMode == settings.OffsiteAutomatic, Dir: v.OffsiteDir, Keep: v.OffsiteKeep}
	}
	a.Bus = events.New(a.Clock.Now)
	a.Jobs = jobs.New(a.DB, a.Bus, a.Clock, a.Log, nil)
	argon := auth.DefaultArgon2
	if o.Argon != nil {
		argon = *o.Argon
	}
	if a.Auth, err = auth.New(a.DB, a.Secrets, a.Clock, a.Log, argon); err != nil {
		return fail(err)
	}
	if err := a.Auth.EnsureAPIKey(ctx); err != nil {
		return fail(err)
	}
	a.Profiles = &library.Profiles{DB: a.DB, Clock: a.Clock, Settings: a.Settings}
	if err := a.Profiles.EnsureDefaults(ctx); err != nil {
		return fail(err)
	}
	a.TMDB = tmdb.New(func(ctx context.Context) string {
		k, _ := a.Secrets.Get(ctx, TMDBKeyRef)
		return k
	}, &dbCache{db: a.DB, clock: a.Clock})
	if cfg.TMDBURL != "" {
		a.TMDB.BaseURL = cfg.TMDBURL
	}
	if o.TMDBBaseURL != "" {
		a.TMDB.BaseURL = o.TMDBBaseURL
	}
	a.TMDB.Language = func(ctx context.Context) string {
		g, _ := a.Settings.General(ctx)
		return g.Metadata.Language
	}
	imgBase := tmdb.ImageBaseURL
	if cfg.TMDBImageURL != "" {
		imgBase = cfg.TMDBImageURL
	}
	if o.ImageBaseURL != "" {
		imgBase = o.ImageBaseURL
	}
	a.Images = images.New(filepath.Join(cfg.ConfigDir, "cache", "images"), imgBase)
	a.Items = &itemlock.Locks{Log: a.Log}
	a.Films = &library.Films{DB: a.DB, Clock: a.Clock, TMDB: a.TMDB, Settings: a.Settings, Profiles: a.Profiles, Bus: a.Bus, Log: a.Log, Items: a.Items}
	a.Series = &library.Series{DB: a.DB, Clock: a.Clock, TMDB: a.TMDB, Settings: a.Settings, Profiles: a.Profiles, Bus: a.Bus, Log: a.Log, Items: a.Items}
	a.Indexers = indexers.New(a.DB, a.Secrets, a.Clock, a.Bus, a.Log)
	a.Indexers.Settings = a.Settings
	a.Indexers.DefinitionsDir = filepath.Join(cfg.ConfigDir, "definitions")
	a.Indexers.BundledDir = indexerDefinitions(cmp.Or(o.IndexerDefinitions, cfg.IndexerDefinitions))
	a.Downloads = downloads.New(a.DB, a.Secrets, a.Clock, a.Bus, a.Log, a.Jobs)
	a.Downloads.HostPaths = hostPaths
	a.Downloads.FetchRelease = a.Indexers.Fetch
	a.Downloads.CheckLink = a.Indexers.CheckLink
	a.Jobs.Register(jobs.Kind{Name: "indexer_health", Label: "Indexer health", Pool: "search", Handler: a.indexerHealth})
	if o.PollActive > 0 {
		a.Downloads.PollActive, a.Downloads.PollIdle = o.PollActive, o.PollActive
	}
	if o.UnguardedHTTP {
		// Tests talk to httptest servers on loopback only; the guard
		// already allows loopback, so this only shortens timeouts.
		a.Indexers.Timeout = 5 * time.Second
	}
	freeSpace := o.FreeSpace
	if freeSpace == nil {
		freeSpace = func(p string) (int64, error) {
			_, free, err := system.DiskUsage(nearestExisting(p))
			return int64(free), err //nolint:gosec // free space fits in int64
		}
	}
	a.Acquire = &acquire.Service{DB: a.DB, Clock: a.Clock, Log: a.Log, Films: a.Films, Series: a.Series, Profiles: a.Profiles,
		Indexers: a.Indexers, Downloads: a.Downloads, FreeSpace: freeSpace, Items: a.Items, TurnWait: o.TurnWait}
	// Searches queued again after missing indexers (v0.2.5) run after any
	// other search job, and at most acquire.MaxQueuedRetries wait at once:
	// beyond that the next missing search covers them, so an indexer back
	// from a long rest isn't met by a pile of searches all at once.
	a.Acquire.Retry = func(ctx context.Context, kind string, args map[string]any, at time.Time) (bool, error) {
		if n, err := a.DB.Q.CountQueuedRetries(ctx); err != nil || n >= acquire.MaxQueuedRetries {
			return false, err
		}
		_, _, err := a.Jobs.Enqueue(ctx, kind, args, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, RunAfter: at, Priority: -1})
		return err == nil, err
	}
	a.Importer = &importer.Importer{DB: a.DB, Clock: a.Clock, Settings: a.Settings, Films: a.Films, Series: a.Series, Profiles: a.Profiles,
		Downloads: a.Downloads, Bus: a.Bus, Log: a.Log, FreeSpace: freeSpace, Link: o.Link, Rename: o.Rename, Items: a.Items}
	// Episode files TMDB renumbered take their new names after a refresh.
	a.Series.RenameRenumbered = func(ctx context.Context, id int64) {
		if _, err := a.Importer.RenameRenumbered(ctx, id); err != nil {
			a.Log.Warn("rename the episode files TMDB renumbered", "series_id", id, "err", err)
		}
	}
	a.buildMusic()
	a.Forecast = &forecast.Service{DB: a.DB, Clock: a.Clock, Series: a.Series, Films: a.Films, Profiles: a.Profiles,
		Indexers: a.Indexers, Bus: a.Bus, Log: a.Log, Zone: o.Zone, Settings: a.Settings, FreeSpace: freeSpace}
	a.Forecast.Register(a.Jobs)
	(&acquire.Jobs{S: a.Acquire, Importer: a.Importer, Settings: a.Settings, Bus: a.Bus, AfterRefresh: a.evaluateStorms, Refreshed: a.refreshed,
		FoundOnDisk: a.foundScan}).Register(a.Jobs)
	a.Migrate = &migrate.Service{DB: a.DB, Secrets: a.Secrets, Settings: a.Settings, Profiles: a.Profiles, Jobs: a.Jobs,
		Bus: a.Bus, Clock: a.Clock, Log: a.Log, Client: migrate.NewClient(30*time.Second, !o.UnguardedHTTP),
		FS: o.MigrateFS, ItemDelay: o.MigrateItemDelay, AfterRun: a.afterImport, HostPaths: hostPaths}
	if o.MigrateRate > 0 {
		a.Migrate.Client.SetRate(o.MigrateRate, int(o.MigrateRate))
	}
	a.Migrate.Register(a.Jobs)
	// Indexers that still read through Prowlarr's feed (field notes item 9).
	a.Indexers.ProwlarrRoutes = a.prowlarrRoutes
	a.Migrate.RegisterSeries(a.Jobs)
	a.Migrate.RegisterArtists(a.Jobs)
	a.Migrate.AfterSeries = func(ctx context.Context) []string {
		return append(a.consumeSubtitles(ctx), a.refreshAfterImport(ctx)...)
	}
	(&system.Builtins{DB: a.DB, Auth: a.Auth, Clock: a.Clock, SelfTestStep: o.SelfTestStep, Extra: a.housekeeping}).Register(a.Jobs)
	a.Backups.Register(a.Jobs)
	a.buildHousehold(imgBase)
	if err := a.buildSubtitles(); err != nil {
		return fail(err)
	}
	a.buildAutopilot()
	a.buildBulk()
	a.buildInbox()
	a.buildHealth()
	a.Health.Provide(a.renumberedChecks)
	a.Updates = update.New(o.Version, a.Clock.Now)
	a.restoreUpdateResult(ctx)
	a.PosterColours = &postercolour.Service{DB: a.DB, Images: a.Images, Jobs: a.Jobs, Clock: a.Clock, Log: a.Log}
	a.PosterColours.Register(a.Jobs)
	a.Jobs.Register(jobs.Kind{Name: "update_check", Label: "Update check", Pool: "system", Handler: a.updateCheck})
	a.registerCollections()
	a.registerRescore()
	a.Sampler = system.NewSampler()
	a.Folders = system.NewFolders()
	a.Scheduler = scheduler.New(a.DB, a.Jobs, a.Bus, a.Clock, a.Log, scheduler.Defaults)
	a.Scheduler.FirstRun = o.ScheduleFirstRun
	if err := a.Scheduler.Ensure(ctx); err != nil {
		return fail(err)
	}

	// Bind and port saved on Settings · General apply unless an environment
	// variable pins them.
	if saved, _ := a.DB.Q.GetSettingUpdatedAt(ctx, settings.KeyGeneral); saved > 0 {
		if g, err := a.Settings.General(ctx); err == nil {
			if _, pinned := a.Config.FromEnv["port"]; !pinned {
				a.Config.Port = g.Server.Port
			}
			if _, pinned := a.Config.FromEnv["bind"]; !pinned {
				a.Config.Bind = g.Server.Bind
			}
		}
	}

	radarr := radarrv3.New(radarrv3.Deps{
		DB: a.DB, Clock: a.Clock, Log: a.Log, Films: a.Films, Profiles: a.Profiles, Downloads: a.Downloads, Jobs: a.Jobs,
		Settings: a.Settings, Started: a.Clock.Now(), URLBase: a.Config.URLBase, IsAdmin: api.IsAdmin,
		Folders: a.Folders,
		Instance: func(ctx context.Context) string {
			g, _ := a.Settings.General(ctx)
			return g.Server.InstanceName
		},
	})
	sonarr := sonarrv3.New(sonarrv3.Deps{
		DB: a.DB, Clock: a.Clock, Log: a.Log, Series: a.Series, Profiles: a.Profiles, Downloads: a.Downloads, Acquire: a.Acquire,
		Jobs: a.Jobs, Settings: a.Settings, Radarr: radarr, Started: a.Clock.Now(), URLBase: a.Config.URLBase, IsAdmin: api.IsAdmin,
		Zone:    o.Zone,
		Folders: a.Folders,
		Instance: func(ctx context.Context) string {
			g, _ := a.Settings.General(ctx)
			return g.Server.InstanceName
		},
	})
	feedsH := feeds.New(feeds.Deps{Indexers: a.Indexers, Secrets: a.Secrets, Log: a.Log, Now: a.Clock.Now, Version: o.Version,
		BaseURL: func(r *http.Request) string { return a.API.BaseURL(r) }, Authorized: api.IsAdmin})
	prowlarr := prowlarrv1.New(prowlarrv1.Deps{Indexers: a.Indexers, Feeds: feedsH, Started: a.Clock.Now(), URLBase: a.Config.URLBase, Now: a.Clock.Now,
		Instance: func(ctx context.Context) string {
			g, _ := a.Settings.General(ctx)
			return g.Server.InstanceName
		},
	})
	a.API = api.New(api.Deps{
		Config: a.Config, Log: a.Log, DB: a.DB, Auth: a.Auth, Settings: a.Settings, Jobs: a.Jobs,
		Scheduler: a.Scheduler, Bus: a.Bus, Clock: a.Clock, Version: o.Version, Commit: o.Commit,
		Web: o.Web, Heartbeat: o.Heartbeat,
		Secrets: a.Secrets, Profiles: a.Profiles, Films: a.Films, Images: a.Images, Indexers: a.Indexers,
		Downloads: a.Downloads, Importer: a.Importer, Acquire: a.Acquire, TMDB: a.TMDB, TMDBKeyRef: TMDBKeyRef,
		Radarr: radarr, Migrate: a.Migrate, Series: a.Series, Forecast: a.Forecast, Sonarr: sonarr,
		Feeds: feedsH, Prowlarr: prowlarr,
		Users: a.Users, Requests: a.Requests, Media: a.Media, Notify: a.Notify,
		Subtitles: a.Subtitles, Music: a.Music, FileFacts: a.FileFacts,
		Backups: a.Backups, Health: a.Health, Updates: a.Updates, Sampler: a.Sampler, Logs: a.Logs,
		Restart: a.RequestRestart, Restored: a.Restored,
		Discover: a.Discover, PosterColours: a.PosterColours,
		Folders: a.Folders, Autopilot: a.Autopilot, Bulk: a.Bulk, Found: a.Found, Inbox: a.Inbox,
	})
	return a, nil
}

// StartWork starts the job workers and the scheduler; they stop when ctx
// is cancelled. Call WaitWork afterwards.
func (a *App) StartWork(ctx context.Context) error {
	// Imports cut short by the last shutdown go back to the queue before
	// any worker can meet a download still marked "importing".
	if n, err := a.Downloads.ResumeImports(ctx); err != nil {
		return err
	} else if n > 0 {
		a.Log.Info("resumed interrupted imports", "count", n)
	}
	// A music inbox filing or Undo a stop left part-way is put right
	// before anything else runs, whatever the inbox's mode.
	a.recoverInbox(ctx)
	if err := a.Jobs.Start(ctx); err != nil {
		return err
	}
	go a.Scheduler.Run(ctx)
	a.Autopilot.StartSizeCheck(ctx)
	go a.Downloads.Run(ctx)
	go a.Autopilot.Run(ctx)
	go a.Sampler.Run(ctx)
	// The health probes (folders, clients, media servers) run once at
	// start, so System has every check before the first 5-minute run.
	if _, _, err := a.Jobs.Enqueue(ctx, "health_checks", nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err != nil && ctx.Err() == nil {
		a.Log.Warn("queue the first health checks", "err", err)
	}
	go a.stormsOnChange(ctx)
	go a.fitOnChange(ctx)
	// Series an earlier import carried (before phase 4) come in now.
	a.Migrate.QueueSeries(ctx)
	// Artists it carried come in now (phase 8); their track lists follow
	// from MusicBrainz.
	a.Migrate.QueueArtists(ctx)
	// Indexer proxies it carried (FlareSolverr) come in now (phase 5).
	if _, err := a.Indexers.ConsumeCarried(ctx); err != nil {
		a.Log.Warn("carried indexer proxies", "err", err)
	}
	a.startHousehold(ctx)
	// v0.3.2: films from before collections were stored get theirs read once.
	a.QueueFilmCollections(ctx)
	// v0.4.3: files scored at grab time are scored again once (audit R1-8).
	a.QueueRescoreOnce(ctx)
	// v0.4.4: an upgraded library's titles get their spoken languages once (181a).
	a.QueueSpokenRefreshOnce(ctx)
	// Phase 7: a subtitle search after each import; Bazarr profiles an
	// earlier import carried come in now.
	go a.Subtitles.Run(ctx)
	a.consumeSubtitles(ctx)
	return nil
}

// WaitWork blocks until job workers have stopped.
func (a *App) WaitWork() { a.Jobs.Wait() }

// Close releases the database and log file, once any music inbox filing
// under way has finished.
func (a *App) Close() {
	if a.Inbox != nil {
		a.Inbox.Close()
	}
	if a.DB != nil {
		_ = a.DB.Close()
	}
	if a.Logs != nil {
		_ = a.Logs.Close()
	}
}

// Serve runs the HTTP server until ctx is cancelled, then shuts down
// gracefully (HTTP first, then jobs).
func (a *App) Serve(ctx context.Context) error {
	srv := &http.Server{
		Addr:              a.Config.Addr(),
		Handler:           a.API.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second, // SSE clears its own deadline
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(a.Log.Handler(), slog.LevelWarn),
		BaseContext:       func(net.Listener) context.Context { return api.Lifetime(ctx) },
	}
	workCtx, stopWork := context.WithCancel(context.Background())
	defer func() {
		stopWork()
		a.WaitWork()
	}()
	if err := a.StartWork(workCtx); err != nil {
		return err
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w (is another copy running, or is the port taken?)", srv.Addr, err)
	}
	a.Log.Info("StayArrwhile started", "version", a.opts.Version, "addr", srv.Addr, "url_base", a.Config.URLBase,
		"config", a.Config.ConfigDir, "web_embedded", a.opts.Web != nil)

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	restarting := false
	select {
	case <-ctx.Done():
		a.Log.Info("shutting down")
	case <-a.restart:
		a.Log.Info("restarting")
		restarting = true
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
	}
	// Event streams never go idle on their own; end them so Shutdown
	// only waits for ordinary requests.
	a.API.CloseStreams()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		a.Log.Warn("http shutdown", "err", err)
	}
	a.Log.Info("stopped")
	if restarting {
		return ErrRestart
	}
	return nil
}

// updateCheck runs the opt-in release check: one GET to the address the
// owner gave, only when the check is on.
func (a *App) updateCheck(ctx context.Context, r *jobs.Run) error {
	st, err := a.Settings.System(ctx)
	if err != nil {
		return err
	}
	if !st.UpdateCheck || st.UpdateURL == "" {
		a.Updates.Off()
		r.Progress(ctx, 1, "The update check is off; nothing was fetched")
		return nil
	}
	res := a.Updates.Check(ctx, st.UpdateURL)
	// Kept across restarts (item 100): the job runs once a day.
	if err := a.Settings.SaveJSON(ctx, updateResultKey, res); err != nil {
		a.Log.Warn("couldn't keep the update check's result", "err", err)
	}
	switch {
	case res.Problem != "":
		r.Progress(ctx, 1, res.Problem)
	case res.Newer:
		a.Log.Info("a newer release is out", "current", res.Current, "latest", res.Latest)
		r.Progress(ctx, 1, res.Latest+" is out (you're on "+res.Current+")")
	default:
		r.Progress(ctx, 1, "You're on the latest release ("+res.Current+")")
	}
	return nil
}

// updateResultKey keeps the last update check's result (item 100).
const updateResultKey = "update.last"

// restoreUpdateResult takes back the update check's last result, so the
// Updates row says when it was last checked from the first minute.
func (a *App) restoreUpdateResult(ctx context.Context) {
	var r update.Result
	if err := a.Settings.LoadJSON(ctx, updateResultKey, &r); err != nil {
		a.Log.Warn("couldn't read the update check's last result", "err", err)
		return
	}
	a.Updates.Restore(r)
}

// preUpdateBackup takes a backup when this version differs from the one
// that last ran, before any migration touches the database. If migrations
// are pending and the backup fails, the app doesn't start: nothing is
// changed without a way back.
func (a *App) preUpdateBackup(ctx context.Context) error {
	name, err := a.Backups.PreUpdate(ctx)
	if name != "" {
		a.PreUpdateBackup = name
		a.Log.Info("pre-update backup taken", "name", name, "version", a.opts.Version)
	}
	if err == nil {
		return nil
	}
	latest, lerr := db.LatestMigration()
	have, herr := a.DB.SchemaVersion(ctx)
	if lerr == nil && herr == nil && have >= latest {
		a.Log.Error("the pre-update backup failed; no database changes are pending, so starting anyway", "err", err)
		return nil
	}
	return fmt.Errorf("%w; the database needs upgrading and StayArrwhile won't change it without a backup. Free some space in %s and start again", err, a.Config.ConfigDir)
}

// redactSecrets gives each stored secret's display form for backups'
// settings export.
func (a *App) redactSecrets(ctx context.Context, refs []string) map[string]string {
	out := make(map[string]string, len(refs))
	for _, r := range refs {
		if v, err := a.Secrets.Get(ctx, r); err == nil {
			out[r] = logging.Mask(v)
		}
	}
	return out
}
