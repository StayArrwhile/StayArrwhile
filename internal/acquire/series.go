package acquire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// seriesRequest says what a series search is for.
type seriesRequest struct {
	// requested episodes (nil: any wanted episode, as RSS).
	requested map[int64]bool
	// season is true for a whole-season search (packs considered).
	season bool
	search string // manual | auto | rss
	// pass: one of many in a pass (the held releases coming due), which
	// doesn't wait for the series' turn (passWait).
	pass bool
	// replace: a search for copies that fit over files that don't.
	replace *decision.Replace
}

// seriesState is what the strategy needs to know about a series' episodes.
type seriesState struct {
	sr      dbgen.Series
	eps     []dbgen.Episode
	profile decision.Profile
	now     int64
}

func (st seriesState) aired(e dbgen.Episode) bool { return e.AirDateUtc > 0 && e.AirDateUtc <= st.now }

// seasonCounts returns how many monitored episodes of a season have aired
// and how many of those have no file, and how many haven't aired.
func (st seriesState) seasonCounts(season int64) (aired, missing, unaired int) {
	for _, e := range st.eps {
		if e.SeasonNumber != season {
			continue
		}
		if !st.aired(e) {
			unaired++
			continue
		}
		if e.Monitored == 0 {
			continue
		}
		aired++
		if e.FileID == nil {
			missing++
		}
	}
	return aired, missing, unaired
}

// seasonEnded reports whether every episode of a season has aired.
func (st seriesState) seasonEnded(season int64) bool {
	_, _, unaired := st.seasonCounts(season)
	return unaired == 0 && hasEpisodesIn(st.eps, season)
}

func hasEpisodesIn(eps []dbgen.Episode, season int64) bool {
	for _, e := range eps {
		if e.SeasonNumber == season {
			return true
		}
	}
	return false
}

// packPolicy is the series' season-pack rule for a season, with the
// storm-warning fix ("episodes, then pack") applied while it airs.
func (st seriesState) packPolicy(season int64) string {
	if st.sr.EpisodesThenPack > 0 && st.sr.EpisodesThenPack == season && !st.seasonEnded(season) {
		return "episodes"
	}
	return st.sr.SeasonPack
}

// SeasonStrategy says how an automatic search covers a season
// (DECISION-ENGINE §8): "season" when a pack is the way (≥50% missing, or
// the series prefers packs), else "episodes".
func SeasonStrategy(policy string, aired, missing int) string {
	switch policy {
	case "episodes":
		return "episodes"
	case "prefer":
		return "season"
	}
	if decision.PreferSeasonSearch(missing, aired) && aired > 1 {
		return "season"
	}
	return "episodes"
}

func (s *Service) seriesState(ctx context.Context, sr dbgen.Series) (seriesState, error) {
	dctx, err := s.Profiles.SeriesContext(ctx, sr.ProfileID, sr.ID, "auto")
	if err != nil {
		return seriesState{}, err
	}
	eps, err := s.DB.Q.ListEpisodes(ctx, sr.ID)
	if err != nil {
		return seriesState{}, err
	}
	return seriesState{sr: sr, eps: eps, profile: dctx.Profile, now: s.Clock.Now().UnixMilli()}, nil
}

