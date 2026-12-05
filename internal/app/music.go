package app

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/coverart"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
)

// buildMusic wires phase 8: the MusicBrainz client (one request a second,
// process-wide), the cover cache, the tag reader and the music library,
// and plugs them into search, import and the forecast.
func (a *App) buildMusic() {
	cfg, o := a.Config, a.opts
	zone := o.Zone
	if zone == nil {
		zone = cfg.Location
	}
	envURL := firstOf(o.MusicBrainzURL, cfg.MusicBrainzURL)
	mb := musicbrainz.New(musicbrainz.DefaultBaseURL)
	mb.Cache = &dbCache{db: a.DB, clock: a.Clock}
	mb.MaxAttempts = o.MusicBrainzTries
	mb.BaseURL = func(ctx context.Context) string {
		if envURL != "" {
			return envURL
		}
		g, _ := a.Settings.General(ctx)
		if u := strings.TrimSpace(g.Metadata.MusicBrainzURL); u != "" {
			return u
		}
		return musicbrainz.DefaultBaseURL
	}
	// musicbrainz.org (and the dev fakes, which play it) get one request a
	// second; a local mirror the owner names in Settings · General may go
	// faster.
	mb.Interval = func(base string) time.Duration {
		if envURL != "" || strings.Contains(strings.ToLower(base), "musicbrainz.org") {
			return time.Second
		}
		return 100 * time.Millisecond
	}
	mb.UserAgent = func() string {
		g, _ := a.Settings.General(context.Background())
		return musicbrainz.UserAgentFor(o.Version, g.Metadata.MusicBrainzContact)
	}
	a.MusicBrainz = mb
	a.Covers = coverart.New(filepath.Join(cfg.ConfigDir, "cache", "covers"), firstOf(o.CoverArtURL, cfg.CoverArtURL))
	a.Covers.UserAgent = mb.UserAgent
	a.Music = &library.Music{DB: a.DB, Clock: a.Clock, MB: mb, Covers: a.Covers, Settings: a.Settings, Profiles: a.Profiles,
		Bus: a.Bus, Log: a.Log, Zone: zone, Items: a.Items}
	var reader audio.Reader = audio.Auto{FF: &audio.FFprobe{Path: cfg.FFprobePath}}
	if o.AudioReader != nil {
		reader = o.AudioReader
	}
	a.Acquire.Music = a.Music
	a.Importer.Music = a.Music
	a.Importer.Audio = reader
	a.Downloads.AlbumArtist = func(ctx context.Context, albumID int64) int64 {
		if al, err := a.DB.Q.GetAlbum(ctx, albumID); err == nil {
			return al.ArtistID
		}
		return 0
	}
	a.Indexers.MusicWanted = func(ctx context.Context) bool {
		n, err := a.DB.Q.CountArtists(ctx)
		return err == nil && n > 0
	}
}
