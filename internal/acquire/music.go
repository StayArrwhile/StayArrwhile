package acquire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// Music (phase 8): album searches by artist and album, grabs, RSS
// matching, the release-day search and the scheduled missing/upgrade
// searches. Downloads use item kind "album".

// AlbumManualResult is the album's release table.
type AlbumManualResult struct {
	AlbumID    int64               `json:"albumId"`
	Label      string              `json:"label"`
	Decisions  []decision.Decision `json:"decisions"`
	Indexers   []indexers.Result   `json:"indexers"`
	SearchedAt time.Time           `json:"searchedAt"`
}

func albumCacheKey(id int64) int64 { return -1_000_000_000 - id }

func (s *Service) albumContext(ctx context.Context, al dbgen.Album, ar dbgen.Artist, search string) (*decision.Context, error) {
	dctx, err := s.Profiles.MusicContext(ctx, ar.ProfileID, al.ID, search)
	if err != nil {
		return nil, err
	}
	dctx.Blocklisted = func(c decision.Candidate) *decision.Blocked {
		rows, err := s.DB.Q.ListBlocklistForItem(ctx, dbgen.ListBlocklistForItemParams{ItemKind: "album", ItemID: al.ID})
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
		d, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "album", ItemID: al.ID})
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
		probe := filepath.Dir(filepath.FromSlash(ar.Path))
		if ar.RootFolderID != nil {
			if root, err := s.DB.Q.GetRootFolder(ctx, *ar.RootFolderID); err == nil {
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

func (s *Service) albumAndArtist(ctx context.Context, albumID int64) (dbgen.Album, dbgen.Artist, decision.Item, error) {
	al, err := s.Music.Album(ctx, albumID)
	if err != nil {
		return al, dbgen.Artist{}, decision.Item{}, err
	}
	ar, err := s.Music.Artist(ctx, al.ArtistID)
	if err != nil {
		return al, ar, decision.Item{}, err
	}
	it, err := s.Music.Item(ctx, al)
	return al, ar, it, err
}

func albumQuery(ar dbgen.Artist, al dbgen.Album) indexers.AlbumQuery {
	return indexers.AlbumQuery{Artist: ar.Name, Album: al.Title, Year: int(al.Year)}
}

// ManualAlbum searches every indexer for an album and returns every
// candidate with its verdict, ranked.
func (s *Service) ManualAlbum(ctx context.Context, albumID int64) (AlbumManualResult, error) {
	al, ar, item, err := s.albumAndArtist(ctx, albumID)
	if err != nil {
		return AlbumManualResult{}, err
	}
	cands, results, err := s.Indexers.SearchAlbum(ctx, albumQuery(ar, al))
	if err != nil {
		return AlbumManualResult{}, err
	}
	dctx, err := s.albumContext(ctx, al, ar, "manual")
	if err != nil {
		return AlbumManualResult{}, err
	}
	ds := decision.Evaluate(dctx, item, dedupe(cands))
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[int64]cached{}
	}
	s.cache[albumCacheKey(albumID)] = cached{at: s.Clock.Now(), decisions: ds}
	s.mu.Unlock()
	_ = s.DB.Q.SetAlbumSearched(ctx, dbgen.SetAlbumSearchedParams{ID: albumID, At: s.Clock.Now().UnixMilli()})
	if results == nil {
		results = []indexers.Result{}
	}
	return AlbumManualResult{AlbumID: albumID, Label: ar.Name + " · " + al.Title, Decisions: ds, Indexers: results, SearchedAt: s.Clock.Now()}, nil
}

// GrabAlbumManual grabs a release from the album's last manual search.
func (s *Service) GrabAlbumManual(ctx context.Context, albumID int64, guid string, indexerID int) (dbgen.Download, error) {
	s.mu.Lock()
	c, ok := s.cache[albumCacheKey(albumID)]
	s.mu.Unlock()
	if !ok || s.Clock.Now().Sub(c.at) > 30*time.Minute {
		return dbgen.Download{}, ErrNotCached
	}
	for _, d := range c.decisions {
		if d.Candidate.GUID != guid || (indexerID != 0 && d.Candidate.IndexerID != indexerID) {
			continue
		}
		if d.Has(decision.CodeUnknownItem) {
			return dbgen.Download{}, &RefusedError{Kind: "album", Reason: d.Rejections[0].Message}
		}
		al, err := s.Music.Album(ctx, albumID)
		if err != nil {
			return dbgen.Download{}, err
		}
		unlock, err := s.turn(ctx, "album", albumID)
		if err != nil {
			return dbgen.Download{}, err
		}
		defer unlock()
		return s.Downloads.Grab(ctx, downloads.GrabRequest{ItemKind: "album", ItemID: albumID, ItemName: al.Title, Decision: d, Manual: true})
	}
	return dbgen.Download{}, ErrNotCached
}

// AutoAlbum searches for an album and grabs the best acceptable release.
func (s *Service) AutoAlbum(ctx context.Context, albumID int64) (AutoResult, error) {
	return s.autoAlbum(ctx, albumID, s.turnWait())
}

// autoAlbum is AutoAlbum waiting at most wait for the album's turn: a pass
// over many albums gives passWait.
func (s *Service) autoAlbum(ctx context.Context, albumID int64, wait time.Duration) (AutoResult, error) {
	al, ar, _, err := s.albumAndArtist(ctx, albumID)
	if err != nil {
		return AutoResult{}, err
	}
	if err := s.freeWithin(ctx, "album", albumID, wait); err != nil {
		if !errors.Is(err, ErrBusy) {
			return AutoResult{}, err
		}
		return AutoResult{Reason: busyReason, Note: busyReason, busy: true}, nil
	}
	cands, results, err := s.Indexers.SearchAlbum(ctx, albumQuery(ar, al))
	if err != nil {
		return AutoResult{}, err
	}
	_ = s.DB.Q.SetAlbumSearched(ctx, dbgen.SetAlbumSearchedParams{ID: albumID, At: s.Clock.Now().UnixMilli()})
	res, err := s.decideAlbum(ctx, al.ID, dedupe(cands), "auto", wait)
	if err != nil {
		return res, err
	}
	if res.Grabbed == "" && res.Pending == "" {
		res.Reason, res.Note = s.withGaps(ctx, results, res.Reason, res.Note, "album_search", map[string]any{"albumId": albumID})
	}
	if res.Found == 0 && len(results) == 0 {
		res.Reason = "No indexers are set up for searching"
	}
	return res, nil
}

// decideAlbum evaluates candidates for an album and grabs or holds the
// best, waiting at most wait for the album's turn.
func (s *Service) decideAlbum(ctx context.Context, albumID int64, cands []decision.Candidate, search string, wait time.Duration) (AutoResult, error) {
	res := AutoResult{Found: len(cands)}
	unlock, err := s.turnWithin(ctx, "album", albumID, wait)
	if errors.Is(err, ErrBusy) {
		res.Reason, res.Note, res.busy = busyReason, busyReason, true
		return res, nil
	} else if err != nil {
		return res, err
	}
	defer unlock()
	// The album as it is now: the caller read it before a search that can
	// take a while, and a download may have imported meanwhile (audit R2-4).
	al, ar, item, err := s.albumAndArtist(ctx, albumID)
	if err != nil {
		return res, err
	}
	pend, _ := s.DB.Q.ListPendingForItem(ctx, dbgen.ListPendingForItemParams{ItemKind: "album", ItemID: al.ID})
	for _, p := range pend {
		var c decision.Candidate
		if json.Unmarshal([]byte(p.CandidateJson), &c) == nil {
			cands = append(cands, c)
		}
	}
	cands = dedupe(cands)
	if len(cands) == 0 {
		res.Reason = "Nothing found"
		return res, nil
	}
	dctx, err := s.albumContext(ctx, al, ar, search)
	if err != nil {
		return res, err
	}
	ds := decision.Evaluate(dctx, item, cands)
	for _, d := range ds {
		if d.Accepted() {
			res.Accepted++
		}
	}
	dl, ok, hold, err := s.grabBest(al.Title, ds, func(d decision.Decision) (time.Time, bool) { return decision.PendingUntil(dctx, item, d) },
		func(d decision.Decision) (dbgen.Download, error) {
			return s.Downloads.Grab(ctx, downloads.GrabRequest{ItemKind: "album", ItemID: al.ID, ItemName: al.Title, Decision: d})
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
			ItemKind: "album", ItemID: al.ID, Title: hold.Candidate.Title, CandidateJson: string(cj),
			PendingUntil: hold.PendingUntil.UnixMilli(), AddedAt: s.Clock.Now().UnixMilli(),
		}); err != nil {
			return res, fmt.Errorf("hold pending release: %w", err)
		}
		res.Pending = hold.Candidate.Title
		return res, nil
	}
	if len(ds) > 0 && len(ds[0].Rejections) > 0 {
		res.Reason = decision.Reason(ds) // the closest candidates' reason, with counts (item 117)
	}
	return res, nil
}