func (s *Service) seriesContext(ctx context.Context, sr dbgen.Series, search string) (*decision.Context, error) {
	dctx, err := s.Profiles.SeriesContext(ctx, sr.ProfileID, sr.ID, search)
	if err != nil {
		return nil, err
	}
	dctx.Blocklisted = func(c decision.Candidate) *decision.Blocked {
		rows, err := s.DB.Q.ListBlocklistForItem(ctx, dbgen.ListBlocklistForItemParams{ItemKind: "series", ItemID: sr.ID})
		if err != nil {
			return nil
		}
		for _, b := range rows {
			if (b.Guid != "" && b.Guid == c.GUID) || (strings.EqualFold(b.SourceTitle, c.Title) && (b.IndexerID == 0 || b.IndexerID == int64(c.IndexerID))) {
				return &decision.Blocked{At: time.UnixMilli(b.AddedAt), Reason: b.Reason}
			}
		}
		return nil
	}
	active, _ := s.DB.Q.ListActiveDownloads(ctx)
	dctx.InQueue = func(it decision.Item) *decision.Queued {
		for _, d := range active {
			if d.ItemKind != "series" || d.ItemID != sr.ID {
				continue
			}
			// A person choosing a release isn't held by a download stuck in
			// Needs you: "Already downloading" means one that is (item 113).
			if d.Status == "blocked" && search == "manual" {
				continue
			}
			for _, id := range downloads.DownloadEpisodes(d) {
				if slices.Contains(it.EpisodeIDs, id) {
					var dec decision.Decision
					_ = json.Unmarshal([]byte(d.ReleaseJson), &dec)
					return &decision.Queued{Title: d.Title, QualityID: int(d.QualityID), Score: int(d.CfScore), Revision: dec.Revision, Group: dec.Parsed.ReleaseGroup, Progress: d.Progress}
				}
			}
		}
		return nil
	}
	dctx.IndexerUnavailable = func(id int) string { return s.Indexers.GrabUnavailable(ctx, int64(id)) }
	dctx.IndexerMinSeeders = s.Indexers.MinSeedersLookup(ctx)
	if s.FreeSpace != nil {
		probe := filepath.Dir(filepath.FromSlash(sr.Path))
		if sr.RootFolderID != nil {
			if root, err := s.DB.Q.GetRootFolder(ctx, *sr.RootFolderID); err == nil {
				probe = filepath.FromSlash(root.Path)
			}
		}
		if free, err := s.FreeSpace(probe); err == nil {
			dctx.FreeSpace = free
			dctx.Location = filepath.ToSlash(probe)
		}
		if s.Disk != nil {
			dctx.Disk = s.Disk(ctx, probe, dctx.FreeSpace)
		}
	}
	return dctx, nil
}

// seriesItem builds the engine's view of the episodes one release covers.
func (s *Service) seriesItem(ctx context.Context, st seriesState, p parser.Release, req seriesRequest) (decision.Item, error) {
	sr := st.sr
	it := decision.Item{
		Kind: "episode", ID: sr.ID, Title: sr.Title, AltTitles: library.AltTitleNames(sr), Year: int(sr.Year),
		TMDbID: int(sr.TmdbID), TVDbID: int(sr.TvdbID), IMDbID: sr.ImdbID, OriginalLanguage: sr.OriginalLanguage,
		SpokenLanguages: library.SpokenLanguages(sr.SpokenLanguagesJson),
		SeriesType:      sr.SeriesType,
	}
	tags, err := s.Series.Tags(ctx, sr.ID)
	if err != nil {
		return it, err
	}
	for _, t := range tags {
		it.Tags = append(it.Tags, int(t))
	}
	eps, unmapped, err := s.Series.Resolve(ctx, sr, p)
	if err != nil {
		return it, err
	}
	it.Unmapped = unmapped
	if len(eps) == 0 {
		return it, nil
	}
	pack := p.IsSeasonPack || p.IsMultiSeason
	it.Season, it.Seasons, it.Episodes, it.EpisodeIDs = library.EpisodeNumbers(eps)
	it.Label = decision.EpisodeLabel(it.Season, it.Seasons, it.Episodes, pack)
	runtime := int(sr.Runtime)
	for _, e := range eps {
		if e.Runtime > 0 {
			runtime = int(e.Runtime)
			break
		}
	}
	it.RuntimeMin = runtime * len(eps)
	existing := s.Series.ExistingFor
	if pack {
		existing = s.Series.PackExisting // a kept episode's file is left out of a pack's import
	}
	if it.Existing, err = existing(ctx, st.profile, eps); err != nil {
		return it, err
	}
	for _, e := range eps {
		if !st.aired(e) {
			it.Unaired++
		}
	}
	policy := st.packPolicy(int64(it.Season))
	switch policy {
	case "episodes":
		it.AllowSeasonPack = false
	case "prefer":
		it.AllowSeasonPack = true
		it.PackOnly = true
	default:
		aired, missing, _ := st.seasonCounts(int64(it.Season))
		it.AllowSeasonPack = req.season || decision.PreferSeasonSearch(missing, aired)
	}
	if !pack {
		it.Unaired = 0 // an early single episode is still that episode
	}
	if req.requested != nil {
		hit := false
		for _, id := range it.EpisodeIDs {
			if req.requested[id] {
				hit = true
			}
		}
		if !hit {
			it.NotRequested = it.Label
		}
	}
	return it, nil
}

