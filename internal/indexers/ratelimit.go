package indexers

import (
	"context"
	"errors"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// RateAdvice is the storm warning for a rate-limited indexer: how its
// calls were spent and the RSS interval that would leave room.
type RateAdvice struct {
	IndexerID    int64  `json:"indexerId"`
	Name         string `json:"name"`
	RetryAt      int64  `json:"retryAt"`
	Calls24h     int    `json:"calls24h"`
	RSSCalls24h  int    `json:"rssCalls24h"`
	Searches24h  int    `json:"searches24h"`
	QueryLimit   int    `json:"queryLimit"`
	RSSEveryMin  int    `json:"rssEveryMin"`  // how often RSS reads it now
	SuggestedMin int    `json:"suggestedMin"` // the fix
	// Fixed: the owner applied the fix; BeforeMin is what Undo restores.
	Fixed     bool `json:"fixed"`
	BeforeMin int  `json:"beforeMin"`
	// RSSPerDayAfter is how many RSS calls a day the fix leaves.
	RSSPerDayAfter int `json:"rssPerDayAfter"`
}

var rssSteps = []int{30, 60, 120, 240, 480}

// RateAdvice lists the rate-limited indexers; globalRSS is the RSS sync
// schedule.
func (s *Service) RateAdvice(ctx context.Context, globalRSS time.Duration) ([]RateAdvice, error) {
	ixs, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	global := int(globalRSS / time.Minute)
	if global <= 0 {
		global = 15
	}
	out := []RateAdvice{}
	for _, ix := range ixs {
		limited := ix.Status.State == StateBackoff && ix.Status.Reason == ReasonRateLimited
		if !limited && (!ix.RSSFixed || ix.Status.Reason != ReasonRateLimited) {
			continue
		}
		every := max(global, ix.RSSInterval)
		a := RateAdvice{IndexerID: ix.ID, Name: ix.Name, RetryAt: ix.Status.DisabledUntil, Calls24h: ix.Stats.Calls24h,
			RSSCalls24h: ix.Stats.RSSCalls24h, Searches24h: ix.Stats.Queries24h, QueryLimit: ix.QueryLimit, RSSEveryMin: every,
			Fixed: ix.RSSFixed, BeforeMin: ix.RSSBefore}
		if ix.RSSFixed {
			a.SuggestedMin = ix.RSSInterval
		} else {
			a.SuggestedMin = rssSteps[len(rssSteps)-1]
			for _, st := range rssSteps {
				if st > every {
					a.SuggestedMin = st
					break
				}
			}
		}
		a.RSSPerDayAfter = 24 * 60 / max(a.SuggestedMin, global)
		out = append(out, a)
	}
	return out, nil
}

// FixRateLimit slows an indexer's RSS reads to every minutes; Undo
// restores the earlier interval.
func (s *Service) FixRateLimit(ctx context.Context, id int64, minutes int) (Indexer, error) {
	if minutes < 5 || minutes > 1440 {
		return Indexer{}, &ValidationError{"minutes", "Use 5 to 1,440 minutes."}
	}
	r, err := s.DB.Q.GetIndexer(ctx, id)
	if err != nil {
		return Indexer{}, err
	}
	before := r.RssIntervalBefore
	if before < 0 {
		before = r.RssIntervalMin
	}
	if err := s.DB.Q.SetIndexerRSSInterval(ctx, dbgen.SetIndexerRSSIntervalParams{ID: id, RssIntervalMin: int64(minutes),
		RssIntervalBefore: before, Now: s.Clock.Now().UnixMilli()}); err != nil {
		return Indexer{}, err
	}
	s.Log.Info("indexer RSS slowed", "indexer_id", id, "name", r.Name, "every_min", minutes, "before_min", before)
	s.publish(id, r.Name)
	return s.Get(ctx, id)
}

// UndoRateLimitFix puts the RSS interval back.
func (s *Service) UndoRateLimitFix(ctx context.Context, id int64) (Indexer, error) {
	r, err := s.DB.Q.GetIndexer(ctx, id)
	if err != nil {
		return Indexer{}, err
	}
	if r.RssIntervalBefore < 0 {
		return Indexer{}, errors.New("there's no fix to undo")
	}
	if err := s.DB.Q.SetIndexerRSSInterval(ctx, dbgen.SetIndexerRSSIntervalParams{ID: id, RssIntervalMin: r.RssIntervalBefore,
		RssIntervalBefore: -1, Now: s.Clock.Now().UnixMilli()}); err != nil {
		return Indexer{}, err
	}
	s.publish(id, r.Name)
	return s.Get(ctx, id)
}
