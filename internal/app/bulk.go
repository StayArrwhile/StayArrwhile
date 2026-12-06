package app

import (
	"context"
	"fmt"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/bulk"
	"github.com/stayarrwhile/stayarrwhile/internal/found"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// buildBulk wires F29's bulk changes (v0.4.1): the library services do the
// per-title work, the importer's recycle bin takes deleted files.
func (a *App) buildBulk() {
	a.Bulk = &bulk.Service{DB: a.DB, Clock: a.Clock, Log: a.Log, Bus: a.Bus, Profiles: a.Profiles, Films: a.Films, Jobs: a.Jobs,
		Recycle: a.Importer.Recycle, UpgradeBatch: 20, UpgradeEvery: 12 * time.Hour, MissingEvery: 6 * time.Hour,
		Do: bulk.Refresher{
			Film:         func(ctx context.Context, id int64) error { _, err := a.Films.Refresh(ctx, id); return err },
			Series:       func(ctx context.Context, id int64) error { _, err := a.Series.Refresh(ctx, id); return err },
			DeleteFilm:   func(ctx context.Context, id int64) error { _, err := a.Films.Delete(ctx, id); return err },
			DeleteSeries: func(ctx context.Context, id int64) error { _, err := a.Series.Delete(ctx, id); return err },
		}}
	if a.Music != nil {
		a.Bulk.Do.Artist = func(ctx context.Context, id int64) error { _, err := a.Music.Refresh(ctx, id); return err }
		a.Bulk.Do.DeleteArtist = a.Music.Delete
	}
	// Item 156 M-3: a removal waits for the title's turn, and a title being
	// moved isn't removed.
	a.Bulk.Do.Removing = func(ctx context.Context, kind string, id int64) (func(), error) {
		switch kind {
		case bulk.Films:
			return a.Films.Removing(ctx, id)
		case bulk.Series:
			return a.Series.Removing(ctx, id)
		}
		if a.Music == nil {
			return func() {}, nil
		}
		return a.Music.Removing(ctx, id)
	}
	// Moving titles to another root folder (item 104): imports for a title
	// wait while it moves, the media servers look again afterwards, and a
	// copy stops at the free-space floor.
	a.Bulk.Disk = a.opts.MoveDisk
	if a.Bulk.Disk.FreeSpace == nil && a.opts.FreeSpace != nil {
		a.Bulk.Disk.FreeSpace = a.opts.FreeSpace
	}
	a.Bulk.LockItem = a.Items.Lock
	a.Bulk.Floor = func(ctx context.Context) int64 {
		mm, err := a.Settings.MediaManagement(ctx)
		if err != nil {
			return 0
		}
		return int64(mm.FreeSpaceFloorGB) << 30
	}
	if a.Media != nil {
		a.Bulk.Refresh = func(ctx context.Context, title string, files []string) { a.Media.RefreshFiles(ctx, title, files) }
	}
	a.Films.MoveFolder = a.Bulk.MoveFolder
	a.Series.MoveFolder = a.Bulk.MoveFolder
	a.Bulk.Register(a.Jobs)
	a.Found = &found.Service{DB: a.DB, Clock: a.Clock, Log: a.Log, Bus: a.Bus, Settings: a.Settings, Films: a.Films, Series: a.Series,
		LookupFilm: a.Films.Lookup, LookupSeries: a.Series.Lookup, Keep: a.keepTitle}
	if a.Music != nil {
		// A found artist folder (item 105): matched and added like one from
		// Music, its files linked where they are, then refreshed at
		// MusicBrainz's pace.
		a.Found.Music, a.Found.LookupArtist = a.Music, a.Music.Lookup
		// Item 148: every artist refresh takes in the albums already in
		// the artist's folder.
		a.Music.TakeInFolder = a.Found.TakeInArtistFolder
		a.Found.RefreshArtist = func(ctx context.Context, id int64) {
			if _, _, err := a.Jobs.Enqueue(ctx, "refresh_artist", map[string]any{"artistId": id},
				jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10}); err != nil {
				a.Log.Warn("found on disk: queue the artist's refresh", "artist_id", id, "err", err)
			}
		}
	}
	if a.Importer != nil {
		a.Found.Audio = a.Importer.Audio
	}
	a.Found.Items = a.Items // D-9's class: recording a title's files takes its turn, never without bound (182.4, 182.5)
	a.Found.Register(a.Jobs)
}

// foundScan runs Found on disk after the disk scan's own checks and sums
// it up for the scan's line.
func (a *App) foundScan(ctx context.Context) string {
	if a.Found == nil {
		return ""
	}
	if a.Inbox != nil {
		a.Inbox.QueueLook(ctx, a.Jobs, jobs.TriggerSystem) // the music inbox, on MusicBrainz's pace
	}
	sum, err := a.Found.Scan(ctx)
	if err != nil {
		a.Log.Warn("found on disk", "err", err)
		return " · found on disk: " + err.Error()
	}
	out := ""
	if n := a.Found.CountNew(ctx); n > 0 {
		out += fmt.Sprintf(" · %d found on disk", n)
	}
	if sum.Added > 0 {
		out += fmt.Sprintf(" · %d added from disk", sum.Added)
	}
	return out
}