// isMusicCandidate reports whether a release belongs to music: an audio
// category, or (with no category) a name that reads as artist and album.
func isMusicCandidate(c decision.Candidate) bool {
	for _, cat := range c.Categories {
		if indexers.IsMusicCategory(cat) {
			return true
		}
	}
	return false
}

// matchAlbum finds the library album a release is for.
func (s *Service) matchAlbum(ctx context.Context, title string) (dbgen.Album, dbgen.Artist, bool) {
	p := parser.ParseMusic(title)
	if p.Kind != "album" {
		return dbgen.Album{}, dbgen.Artist{}, false
	}
	artists, err := s.DB.Q.FindArtistsByCleanName(ctx, parser.CleanTitle(p.Artist))
	if err != nil || len(artists) == 0 {
		all, _ := s.DB.Q.ListArtists(ctx)
		artists = nil
		for _, a := range all {
			if decision.ArtistMatches(p.Artist, a.Name, library.AltNames(a)) {
				artists = append(artists, a)
			}
		}
	}
	editions := func(albumID int64) []int {
		rs, _ := s.DB.Q.ListAlbumReleases(ctx, albumID)
		return library.ReleaseYears(rs)
	}
	for _, ar := range artists {
		albums, _ := s.DB.Q.ListAlbumsForArtist(ctx, ar.ID)
		if al, ok := pickAlbum(p, albums, editions); ok {
			return al, ar, true
		}
	}
	return dbgen.Album{}, dbgen.Artist{}, false
}