// evaluateSeries runs every candidate through the engine against the
// episodes it covers.
func (s *Service) evaluateSeries(ctx context.Context, sr dbgen.Series, cands []decision.Candidate, req seriesRequest) ([]decision.Decision, error) {
	st, err := s.seriesState(ctx, sr)
	if err != nil {
		return nil, err
	}
	dctx, err := s.seriesContext(ctx, sr, req.search)
	if err != nil {
		return nil, err
	}
	dctx.Replace = req.replace // replace_series.go
	pairs := make([]decision.Pair, 0, len(cands))
	for _, c := range dedupe(cands) {
		p := library.ParseFor(c.Title)
		it, err := s.seriesItem(ctx, st, p, req)
		if err != nil {
			return nil, err
		}
		// RSS only considers releases for monitored episodes.
		if req.requested == nil && req.search == "rss" && !anyMonitored(st.eps, it.EpisodeIDs) {
			continue
		}
		pairs = append(pairs, decision.Pair{Item: it, Candidate: c})
	}
	return decision.EvaluatePairs(dctx, pairs), nil
}

func anyMonitored(eps []dbgen.Episode, ids []int64) bool {
	for _, e := range eps {
		if e.Monitored != 0 && slices.Contains(ids, e.ID) {
			return true
		}
	}
	return false
}

// SeriesQueryFor builds the indexer query for a season or one episode.
func (s *Service) SeriesQueryFor(ctx context.Context, sr dbgen.Series, season int, ep *dbgen.Episode) indexers.SeriesQuery {
	q := indexers.SeriesQuery{Title: sr.Title, Year: int(sr.Year), TVDbID: int(sr.TvdbID), TMDbID: int(sr.TmdbID), IMDbID: sr.ImdbID,
		Type: sr.SeriesType, Season: season}
	if tags, err := s.Series.Tags(ctx, sr.ID); err == nil {
		for _, t := range tags {
			q.Tags = append(q.Tags, int(t))
		}
	}
	if ep != nil {
		q.Season, q.Episode = int(ep.SeasonNumber), int(ep.EpisodeNumber)
		if sr.SeriesType == "daily" {
			q.AirDate = ep.AirDate
		}
		if sr.SeriesType == "anime" {
			q.Absolute = int(ep.AbsoluteNumber)
		}
	}
	if sr.SeriesType == "anime" {
		for _, a := range library.AltTitles(sr) {
			if a.Season < 0 || a.Season == season {
				q.SceneTitles = append(q.SceneTitles, a.Title)
			}
		}
	}
	return q
}

// SeriesManualResult is the series page's release table.
type SeriesManualResult struct {
	SeriesID   int64               `json:"seriesId"`
	Season     int                 `json:"season"`
	EpisodeID  int64               `json:"episodeId,omitempty"`
	Label      string              `json:"label"`
	Decisions  []decision.Decision `json:"decisions"`
	Indexers   []indexers.Result   `json:"indexers"`
	SearchedAt time.Time           `json:"searchedAt"`
}

func seriesCacheKey(seriesID int64) int64 { return -seriesID }

