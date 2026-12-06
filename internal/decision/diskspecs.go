package decision

import "fmt"

// The disk-aware specs (F18): the free-space floor, and upgrades paused
// while the disk fills up.

// checkFreeSpace refuses a release that would leave the library disk under
// its free-space floor.
func checkFreeSpace(s *evalState) string {
	if s.ctx.FreeSpace < 0 || s.ctx.Settings.FreeSpaceFloor <= 0 {
		return ""
	}
	after := s.ctx.FreeSpace - s.cand.Size
	if after >= s.ctx.Settings.FreeSpaceFloor {
		return ""
	}
	where := s.ctx.Location
	if where == "" {
		where = "the library disk"
	}
	return fmt.Sprintf("Only %s would be left on %s; the floor is %s", FormatBytes(max(after, 0)), where, FormatBytes(s.ctx.Settings.FreeSpaceFloor))
}

// checkUpgradesPaused holds a release that would replace the title's file
// while the disk is filling up (F18). Only real upgrades are held: one the
// other specs refuse anyway gets no second reason.
func checkUpgradesPaused(s *evalState) string {
	e := s.item.Existing
	if !s.ctx.Disk.PauseUpgrades || e == nil || !s.allowed || !s.ctx.Profile.UpgradeAllowed || CutoffMet(s.ctx.Profile, e) ||
		(s.replace && s.cand.Size > 0 && s.cand.Size < e.Size) { // a smaller copy over a file that doesn't fit saves space
		return ""
	}
	if !isUpgradeAt(s.ctx.Profile, e, candidateAt(s), s.score, s.rev, s.parsed.ReleaseGroup, s.item.IsAnime(), s.ctx.Settings.PropersAndRepacks) ||
		guessedOverKnown(s, e) {
		return ""
	}
	if s.ctx.Disk.Why == "" {
		return "Upgrades are paused while the disk fills up; titles with no file are still grabbed"
	}
	return fmt.Sprintf("Upgrades are paused while the disk fills up (%s); titles with no file are still grabbed", s.ctx.Disk.Why)
}
