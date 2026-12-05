package app

import (
	"context"
)

// keepProbed keeps a probe's root folders for the health checks.
//
// Their free space is read as grabs read it (Acquire.FreeSpace: the disk,
// or a test's stand-in), so System health, the log and a refused grab
// agree. And a root folder that has gone below the free-space floor since
// the last probe is logged as a warning, once, and again at info when it's
// back above: a grab the floor refuses says so only on its title's page,
// so the log showed nothing while every grab for that folder was refused.
func (a *App) keepProbed(ctx context.Context, out []folderState) {
	if a.Acquire != nil && a.Acquire.FreeSpace != nil {
		for i := range out {
			if !out[i].Check.Exists {
				continue
			}
			if free, err := a.Acquire.FreeSpace(out[i].Check.Path); err == nil {
				out[i].Check.FreeBytes = free
			}
		}
	}
	var floor int64
	mm, err := a.Settings.MediaManagement(ctx)
	if err == nil {
		floor = int64(mm.FreeSpaceFloorGB) << 30
	}
	below := func(f folderState) bool {
		return floor > 0 && f.Check.Problem == "" && f.Check.TotalBytes > 0 && f.Check.FreeBytes < floor
	}
	// Judged against the probe before, under the same lock, so two probes
	// at once (the 5-minute one and a root folder just added) say it once.
	var went, back []folderState
	a.probed.mu.Lock()
	was := map[int64]bool{}
	for _, f := range a.probed.folders {
		was[f.ID] = below(f)
	}
	for _, f := range out {
		switch now := below(f); {
		case now && !was[f.ID]:
			went = append(went, f)
		case !now && was[f.ID]:
			back = append(back, f)
		}
	}
	a.probed.folders = out
	a.probed.mu.Unlock()

	for _, f := range went {
		a.Log.Warn("a root folder is below the free-space floor: grabs for it are refused until there's room; free some space or lower the floor in Media management",
			"path", f.Check.Path, "free_gb", f.Check.FreeBytes>>30, "floor_gb", mm.FreeSpaceFloorGB)
	}
	for _, f := range back {
		a.Log.Info("a root folder is above the free-space floor again: grabs for it go ahead",
			"path", f.Check.Path, "free_gb", f.Check.FreeBytes>>30, "floor_gb", mm.FreeSpaceFloorGB)
	}
}