// ManualSeries searches every indexer for one episode (episodeID) or a
// whole season and returns every candidate with its verdict.
func (s *Service) ManualSeries(ctx context.Context, seriesID int64, season int, episodeID int64) (SeriesManualResult, error) {
	sr, err := s.Series.Get(ctx, seriesID)
	if err != nil {
		return SeriesManualResult{}, err
	}
	req := seriesRequest{search: "manual", requested: map[int64]bool{}}
	var q indexers.SeriesQuery
	label := fmt.Sprintf("Season %d", season)
	if episodeID != 0 {
		ep, err := s.DB.Q.GetEpisode(ctx, episodeID)
		if err != nil || ep.SeriesID != seriesID {
			return SeriesManualResult{}, library.ErrNotFound
		}
		req.requested[ep.ID] = true
		season = int(ep.SeasonNumber)
		q = s.SeriesQueryFor(ctx, sr, season, &ep)
		label = decision.EpisodeLabel(season, nil, []int{int(ep.EpisodeNumber)}, false)
	} else {
		req.season = true
		eps, _ := s.DB.Q.ListEpisodes(ctx, seriesID)
		for _, e := range eps {
			if e.SeasonNumber == int64(season) {
				req.requested[e.ID] = true
			}
		}
		q = s.SeriesQueryFor(ctx, sr, season, nil)
	}
	cands, results, err := s.Indexers.SearchSeries(ctx, q)
	if err != nil {
		return SeriesManualResult{}, err
	}
	ds, err := s.evaluateSeries(ctx, sr, cands, req)
	if err != nil {
		return SeriesManualResult{}, err
	}
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[int64]cached{}
	}
	s.cache[seriesCacheKey(seriesID)] = cached{at: s.Clock.Now(), decisions: ds}
	s.mu.Unlock()
	_ = s.DB.Q.SetSeriesSearched(ctx, dbgen.SetSeriesSearchedParams{ID: seriesID, At: s.Clock.Now().UnixMilli()})
	if results == nil {
		results = []indexers.Result{}
	}
	return SeriesManualResult{SeriesID: seriesID, Season: season, EpisodeID: episodeID, Label: label, Decisions: ds,
		Indexers: results, SearchedAt: s.Clock.Now()}, nil
}

// GrabSeriesManual grabs a release from the series' last manual search. A
// release for another series, or with no episodes mapped, is never sent.
func (s *Service) GrabSeriesManual(ctx context.Context, seriesID int64, guid string, indexerID int) (dbgen.Download, error) {
	s.mu.Lock()
	c, ok := s.cache[seriesCacheKey(seriesID)]
	s.mu.Unlock()
	if !ok || s.Clock.Now().Sub(c.at) > 30*time.Minute {
		return dbgen.Download{}, ErrNotCached
	}
	for _, d := range c.decisions {
		if d.Candidate.GUID != guid || (indexerID != 0 && d.Candidate.IndexerID != indexerID) {
			continue
		}
		if d.Has(decision.CodeUnknownItem) || len(d.EpisodeIDs) == 0 {
			msg := "It names no episode of this series"
			if len(d.Rejections) > 0 {
				msg = d.Rejections[0].Message
			}
			return dbgen.Download{}, &RefusedError{Kind: "series", Reason: msg}
		}
		sr, err := s.Series.Get(ctx, seriesID)
		if err != nil {
			return dbgen.Download{}, err
		}
		unlock, err := s.turn(ctx, "series", seriesID)
		if err != nil {
			return dbgen.Download{}, err
		}
		defer unlock()
		return s.grabSeries(ctx, sr, d, true)
	}
	return dbgen.Download{}, ErrNotCached
}

func (s *Service) grabSeries(ctx context.Context, sr dbgen.Series, d decision.Decision, manual bool) (dbgen.Download, error) {
	return s.Downloads.Grab(ctx, downloads.GrabRequest{ItemKind: "series", ItemID: sr.ID, ItemIDs: d.EpisodeIDs,
		ItemName: sr.Title + " " + d.Label, Decision: d, Manual: manual})
}

// SeriesAutoResult says what an automatic series search did.
type SeriesAutoResult struct {
	Searches int      `json:"searches"` // indexer queries made
	Found    int      `json:"found"`
	Accepted int      `json:"accepted"`
	Grabbed  []string `json:"grabbed"`
	Pending  []string `json:"pending"`
	Reason   string   `json:"reason,omitempty"`
	// Note says in a few words why nothing was grabbed (Discover shows it).
	Note string   `json:"note,omitempty"`
	Plan []string `json:"plan"` // "Season 2 (pack: 5 of 8 missing)", "S02E05"
	// covered: the requested episodes a grabbed or held release covers.
	covered map[int64]bool
	// busy: the decision found the series' turn taken.
	busy bool
}

