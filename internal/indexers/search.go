package indexers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/flaresolverr"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// Result is the outcome of searching one indexer.
type Result struct {
	IndexerID int64  `json:"indexerId"`
	Indexer   string `json:"indexer"`
	Count     int    `json:"count"`
	Error     string `json:"error,omitempty"`
	Skipped   string `json:"skipped,omitempty"`
	TookMs    int64  `json:"tookMs"`
	// Duplicates is how many of its results another indexer also had.
	Duplicates int `json:"duplicates,omitempty"`
	// Gap says in a few words why an indexer that should have been asked
	// wasn't, or didn't answer ("LimeTorrents resting until 17:33"); ""
	// when it was searched, or isn't one for this search (v0.2.5).
	Gap string `json:"gap,omitempty"`
	// RetryAt is when it can be asked again (Unix ms), with a Gap.
	RetryAt int64 `json:"retryAt,omitempty"`
}

// retryAfterError is how soon an indexer that errored without resting is
// asked again for the items it missed.
const retryAfterError = 5 * time.Minute

// Coverage sums up a search across indexers: how many of the indexers
// that should have been asked answered, the gaps in plain words, and
// when the earliest missing one can be asked again (zero if none).
// Results of several queries (a series' episodes) count each indexer
// once: it is a gap if any of its queries was.
func Coverage(results []Result) (searched, total int, gaps []string, retryAt time.Time) {
	type entry struct {
		gap     string
		retryAt int64
	}
	byID := map[int64]*entry{}
	var order []int64
	for _, r := range results {
		if r.Skipped != "" && r.Gap == "" {
			continue // not one for this search (no categories, can't search by id)
		}
		e, ok := byID[r.IndexerID]
		if !ok {
			e = &entry{}
			byID[r.IndexerID] = e
			order = append(order, r.IndexerID)
		}
		if r.Gap != "" && e.gap == "" {
			e.gap, e.retryAt = r.Gap, r.RetryAt
		}
	}
	for _, id := range order {
		e := byID[id]
		total++
		if e.gap == "" {
			searched++
			continue
		}
		gaps = append(gaps, e.gap)
		if at := time.UnixMilli(e.retryAt); e.retryAt > 0 && (retryAt.IsZero() || at.Before(retryAt)) {
			retryAt = at
		}
	}
	return searched, total, gaps, retryAt
}

// CoverageNote is "searched 1 of 3 indexers · LimeTorrents resting until
// 17:33", or "" when every indexer that should have been asked answered.
func CoverageNote(results []Result) string {
	searched, total, gaps, _ := Coverage(results)
	if len(gaps) == 0 {
		return ""
	}
	return fmt.Sprintf("searched %d of %d indexers · %s", searched, total, strings.Join(gaps, " · "))
}

// searchBudget is how long one search may spend on one indexer, all its
// requests and waits for the limiter together; each request gets the
// search timeout to answer (v0.2.5: the timeout used to cover the wait for
// the limiter as well). It leaves room for one request to be tried again
// on a new connection after a dead kept-alive one swallowed it.
func searchBudget(timeout time.Duration) time.Duration { return 2*timeout + 10*time.Second }

// FilmQuery describes the film to search for.
type FilmQuery struct {
	Title  string
	Year   int
	IMDbID string
	TMDbID int
	Tags   []int
}

// Found is one release with the indexer it came from.
type Found struct {
	Indexer dbgen.Indexer
	Release newznab.Release
}

// maxPages bounds paging through one indexer for one query.
const maxPages = 10

