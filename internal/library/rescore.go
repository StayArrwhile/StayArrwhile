package library

import (
	"context"
)

// scoresChanged tells the app that what files score may have changed (a
// custom format or a profile's scores), so it re-scores them.
func (p *Profiles) scoresChanged(ctx context.Context) {
	if p.OnScoresChanged != nil {
		p.OnScoresChanged(ctx)
	}
}

// FilesChanged is scoresChanged for what happens outside the profiles: a
// title moved to another profile, its runtime refreshed. The files are
// scored and checked again.
func (p *Profiles) FilesChanged(ctx context.Context) { p.scoresChanged(ctx) }

// RescoreFiles scores every film and episode file again with its title's
// current profile and custom formats, and keeps the new score where it
// changed (audit R1-8). A file's score was frozen at grab time, so after a
// format or a profile's scores changed, upgrades were judged against a
// stale number, and the cutoff checks that pick what to search read it
// too. The same pass checks each file still fits its profile (CheckFiles).
// progress hears how far it is. It returns how many scores changed.
func (p *Profiles) RescoreFiles(ctx context.Context, progress func(done, total int)) (int, error) {
	res, err := p.CheckFiles(ctx, 0, progress)
	return res.Rescored, err
}