// pickAlbum is the artist's album a release names: an exact title before
// one that only matches without an edition suffix, and among albums of the
// same title the one the release's year places it with (audit R1-6): its
// own year, or a reissue's year by each album's MusicBrainz releases,
// editions(albumID) (item 158 Q-4). A year that could be several goes to
// the first of them, where the engine says it can't tell and nothing grabs
// it by itself.
func pickAlbum(p parser.Release, albums []dbgen.Album, editions func(albumID int64) []int) (dbgen.Album, bool) {
	var exact, loose []dbgen.Album
	for _, al := range albums {
		switch {
		case parser.CleanTitle(p.Album) == parser.CleanTitle(al.Title):
			exact = append(exact, al)
		case decision.AlbumMatches(p.Album, al.Title, nil):
			loose = append(loose, al)
		}
	}
	for _, set := range [][]dbgen.Album{exact, loose} {
		var unsure []dbgen.Album
		for _, al := range set {
			it := decision.Item{Year: int(al.Year)}
			for _, o := range set {
				if o.ID != al.ID && o.Year != 0 {
					it.SameTitleYears = append(it.SameTitleYears, int(o.Year))
				}
			}
			if p.Year != 0 && p.Year != it.Year && len(it.SameTitleYears) > 0 && !slices.Contains(it.SameTitleYears, p.Year) {
				it.EditionYears = editions(al.ID)
				it.SameTitleEditions = map[int][]int{}
				for _, o := range set {
					if o.ID != al.ID && o.Year != 0 {
						it.SameTitleEditions[int(o.Year)] = append(it.SameTitleEditions[int(o.Year)], editions(o.ID)...)
					}
				}
			}
			switch decision.AlbumYearPlace(p.Year, it) {
			case decision.YearMine:
				return al, true
			case decision.YearUnsure:
				unsure = append(unsure, al)
			}
		}
		if len(unsure) > 0 {
			return unsure[0], true
		}
	}
	return dbgen.Album{}, false
}