// AutoSeries searches for wanted episodes of a series and grabs the best
// releases. episodeIDs nil means every wanted episode. For each season it
// searches the whole season when a pack is the way (≥50% missing or the
// series prefers packs), otherwise episode by episode.
func (s *Service) AutoSeries(ctx context.Context, seriesID int64, episodeIDs []int64) (SeriesAutoResult, error) {
	res := SeriesAutoResult{Grabbed: []string{}, Pending: []string{}, Plan: []string{}}
	sr, err := s.Series.Get(ctx, seriesID)
	if err != nil {
		return res, err
	}
	st, err := s.seriesState(ctx, sr)
	if err != nil {
		return res, err
	}
	want := map[int64]bool{}
	for _, id := range episodeIDs {
		want[id] = true
	}
	bySeason := map[int64][]dbgen.Episode{}
	for _, e := range st.eps {
		if episodeIDs != nil && !want[e.ID] {
			continue
		}
		if episodeIDs == nil && (e.Monitored == 0 || e.FileID != nil || !st.aired(e) || (e.SeasonNumber == 0 && sr.IncludeSpecials == 0)) {
			continue
		}
		bySeason[e.SeasonNumber] = append(bySeason[e.SeasonNumber], e)
	}
	seasons := make([]int64, 0, len(bySeason))
	for n := range bySeason {
		seasons = append(seasons, n)
	}
	sort.Slice(seasons, func(i, j int) bool { return seasons[i] < seasons[j] })
	if len(seasons) == 0 {
		res.Reason = "Nothing is wanted for this series"
		return res, nil
	}
	if err := s.free(ctx, "series", seriesID); err != nil {
		if !errors.Is(err, ErrBusy) {
			return res, err
		}
		res.Reason, res.Note = busyReason, busyReason
		return res, nil
	}
	var results []indexers.Result // every query's indexers, for the note
	var left []int64              // requested episodes nothing was grabbed or held for
	lastNote := ""
	add := func(r SeriesAutoResult) {
		res.Found += r.Found
		res.Accepted += r.Accepted
		res.Grabbed = append(res.Grabbed, r.Grabbed...)
		res.Pending = append(res.Pending, r.Pending...)
		if res.Reason == "" {
			res.Reason = r.Reason
		}
		lastNote = r.Note
	}
seasonLoop:
	for _, n := range seasons {
		eps := bySeason[n]
		aired, missing, _ := st.seasonCounts(n)
		strategy := SeasonStrategy(st.packPolicy(n), aired, missing)
		if n == 0 {
			strategy = "episodes" // specials have no packs
		}
		if strategy == "season" {
			req := seriesRequest{search: "auto", requested: map[int64]bool{}, season: true}
			for _, e := range eps {
				req.requested[e.ID] = true
			}
			res.Plan = append(res.Plan, fmt.Sprintf("Season %d as a pack (%d of %d aired episodes missing)", n, missing, aired))
			c, rs, err := s.Indexers.SearchSeries(ctx, s.SeriesQueryFor(ctx, sr, int(n), nil))
			if err != nil {
				return res, err
			}
			// The pack search was a search for each of its episodes: marked,
			// the missing search moves on to others. Unmarked, a series
			// waiting for packs filled every batch for good (audit D1-2).
			searchedAt := s.Clock.Now().UnixMilli()
			for _, e := range eps {
				_ = s.DB.Q.SetEpisodeSearched(ctx, dbgen.SetEpisodeSearchedParams{ID: e.ID, At: searchedAt})
			}
			res.Searches++
			results = append(results, rs...)
			r, err := s.decideSeries(ctx, sr, c, req)
			if err != nil {
				return res, err
			}
			add(r)
			if r.busy {
				break seasonLoop // busy since the look: no more queries (item 176)
			}
			// No pack grabbed or held for some episodes (rejected, none
			// acceptable, or nothing found): search those one by one, now
			// (v0.2.5). Not for a series that waits for packs, and not when
			// no indexer could be asked at all.
			rest := uncovered(eps, r.covered)
			searched, _, _, _ := indexers.Coverage(rs)
			if len(rest) == 0 || st.packPolicy(n) == "prefer" || searched == 0 {
				left = append(left, ids(rest)...)
				continue
			}
			res.Plan = append(res.Plan, fmt.Sprintf("then %d episodes one by one", len(rest)))
			eps = rest
		} else {
			for _, e := range eps {
				res.Plan = append(res.Plan, decision.EpisodeLabel(int(n), nil, []int{int(e.EpisodeNumber)}, false))
			}
		}
		r, rs, err := s.searchEpisodes(ctx, sr, n, eps)
		if err != nil {
			return res, err
		}
		res.Searches += len(eps)
		results = append(results, rs...)
		add(r)
		left = append(left, ids(uncovered(eps, r.covered))...)
		if r.busy {
			break // busy since the look: no more queries (item 176)
		}
	}
	_ = s.DB.Q.SetSeriesSearched(ctx, dbgen.SetSeriesSearchedParams{ID: seriesID, At: s.Clock.Now().UnixMilli()})
	res.Note = lastNote
	gapped := false
	if len(left) > 0 {
		// Some indexers couldn't be asked: say so, and search the episodes
		// still missing again once they can.
		reason, note := s.withGaps(ctx, results, res.Reason, lastNote, "episode_search",
			map[string]any{"seriesId": seriesID, "episodeIds": left})
		if note != lastNote {
			gapped = true
			res.Reason, res.Note = reason, note
			s.seriesNote(ctx, sr, seriesRequest{search: "auto"}, note)
		}
	}
	if len(res.Grabbed) > 0 && !gapped {
		res.Reason = ""
	}
	return res, nil
}

