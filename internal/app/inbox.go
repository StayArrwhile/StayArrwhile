package app

import (
	"context"

	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
)

// buildInbox sets up the music inbox (public issue #93) when it's switched
// on: while it's being built, only with STAYARR_MUSIC_INBOX=1. Without
// music it has nothing to read.
func (a *App) buildInbox(on bool) {
	if !on || a.Music == nil {
		return
	}
	a.Inbox = &inbox.Service{DB: a.DB, Clock: a.Clock, Log: a.Log, Bus: a.Bus, Settings: a.Settings, MB: a.MusicBrainz}
	if a.Importer != nil {
		a.Inbox.Audio = a.Importer.Audio
	}
	if a.Downloads != nil {
		a.Inbox.Busy = func(ctx context.Context, path string) (string, error) { return a.Downloads.InUse(ctx, path) }
	}
	a.Inbox.Register(a.Jobs)
}
