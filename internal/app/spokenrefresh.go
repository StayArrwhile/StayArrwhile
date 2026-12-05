package app

import (
	"context"

	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// SpokenRefreshDueKey is set by migration 00036 in a library upgraded with
// titles in it, and cleared once the refresh it asks for is queued (item
// 181a).
const SpokenRefreshDueKey = "metadata.spoken_refresh_due"

// QueueSpokenRefreshOnce queues one metadata refresh after the upgrade to
// v0.4.4 (item 181a, 174's gap). Titles from before it have no spoken
// languages until a refresh, and until then an English profile takes
// untagged releases of a film really in another language, each held by
// the import's audio check (in Automatic, blocklisted and searched again:
// a download each time). The nightly refresh fills them in within a day;
// this does it at once, within TMDB's pace. Only where the migration
// marked it due, and only once: a new install, or a library seeded after
// its migrations, is never marked; and a title TMDB doesn't answer for
// never queues it again. Without a TMDB key it stays due for when one is
// added.
func (a *App) QueueSpokenRefreshOnce(ctx context.Context) {
	var due bool
	if err := a.Settings.LoadJSON(ctx, SpokenRefreshDueKey, &due); err != nil || !due {
		return
	}
	if k, err := a.Secrets.Get(ctx, TMDBKeyRef); err != nil || k == "" {
		return
	}
	if _, _, err := a.Jobs.Enqueue(ctx, "refresh_metadata", nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err != nil {
		a.Log.Warn("the metadata refresh after the upgrade wasn't queued; it is tried at the next start, and the nightly one does it", "err", err)
		return
	}
	a.Log.Info("metadata refresh queued once after the upgrade: titles' spoken languages (item 181a)")
	if err := a.Settings.SaveJSON(ctx, SpokenRefreshDueKey, false); err != nil {
		a.Log.Warn("the metadata refresh after the upgrade may be queued again at the next start", "err", err)
	}
}