// rssMusic matches RSS releases to monitored albums and grabs.
func (s *Service) rssMusic(ctx context.Context, cands []decision.Candidate, out *RSSResult) {
	byAlbum := map[int64][]decision.Candidate{}
	albums := map[int64]dbgen.Album{}
	artists := map[int64]dbgen.Artist{}
	for _, c := range cands {
		al, ar, ok := s.matchAlbum(ctx, c.Title)
		if !ok {
			continue
		}
		albums[al.ID], artists[al.ID] = al, ar
		byAlbum[al.ID] = append(byAlbum[al.ID], c)
	}
	for id, cs := range byAlbum {
		al, ar := albums[id], artists[id]
		if al.Monitored == 0 || ar.Monitored == 0 {
			continue
		}
		out.Matched += len(cs)
		r, err := s.decideAlbum(ctx, al.ID, cs, "rss", passWait)
		if err != nil {
			out.Errors = append(out.Errors, al.Title+": "+err.Error())
			continue
		}
		if r.Grabbed != "" {
			out.Grabbed = append(out.Grabbed, r.Grabbed)
		}
	}
}

// processPendingAlbum re-evaluates a delayed album release. busy: the
// album's turn was taken, so its held releases wait for the next pass.
func (s *Service) processPendingAlbum(ctx context.Context, p dbgen.ListPendingDueRow) (busy, grabbed bool, err error) {
	al, ar, _, err := s.albumAndArtist(ctx, p.ItemID)
	if err != nil {
		_ = s.DB.Q.ClearPendingForItem(ctx, dbgen.ClearPendingForItemParams(p))
		return false, false, nil //nolint:nilerr // the album is gone; drop its pending release
	}
	if s.dropUnmonitored(ctx, p, al.Monitored != 0 && ar.Monitored != 0, al.Title) {
		return false, false, nil
	}
	r, err := s.decideAlbum(ctx, al.ID, nil, "auto", passWait)
	return r.busy, r.Grabbed != "", err
}

// ReleaseDaySearch searches for monitored albums whose release day has
// begun and that haven't had their release-day search yet. It returns the
// albums searched and grabbed.
func (s *Service) ReleaseDaySearch(ctx context.Context) (searched, grabbed []string, err error) {
	if s.Music == nil {
		return nil, nil, nil
	}
	now := s.Clock.Now()
	due, err := s.DB.Q.ListAlbumsDueReleaseSearch(ctx, dbgen.ListAlbumsDueReleaseSearchParams{
		Now: now.UnixMilli(), Since: now.Add(-14 * 24 * time.Hour).UnixMilli()})
	if err != nil {
		return nil, nil, fmt.Errorf("list albums out today: %w", err)
	}
	for _, al := range due {
		if ctx.Err() != nil {
			return searched, grabbed, ctx.Err()
		}
		_ = s.DB.Q.SetAlbumReleaseSearched(ctx, dbgen.SetAlbumReleaseSearchedParams{ID: al.ID, At: now.UnixMilli()})
		if it, err := s.Music.Item(ctx, al); err == nil && it.Existing != nil {
			continue // already on disk (grabbed early)
		}
		if _, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "album", ItemID: al.ID}); err == nil {
			continue
		}
		searched = append(searched, al.Title)
		res, err := s.autoAlbum(ctx, al.ID, passWait)
		if err != nil {
			s.Log.Warn("release-day search", "album_id", al.ID, "title", al.Title, "err", err)
			continue
		}
		s.Log.Info("release-day search", "album_id", al.ID, "title", al.Title, "found", res.Found, "grabbed", res.Grabbed, "reason", res.Reason)
		if res.Grabbed != "" {
			grabbed = append(grabbed, res.Grabbed)
		}
	}
	return searched, grabbed, nil
}

