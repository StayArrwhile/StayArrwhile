package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
)

// TMDBKeyRef is where the owner's TMDB API key lives in the secret store.
const TMDBKeyRef = "tmdb.apikey"

// dbCache implements tmdb.Cache over the metadata_cache table.
type dbCache struct {
	db    *db.DB
	clock clock.Clock
}

func (c *dbCache) Get(ctx context.Context, key string) ([]byte, bool) {
	r, err := c.db.Q.GetCache(ctx, key)
	if err != nil || r.ExpiresAt < c.clock.Now().UnixMilli() {
		return nil, false
	}
	return r.Value, true
}

func (c *dbCache) Put(ctx context.Context, key string, value []byte, ttl time.Duration) {
	now := c.clock.Now()
	_ = c.db.Q.PutCache(ctx, dbgen.PutCacheParams{Key: key, Value: value, Now: now.UnixMilli(), ExpiresAt: now.Add(ttl).UnixMilli()})
}

// nearestExisting walks up from p to a directory that exists, so free
// space can be measured before a film folder is created.
func nearestExisting(p string) string {
	p = filepath.Clean(filepath.FromSlash(p))
	for {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

// housekeeping empties the recycle bin past its retention and trims the
// artwork and metadata caches.
func (a *App) housekeeping(ctx context.Context) string {
	a.reportDroppedEvents()
	// A bin that is, or holds, a root folder is never emptied (item 137,
	// W1-1): the library would go with it.
	var roots []string
	if rfs, err := a.DB.Q.ListRootFolders(ctx); err == nil {
		for _, rf := range rfs {
			roots = append(roots, rf.Path)
		}
	} else {
		a.Log.Warn("empty recycle bin: list the root folders", "err", err)
		return "the root folders couldn't be read, so the recycle bin wasn't emptied"
	}
	n, folders, err := acquire.RecycleAndCache(ctx, a.Settings, a.Clock.Now(), roots)
	var be *importer.BinError
	if errors.As(err, &be) {
		a.Log.Error("recycle bin not emptied: it holds the library", "reason", be.Msg)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		a.Log.Warn("empty recycle bin", "err", err)
	}
	// v0.4.0 (F13): the fallback bins the autopilot used, the same way.
	if mm, merr := a.Settings.MediaManagement(ctx); merr == nil && a.Autopilot != nil {
		for _, bin := range a.Autopilot.FallbackBins(ctx) {
			m, f, err := importer.EmptyRecycleBin(filepath.FromSlash(bin), a.Clock.Now(), a.Clock.Now().Add(-time.Duration(mm.RecycleDays)*24*time.Hour), roots)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				a.Log.Warn("empty a fallback recycle bin", "bin", bin, "err", err)
			}
			n, folders = n+m, folders+f
		}
	}
	if pruned, err := a.Autopilot.Prune(ctx, 90*24*time.Hour); err != nil {
		a.Log.Warn("prune the autopilot log", "err", err)
	} else if pruned > 0 {
		a.Log.Info("autopilot log pruned", "rows", pruned)
	}
	g, _ := a.Settings.General(ctx)
	pruned, err := a.Images.Prune(int64(g.Metadata.ArtworkCacheGB) << 30)
	if err != nil {
		a.Log.Warn("prune artwork cache", "err", err)
	}
	expired, err := a.DB.Q.PruneCache(ctx, a.Clock.Now().UnixMilli())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		a.Log.Warn("prune metadata cache", "err", err)
	}
	return fmt.Sprintf("%d recycled files and %d empty folders emptied · %d artwork files trimmed · %d cached lookups expired", n, folders, pruned, expired)
}

// stormsOnChange re-evaluates storm warnings when a title is added,
// changed or removed (a new 4K film, a series set to prefer packs), so the
// Forecast doesn't wait for the hourly run. The job's duplicate guard
// folds a burst of changes into one evaluation.
func (a *App) stormsOnChange(ctx context.Context) {
	sub := a.Bus.Subscribe(64, func(e events.Event) bool {
		// Phase 9: an indexer's health changing can open or clear the
		// coverage-gap warning.
		hit := e.Type == library.EventItemAdded || e.Type == library.EventItemUpdated || e.Type == library.EventItemDeleted ||
			e.Type == indexers.EventStatus
		if hit {
			// Counted as it is published (the filter runs inside Publish),
			// so a storm run already under way sees it before it finishes,
			// even before this goroutine reads the event.
			a.Forecast.Changed()
		}
		return hit
	})
	defer sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sub.C:
			if _, _, err := a.Jobs.Enqueue(ctx, "storm_warnings", nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err != nil && ctx.Err() == nil {
				a.Log.Debug("storm warnings not queued", "err", err)
			}
		}
	}
}

