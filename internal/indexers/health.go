package indexers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/flaresolverr"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// SlowMs is the average response time above which an indexer shows as
// slow. Public trackers answer in 3 to 5 s (v0.2.5; it was 1.5 s).
const SlowMs = 5000

// FailuresBeforeRest is how many failed queries or RSS reads in a row put
// an indexer into back-off (v0.2.5). A 429, a refused key or sign-in, or a
// captcha rests it at once.
const FailuresBeforeRest = 3

// ErrorRestCap caps a plain error's rest (field notes item 60: The Pirate
// Bay rested 7½ hours). A rate limit, a refused key, sign-in or captcha keep
// their own, longer rests.
const ErrorRestCap = 3 * time.Hour

// RestTryEvery is how often an indexer resting after errors gets one light
// test; the first success ends the rest (item 60).
const RestTryEvery = 30 * time.Minute

// Back-off reasons.
const (
	ReasonRateLimited = "rate_limited"
	ReasonError       = "error"
	ReasonLogin       = "login"
	ReasonCaptcha     = "captcha"
	ReasonChallenge   = "challenge"
	ReasonAuth        = "auth"
)

// classify names why a call failed and how long to rest.
func classify(err error, failures int64) (reason string, rest time.Duration) {
	rest = 5 * time.Minute
	for i := int64(1); i < failures && rest < 24*time.Hour; i++ {
		rest *= 3
	}
	var le *cardigann.LoginError
	var se *httpx.StatusError
	var ae *newznab.APIError
	var te *flaresolverr.TimeoutError
	var ce *flaresolverr.ChallengeError
	var ue *flaresolverr.UnreachableError
	var sie *cardigann.SiteError
	switch {
	case errors.As(err, &sie) && sie.RateLimited():
		return ReasonRateLimited, rest // a page saying "too many requests" is a 429
	case errors.As(err, &le) && le.Reason == "captcha":
		return ReasonCaptcha, max(rest, 6*time.Hour)
	case errors.As(err, &le):
		return ReasonLogin, max(rest, time.Hour)
	case errors.As(err, &te), errors.As(err, &ce), errors.As(err, &ue), errors.Is(err, flaresolverr.ErrNotConfigured):
		return ReasonChallenge, min(rest, ErrorRestCap)
	case newznab.IsRateLimit(err):
		if errors.As(err, &se) && se.Retry > 0 {
			return ReasonRateLimited, min(se.Retry, 24*time.Hour)
		}
		if errors.As(err, &ae) {
			// A daily API limit: rest at least an hour, as indexers reset late.
			return ReasonRateLimited, max(rest, time.Hour)
		}
		return ReasonRateLimited, rest
	case newznab.IsAuth(err):
		return ReasonAuth, max(rest, time.Hour)
	}
	return ReasonError, min(rest, ErrorRestCap)
}

func callStatus(err error) int64 {
	var se *httpx.StatusError
	if errors.As(err, &se) {
		return int64(se.Code)
	}
	var ae *newznab.APIError
	if errors.As(err, &ae) && newznab.IsRateLimit(err) {
		return 429
	}
	return 0
}

// restsAtOnce reports whether one failure is enough to rest an indexer:
// it asked us to slow down (429), or it needs the owner (key, sign-in,
// captcha). Timeouts, 5xx, network errors and browser-check trouble are
// often passing, and rest it only after FailuresBeforeRest in a row.
func restsAtOnce(reason string) bool {
	switch reason {
	case ReasonRateLimited, ReasonAuth, ReasonLogin, ReasonCaptcha:
		return true
	}
	return false
}

// stillThere reports whether the indexer a call was made for is still the
// one under its id: the same kind, address and creation time.
func (s *Service) stillThere(ctx context.Context, r dbgen.Indexer) bool {
	cur, err := s.DB.Q.GetIndexer(ctx, r.ID)
	if err != nil {
		return false
	}
	return cur.CreatedAt == r.CreatedAt && cur.Kind == r.Kind && cur.Url == r.Url
}