// searchEpisodes searches episodes of one season one by one and decides
// them together (singles that don't overlap are grabbed).
func (s *Service) searchEpisodes(ctx context.Context, sr dbgen.Series, season int64, eps []dbgen.Episode) (SeriesAutoResult, []indexers.Result, error) {
	req := seriesRequest{search: "auto", requested: map[int64]bool{}}
	var cands []decision.Candidate
	var results []indexers.Result
	for _, e := range eps {
		req.requested[e.ID] = true
		c, rs, err := s.Indexers.SearchSeries(ctx, s.SeriesQueryFor(ctx, sr, int(season), &e))
		if err != nil {
			return SeriesAutoResult{}, nil, err
		}
		cands = append(cands, c...)
		results = append(results, rs...)
		_ = s.DB.Q.SetEpisodeSearched(ctx, dbgen.SetEpisodeSearchedParams{ID: e.ID, At: s.Clock.Now().UnixMilli()})
	}
	r, err := s.decideSeries(ctx, sr, cands, req)
	return r, results, err
}

// uncovered returns the episodes no grabbed or held release covers.
func uncovered(eps []dbgen.Episode, covered map[int64]bool) []dbgen.Episode {
	var out []dbgen.Episode
	for _, e := range eps {
		if !covered[e.ID] {
			out = append(out, e)
		}
	}
	return out
}

func ids(eps []dbgen.Episode) []int64 {
	out := make([]int64, 0, len(eps))
	for _, e := range eps {
		out = append(out, e.ID)
	}
	return out
}

// decideSeries evaluates candidates (plus releases held for the requested
// episodes) and grabs the best non-overlapping set; a release the delay
// profile holds back is saved as pending.
func (s *Service) decideSeries(ctx context.Context, sr dbgen.Series, cands []decision.Candidate, req seriesRequest) (SeriesAutoResult, error) {
	res := SeriesAutoResult{Found: len(cands), covered: map[int64]bool{}}
	wait := s.turnWait()
	if req.pass {
		wait = passWait
	}
	unlock, err := s.turnWithin(ctx, "series", sr.ID, wait)
	if errors.Is(err, ErrBusy) {
		res.Reason, res.Note, res.busy = busyReason, busyReason, true
		return res, nil
	} else if err != nil {
		return res, err
	}
	defer unlock()
	for id := range req.requested {
		pend, _ := s.DB.Q.ListPendingForItem(ctx, dbgen.ListPendingForItemParams{ItemKind: "episode", ItemID: id})
		for _, p := range pend {
			var c decision.Candidate
			if json.Unmarshal([]byte(p.CandidateJson), &c) == nil {
				cands = append(cands, c)
			}
		}
	}
	if len(cands) == 0 {
		res.Reason = "Nothing found"
		res.Note = "nothing found yet"
		s.seriesNote(ctx, sr, req, res.Note)
		return res, nil
	}
	ds, err := s.evaluateSeries(ctx, sr, cands, req)
	if err != nil {
		return res, err
	}
	for _, d := range ds {
		if d.Accepted() {
			res.Accepted++
		}
	}
	held, err := s.grabSet(ctx, sr, ds, &res)
	if err != nil {
		return res, err
	}
	for _, d := range held {
		for _, id := range d.EpisodeIDs {
			res.covered[id] = true
		}
		cj, _ := json.Marshal(d.Candidate)
		if err := s.DB.Q.UpsertPending(ctx, dbgen.UpsertPendingParams{
			ItemKind: "episode", ItemID: d.EpisodeIDs[0], Title: d.Candidate.Title, CandidateJson: string(cj),
			PendingUntil: d.PendingUntil.UnixMilli(), AddedAt: s.Clock.Now().UnixMilli(),
		}); err != nil {
			return res, fmt.Errorf("hold pending release: %w", err)
		}
		res.Pending = append(res.Pending, d.Candidate.Title)
	}
	if len(res.Grabbed) == 0 && len(held) == 0 && len(ds) > 0 && len(ds[0].Rejections) > 0 {
		res.Reason = decision.Reason(ds) // the closest candidates' reason, with counts (item 117)
		res.Note = decision.SearchNote(ds)
	}
	s.seriesNote(ctx, sr, req, res.Note)
	return res, nil
}

