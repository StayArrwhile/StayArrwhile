package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/config"
	"github.com/stayarrwhile/stayarrwhile/internal/discover"
	"github.com/stayarrwhile/stayarrwhile/internal/forecast"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver/plex"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/notify"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// JobRequestSync is the scheduled request sync.
const JobRequestSync = "request_sync"

// buildHousehold wires phase 6: users, media servers, requests and
// notifications.
func (a *App) buildHousehold(imgBase string) {
	cfg, o := a.Config, a.opts
	zone := o.Zone
	if zone == nil {
		zone = cfg.Location
	}
	hc := httpx.NewClient(15*time.Second, !o.UnguardedHTTP)
	a.Users = &users.Service{DB: a.DB, Clock: a.Clock, Settings: a.Settings, Profiles: a.Profiles, Log: a.Log, Zone: zone}
	a.Media = &mediaserver.Service{DB: a.DB, Secrets: a.Secrets, Settings: a.Settings, Clock: a.Clock, Bus: a.Bus, Log: a.Log,
		HTTP: hc, Version: o.Version, PlexWebURL: firstOf(o.PlexWebURL, cfg.PlexWebURL), HostPaths: hostPathsOf(cfg, o),
		PlexTV: &plex.TV{BaseURL: firstOf(o.PlexTVURL, cfg.PlexTVURL), DiscoverURL: firstOf(o.PlexDiscoverURL, cfg.PlexDiscoverURL),
			AuthURL: firstOf(o.PlexAuthURL, cfg.PlexAuthURL), HTTP: httpx.NewClient(20*time.Second, false)}}
	a.Requests = &requests.Service{DB: a.DB, Clock: a.Clock, Bus: a.Bus, Log: a.Log, Users: a.Users, Films: a.Films, Series: a.Series,
		TMDB: a.TMDB, Jobs: a.Jobs, Zone: zone}
	// F2: Discover lists cinemas and digital releases for the household's
	// region (the certification country).
	if a.TMDB.Region == nil {
		a.TMDB.Region = a.Users.Country
	}
	a.Discover = &discover.Service{DB: a.DB, TMDB: a.TMDB, Requests: a.Requests, Users: a.Users, Clock: a.Clock}
	// Logo art (v0.3.2): used only when it reads on a dark ground. Each
	// logo is fetched into the artwork cache and looked at once.
	var logos sync.Map
	a.Discover.LogoReads = func(ctx context.Context, path string) bool {
		if v, ok := logos.Load(path); ok {
			return v.(bool)
		}
		local, err := a.Images.Path(ctx, "w500", strings.TrimPrefix(path, "/"))
		if err != nil {
			return false // not remembered: tried again next time
		}
		ok := discover.LogoReadable(local)
		logos.Store(path, ok)
		return ok
	}
	imageBase := ""
	if imgBase == tmdb.ImageBaseURL {
		imageBase = imgBase
	}
	a.Notify = &notify.Service{DB: a.DB, Secrets: a.Secrets, Settings: a.Settings, Clock: a.Clock, Bus: a.Bus, Log: a.Log,
		Users: a.Users, Media: a.Media, HTTP: hc, Zone: zone, ImageBase: imageBase, RootCAs: o.SMTPRootCAs,
		PublicURL: func(ctx context.Context) string {
			g, _ := a.Settings.General(ctx)
			return g.Server.PublicURL
		},
		DigestSource: a.digestData}
	a.Jobs.Register(jobs.Kind{Name: JobRequestSync, Label: "Watchlist sync", Pool: "system", Handler: a.requestSync})
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// requestSync brings in carried Seerr requests (once), turns Plex
// watchlists into requests and moves open requests along.
func (a *App) requestSync(ctx context.Context, r *jobs.Run) error {
	var notes []string
	if a.Requests.PendingSeerr(ctx) > 0 {
		if n, _ := a.DB.Q.CountOwners(ctx); n > 0 {
			res, err := a.Requests.ConsumeSeerr(ctx)
			if err != nil {
				return fmt.Errorf("bring in Seerr requests: %w", err)
			}
			notes = append(notes, fmt.Sprintf("%d users and %d requests brought in from Seerr", res.Users, res.Requests))
		}
	}
	res, err := a.Requests.SyncWatchlists(ctx, a.Media, func(p float64, msg string) { r.Progress(ctx, p*0.8, msg) })
	if err != nil {
		return err
	}
	moved := a.Requests.ReconcileAll(ctx)
	if n := a.Requests.FillTitles(ctx, 50); n > 0 {
		notes = append(notes, fmt.Sprintf("%d request titles looked up", n))
	}
	switch res.Users {
	case 0:
		notes = append(notes, "no Plex watchlist linked")
	default:
		notes = append(notes, fmt.Sprintf("%d watchlists · %d new requests · %d “me too” · %d waiting for quota", res.Users, res.Requested, res.Voted, res.Quota))
		if res.Retry > 0 {
			notes = append(notes, fmt.Sprintf("%d to try again", res.Retry))
		}
	}
	if moved > 0 {
		notes = append(notes, fmt.Sprintf("%d requests moved on", moved))
	}
	r.Progress(ctx, 1, strings.Join(notes, " · "))
	return nil
}

// startHousehold runs phase 6's background loops.
func (a *App) startHousehold(ctx context.Context) {
	go a.Media.Run(ctx)
	go a.Requests.Run(ctx)
	go a.Notify.Run(ctx)
	// Seerr users and requests an earlier import carried come in now.
	if a.Requests.PendingSeerr(ctx) > 0 {
		if _, _, err := a.Jobs.Enqueue(ctx, JobRequestSync, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err != nil {
			a.Log.Warn("couldn't queue bringing in Seerr requests", "err", err)
		}
	}
}

type forecastItem = forecast.Item

// hostPathsOf is the share's names on other machines, as the import and
// the download clients use them (the options override the config in tests).
func hostPathsOf(cfg config.Config, o Options) []pathmatch.Alias {
	if o.HostPaths != nil {
		return o.HostPaths
	}
	return cfg.HostPaths()
}
