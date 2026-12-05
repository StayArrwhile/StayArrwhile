package system

import (
	"context"
	"fmt"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// Builtins are the phase 1 job handlers (the backup job moved to the backup
// package in phase 9).
type Builtins struct {
	DB    *db.DB
	Auth  *auth.Service
	Clock clock.Clock
	// SelfTestStep is the pause between self-test steps (shortened in tests).
	SelfTestStep time.Duration
	// Extra runs more housekeeping (recycle bin, caches) and describes it.
	Extra func(ctx context.Context) string
}

// Register adds every built-in kind to q.
func (b *Builtins) Register(q *jobs.Queue) {
	if b.SelfTestStep == 0 {
		b.SelfTestStep = 600 * time.Millisecond
	}
	q.Register(jobs.Kind{Name: "selftest", Label: "Self-test", Pool: "system", Handler: b.selfTest})
	q.Register(jobs.Kind{Name: "housekeeping", Label: "Housekeeping", Pool: "system", Handler: b.housekeeping})
}

var selfTestSteps = []string{
	"Job claimed by a worker", "Progress saved to the database", "Event published on the bus",
	"Delivered over Server-Sent Events", "Segment 5", "Segment 6", "Segment 7", "Segment 8",
	"Segment 9", "Segment 10", "Segment 11", "All 12 segments arrived",
}

func (b *Builtins) selfTest(ctx context.Context, r *jobs.Run) error {
	n := len(selfTestSteps)
	for i, msg := range selfTestSteps {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(b.SelfTestStep):
		}
		r.Progress(ctx, float64(i+1)/float64(n), fmt.Sprintf("%d of %d · %s", i+1, n, msg))
	}
	return nil
}

func (b *Builtins) housekeeping(ctx context.Context, r *jobs.Run) error {
	sessions, err := b.Auth.PruneSessions(ctx)
	if err != nil {
		return err
	}
	cutoff := b.Clock.Now().Add(-30 * 24 * time.Hour).UnixMilli()
	old, err := b.DB.Q.PruneFinishedJobs(ctx, cutoff)
	if err != nil {
		return fmt.Errorf("prune jobs: %w", err)
	}
	msg := fmt.Sprintf("%d expired sessions · %d old job records removed", sessions, old)
	if b.Extra != nil {
		if more := b.Extra(ctx); more != "" {
			msg += " · " + more
		}
	}
	r.Progress(ctx, 1, msg)
	return nil
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