// fanOut searches every enabled, available search indexer that keep
// accepts, in parallel. Each indexer gets the search timeout for all its
// queries; one that is slow is cancelled and reported, and doesn't hold
// up the rest. Results are capped per indexer and de-duplicated.
func (s *Service) fanOut(ctx context.Context, keep func(dbgen.Indexer) bool, build func(dbgen.Indexer, newznab.Caps) ([]newznab.Query, string)) ([]Found, []Result, error) {
	rows, err := s.DB.Q.ListIndexers(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list indexers: %w", err)
	}
	timeout := s.searchTimeout(ctx)
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		found   []Found
		results []Result
	)
	// Goroutines started for earlier indexers append under mu as well.
	skipped := func(res Result) {
		mu.Lock()
		results = append(results, res)
		mu.Unlock()
	}
	for _, r := range rows {
		if r.Enabled == 0 || r.EnableSearch == 0 || (keep != nil && !keep(r)) {
			continue
		}
		res := Result{IndexerID: r.ID, Indexer: r.Name}
		var caps newznab.Caps
		_ = json.Unmarshal([]byte(r.CapsJson), &caps)
		if r.Kind == "cardigann" {
			if e, err := s.engine(ctx, r); err == nil {
				caps = e.Caps()
			}
		}
		// First whether it's one to ask at all (an album search and an
		// indexer with no music categories): one that isn't is no gap, resting
		// or not, so it neither says "searched 1 of 3" nor queues the search
		// again (field notes item 119).
		queries, skip := build(r, caps)
		if skip != "" || len(queries) == 0 {
			if skip == "" {
				skip = "nothing to ask it"
			}
			res.Skipped = r.Name + " " + skip
			skipped(res)
			continue
		}
		if why, gap, until := s.availability(ctx, r, "query"); why != "" {
			res.Skipped, res.Gap, res.RetryAt = why, gap, until
			skipped(res)
			continue
		}
		wg.Add(1)
		go func(r dbgen.Indexer, res Result) {
			defer wg.Done()
			// Its own budget (item 67): an indexer behind FlareSolverr gets
			// FlareSolverr's timeout, and its wait in the queue isn't counted.
			cctx, cancel, timeout := s.withBudget(ctx, r, timeout)
			defer cancel()
			start := time.Now()
			var rels []newznab.Release
			callErr := s.recovered(r.Name, func() (err error) {
				rels, err = s.searchOne(cctx, r, caps, queries)
				return err
			})
			took := time.Since(start)
			res.TookMs = took.Milliseconds()
			var gapUntil int64
			if callErr != nil {
				gapUntil = s.retryAt(context.WithoutCancel(ctx), r)
			}
			mu.Lock()
			defer mu.Unlock()
			if callErr != nil {
				var we *httpx.WaitError
				switch {
				case errors.As(callErr, &we):
					// Never asked: not a failure of the indexer.
					res.Skipped, res.Gap = r.Name+" "+we.Error(), r.Name+" busy"
					if !we.Until.IsZero() {
						res.Gap = r.Name + " paused until " + s.clock(we.Until.UnixMilli())
						gapUntil = max(gapUntil, we.Until.UnixMilli())
					}
				case errors.Is(callErr, context.DeadlineExceeded) || errors.Is(cctx.Err(), context.DeadlineExceeded):
					res.Error = fmt.Sprintf("%s didn't answer within %s, so its results were left out", r.Name, timeout)
					res.Gap = r.Name + " didn't answer"
				default:
					res.Error = r.Name + " " + plain(callErr)
					res.Gap = gapFor(r.Name, callErr)
				}
				res.RetryAt = gapUntil
				results = append(results, res)
				return
			}
			res.Count = len(rels)
			results = append(results, res)
			for _, rel := range rels {
				found = append(found, Found{Indexer: r, Release: rel})
			}
		}(r, res)
	}
	wg.Wait()
	found, dups := dedupe(found)
	for i := range results {
		results[i].Duplicates = dups[results[i].IndexerID]
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Indexer < results[j].Indexer })
	return found, results, nil
}

// gapFor says in a few words why an indexer's search failed.
func gapFor(name string, err error) string {
	var se *httpx.StatusError
	var ue *flaresolverr.UnreachableError
	switch {
	case errors.As(err, &ue):
		return name + " needs FlareSolverr, which isn't answering"
	case errors.As(err, &se) && se.Code == 429:
		return name + " is rate-limiting us"
	case errors.As(err, &se) && se.Code >= 500:
		return name + " had a server error"
	case errors.As(err, &se):
		return fmt.Sprintf("%s answered %d", name, se.Code)
	}
	return name + " failed"
}

// retryAt is when an indexer that just failed a search can be asked
// again: when its back-off ends, if it is resting now, else in a few
// minutes.
func (s *Service) retryAt(ctx context.Context, r dbgen.Indexer) int64 {
	at := s.Clock.Now().Add(retryAfterError).UnixMilli()
	if st, err := s.DB.Q.GetIndexerStatus(ctx, r.ID); err == nil && st.DisabledUntil > at {
		at = st.DisabledUntil
	}
	return at
}