// evaluateStorms re-runs the storm-warning rules after a metadata refresh.
func (a *App) evaluateStorms(ctx context.Context) {
	if _, err := a.Forecast.Evaluate(ctx); err != nil {
		a.Log.Warn("storm warnings", "err", err)
	}
}

// afterImport queues a metadata refresh once an *arr import finishes, so
// artwork, dates and certifications come from TMDB rather than the old app.
func (a *App) afterImport(ctx context.Context) []string {
	proxyNotes, err := a.Indexers.ConsumeCarried(ctx)
	if err != nil {
		a.Log.Warn("carried indexer proxies", "err", err)
	}
	// Seerr users and requests come in with the next request sync (phase 6).
	if a.Requests != nil && a.Requests.PendingSeerr(ctx) > 0 {
		if _, _, err := a.Jobs.Enqueue(ctx, JobRequestSync, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err == nil {
			proxyNotes = append(proxyNotes, "Seerr users and requests are being brought in.")
		}
	}
	// Bazarr language profiles become subtitle profiles (phase 7).
	proxyNotes = append(proxyNotes, a.consumeSubtitles(ctx)...)
	// Series carried by the importer come in first; the refresh follows.
	// The migrate pool runs one job at a time, so they are queued ahead of
	// the artists (item 169: queued behind 57 artists, the library showed
	// no series for that long after "Moved in").
	seriesQueued := false
	if a.Migrate.PendingSeries(ctx) > 0 {
		if _, _, err := a.Jobs.Enqueue(ctx, migrate.JobSeries, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err == nil {
			seriesQueued = true
			proxyNotes = append(proxyNotes, "Series from Sonarr are being brought in (files linked in place); a metadata refresh follows.")
		}
	}
	// Artists carried from Lidarr come in (phase 8); their track lists
	// follow from MusicBrainz, one request a second.
	if a.Migrate.PendingArtists(ctx) > 0 {
		if _, _, err := a.Jobs.Enqueue(ctx, migrate.JobArtists, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err == nil {
			proxyNotes = append(proxyNotes, "Artists from Lidarr are being brought in (files linked in place); their track lists follow from MusicBrainz.")
		}
	}
	if seriesQueued {
		return proxyNotes // the series job refreshes when it is done
	}
	return append(proxyNotes, a.refreshAfterImport(ctx)...)
}

// refreshAfterImport queues a metadata refresh, or says what's needed for one.
func (a *App) refreshAfterImport(ctx context.Context) []string {
	if k, err := a.Secrets.Get(ctx, TMDBKeyRef); err != nil || k == "" {
		return []string{"Add your TMDB API key under Settings · General to refresh artwork and release dates; the import used what Radarr knew."}
	}
	if _, _, err := a.Jobs.Enqueue(ctx, "refresh_metadata", nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err != nil {
		a.Log.Warn("couldn't queue the metadata refresh after the import", "err", err)
		return []string{"The metadata refresh couldn't be queued; run Refresh metadata from Settings · General."}
	}
	return []string{"A metadata refresh is queued: artwork, dates and certifications update from TMDB."}
}

// indexerHealth is the scheduled indexer check: it re-tests indexers whose
// back-off has ended and prunes the call log.
func (a *App) indexerHealth(ctx context.Context, r *jobs.Run) error {
	tested, ok, err := a.Indexers.HealthCheck(ctx)
	if err != nil {
		return err
	}
	if tested == 0 {
		r.Progress(ctx, 1, "Every indexer is healthy or still resting")
		return nil
	}
	r.Progress(ctx, 1, fmt.Sprintf("Re-tested %d resting indexers · %d healthy again", tested, ok))
	return nil
}

// reportDroppedEvents says in the log when the event bus has dropped events
// since the last look (hourly, with housekeeping). A browser stream that
// fell behind is told to refetch and loses nothing; an in-process
// subscriber only drops past events.QueueLimit, which means it is stuck.
// Either way it shouldn't happen quietly (v0.2.3).
func (a *App) reportDroppedEvents() {
	total := a.Bus.Dropped()
	if seen := a.droppedSeen.Swap(total); total > seen {
		a.Log.Warn("live events were dropped for subscribers that fell behind", "since_last_check", total-seen, "total", total)
	}
}