// isTVCandidate reports whether a release belongs to series: TV categories,
// or a name with episode numbering.
func isTVCandidate(c decision.Candidate) (parser.Release, bool) {
	tvCat, filmCat := false, false
	for _, cat := range c.Categories {
		switch {
		case cat >= 5000 && cat < 6000:
			tvCat = true
		case cat >= 2000 && cat < 3000:
			filmCat = true
		}
	}
	p := parser.ParseEpisode(c.Title)
	numbered := len(p.Episodes) > 0 || p.IsSeasonPack || p.IsMultiSeason || p.AirDate != "" || len(p.AbsoluteEpisodes) > 0
	switch {
	case tvCat && p.Title != "":
		return p, true
	case filmCat:
		return p, false
	}
	return p, numbered && p.Title != ""
}

// rssSeries matches RSS candidates to series and grabs for wanted episodes.
func (s *Service) rssSeries(ctx context.Context, cands []decision.Candidate, out *RSSResult) {
	bySeries := map[int64][]decision.Candidate{}
	series := map[int64]dbgen.Series{}
	for _, c := range cands {
		p := library.ParseFor(c.Title)
		sr, ok := s.Series.MatchSeries(ctx, p, c.TVDbID, 0)
		if !ok {
			continue
		}
		series[sr.ID] = sr
		bySeries[sr.ID] = append(bySeries[sr.ID], c)
	}
	for id, cs := range bySeries {
		sr := series[id]
		if sr.Monitored == 0 {
			continue
		}
		out.Matched += len(cs)
		r, err := s.decideSeries(ctx, sr, cs, seriesRequest{search: "rss"})
		if err != nil {
			out.Errors = append(out.Errors, sr.Title+": "+err.Error())
			continue
		}
		out.Grabbed = append(out.Grabbed, r.Grabbed...)
	}
}

// processPendingEpisode re-evaluates a delayed series release. busy: the
// series' turn was taken, so its held releases wait for the next pass.
func (s *Service) processPendingEpisode(ctx context.Context, p dbgen.ListPendingDueRow) (busy, grabbed bool, err error) {
	ep, err := s.DB.Q.GetEpisode(ctx, p.ItemID)
	if err != nil {
		_ = s.DB.Q.ClearPendingForItem(ctx, dbgen.ClearPendingForItemParams(p))
		return false, false, nil
	}
	sr, err := s.Series.Get(ctx, ep.SeriesID)
	if err != nil {
		return false, false, err
	}
	if s.dropUnmonitored(ctx, p, sr.Monitored != 0 && ep.Monitored != 0, sr.Title) {
		return false, false, nil
	}
	r, err := s.decideSeries(ctx, sr, nil, seriesRequest{search: "auto", requested: map[int64]bool{ep.ID: true}, pass: true})
	if err != nil {
		return false, false, err
	}
	return r.busy, len(r.Grabbed) > 0, nil
}

// seriesNote keeps why the last automatic search for a series grabbed
// nothing (an RSS sync only sees a few releases, so it leaves the note).
func (s *Service) seriesNote(ctx context.Context, sr dbgen.Series, req seriesRequest, note string) {
	if req.search == "rss" {
		return
	}
	if err := s.DB.Q.SetSeriesSearchNote(ctx, dbgen.SetSeriesSearchNoteParams{ID: sr.ID, Note: note}); err != nil {
		s.Log.Warn("save search note", "series_id", sr.ID, "err", err)
	}
}