// searchOne runs an indexer's queries, paging Newznab/Torznab results up
// to the indexer's result cap. Every request is logged as a query.
func (s *Service) searchOne(ctx context.Context, r dbgen.Indexer, caps newznab.Caps, queries []newznab.Query) ([]newznab.Release, error) {
	sr, err := s.searcher(ctx, r)
	if err != nil {
		return nil, err
	}
	limit := int(r.ResultLimit)
	if limit <= 0 {
		limit = 100
	}
	page := caps.LimitMax
	if page <= 0 {
		page = 100
	}
	var out []newznab.Release
	seen := map[string]bool{}
	for _, q := range queries {
		q.Offset = 0
		for p := 0; p < maxPages && len(out) < limit; p++ {
			if p > 0 {
				if why := s.unavailable(ctx, r, "query"); why != "" {
					break // the hourly limit: keep what we have
				}
			}
			q.Limit = min(limit-len(out), page)
			start := time.Now()
			got, err := sr.Search(ctx, q)
			err = timedOut(ctx, err)
			s.record(context.WithoutCancel(ctx), r, "query", time.Since(start), err, len(got))
			if err != nil {
				if len(out) > 0 && p > 0 {
					return out, nil
				}
				return nil, err
			}
			added := 0
			for _, rel := range got {
				if seen[rel.GUID] {
					continue
				}
				seen[rel.GUID] = true
				out = append(out, rel)
				added++
				if len(out) >= limit {
					break
				}
			}
			// Only Newznab/Torznab page; stop on a short page.
			if r.Kind == "cardigann" || len(got) < q.Limit || added == 0 {
				break
			}
			q.Offset += len(got)
		}
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// dedupe keeps one copy of a release several indexers list: the one from
// the preferred indexer (lower priority number), then the better seeded.
// When the copy kept has no size worth the name (none, a stand-in, a few
// bytes misread) and the one dropped has, the kept copy takes it: the same
// torrent weighs the same, and an unknown size isn't taken by itself where
// the profile limits size.
func dedupe(in []Found) ([]Found, map[int64]int) {
	best := map[string]int{}
	dups := map[int64]int{}
	var out []Found
	for _, f := range in {
		k := dedupeKey(f)
		i, ok := best[k]
		if !ok {
			best[k] = len(out)
			out = append(out, f)
			continue
		}
		keep, drop := out[i], f
		if f.Indexer.Priority < keep.Indexer.Priority || (f.Indexer.Priority == keep.Indexer.Priority && f.Release.Seeders > keep.Release.Seeders) {
			keep, drop = f, out[i]
		}
		dups[drop.Indexer.ID]++
		if keep.Release.Size < MinVideoSize && drop.Release.Size > keep.Release.Size {
			keep.Release.Size, keep.Release.SizeText, keep.Release.SizeStandIn = drop.Release.Size, drop.Release.SizeText, drop.Release.SizeStandIn
		}
		out[i] = keep
	}
	return out, dups
}

func dedupeKey(f Found) string {
	if h := strings.ToLower(f.Release.InfoHash); h != "" {
		return f.Indexer.Protocol + ":h:" + h
	}
	if m := f.Release.MagnetURL; m != "" {
		if i := strings.Index(strings.ToLower(m), "btih:"); i >= 0 {
			h := strings.ToLower(m[i+5:])
			if j := strings.IndexAny(h, "&"); j >= 0 {
				h = h[:j]
			}
			return f.Indexer.Protocol + ":h:" + h
		}
	}
	t := strings.ToLower(strings.Map(func(r rune) rune {
		if r == ' ' || r == '.' || r == '_' || r == '-' {
			return -1
		}
		return r
	}, f.Release.Title))
	// Sizes reported by different indexers differ slightly: 64 MB buckets.
	return fmt.Sprintf("%s:t:%s:%d", f.Indexer.Protocol, t, f.Release.Size>>26)
}

// candidates turns what the indexers found into the engine's candidates.
// video says the search was for a film or episodes (sizeguard.go).
func (s *Service) candidates(found []Found, video bool) []decision.Candidate {
	out := make([]decision.Candidate, 0, len(found))
	for _, f := range found {
		rel := f.Release
		s.guardSize(f.Indexer, &rel, video)
		out = append(out, Candidate(f.Indexer, rel))
	}
	return out
}

// SearchFilm queries every enabled search indexer in parallel, by id where
// supported and by title + year otherwise.
func (s *Service) SearchFilm(ctx context.Context, fq FilmQuery) ([]decision.Candidate, []Result, error) {
	found, results, err := s.fanOut(ctx, func(r dbgen.Indexer) bool { return tagsMatch(r.TagsJson, fq.Tags) },
		func(r dbgen.Indexer, caps newznab.Caps) ([]newznab.Query, string) {
			var cats []int
			_ = json.Unmarshal([]byte(r.CategoriesJson), &cats)
			q := newznab.Query{Type: "search", Q: fq.Title, Year: fq.Year, Categories: cats}
			if caps.MovieSearch {
				q.Type = "movie"
				switch {
				case caps.Supports("tmdbid") && fq.TMDbID > 0:
					q.TMDbID, q.Q, q.Year = fq.TMDbID, "", 0
				case caps.Supports("imdbid") && fq.IMDbID != "":
					q.IMDbID, q.Q, q.Year = fq.IMDbID, "", 0
				}
			}
			if q.Q != "" && q.Year > 0 && q.Type == "search" {
				q.Q = fmt.Sprintf("%s %d", q.Q, q.Year)
				q.Year = 0
			}
			return []newznab.Query{q}, ""
		})
	if err != nil {
		return nil, nil, err
	}
	return s.candidates(found, true), results, nil
}

// SearchSeries queries every enabled search indexer in parallel for a
// series query, in the indexer's TV categories.
func (s *Service) SearchSeries(ctx context.Context, sq SeriesQuery) ([]decision.Candidate, []Result, error) {
	found, results, err := s.fanOut(ctx, func(r dbgen.Indexer) bool { return tagsMatch(r.TagsJson, sq.Tags) },
		func(r dbgen.Indexer, caps newznab.Caps) ([]newznab.Query, string) {
			cats := tvCats(r)
			qs := []newznab.Query{tvQuery(caps, cats, sq)}
			if sq.Type == "anime" && sq.Absolute > 0 {
				for _, t := range sq.SceneTitles {
					alt := sq
					alt.Title = t
					qs = append(qs, tvQuery(caps, cats, alt))
				}
			}
			return qs, ""
		})
	if err != nil {
		return nil, nil, err
	}
	return s.candidates(found, true), results, nil
}

// Filter narrows a raw search (feeds and the Prowlarr compat API).
type Filter struct {
	IDs      []int64 // nil = every indexer
	Protocol string  // "" | torrent | usenet
}

// Search runs a Newznab-style query across indexers (the outbound feeds
// and the Prowlarr search). Ids the indexer can't search by are dropped
// when there's a title to fall back on; otherwise that indexer is skipped.
func (s *Service) Search(ctx context.Context, q newznab.Query, f Filter) ([]Found, []Result, error) {
	return s.fanOut(ctx, func(r dbgen.Indexer) bool {
		if f.Protocol != "" && r.Protocol != f.Protocol {
			return false
		}
		return f.IDs == nil || slices.Contains(f.IDs, r.ID)
	}, func(r dbgen.Indexer, caps newznab.Caps) ([]newznab.Query, string) {
		return adaptQuery(q, caps)
	})
}

// adaptQuery fits a query to what an indexer supports.
func adaptQuery(q newznab.Query, caps newznab.Caps) ([]newznab.Query, string) {
	out := q
	supports := func(params []string, p string) bool {
		for _, x := range params {
			if strings.EqualFold(x, p) {
				return true
			}
		}
		return false
	}
	var params []string
	switch q.Type {
	case "movie":
		if !caps.MovieSearch {
			out.Type = "search"
		}
		params = caps.MovieParams
	case "tvsearch":
		if !caps.TVSearch {
			out.Type = "search"
			if q.Season != "" {
				ep := ""
				if q.Ep != "" {
					ep = fmt.Sprintf("E%02s", q.Ep)
				}
				out.Q = strings.TrimSpace(fmt.Sprintf("%s S%02s%s", q.Q, q.Season, ep))
				out.Season, out.Ep = "", ""
			}
		}
		params = caps.TVParams
	case "music":
		if !caps.MusicSearch {
			out.Type = "search"
			out.Q = strings.TrimSpace(strings.Join([]string{q.Q, q.Artist, q.Album}, " "))
			out.Artist, out.Album = "", ""
		}
		params = caps.MusicParams
	default:
		out.Type = "search"
	}
	if out.Type != "search" {
		if q.IMDbID != "" && !supports(params, "imdbid") {
			out.IMDbID = ""
		}
		if q.TMDbID > 0 && !supports(params, "tmdbid") {
			out.TMDbID = 0
		}
		if q.TVDbID > 0 && !supports(params, "tvdbid") {
			out.TVDbID = 0
		}
	} else {
		out.IMDbID, out.TMDbID, out.TVDbID = "", 0, 0
	}
	hadID := q.IMDbID != "" || q.TMDbID > 0 || q.TVDbID > 0
	hasID := out.IMDbID != "" || out.TMDbID > 0 || out.TVDbID > 0
	if hadID && !hasID && strings.TrimSpace(out.Q) == "" {
		return nil, "can't search by that id and no title was given"
	}
	return []newznab.Query{out}, ""
}

// Candidate converts an indexer release to an engine candidate.
func Candidate(r dbgen.Indexer, rel newznab.Release) decision.Candidate {
	c := decision.Candidate{
		GUID: rel.GUID, Title: rel.Title, Indexer: r.Name, IndexerID: int(r.ID), IndexerPriority: int(r.Priority),
		Protocol: decision.Protocol(r.Protocol), Size: rel.Size, PublishDate: rel.PublishDate, Seeders: rel.Seeders,
		Leechers: max(rel.Peers-rel.Seeders, 0), Grabs: rel.Grabs, DownloadURL: rel.Link, InfoURL: rel.InfoURL,
		TMDbID: rel.TMDbID, IMDbID: rel.IMDbID, Languages: rel.Languages, TVDbID: rel.TVDbID, Categories: rel.Categories,
	}
	if rel.MagnetURL != "" && c.DownloadURL == "" {
		c.DownloadURL = rel.MagnetURL
	}
	if rel.DownloadVol == 0 {
		c.IndexerFlags |= decision.FlagFreeleech
	} else if rel.DownloadVol <= 0.5 {
		c.IndexerFlags |= decision.FlagHalfleech
	}
	if rel.UploadVol >= 2 {
		c.IndexerFlags |= decision.FlagDoubleUpload
	}
	return c
}

// RSSResult is new releases from one indexer's feed.
type RSSResult struct {
	Indexer    string
	Candidates []decision.Candidate
	Err        error
	// NotDue is set when the indexer's own RSS interval hasn't passed.
	NotDue bool
}

// RSS fetches each enabled RSS indexer's feed and returns releases newer
// than the last one seen. Indexers with their own RSS interval are read
// only when it has passed.
func (s *Service) RSS(ctx context.Context) ([]RSSResult, error) {
	rows, err := s.DB.Q.ListIndexers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list indexers: %w", err)
	}
	timeout := s.searchTimeout(ctx)
	var out []RSSResult
	for _, r := range rows {
		if r.Enabled == 0 || r.EnableRss == 0 {
			continue
		}
		if why := s.unavailable(ctx, r, "query"); why != "" {
			out = append(out, RSSResult{Indexer: r.Name, Err: errors.New(why)})
			continue
		}
		st, _ := s.DB.Q.GetIndexerStatus(ctx, r.ID)
		if r.RssIntervalMin > 0 && st.LastRssAt > 0 &&
			s.Clock.Now().Before(time.UnixMilli(st.LastRssAt).Add(time.Duration(r.RssIntervalMin)*time.Minute-30*time.Second)) {
			out = append(out, RSSResult{Indexer: r.Name, NotDue: true})
			continue
		}
		var cats []int
		_ = json.Unmarshal([]byte(r.CategoriesJson), &cats)
		// One feed covers films and series: the matchers sort them out.
		for _, c := range tvCats(r) {
			if !slices.Contains(cats, c) {
				cats = append(cats, c)
			}
		}
		// Albums too, once the library has artists (phase 8).
		if s.MusicWanted != nil && s.MusicWanted(ctx) {
			for _, c := range musicCats(r) {
				if !slices.Contains(cats, c) {
					cats = append(cats, c)
				}
			}
		}
		cctx, cancel, _ := s.withBudget(ctx, r, timeout)
		start := time.Now()
		var rels []newznab.Release
		sr, err := s.searcher(cctx, r)
		if err == nil {
			rels, err = sr.Search(cctx, newznab.Query{Type: "search", Categories: cats, Limit: min(int(max(r.ResultLimit, 1)), 100)})
		}
		cancel()
		s.record(ctx, r, "rss", time.Since(start), err, len(rels))
		if err != nil {
			out = append(out, RSSResult{Indexer: r.Name, Err: err})
			continue
		}
		res := RSSResult{Indexer: r.Name}
		for _, rel := range rels {
			if rel.GUID == st.LastRssGuid {
				break // feeds are newest first; stop at the last one seen
			}
			s.guardSize(r, &rel, false)
			res.Candidates = append(res.Candidates, Candidate(r, rel))
		}
		s.mu.Lock()
		st2, _ := s.DB.Q.GetIndexerStatus(ctx, r.ID)
		guid := st2.LastRssGuid
		if len(rels) > 0 {
			guid = rels[0].GUID
		}
		_ = s.DB.Q.UpsertIndexerStatus(ctx, dbgen.UpsertIndexerStatusParams{
			IndexerID: r.ID, DisabledUntil: st2.DisabledUntil, FailureCount: st2.FailureCount, LastError: st2.LastError,
			AvgMs: st2.AvgMs, LastRssAt: s.Clock.Now().UnixMilli(), LastRssGuid: guid, UpdatedAt: s.Clock.Now().UnixMilli(),
		})
		s.mu.Unlock()
		out = append(out, res)
	}
	return out, nil
}
