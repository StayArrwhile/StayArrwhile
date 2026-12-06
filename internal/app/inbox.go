package app

import (
	"context"

	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// buildInbox sets up the music inbox (public issue #93) when it's switched
// on: while it's being built, only with STAYARR_MUSIC_INBOX=1. Without
// music it has nothing to read.
func (a *App) buildInbox(on bool) {
	if !on || a.Music == nil {
		return
	}
	a.Inbox = a.inboxService()
	if a.Downloads != nil {
		a.Inbox.Busy = func(ctx context.Context, path string) (string, error) { return a.Downloads.InUse(ctx, path) }
	}
	// A filing's files are joined to their tracks by the artist's refresh,
	// as Found on disk's are.
	a.Inbox.RefreshArtist = func(ctx context.Context, id int64) {
		if _, _, err := a.Jobs.Enqueue(ctx, "refresh_artist", map[string]any{"artistId": id},
			jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: 10}); err != nil {
			a.Log.Warn("music inbox: queue the artist's refresh", "artist_id", id, "err", err)
		}
	}
	a.Inbox.Register(a.Jobs)
}

func (a *App) inboxService() *inbox.Service {
	s := &inbox.Service{DB: a.DB, Clock: a.Clock, Log: a.Log, Bus: a.Bus, Settings: a.Settings, MB: a.MusicBrainz, Music: a.Music, Items: a.Items}
	if a.Importer != nil {
		s.Audio = a.Importer.Audio
	}
	return s
}

// recoverInbox puts right a filing or an Undo a stop left part-way: only
// in the server (StartWork), never in a command that opens the database
// beside it, and also with the inbox switched off, so files a filing had
// placed before it was switched off aren't left half-done.
func (a *App) recoverInbox(ctx context.Context) {
	switch {
	case a.Inbox != nil:
		a.Inbox.Recover(ctx)
	case a.Music != nil:
		a.inboxService().Recover(ctx)
	}
}
