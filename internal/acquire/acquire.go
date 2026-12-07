// Package acquire ties the library, indexers, decision engine and download
// clients together: manual and automatic film searches, RSS sync, pending
// (delayed) releases, and the scheduled film jobs.
package acquire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// Service runs searches and grabs.
type Service struct {
	DB        *db.DB
	Clock     clock.Clock
	Log       *slog.Logger
	Films     *library.Films
	Series    *library.Series
	Music     *library.Music // phase 8 (nil = no music)
	Profiles  *library.Profiles
	Indexers  *indexers.Service
	Downloads *downloads.Service
	// FreeSpace reports free bytes for a path (nil = unknown).
	FreeSpace func(path string) (int64, error)
	// Disk is Save disk space (F18): what the root folder at a path, with
	// free bytes free (-1: unknown), asks of the engine (nil: nothing).
	Disk func(ctx context.Context, rootPath string, free int64) decision.DiskStage
	// Retry queues a search job to run at a time (nil: none), and says
	// whether it did (false: too many are waiting already). An automatic
	// search that couldn't ask every indexer, and found nothing to grab,
	// is searched again once they can be asked (v0.2.5).
	Retry func(ctx context.Context, kind string, args map[string]any, at time.Time) (bool, error)

	retryMu   sync.Mutex
	retryNext time.Time // retries queued close together are spaced out

	mu    sync.Mutex
	cache map[int64]cached // manual-search results per film, for "grab this one"
	// rcache: the same for a replace search, apart, so a search of one kind
	// never hands its releases to a grab of the other; one for each title
	// and lower choice (replaceSlot).
	rcache map[replaceSlot]cached
	// Items makes evaluate-and-grab take turns per library item, with
	// imports and moves too when the app gives them one: a search must not
	// read a title as having no file while its import commits (item 157
	// D-9). nil: the service's own.
	Items *itemlock.Locks
	own   itemlock.Locks
	// TurnWait is how long a search waits for a title's turn (0 =
	// DefaultTurnWait; tests shorten it).
	TurnWait time.Duration
}

func (s *Service) items() *itemlock.Locks {
	if s.Items != nil {
		return s.Items
	}
	return &s.own
}

type cached struct {
	at        time.Time
	decisions []decision.Decision
	// replace: a replace search's, what it judged (replace.go).
	replace *replaceKey
}

// ManualResult is the Film page's release table.
type ManualResult struct {
	FilmID     int64               `json:"filmId"`
	Decisions  []decision.Decision `json:"decisions"`
	Indexers   []indexers.Result   `json:"indexers"`
	SearchedAt time.Time           `json:"searchedAt"`
}