// SearchArtist searches every wanted album of an artist (Search missing).
func (s *Service) SearchArtist(ctx context.Context, artistID int64) (searched, grabbed int, err error) {
	albums, err := s.DB.Q.ListAlbumsForArtist(ctx, artistID)
	if err != nil {
		return 0, 0, err
	}
	ar, err := s.Music.Artist(ctx, artistID)
	if err != nil {
		return 0, 0, err
	}
	now := s.Clock.Now().UnixMilli()
	for _, al := range albums {
		if al.Monitored == 0 || ar.Monitored == 0 || (al.ReleaseAt > 0 && al.ReleaseAt > now) {
			continue
		}
		it, err := s.Music.Item(ctx, al)
		if err != nil || (it.Existing != nil && s.cutoffMet(ctx, ar, it.Existing)) {
			continue
		}
		searched++
		res, err := s.autoAlbum(ctx, al.ID, passWait)
		if err != nil {
			return searched, grabbed, err
		}
		if res.Grabbed != "" {
			grabbed++
		}
	}
	_ = s.DB.Q.SetArtistSearched(ctx, dbgen.SetArtistSearchedParams{ID: artistID, At: now})
	return searched, grabbed, nil
}

func (s *Service) cutoffMet(ctx context.Context, ar dbgen.Artist, e *decision.ExistingFile) bool {
	p, err := s.Profiles.Get(ctx, ar.ProfileID)
	if err != nil {
		return true
	}
	return !p.UpgradeAllowed || decision.CutoffMet(p, e)
}

// MissingAlbums searches wanted albums (the Missing search schedule).
func (s *Service) MissingAlbums(ctx context.Context, batch int) (searched, grabbed int, err error) {
	if s.Music == nil {
		return 0, 0, nil
	}
	wanted, err := s.DB.Q.ListWantedAlbums(ctx, dbgen.ListWantedAlbumsParams{Now: s.Clock.Now().UnixMilli(), Lim: int64(batch)})
	if err != nil {
		return 0, 0, fmt.Errorf("list wanted albums: %w", err)
	}
	for _, al := range wanted {
		if ctx.Err() != nil {
			return searched, grabbed, ctx.Err()
		}
		if _, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "album", ItemID: al.ID}); err == nil {
			continue
		}
		// An unpinned album whose files complete another edition isn't
		// missing: it goes back onto that edition, unsearched (item 93).
		// One being imported or moved waits for the next search: nothing
		// is decided on what its import hasn't recorded yet (F35 stage 2).
		if fitted, err := s.Music.FitToFiles(ctx, al.ID, 0); errors.Is(err, library.ErrAlbumBusy) {
			s.Log.Info("missing search: an album's files are being imported or moved; it waits for the next search", "album_id", al.ID, "title", al.Title)
			continue
		} else if err != nil {
			s.Log.Warn("missing search: fit the album's edition to its files", "album_id", al.ID, "title", al.Title, "err", err)
		} else if fitted {
			if now, err := s.Music.Album(ctx, al.ID); err == nil {
				if it, err := s.Music.Item(ctx, now); err == nil && it.Existing != nil {
					continue
				}
			}
		}
		searched++
		res, err := s.autoAlbum(ctx, al.ID, passWait)
		if err != nil {
			s.Log.Warn("missing search", "album_id", al.ID, "title", al.Title, "err", err)
			continue
		}
		if res.Grabbed != "" {
			grabbed++
		}
	}
	return searched, grabbed, nil
}

// UpgradeAlbums searches albums on disk below their profile's cutoff.
func (s *Service) UpgradeAlbums(ctx context.Context, batch int) (checked, grabbed int, err error) {
	if s.Music == nil {
		return 0, 0, nil
	}
	rows, err := s.DB.Q.ListAlbumsWithFiles(ctx, int64(batch*5))
	if err != nil {
		return 0, 0, err
	}
	for _, al := range rows {
		if checked >= batch || ctx.Err() != nil {
			break
		}
		ar, err := s.Music.Artist(ctx, al.ArtistID)
		if err != nil || ar.Monitored == 0 {
			continue
		}
		it, err := s.Music.Item(ctx, al)
		if err != nil || it.Existing == nil || s.cutoffMet(ctx, ar, it.Existing) {
			continue
		}
		checked++
		if res, err := s.autoAlbum(ctx, al.ID, passWait); err == nil && res.Grabbed != "" {
			grabbed++
		}
	}
	return checked, grabbed, nil
}
