package app

import (
	"context"
	"fmt"

	"github.com/stayarrwhile/stayarrwhile/internal/autopilot"
	"github.com/stayarrwhile/stayarrwhile/internal/health"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// buildAutopilot wires the autopilot (v0.4.0: F8 stalled rescue, F13
// self-healing Needs you, F15 VPN guard) into the download manager.
func (a *App) buildAutopilot() {
	a.Autopilot = &autopilot.Service{DB: a.DB, Settings: a.Settings, Clock: a.Clock, Bus: a.Bus, Log: a.Log,
		Downloads: a.Downloads, ItemTitle: a.itemTitle, Interfaces: a.opts.NetInterfaces}
	a.Downloads.PrivateIndexer = a.Indexers.Private
	a.Downloads.AfterPoll = a.Autopilot.AfterPoll
	a.Downloads.Annotate = a.Autopilot.Annotate
	a.Downloads.AfterAdd = a.Autopilot.AfterAdd
	a.Importer.AfterBlocked = a.Autopilot.Held
	a.Importer.AfterImported = a.Autopilot.Imported
	a.Importer.RecycleFallback = a.Autopilot.RecycleFallback
	a.Autopilot.Retry = a.retryImport
	a.Subtitles.Refused = a.Autopilot.SubtitleRefused
	a.Autopilot.ResumeSubtitles = a.Subtitles.ResumeRefused
	// Lower the bar (F16) and Save disk space (F18).
	a.Autopilot.Profiles = a.Profiles
	a.Autopilot.Search = a.searchTitle
	a.Autopilot.FreeSpace = a.Acquire.FreeSpace
	a.Acquire.Disk = a.Autopilot.DiskStage
	// Sizes the indexer got wrong (#184).
	a.Autopilot.RealSize = a.Acquire.AtRealSize
	a.Autopilot.KeepRealSize = a.Acquire.KeepAtRealSize
	if a.opts.PollActive > 0 {
		a.Autopilot.Tick = a.opts.PollActive
	}
}

// searchTitle queues a title's search (Lower the bar, F16): a film, a
// series (its missing episodes) or an album.
func (a *App) searchTitle(ctx context.Context, kind string, id int64) error {
	job, arg := map[string]string{"film": "film_search", "series": "series_search", "album": "album_search"}[kind],
		map[string]string{"film": "filmId", "series": "seriesId", "album": "albumId"}[kind]
	if job == "" {
		return fmt.Errorf("no search for a %s", kind)
	}
	_, _, err := a.Jobs.Enqueue(ctx, job, map[string]any{arg: id}, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem})
	return err
}

// retryImport puts a held-up import back in the import queue, as Try
// again does, with the answers the download carries; one being imported or
// removed meanwhile is left as it is.
func (a *App) retryImport(ctx context.Context, id int64) error {
	ok, err := a.Downloads.RetryImport(ctx, id, false)
	if err != nil || !ok {
		return err
	}
	_, _, err = a.Jobs.Enqueue(ctx, "import", map[string]any{"downloadId": id}, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: 5})
	return err
}

// itemTitle names a library item the way cards do: "Northlight (2024)",
// "The Long Watch", "Glass Weather · Low Tide".
func (a *App) itemTitle(ctx context.Context, kind string, id int64) string {
	switch kind {
	case "film":
		if f, err := a.DB.Q.GetFilm(ctx, id); err == nil {
			if f.Year > 0 {
				return fmt.Sprintf("%s (%d)", f.Title, f.Year)
			}
			return f.Title
		}
	case "series":
		if s, err := a.DB.Q.GetSeries(ctx, id); err == nil {
			return s.Title
		}
	case "album":
		if al, err := a.DB.Q.GetAlbum(ctx, id); err == nil {
			if ar, err := a.DB.Q.GetArtist(ctx, al.ArtistID); err == nil {
				return ar.Name + " · " + al.Title
			}
			return al.Title
		}
	}
	return ""
}

// vpnChecks is the VPN guard on System's health list (F15): "▲ VPN down:
// torrents paused" while it is down, with what it saw.
func (a *App) vpnChecks(ctx context.Context) []health.Check {
	if a.Autopilot == nil || a.Autopilot.Load(ctx).VPN.Mode == autopilot.Off {
		return nil
	}
	v := a.Autopilot.VPN()
	hc := health.Check{ID: "vpn", Kind: "vpn", Title: "VPN guard", Detail: v.Reason, Href: "/settings/autopilot#vpn", Fix: "Open the VPN guard"}
	switch {
	case v.Down && v.Paused > 0:
		hc.Tone, hc.State = health.Warn, "▲ VPN down: torrents paused"
	case v.Down:
		hc.Tone, hc.State = health.Warn, "▲ VPN down: torrents running"
	case v.State == "up":
		hc.Tone, hc.State, hc.Fix, hc.Href = health.OK, "● VPN up", "", ""
	default:
		hc.Tone, hc.State = health.Warn, "▲ Can't tell"
		if hc.Detail == "" {
			hc.Detail = "The VPN guard hasn't looked yet."
		}
	}
	return []health.Check{hc}
}
