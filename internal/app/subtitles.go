package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/fetchguard"
	"github.com/stayarrwhile/stayarrwhile/internal/filefacts"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles/opensubtitles" // registers the OpenSubtitles.com provider
)

// buildSubtitles wires phase 7: subtitle profiles, providers, ffprobe and
// the sync tool, and the search jobs.
func (a *App) buildSubtitles() error {
	cfg, o := a.Config, a.opts
	zone := o.Zone
	if zone == nil {
		zone = cfg.Location
	}
	// One ffprobe for the file facts and the embedded subtitles (v0.3.2).
	// It reads through filefacts, the one reader and writer of what a file
	// is: an import's files right away, the rest of the library a few files
	// a minute ("Read file details").
	var prober subtitles.Prober = subtitles.FFprobe{Path: cfg.FFprobePath}
	if o.SubtitleProber != nil {
		prober = o.SubtitleProber
	}
	a.FileFacts = &filefacts.Service{DB: a.DB, Clock: a.Clock, Settings: a.Settings, Jobs: a.Jobs, Bus: a.Bus, Log: a.Log,
		Prober: prober, Importing: a.Importer.Active, Poll: o.FileFactsPoll}
	a.FileFacts.Register(a.Jobs)
	if err := a.FileFacts.Load(context.Background()); err != nil {
		return err
	}
	a.Importer.AfterFiles = a.FileFacts.Queue
	// Item 174: an import's audio languages, read before it is placed, and
	// kept as the placed file's facts.
	a.Importer.Probe, a.Importer.KnownFacts = prober.Probe, a.FileFacts.Known
	// Gentle paces the audio read (Background work, field notes item 58).
	var syncer subtitles.Syncer = subtitles.Alass{Path: cfg.AlassPath, FFmpeg: cfg.FFmpegPath, Gentle: a.Settings.Gentle}
	if o.SubtitleSyncer != nil {
		syncer = o.SubtitleSyncer
	}
	// A provider hands out addresses (OpenSubtitles' API host for the
	// account, its download links): they reach this machine or the local
	// network only at the provider's address set up here (fetchguard).
	osURL := firstOf(o.OpenSubtitlesURL, cfg.OpenSubtitlesURL)
	osHTTP := httpx.NewClient(30*time.Second, !o.UnguardedHTTP)
	osHTTP.Transport = (&fetchguard.Transports{}).For(osHTTP.Transport, firstOf(osURL, opensubtitles.DefaultBaseURL))
	a.Subtitles = &subtitles.Service{DB: a.DB, Secrets: a.Secrets, Settings: a.Settings, Clock: a.Clock, Bus: a.Bus, Jobs: a.Jobs,
		Log: a.Log, Zone: zone, Prober: prober, Facts: a.FileFacts, Syncer: syncer, Recycle: a.Importer.Recycle,
		HTTP: osHTTP, OpenSubtitlesURL: osURL,
		Version: o.Version,
		// v0.4.0, item 64: work files on the app's own disk, never in the library.
		WorkDir: filepath.Join(cfg.ConfigDir, "cache", "subtitle-work"),
		// Item 156 M-2: a subtitle is written in the title's turn, so never
		// into a folder being moved.
		Items: a.Items, TurnWait: o.SubtitleTurnWait}
	a.Subtitles.Register(a.Jobs)
	return a.Subtitles.EnsureDefaults(context.Background())
}

// consumeSubtitles brings in Bazarr profiles an import carried.
func (a *App) consumeSubtitles(ctx context.Context) []string {
	notes, err := a.Subtitles.ConsumeCarried(ctx, a.Migrate.PendingSeries(ctx) > 0)
	if err != nil {
		a.Log.Warn("carried subtitle profiles", "err", err)
	}
	return notes
}