func (s *Service) context(ctx context.Context, film dbgen.Film, search string) (*decision.Context, error) {
	dctx, err := s.Profiles.ItemContext(ctx, film.ProfileID, "film", film.ID, search)
	if err != nil {
		return nil, err
	}
	dctx.Blocklisted = func(c decision.Candidate) *decision.Blocked {
		rows, err := s.DB.Q.ListBlocklistForItem(ctx, dbgen.ListBlocklistForItemParams{ItemKind: "film", ItemID: film.ID})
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
	dctx.InQueue = func(decision.Item) *decision.Queued {
		d, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "film", ItemID: film.ID})
		if err != nil {
			return nil
		}
		// A person choosing a release isn't held by a download stuck in
		// Needs you: "Already downloading" means one that is (item 113).
		if d.Status == "blocked" && search == "manual" {
			return nil
		}
		var dec decision.Decision
		_ = json.Unmarshal([]byte(d.ReleaseJson), &dec)
		return &decision.Queued{Title: d.Title, QualityID: int(d.QualityID), Score: int(d.CfScore), Revision: dec.Revision, Group: dec.Parsed.ReleaseGroup, Progress: d.Progress}
	}
	dctx.IndexerUnavailable = func(id int) string { return s.Indexers.GrabUnavailable(ctx, int64(id)) }
	dctx.IndexerMinSeeders = s.Indexers.MinSeedersLookup(ctx)
	if s.FreeSpace != nil {
		probe := filepath.Dir(filepath.FromSlash(film.Path))
		if film.RootFolderID != nil {
			if root, err := s.DB.Q.GetRootFolder(ctx, *film.RootFolderID); err == nil {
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

func (s *Service) filmQuery(film dbgen.Film, item decision.Item) indexers.FilmQuery {
	return indexers.FilmQuery{Title: film.Title, Year: int(film.Year), IMDbID: film.ImdbID, TMDbID: int(film.TmdbID), Tags: item.Tags}
}

// Manual searches every indexer and returns every candidate with its
// verdict, ranked (the Film page's release table).
func (s *Service) Manual(ctx context.Context, filmID int64) (ManualResult, error) {
	film, err := s.Films.Get(ctx, filmID)
	if err != nil {
		return ManualResult{}, err
	}
	item, err := s.Films.Item(ctx, film)
	if err != nil {
		return ManualResult{}, err
	}
	cands, results, err := s.Indexers.SearchFilm(ctx, s.filmQuery(film, item))
	if err != nil {
		return ManualResult{}, err
	}
	dctx, err := s.context(ctx, film, "manual")
	if err != nil {
		return ManualResult{}, err
	}
	ds := decision.Evaluate(dctx, item, dedupe(cands))
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[int64]cached{}
	}
	s.cache[filmID] = cached{at: s.Clock.Now(), decisions: ds}
	s.mu.Unlock()
	_ = s.DB.Q.SetFilmSearched(ctx, dbgen.SetFilmSearchedParams{ID: filmID, At: s.Clock.Now().UnixMilli()})
	if results == nil {
		results = []indexers.Result{}
	}
	return ManualResult{FilmID: filmID, Decisions: ds, Indexers: results, SearchedAt: s.Clock.Now()}, nil
}

// dedupe drops repeated GUIDs (the same release from one indexer twice).
func dedupe(cs []decision.Candidate) []decision.Candidate {
	seen := map[string]bool{}
	out := cs[:0:0]
	for _, c := range cs {
		key := fmt.Sprintf("%d|%s", c.IndexerID, c.GUID)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out
}

// ErrNotCached means the release isn't in the last manual search.
var ErrNotCached = errors.New("that release isn't in the latest search; search again")

// RefusedError is a grab by hand the decision refuses (item 163): the
// release is for another title, which is never sent, Override or not.
type RefusedError struct {
	Kind   string // film | series | album
	Reason string // the decision's, in words
}

func (e *RefusedError) Error() string {
	return fmt.Sprintf("this release isn't for this %s: %s", e.Kind, e.Reason)
}

// GrabManual grabs a release from the film's last manual search. A person
// may grab a rejected release on purpose; permanent rejections still apply
// to identity only (a release for another film is never sent).
func (s *Service) GrabManual(ctx context.Context, filmID int64, guid string, indexerID int) (dbgen.Download, error) {
	s.mu.Lock()
	c, ok := s.cache[filmID]
	s.mu.Unlock()
	if !ok || s.Clock.Now().Sub(c.at) > 30*time.Minute {
		return dbgen.Download{}, ErrNotCached
	}
	for _, d := range c.decisions {
		if d.Candidate.GUID != guid || (indexerID != 0 && d.Candidate.IndexerID != indexerID) {
			continue
		}
		if d.Has(decision.CodeUnknownItem) {
			return dbgen.Download{}, &RefusedError{Kind: "film", Reason: d.Rejections[0].Message}
		}
		film, err := s.Films.Get(ctx, filmID)
		if err != nil {
			return dbgen.Download{}, err
		}
		// A grab by hand takes its turn too, so an automatic search evaluating
		// this film right now sees it in the queue.
		unlock, err := s.turn(ctx, "film", filmID)
		if err != nil {
			return dbgen.Download{}, err
		}
		defer unlock()
		return s.Downloads.Grab(ctx, downloads.GrabRequest{ItemKind: "film", ItemID: filmID, ItemName: film.Title, Decision: d, Manual: true})
	}
	return dbgen.Download{}, ErrNotCached
}

// AutoResult says what an automatic search did.
type AutoResult struct {
	Found    int    `json:"found"`
	Accepted int    `json:"accepted"`
	Grabbed  string `json:"grabbed,omitempty"`
	Pending  string `json:"pending,omitempty"`
	Reason   string `json:"reason,omitempty"`
	// Note says in a few words why nothing was grabbed (Discover shows it).
	Note string `json:"note,omitempty"`
	// busy: the title's turn was taken, so nothing was decided.
	busy bool
}

// Auto searches for a film and grabs the best acceptable release.
func (s *Service) Auto(ctx context.Context, filmID int64) (AutoResult, error) {
	film, err := s.Films.Get(ctx, filmID)
	if err != nil {
		return AutoResult{}, err
	}
	item, err := s.Films.Item(ctx, film)
	if err != nil {
		return AutoResult{}, err
	}
	if err := s.free(ctx, "film", filmID); err != nil {
		if !errors.Is(err, ErrBusy) {
			return AutoResult{}, err
		}
		res := AutoResult{Reason: busyReason, Note: busyReason}
		if err := s.DB.Q.SetFilmSearchNote(ctx, dbgen.SetFilmSearchNoteParams{ID: filmID, Note: res.Note}); err != nil {
			s.Log.Warn("save search note", "film_id", filmID, "err", err)
		}
		return res, nil
	}
	cands, results, err := s.Indexers.SearchFilm(ctx, s.filmQuery(film, item))
	if err != nil {
		return AutoResult{}, err
	}
	_ = s.DB.Q.SetFilmSearched(ctx, dbgen.SetFilmSearchedParams{ID: filmID, At: s.Clock.Now().UnixMilli()})
	res, err := s.decide(ctx, film, dedupe(cands))
	if err != nil {
		return res, err
	}
	if res.Grabbed == "" && res.Pending == "" {
		res.Reason, res.Note = s.withGaps(ctx, results, res.Reason, res.Note, "film_search", map[string]any{"filmId": filmID})
	}
	if err := s.DB.Q.SetFilmSearchNote(ctx, dbgen.SetFilmSearchNoteParams{ID: filmID, Note: res.Note}); err != nil {
		s.Log.Warn("save search note", "film_id", filmID, "err", err)
	}
	if res.Found == 0 && len(results) == 0 {
		res.Reason = "No indexers are set up for searching"
	}
	return res, nil
}

// withGaps adds to an automatic search's reason and note which indexers
// it couldn't ask ("searched 1 of 3 indexers · LimeTorrents resting until
// 17:33"), and queues the same search again for when they can be asked.
// Nothing changes when every indexer was asked.
func (s *Service) withGaps(ctx context.Context, results []indexers.Result, reason, note, kind string, args map[string]any) (string, string) {
	cov := indexers.CoverageNote(results)
	if cov == "" {
		return reason, note
	}
	_, _, _, at := indexers.Coverage(results)
	if at = s.retryLater(ctx, kind, args, at); !at.IsZero() {
		cov += " · searching again at " + at.In(time.Local).Format("15:04")
	} else if RetryTries(ctx) >= MaxRetryChain {
		cov += " · the next scheduled search tries them again"
	}
	if note == "" || note == "nothing found yet" {
		note = cov
	} else {
		note += " · " + cov
	}
	if reason == "" {
		reason = "Nothing to grab"
	}
	return reason + " · " + cov, note
}

// retryLater queues a search for when the missed indexers can be asked
// (a little after at, at least a minute from now; retries queued close
// together run 5 s apart) and returns when it will run (zero if none).
// The args carry "retry" (its time), so the queued job never stands in
// for a search the owner asks for meanwhile, and a retry that misses
// again can queue the next one while it runs.
func (s *Service) retryLater(ctx context.Context, kind string, args map[string]any, at time.Time) time.Time {
	if s.Retry == nil || at.IsZero() {
		return time.Time{}
	}
	// A few tries, then the next scheduled search: an outage that won't end
	// by itself (FlareSolverr stopped) queued the same searches every few
	// minutes for as long as it lasted (field notes item 119).
	tries := RetryTries(ctx) + 1
	if tries > MaxRetryChain {
		return time.Time{}
	}
	args["tries"] = tries
	now := s.Clock.Now()
	at = at.Add(30 * time.Second)
	if soonest := now.Add(time.Minute); at.Before(soonest) {
		at = soonest
	}
	s.retryMu.Lock()
	if at.Before(s.retryNext) {
		at = s.retryNext
	}
	s.retryNext = at.Add(5 * time.Second)
	s.retryMu.Unlock()
	args["retry"] = at.UnixMilli()
	queued, err := s.Retry(ctx, kind, args, at)
	if err != nil {
		s.Log.Warn("search not queued again", "kind", kind, "err", err)
	}
	if !queued {
		return time.Time{}
	}
	return at
}

// MaxRetryChain is how many times in a row one title's search is queued
// again for indexers it missed (item 119).
const MaxRetryChain = 3

type triesKey struct{}

// WithRetryTries says how many times in a row this search was queued again
// (a search job's "tries"); RetryTries reads it.
func WithRetryTries(ctx context.Context, n int) context.Context {
	return context.WithValue(ctx, triesKey{}, n)
}

// RetryTries is WithRetryTries' count, 0 for a search that wasn't one.
func RetryTries(ctx context.Context) int {
	n, _ := ctx.Value(triesKey{}).(int)
	return n
}

// MaxQueuedRetries is how many searches queued again after missing
// indexers may wait at once; more are left to the next missing search.
const MaxQueuedRetries = 25

// decide evaluates candidates for a film and grabs or holds the best one.
func (s *Service) decide(ctx context.Context, film dbgen.Film, cands []decision.Candidate) (AutoResult, error) {
	res := AutoResult{Found: len(cands)}
	unlock, err := s.turn(ctx, "film", film.ID)
	if errors.Is(err, ErrBusy) {
		res.Reason, res.Note, res.busy = busyReason, busyReason, true
		return res, nil
	} else if err != nil {
		return res, err
	}
	defer unlock()
	// The film as it is now: the caller read it before a search that can
	// take a while, and a download may have imported meanwhile (audit
	// R2-4; series already read theirs here).
	cur, err := s.Films.Get(ctx, film.ID)
	if err != nil {
		return res, err
	}
	item, err := s.Films.Item(ctx, cur)
	if err != nil {
		return res, err
	}
	film = cur
	// Pending releases held for this film take part again.
	pend, _ := s.DB.Q.ListPendingForItem(ctx, dbgen.ListPendingForItemParams{ItemKind: "film", ItemID: film.ID})
	for _, p := range pend {
		var c decision.Candidate
		if json.Unmarshal([]byte(p.CandidateJson), &c) == nil {
			cands = append(cands, c)
		}
	}
	cands = dedupe(cands)
	if len(cands) == 0 {
		res.Reason = "Nothing found"
		res.Note = "nothing found yet"
		return res, nil
	}
	dctx, err := s.context(ctx, film, "auto")
	if err != nil {
		return res, err
	}
	ds := decision.Evaluate(dctx, item, cands)
	for _, d := range ds {
		if d.Accepted() {
			res.Accepted++
		}
	}
	dl, ok, hold, err := s.grabBest(film.Title, ds, func(d decision.Decision) (time.Time, bool) { return decision.PendingUntil(dctx, item, d) },
		func(d decision.Decision) (dbgen.Download, error) {
			return s.Downloads.Grab(ctx, downloads.GrabRequest{ItemKind: "film", ItemID: film.ID, ItemName: film.Title, Decision: d})
		})
	if err != nil {
		return res, err
	}
	if ok {
		res.Grabbed = dl.Title
		return res, nil
	}
	if hold != nil {
		cj, _ := json.Marshal(hold.Candidate)
		if err := s.DB.Q.UpsertPending(ctx, dbgen.UpsertPendingParams{
			ItemKind: "film", ItemID: film.ID, Title: hold.Candidate.Title, CandidateJson: string(cj),
			PendingUntil: hold.PendingUntil.UnixMilli(), AddedAt: s.Clock.Now().UnixMilli(),
		}); err != nil {
			return res, fmt.Errorf("hold pending release: %w", err)
		}
		res.Pending = hold.Candidate.Title
		return res, nil
	}
	if len(ds) > 0 && len(ds[0].Rejections) > 0 {
		res.Reason = decision.Reason(ds) // the closest candidates' reason, with counts (item 117)
		res.Note = decision.SearchNote(ds)
	}
	return res, nil
}

// RSSResult summarises one RSS sync.
type RSSResult struct {
	Releases int      `json:"releases"`
	Matched  int      `json:"matched"`
	Grabbed  []string `json:"grabbed"`
	Errors   []string `json:"errors"`
}

// RSS reads every indexer feed and grabs releases for wanted films.
func (s *Service) RSS(ctx context.Context) (RSSResult, error) {
	feeds, err := s.Indexers.RSS(ctx)
	if err != nil {
		return RSSResult{}, err
	}
	var out RSSResult
	var cands []decision.Candidate
	for _, f := range feeds {
		if f.Err != nil {
			out.Errors = append(out.Errors, f.Indexer+": "+f.Err.Error())
			continue
		}
		cands = append(cands, f.Candidates...)
	}
	out.Releases = len(cands)
	byFilm := map[int64][]decision.Candidate{}
	films := map[int64]dbgen.Film{}
	var tv, music []decision.Candidate
	for _, c := range cands {
		if s.Music != nil && isMusicCandidate(c) {
			music = append(music, c)
			continue
		}
		if _, isTV := isTVCandidate(c); isTV && s.Series != nil {
			tv = append(tv, c)
			continue
		}
		film, ok := s.matchFilm(ctx, c)
		if !ok {
			continue
		}
		films[film.ID] = film
		byFilm[film.ID] = append(byFilm[film.ID], c)
	}
	for id, cs := range byFilm {
		film := films[id]
		if film.Monitored == 0 {
			continue
		}
		out.Matched += len(cs)
		r, err := s.decide(ctx, film, cs)
		if err != nil {
			out.Errors = append(out.Errors, film.Title+": "+err.Error())
			continue
		}
		if r.Grabbed != "" {
			out.Grabbed = append(out.Grabbed, r.Grabbed)
		}
	}
	if len(tv) > 0 {
		s.rssSeries(ctx, tv, &out)
	}
	if len(music) > 0 {
		s.rssMusic(ctx, music, &out)
	}
	return out, nil
}

// matchFilm finds the library film a release is for: by TMDB/IMDb id when
// the indexer gives one, else by clean title and year.
func (s *Service) matchFilm(ctx context.Context, c decision.Candidate) (dbgen.Film, bool) {
	if c.TMDbID > 0 {
		if f, err := s.DB.Q.GetFilmByTMDB(ctx, int64(c.TMDbID)); err == nil {
			return f, true
		}
	}
	if c.IMDbID != "" {
		if f, err := s.DB.Q.FindFilmByIMDB(ctx, c.IMDbID); err == nil {
			return f, true
		}
	}
	p := parser.ParseFilm(c.Title)
	if p.Title == "" {
		return dbgen.Film{}, false
	}
	rows, err := s.DB.Q.FindFilmsByCleanTitle(ctx, parser.CleanTitle(p.Title))
	if err != nil {
		return dbgen.Film{}, false
	}
	// No year in the name: only an unambiguous title matches (audit R1-10).
	if p.Year == 0 {
		if len(rows) == 1 {
			return rows[0], true
		}
		return dbgen.Film{}, false
	}
	for _, f := range rows {
		if int64(p.Year) == f.Year {
			return f, true
		}
	}
	return dbgen.Film{}, false
}

// ProcessPending re-evaluates films, episodes and albums whose delayed
// releases are due. One no longer monitored has its held releases dropped,
// not grabbed; and a due release that is neither grabbed nor held anew is
// cleared, rather than looked at again every sync and listed as pending
// for good (audit R1-7). A title whose turn was taken (its files are being
// imported or moved) decided nothing, so its held releases stay for the
// next pass; an album or an episode doesn't wait for its turn here, since
// a move holds every album of the artist, or the series for every episode.
func (s *Service) ProcessPending(ctx context.Context) (int, error) {
	now := s.Clock.Now().UnixMilli()
	due, err := s.DB.Q.ListPendingDue(ctx, now)
	if err != nil {
		return 0, err
	}
	grabbed := 0
	for _, p := range due {
		if busy := s.processPending(ctx, p, &grabbed); busy {
			s.Log.Info("held releases wait for the next pass: the title's files are being imported or moved", "item_kind", p.ItemKind, "item_id", p.ItemID)
			continue
		}
		if err := s.DB.Q.ClearDuePendingForItem(ctx, dbgen.ClearDuePendingForItemParams{ItemKind: p.ItemKind, ItemID: p.ItemID, Now: now}); err != nil {
			s.Log.Warn("clear a looked-at pending release", "item_kind", p.ItemKind, "item_id", p.ItemID, "err", err)
		}
	}
	return grabbed, nil
}

// dropUnmonitored clears an item's held releases when it is no longer
// monitored, and says so.
func (s *Service) dropUnmonitored(ctx context.Context, p dbgen.ListPendingDueRow, monitored bool, title string) bool {
	if monitored {
		return false
	}
	_ = s.DB.Q.ClearPendingForItem(ctx, dbgen.ClearPendingForItemParams(p))
	s.Log.Info("dropped a held release: no longer monitored", "item_kind", p.ItemKind, "item_id", p.ItemID, "title", title)
	return true
}

// processPending decides one title's due held releases. busy: its turn was
// taken, so nothing was decided.
func (s *Service) processPending(ctx context.Context, p dbgen.ListPendingDueRow, grabbed *int) (busy bool) {
	switch {
	case p.ItemKind == "episode" && s.Series != nil:
		busy, ok, err := s.processPendingEpisode(ctx, p)
		if err != nil {
			s.Log.Warn("pending series release", "episode_id", p.ItemID, "err", err)
		}
		if ok {
			*grabbed++
		}
		return busy
	case p.ItemKind == "album" && s.Music != nil:
		busy, ok, err := s.processPendingAlbum(ctx, p)
		if err != nil {
			s.Log.Warn("pending album release", "album_id", p.ItemID, "err", err)
		}
		if ok {
			*grabbed++
		}
		return busy
	case p.ItemKind == "film":
		film, err := s.Films.Get(ctx, p.ItemID)
		if err != nil {
			_ = s.DB.Q.ClearPendingForItem(ctx, dbgen.ClearPendingForItemParams(p))
			return false
		}
		if s.dropUnmonitored(ctx, p, film.Monitored != 0, film.Title) {
			return false
		}
		r, err := s.decide(ctx, film, nil)
		if err != nil {
			s.Log.Warn("pending release", "film_id", film.ID, "err", err)
			return false
		}
		if r.Grabbed != "" {
			*grabbed++
		}
		return r.busy
	}
	return false
}