// record logs a call and updates health. A query or RSS read that fails
// shows the indexer as failing with the error; the third failure in a row
// (or the first that rests at once, such as a 429) puts it into back-off:
// 5 min, then 15, 45 … capped at 24 h (a 429 rests for its Retry-After).
// A grab that fails rests it at once, as before v0.2.5. A test that fails
// reports without resting, and any success clears the count and back-off.
func (s *Service) record(ctx context.Context, r dbgen.Indexer, kind string, took time.Duration, callErr error, results int) {
	s.recordCall(ctx, r, kind, took, callErr, results, true)
}

// recordUnsent records a call that sent nothing to the site: a magnet grab
// counts towards "grabs an hour" and the grab stats (item 132, R8-5), but
// says nothing of the site, so its health, failure count, last error and
// average response time are left as they were. Recorded as a success, it
// cleared a failing site's count, so it never rested, and showed it
// healthy (v0.4.4, item 157 D-8).
func (s *Service) recordUnsent(ctx context.Context, r dbgen.Indexer, kind string) {
	s.recordCall(ctx, r, kind, 0, nil, 0, false)
}

// recordCall is record; reached is false for a call that sent nothing.
func (s *Service) recordCall(ctx context.Context, r dbgen.Indexer, kind string, took time.Duration, callErr error, results int, reached bool) {
	if errors.Is(callErr, context.Canceled) {
		// The caller went away (a page closed, a job stopped): not the indexer's doing.
		return
	}
	var we *httpx.WaitError
	if errors.As(callErr, &we) {
		// Never sent: the limiter would have held it past the deadline.
		return
	}
	if !s.stillThere(ctx, r) {
		// The indexer was deleted while this call was out, or replaced by a
		// new one that took its id (SQLite reuses the highest freed id): the
		// answer is about one that's gone. Recorded, it cleared the new one's
		// 429 rest (field notes item 109).
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Clock.Now()
	ms := took.Milliseconds()
	if err := s.DB.Q.AddIndexerCall(ctx, dbgen.AddIndexerCallParams{
		IndexerID: r.ID, At: now.UnixMilli(), Kind: kind, Ok: b2i(callErr == nil), Ms: ms, Status: callStatus(callErr), Results: int64(results),
	}); err != nil {
		s.Log.Warn("indexer call not logged", "indexer_id", r.ID, "err", err)
	}
	st := dbgen.AddIndexerStatParams{IndexerID: r.ID, Day: now.UTC().Format("2006-01-02"), TotalMs: ms}
	switch kind {
	case "grab":
		st.Grabs = 1
	default:
		st.Queries = 1
	}
	// A grab answered 404 or 410: that release is gone from the site (taken
	// down), not the site (Radarr's ReleaseUnavailableException). Logged as
	// the call it was, it neither counts against the indexer nor rests it:
	// resting it kept a search from the site's next release (v0.4.4, item
	// 157 D-1's neighbour).
	releaseGone := kind == "grab" && (callStatus(callErr) == http.StatusNotFound || callStatus(callErr) == http.StatusGone)
	if callErr != nil && !releaseGone {
		st.Failures = 1
	}
	_ = s.DB.Q.AddIndexerStat(ctx, st)
	// Class (item 157 D-1, D-8): a call that says nothing of the site,
	// sent nowhere or answered for one release only, leaves its health be.
	if releaseGone || !reached {
		return
	}

	old, err := s.DB.Q.GetIndexerStatus(ctx, r.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return
	}
	p := dbgen.UpsertIndexerStatusParams{
		IndexerID: r.ID, DisabledUntil: old.DisabledUntil, FailureCount: old.FailureCount, LastError: old.LastError,
		AvgMs: old.AvgMs, LastRssAt: old.LastRssAt, LastRssGuid: old.LastRssGuid, UpdatedAt: now.UnixMilli(),
	}
	var reason string
	lastErrAt, lastOK := old.LastErrorAt, old.LastOkAt
	if callErr == nil || kind != "grab" {
		if p.AvgMs == 0 {
			p.AvgMs = ms
		} else {
			p.AvgMs = (p.AvgMs*4 + ms) / 5
		}
	}
	// A call that was already out when a rest began says nothing about the
	// indexer since: its success left the rest alone, as if the indexer
	// that asked us to slow down for hours were fine at once (field notes
	// item 112). The owner's Test still clears it. A call that began in the
	// same millisecond as the rest counts as before it.
	startedBeforeRest := kind != "test" && old.DisabledUntil > now.UnixMilli() && old.LastErrorAt >= now.Add(-took).UnixMilli()
	switch {
	case callErr == nil && startedBeforeRest:
		return
	case callErr == nil:
		p.FailureCount, p.LastError, p.DisabledUntil, reason, lastOK = 0, "", 0, "", now.UnixMilli()
	default:
		reason, _ = classify(callErr, p.FailureCount+1)
		p.LastError, lastErrAt = describe(r.Name, callErr), now.UnixMilli()
		if kind != "test" {
			p.FailureCount++
			switch {
			case kind == "grab" || restsAtOnce(reason):
				_, rest := classify(callErr, p.FailureCount)
				p.DisabledUntil = now.Add(rest).UnixMilli()
			case p.FailureCount >= FailuresBeforeRest:
				// The third in a row rests 5 min, the fourth 15, and so on.
				_, rest := classify(callErr, p.FailureCount-FailuresBeforeRest+1)
				p.DisabledUntil = now.Add(rest).UnixMilli()
			}
		}
		backoff := "none"
		if p.DisabledUntil > now.UnixMilli() {
			backoff = time.UnixMilli(p.DisabledUntil).UTC().Format(time.RFC3339)
		}
		s.Log.Warn("indexer failed", "indexer_id", r.ID, "name", r.Name, "kind", kind, "reason", reason, "err", plain(callErr),
			"failures_in_a_row", p.FailureCount, "backoff_until", backoff)
	}
	if err := s.DB.Q.UpsertIndexerStatus(ctx, p); err != nil {
		s.Log.Warn("indexer status not saved", "indexer_id", r.ID, "err", err)
		return
	}
	_ = s.DB.Q.SetIndexerStatusReason(ctx, dbgen.SetIndexerStatusReasonParams{IndexerID: r.ID, Reason: reason, LastErrorAt: lastErrAt, LastOkAt: lastOK})
	if (old.Reason != reason || (old.FailureCount > 0) != (p.FailureCount > 0) || old.DisabledUntil != p.DisabledUntil) && s.Bus != nil {
		s.Bus.Publish(EventStatus, events.Admins, map[string]any{"id": r.ID, "name": r.Name, "failing": p.FailureCount > 0,
			"reason": reason, "error": p.LastError, "disabledUntil": p.DisabledUntil})
	}
}

// status works out what the health table shows.
func (s *Service) status(ctx context.Context, r dbgen.Indexer, st *dbgen.IndexerStatus) Status {
	out := Status{State: StateHealthy}
	if st != nil {
		out.Failures = int(st.FailureCount)
		out.LastError = st.LastError
		out.AvgMs = int(st.AvgMs)
		out.DisabledUntil = st.DisabledUntil
		out.Reason = st.Reason
		out.LastErrorAt = st.LastErrorAt
		out.LastOkAt = st.LastOkAt
		out.DisabledAt = st.DisabledByUserAt
	}
	if r.Enabled == 0 {
		out.State = StateDisabled
		return out
	}
	now := s.Clock.Now().UnixMilli()
	switch {
	case st != nil && (st.Reason == ReasonCaptcha || st.Reason == ReasonLogin || st.Reason == ReasonAuth) && st.LastErrorAt > st.LastOkAt:
		out.State = StateNeedsYou
	case st != nil && st.DisabledUntil > now:
		out.State = StateBackoff
	case st != nil && st.FailureCount > 0:
		out.State = StateFailing
	}
	if out.State == StateHealthy {
		if until := s.limitReset(ctx, r, r.QueryLimit, "query", "rss"); until > 0 {
			out.State, out.LimitResetAt = StateLimited, until
		}
	}
	return out
}

// limitReset returns when the hourly limit frees up, or 0 if not reached.
func (s *Service) limitReset(ctx context.Context, r dbgen.Indexer, limit int64, kinds ...string) int64 {
	if limit <= 0 {
		return 0
	}
	since := s.Clock.Now().Add(-time.Hour).UnixMilli()
	n, err := s.DB.Q.CountIndexerCallsSince(ctx, dbgen.CountIndexerCallsSinceParams{IndexerID: r.ID, Since: since, Kinds: kinds})
	if err != nil || n < limit {
		return 0
	}
	oldest, err := s.DB.Q.OldestIndexerCallSince(ctx, dbgen.OldestIndexerCallSinceParams{IndexerID: r.ID, Since: since, Kinds: kinds})
	if err != nil || oldest == 0 {
		return 0
	}
	return oldest + time.Hour.Milliseconds()
}

func (s *Service) clock(ms int64) string {
	return time.UnixMilli(ms).In(time.Local).Format("15:04")
}

// Unavailable reports why an indexer can't be searched right now ("" if
// it can): a back-off, or its hourly query limit.
func (s *Service) Unavailable(ctx context.Context, id int64) string {
	r, err := s.DB.Q.GetIndexer(ctx, id)
	if err != nil {
		return ""
	}
	return s.unavailable(ctx, r, "query")
}

// GrabUnavailable reports why a release from the indexer can't be grabbed
// now: a back-off, or its hourly grab limit.
func (s *Service) GrabUnavailable(ctx context.Context, id int64) string {
	r, err := s.DB.Q.GetIndexer(ctx, id)
	if err != nil {
		return ""
	}
	return s.unavailable(ctx, r, "grab")
}

func (s *Service) unavailable(ctx context.Context, r dbgen.Indexer, what string) string {
	why, _, _ := s.availability(ctx, r, what)
	return why
}

// availability is unavailable with, for a search's note, the gap in a few
// words ("LimeTorrents resting until 17:33") and when it ends (Unix ms).
func (s *Service) availability(ctx context.Context, r dbgen.Indexer, what string) (why, gap string, until int64) {
	if st, err := s.DB.Q.GetIndexerStatus(ctx, r.ID); err == nil && st.DisabledUntil > s.Clock.Now().UnixMilli() {
		at := s.clock(st.DisabledUntil)
		switch st.Reason {
		case ReasonRateLimited:
			// v0.3.3: one word for it everywhere, "resting until", with the reason.
			return fmt.Sprintf("Indexer %s is resting until %s: it asked to slow down", r.Name, at), r.Name + " resting until " + at, st.DisabledUntil
		case ReasonLogin, ReasonCaptcha, ReasonAuth:
			return fmt.Sprintf("Indexer %s needs you to sign in again (resting until %s)", r.Name, at),
				r.Name + " needs you to sign in again", st.DisabledUntil
		}
		return fmt.Sprintf("Indexer %s is resting after errors until %s", r.Name, at), r.Name + " resting until " + at, st.DisabledUntil
	}
	if what == "grab" {
		if until := s.limitReset(ctx, r, r.GrabLimit, "grab"); until > 0 {
			return fmt.Sprintf("Indexer %s reached its %d grabs an hour; more from %s", r.Name, r.GrabLimit, s.clock(until)),
				r.Name + " at its grab limit until " + s.clock(until), until
		}
		return "", "", 0
	}
	if until := s.limitReset(ctx, r, r.QueryLimit, "query", "rss"); until > 0 {
		return fmt.Sprintf("Indexer %s reached its %d queries an hour; searches resume at %s", r.Name, r.QueryLimit, s.clock(until)),
			r.Name + " at its hourly limit until " + s.clock(until), until
	}
	return "", "", 0
}

// ClearBackoff lifts a back-off now (the owner says the problem is fixed).
func (s *Service) ClearBackoff(ctx context.Context, id int64) error {
	r, err := s.DB.Q.GetIndexer(ctx, id)
	if err != nil {
		return err
	}
	// Under the same lock as record: a failed call being recorded right now
	// reads the status row, then writes all of it back, and would put the
	// old failure count and back-off straight back (v0.2.3, hardening I1).
	s.mu.Lock()
	err = s.DB.Q.ClearIndexerBackoff(ctx, id)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.Limiter.Clear("ix:" + strconv.FormatInt(id, 10))
	s.publish(id, r.Name)
	return nil
}

// Hour is one bar of the 24-hour sparkbar.
type Hour struct {
	Calls    int   `json:"calls"`
	Failures int   `json:"failures"`
	AvgMs    int64 `json:"avgMs"`
}

// Stats are an indexer's numbers for the health table.
type Stats struct {
	// Bars are the last 24 hours, oldest first (the last is this hour).
	Bars        []Hour `json:"bars"`
	Calls24h    int    `json:"calls24h"`
	Failures24h int    `json:"failures24h"`
	// Success24h is the share of calls that worked (-1 when there were none).
	Success24h   int `json:"success24h"`
	RSSCalls24h  int `json:"rssCalls24h"`
	Queries24h   int `json:"queries24h"`
	GrabsToday   int `json:"grabsToday"`
	GrabsWeek    int `json:"grabsWeek"`
	QueriesToday int `json:"queriesToday"`
	QueriesHour  int `json:"queriesHour"`
	GrabsHour    int `json:"grabsHour"`
}

func emptyStats() Stats {
	return Stats{Bars: make([]Hour, 24), Success24h: -1}
}

// stats reads the call log (24 h) and day totals (7 days) for every indexer.
func (s *Service) stats(ctx context.Context) (map[int64]Stats, error) {
	now := s.Clock.Now()
	hourStart := now.Truncate(time.Hour)
	since := hourStart.Add(-23 * time.Hour)
	calls, err := s.DB.Q.ListIndexerCallsSince(ctx, since.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("read indexer calls: %w", err)
	}
	out := map[int64]Stats{}
	sums := map[int64][]int64{}
	hourAgo := now.Add(-time.Hour).UnixMilli()
	for _, c := range calls {
		st, ok := out[c.IndexerID]
		if !ok {
			st = emptyStats()
			sums[c.IndexerID] = make([]int64, 24)
		}
		if c.Kind == "grab" {
			if c.At >= hourAgo {
				st.GrabsHour++
			}
			out[c.IndexerID] = st
			continue
		}
		i := int(time.UnixMilli(c.At).Sub(since) / time.Hour)
		if i < 0 || i > 23 {
			out[c.IndexerID] = st
			continue
		}
		st.Bars[i].Calls++
		st.Calls24h++
		sums[c.IndexerID][i] += c.Ms
		if c.Ok == 0 {
			st.Bars[i].Failures++
			st.Failures24h++
		}
		switch c.Kind {
		case "rss":
			st.RSSCalls24h++
		case "query":
			st.Queries24h++
		}
		if c.At >= hourAgo && (c.Kind == "query" || c.Kind == "rss") {
			st.QueriesHour++
		}
		out[c.IndexerID] = st
	}
	for id, st := range out {
		for i := range st.Bars {
			if st.Bars[i].Calls > 0 {
				st.Bars[i].AvgMs = sums[id][i] / int64(st.Bars[i].Calls)
			}
		}
		if st.Calls24h > 0 {
			st.Success24h = (st.Calls24h - st.Failures24h) * 100 / st.Calls24h
		}
		out[id] = st
	}
	today := now.UTC().Format("2006-01-02")
	days, err := s.DB.Q.ListIndexerStatsSince(ctx, now.UTC().AddDate(0, 0, -6).Format("2006-01-02"))
	if err != nil {
		return nil, fmt.Errorf("read indexer stats: %w", err)
	}
	for _, d := range days {
		st, ok := out[d.IndexerID]
		if !ok {
			st = emptyStats()
		}
		st.GrabsWeek += int(d.Grabs)
		if d.Day == today {
			st.GrabsToday = int(d.Grabs)
			st.QueriesToday = int(d.Queries)
		}
		out[d.IndexerID] = st
	}
	return out, nil
}

// DayStat is one indexer's totals for one day.
type DayStat struct {
	IndexerID int64  `json:"indexerId"`
	Day       string `json:"day"`
	Queries   int    `json:"queries"`
	Grabs     int    `json:"grabs"`
	Failures  int    `json:"failures"`
	AvgMs     int64  `json:"avgMs"`
}

// DayStats returns per-day totals for the last n days.
func (s *Service) DayStats(ctx context.Context, n int) ([]DayStat, error) {
	rows, err := s.DB.Q.ListIndexerStatsSince(ctx, s.Clock.Now().UTC().AddDate(0, 0, -(n-1)).Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	out := make([]DayStat, 0, len(rows))
	for _, r := range rows {
		d := DayStat{IndexerID: r.IndexerID, Day: r.Day, Queries: int(r.Queries), Grabs: int(r.Grabs), Failures: int(r.Failures)}
		if r.Queries > 0 {
			d.AvgMs = r.TotalMs / r.Queries
		}
		out = append(out, d)
	}
	return out, nil
}

// HealthCheck re-tests indexers whose back-off has ended and prunes the
// call log (the scheduled "indexer_health" job). An indexer resting after
// errors also gets one light test every RestTryEvery during its rest, and
// a success ends the rest (field notes item 60). It returns how many were
// tested and how many are healthy again.
func (s *Service) HealthCheck(ctx context.Context) (tested, recovered int, err error) {
	rows, err := s.DB.Q.ListIndexers(ctx)
	if err != nil {
		return 0, 0, err
	}
	now := s.Clock.Now().UnixMilli()
	for _, r := range rows {
		if r.Enabled == 0 {
			continue
		}
		st, err := s.DB.Q.GetIndexerStatus(ctx, r.ID)
		if err != nil || st.FailureCount == 0 {
			continue
		}
		if st.DisabledUntil > now && !tryDuringRest(st, now) {
			continue
		}
		tested++
		if res, _ := s.test(ctx, r.ID, true); res.OK {
			recovered++
		}
	}
	if err := s.DB.Q.PruneIndexerCalls(ctx, s.Clock.Now().AddDate(0, 0, -8).UnixMilli()); err != nil {
		return tested, recovered, err
	}
	return tested, recovered, nil
}

// tryDuringRest says whether a resting indexer is due a light test: it
// rests after plain errors or a browser challenge (not a rate limit, which
// asked us to wait, nor a sign-in or key, which need the owner), and its
// last failure, or last light test, was RestTryEvery ago or more.
func tryDuringRest(st dbgen.IndexerStatus, now int64) bool {
	if st.Reason != ReasonError && st.Reason != ReasonChallenge {
		return false
	}
	return now-st.LastErrorAt >= RestTryEvery.Milliseconds()
}

// describe makes an error a sentence about the indexer: messages that
// start with a verb ("is rate-limiting us…") get its name in front.
func describe(name string, err error) string {
	msg := plain(err)
	first, _, _ := strings.Cut(msg, " ")
	switch first {
	case "is", "had", "refused", "answered", "doesn't", "didn't", "rejected", "returned", "sent":
		return name + " " + msg
	}
	return msg
}

// MinSeedersLookup returns each indexer's own minimum seeders for the
// decision engine (field notes item 23), read once per indexer per search.
func (s *Service) MinSeedersLookup(ctx context.Context) func(id int) int {
	var mu sync.Mutex
	seen := map[int]int{}
	return func(id int) int {
		mu.Lock()
		defer mu.Unlock()
		if n, ok := seen[id]; ok {
			return n
		}
		n := 0
		if r, err := s.DB.Q.GetIndexer(ctx, int64(id)); err == nil {
			n = int(r.MinSeeders)
		}
		seen[id] = n
		return n
	}
}
