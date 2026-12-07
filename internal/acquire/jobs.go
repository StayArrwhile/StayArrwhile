package acquire

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
)

// Jobs registers the film job kinds.
type Jobs struct {
	S        *Service
	Importer *importer.Importer
	Settings *settings.Store
	Bus      *events.Bus
	// MissingBatch is how many wanted films (and episodes) one missing
	// search covers.
	MissingBatch int
	// AfterRefresh runs after metadata refreshes (storm-warning evaluation).
	AfterRefresh func(ctx context.Context)
	// Refreshed follows a refresh of a film's or a series' metadata (kind
	// "" and id 0: every film and series), whose runtimes their files are
	// held to.
	Refreshed func(ctx context.Context, kind string, id int64)
	// FoundOnDisk lists the root folders for what no title owns (v0.4.1,
	// item 97) and says what it found, for the scan's summary.
	FoundOnDisk func(ctx context.Context) string

	// queue is where Register put the kinds (a busy artist's retry).
	queue *jobs.Queue
}

// Register adds the film kinds to q.
func (j *Jobs) Register(q *jobs.Queue) {
	j.queue = q
	if j.MissingBatch == 0 {
		j.MissingBatch = 20
	}
	q.Register(jobs.Kind{Name: "rss_sync", Label: "RSS sync", Pool: "search", Handler: j.rssSync})
	q.Register(jobs.Kind{Name: "missing_search", Label: "Missing search", Pool: "search", Handler: j.missingSearch})
	q.Register(jobs.Kind{Name: "wanted_search", Label: "Search wanted", Pool: "search", Handler: j.wantedSearch})
	q.Register(jobs.Kind{Name: "upgrade_search", Label: "Upgrade search", Pool: "search", Handler: j.upgradeSearch})
	q.Register(jobs.Kind{Name: "refresh_metadata", Label: "Refresh metadata", Pool: "metadata", Handler: j.refreshMetadata})
	q.Register(jobs.Kind{Name: "disk_scan", Label: "Disk scan", Pool: "import", Handler: j.diskScan})
	q.Register(jobs.Kind{Name: "film_search", Label: "Film search", Pool: "search", Handler: j.filmSearch, Rerun: true})
	// An import asked for while one for the download runs (an answer given as
	// its card comes up) runs again: that run has read the download already.
	q.Register(jobs.Kind{Name: "import", Label: "Import", Pool: "import", Handler: j.importDownload, Rerun: true})
	q.Register(jobs.Kind{Name: "refresh_film", Label: "Refresh film", Pool: "metadata", Handler: j.refreshFilm})
	j.registerSeries(q)
	j.registerMusic(q)
}

func (j *Jobs) rssSync(ctx context.Context, r *jobs.Run) error {
	n, err := j.S.ProcessPending(ctx)
	if err != nil {
		return err
	}
	ixs, err := j.S.Indexers.List(ctx)
	if err != nil {
		return err
	}
	if len(ixs) == 0 {
		r.Progress(ctx, 1, "No indexers connected yet · nothing to check")
		return nil
	}
	r.Progress(ctx, 0.2, "Reading indexer feeds")
	res, err := j.S.RSS(ctx)
	if err != nil {
		return err
	}
	// Albums whose release day has begun are searched once, straight away.
	out, got, err := j.S.ReleaseDaySearch(ctx)
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("%d new releases · %d for titles you want · %d grabbed", res.Releases, res.Matched, len(res.Grabbed)+n+len(got))
	if len(out) > 0 {
		msg += fmt.Sprintf(" · %d albums out today searched (%s)", len(out), strings.Join(out, ", "))
	}
	if len(res.Errors) > 0 {
		msg += " · " + strings.Join(res.Errors, "; ")
	}
	r.Progress(ctx, 1, msg)
	return nil
}

func (j *Jobs) missingSearch(ctx context.Context, r *jobs.Run) error {
	wanted, err := j.S.DB.Q.ListWantedFilms(ctx, dbgen.ListWantedFilmsParams{Now: j.S.Clock.Now().UnixMilli(), Lim: int64(j.MissingBatch)})
	if err != nil {
		return fmt.Errorf("list wanted films: %w", err)
	}
	epSearched, epGrabbed := 0, 0
	if j.S.Series != nil {
		// Say what it is doing from the start: the episodes and albums come
		// first, and a season pack that falls back to single episodes
		// (v0.2.5) can take a while.
		if epSearched, epGrabbed, err = j.missingSeries(ctx, r); err != nil {
			return err
		}
	}
	r.Progress(ctx, 0.3, "Searching wanted albums")
	alSearched, alGrabbed, err := j.S.MissingAlbums(ctx, j.MissingBatch)
	if err != nil {
		return err
	}
	albums := ""
	if alSearched > 0 {
		albums = fmt.Sprintf(" · %d wanted albums · %d grabbed", alSearched, alGrabbed)
	}
	if len(wanted) == 0 {
		if epSearched > 0 || alSearched > 0 {
			r.Progress(ctx, 1, fmt.Sprintf("Searched %d wanted episodes · %d grabbed", epSearched, epGrabbed)+albums)
			return nil
		}
		r.Progress(ctx, 1, "Nothing is wanted right now")
		return nil
	}
	grabbed := 0
	for i, f := range wanted {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res, err := j.S.Auto(ctx, f.ID)
		if err != nil {
			j.S.Log.Warn("missing search", "film_id", f.ID, "title", f.Title, "err", err)
		} else if res.Grabbed != "" {
			grabbed++
		}
		r.Progress(ctx, 0.4+0.6*float64(i+1)/float64(len(wanted)), fmt.Sprintf("Wanted films · %d of %d · %s", i+1, len(wanted), f.Title))
	}
	r.Progress(ctx, 1, fmt.Sprintf("Searched %d wanted films · %d grabbed · %d wanted episodes · %d grabbed", len(wanted), grabbed, epSearched, epGrabbed)+albums)
	return nil
}

func (j *Jobs) upgradeSearch(ctx context.Context, r *jobs.Run) error {
	rows, err := j.S.DB.Q.ListFilmsWithFiles(ctx)
	if err != nil {
		return fmt.Errorf("list films with files: %w", err)
	}
	profiles := map[int64]decision.Profile{}
	var below []dbgen.ListFilmsWithFilesRow
	for _, f := range rows {
		p, ok := profiles[f.ProfileID]
		if !ok {
			if p, err = j.S.Profiles.Get(ctx, f.ProfileID); err != nil {
				continue
			}
			profiles[f.ProfileID] = p
		}
		if !p.UpgradeAllowed {
			continue
		}
		if !decision.CutoffMet(p, library.FilmRowExisting(f)) {
			below = append(below, f)
		}
	}
	if len(below) > j.MissingBatch {
		below = below[:j.MissingBatch]
	}
	epChecked, epGrabbed := 0, 0
	if j.S.Series != nil {
		if epChecked, epGrabbed, err = j.upgradeSeries(ctx); err != nil {
			return err
		}
	}
	if alChecked, alGrabbed, err := j.S.UpgradeAlbums(ctx, j.MissingBatch); err == nil && alChecked > 0 {
		epChecked += alChecked
		epGrabbed += alGrabbed
	}
	if len(below) == 0 {
		if epChecked > 0 {
			r.Progress(ctx, 1, fmt.Sprintf("Every film meets its cutoff · %d episodes below cutoff · %d upgrades grabbed", epChecked, epGrabbed))
			return nil
		}
		r.Progress(ctx, 1, "Every film and episode meets its cutoff")
		return nil
	}
	grabbed := 0
	for i, f := range below {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if res, err := j.S.Auto(ctx, f.ID); err == nil && res.Grabbed != "" {
			grabbed++
		}
		r.Progress(ctx, float64(i+1)/float64(len(below)), fmt.Sprintf("%d of %d · %s", i+1, len(below), f.Title))
	}
	r.Progress(ctx, 1, fmt.Sprintf("Checked %d films below cutoff · %d upgrades grabbed · %d episodes · %d grabbed", len(below), grabbed, epChecked, epGrabbed))
	return nil
}

func (j *Jobs) refreshMetadata(ctx context.Context, r *jobs.Run) error {
	films, err := j.S.DB.Q.ListAllFilms(ctx)
	if err != nil {
		return err
	}
	nSeries := int64(0)
	if j.S.Series != nil {
		nSeries, _ = j.S.DB.Q.CountSeries(ctx)
	}
	nArtists := int64(0)
	if j.S.Music != nil {
		nArtists, _ = j.S.DB.Q.CountArtists(ctx)
	}
	total := len(films) + int(nSeries) + int(nArtists)
	if total == 0 {
		r.Progress(ctx, 1, "No titles to refresh yet")
		return nil
	}
	// Artists first: MusicBrainz needs no key, so a missing TMDB key
	// doesn't hold music back.
	artistsFailed := 0
	if nArtists > 0 {
		artistsFailed = j.refreshAllArtists(ctx, r, len(films)+int(nSeries), total)
	}
	failed := 0
	for i, f := range films {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := j.S.Films.Refresh(ctx, f.ID); err != nil {
			failed++
			if errors.Is(err, tmdb.ErrNoKey) {
				return jobs.Permanent(err)
			}
		}
		r.Progress(ctx, float64(i+1)/float64(total), fmt.Sprintf("%d of %d · %s", i+1, total, f.Title))
	}
	seriesFailed := 0
	if nSeries > 0 {
		if seriesFailed, err = j.refreshAllSeries(ctx, r, len(films), total); err != nil {
			return err
		}
	}
	j.afterRefresh(ctx)
	j.refreshed(ctx, "", 0)
	msg := fmt.Sprintf("Refreshed %d films and %d series from TMDB", len(films)-failed, int(nSeries)-seriesFailed)
	if nArtists > 0 {
		msg += fmt.Sprintf(" · %d artists from MusicBrainz", int(nArtists)-artistsFailed)
		failed += artistsFailed
	}
	if failed+seriesFailed > 0 {
		msg += fmt.Sprintf(" · %d couldn't be refreshed", failed+seriesFailed)
	}
	r.Progress(ctx, 1, msg)
	return nil
}

func (j *Jobs) refreshFilm(ctx context.Context, r *jobs.Run) error {
	var a struct {
		FilmID int64 `json:"filmId"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	f, err := j.S.Films.Refresh(ctx, a.FilmID)
	if err != nil {
		return err
	}
	j.refreshed(ctx, "film", a.FilmID)
	r.Progress(ctx, 1, "Refreshed "+f.Title)
	return nil
}

func (j *Jobs) filmSearch(ctx context.Context, r *jobs.Run) error {
	ctx = retryCtx(ctx, r)
	var a struct {
		FilmID int64 `json:"filmId"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	f, err := j.S.Films.Get(ctx, a.FilmID)
	if errors.Is(err, library.ErrNotFound) {
		return jobs.Permanent(fmt.Errorf("film %d isn't in the library", a.FilmID))
	}
	if err != nil {
		return err
	}
	r.Progress(ctx, 0.1, "Searching indexers for "+f.Title)
	res, err := j.S.Auto(ctx, a.FilmID)
	if err != nil {
		var nc downloads.ErrNoClient
		if errors.As(err, &nc) {
			return jobs.Permanent(err)
		}
		return err
	}
	switch {
	case res.Grabbed != "":
		r.Progress(ctx, 1, fmt.Sprintf("%s · %d found · grabbed %s", f.Title, res.Found, res.Grabbed))
	case res.Pending != "":
		r.Progress(ctx, 1, fmt.Sprintf("%s · %d found · holding %s for the delay profile", f.Title, res.Found, res.Pending))
	default:
		msg := fmt.Sprintf("%s · %d found · %d acceptable", f.Title, res.Found, res.Accepted)
		if res.Reason != "" {
			msg += " · " + res.Reason
		}
		r.Progress(ctx, 1, msg)
	}
	return nil
}

func (j *Jobs) importDownload(ctx context.Context, r *jobs.Run) error {
	// The download carries a person's answers (importer.Options); an import
	// queued before it did brings its own.
	var a struct {
		DownloadID int64    `json:"downloadId"`
		DeleteOld  bool     `json:"deleteOld"`
		Answered   []string `json:"answered"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	r.Progress(ctx, 0.1, "Importing")
	if err := j.Importer.Import(ctx, a.DownloadID, importer.Options{DeleteOld: a.DeleteOld, Answered: a.Answered}); err != nil {
		return err
	}
	d, err := j.S.DB.Q.GetDownload(ctx, a.DownloadID)
	if err != nil {
		return err
	}
	switch d.Status {
	case "imported":
		r.Progress(ctx, 1, "Imported "+d.Title)
	case "blocked":
		r.Progress(ctx, 1, "Needs you · "+d.Error)
	case "queued", "downloading", "paused":
		r.Progress(ctx, 1, "Waiting for the download client to finish · "+d.Title)
	default:
		r.Progress(ctx, 1, d.Status+" · "+d.Title)
	}
	return nil
}

// diskScan checks root folders, then every film's file: files that vanished
// are marked missing, and video files nobody knows about are reported.
func (j *Jobs) diskScan(ctx context.Context, r *jobs.Run) error {
	roots, err := j.S.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return fmt.Errorf("list root folders: %w", err)
	}
	if len(roots) == 0 {
		r.Progress(ctx, 1, "No root folders yet · add them in setup")
		return nil
	}
	var unreachable []string
	for _, root := range roots {
		if c := system.StatFolder(root.Path); c.Problem != "" {
			unreachable = append(unreachable, root.Path)
		}
	}
	if len(unreachable) == len(roots) {
		return jobs.Permanent(fmt.Errorf("%s not reachable; check the mount", strings.Join(unreachable, ", ")))
	}
	films, err := j.S.DB.Q.ListAllFilms(ctx)
	if err != nil {
		return err
	}
	missing, unmapped := 0, 0
	gone := &missingFiles{}
	// Background work: Gentle rests the scan as long as it reads (item 58).
	pace := system.NewPacer(j.Settings != nil && j.Settings.Gentle(ctx))
	for i, f := range films {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if f.FileID != nil {
			mf, err := j.S.DB.Q.GetMediaFile(ctx, *f.FileID)
			if err == nil {
				if _, serr := os.Stat(filepath.FromSlash(mf.Path)); errors.Is(serr, os.ErrNotExist) && !underUnreachable(mf.Path, unreachable) {
					if dropped, err := j.dropMissingFilmFile(ctx, f, mf); err != nil {
						j.S.Log.Warn("forget a missing film file", "film_id", f.ID, "path", mf.Path, "err", err)
					} else if dropped {
						missing++
						gone.add(map[string]any{"kind": "file_missing", "filmId": f.ID, "title": f.Title, "path": mf.Path})
					}
				}
			}
		}
		if entries, err := os.ReadDir(filepath.FromSlash(f.Path)); err == nil {
			for _, e := range entries {
				if e.IsDir() || !parser.IsVideoExtension(filepath.Ext(e.Name())) {
					continue
				}
				p := filepath.ToSlash(filepath.Join(filepath.FromSlash(f.Path), e.Name()))
				if _, err := j.S.DB.Q.GetMediaFileByPath(ctx, p); err != nil {
					unmapped++
				}
			}
		}
		pace.Step(ctx)
		if i%50 == 0 || i == len(films)-1 {
			r.Progress(ctx, float64(i+1)/float64(len(films)), fmt.Sprintf("%d of %d films checked", i+1, len(films)))
		}
	}
	epChecked, epMissing, epUnmapped := 0, 0, 0
	if j.S.Series != nil {
		epChecked, epMissing, epUnmapped = j.scanSeries(ctx, unreachable, gone, pace)
	}
	gone.publish(j.Bus)
	msg := fmt.Sprintf("%d root folders · %d films and %d episode files checked · %d files missing · %d unmapped files",
		len(roots), len(films), epChecked, missing+epMissing, unmapped+epUnmapped)
	if j.FoundOnDisk != nil {
		msg += j.FoundOnDisk(ctx)
	}
	if len(unreachable) > 0 {
		msg += " · not reachable: " + strings.Join(unreachable, ", ")
	}
	r.Progress(ctx, 1, msg)
	return nil
}

func underUnreachable(p string, roots []string) bool {
	for _, r := range roots {
		if strings.HasPrefix(p, strings.TrimRight(r, "/")+"/") {
			return true
		}
	}
	return false
}

// RecycleAndCache empties the recycle bin past its retention, and the
// folders that leaves empty; housekeeping calls it. roots are the root
// folders, which the bin must never hold.
func RecycleAndCache(ctx context.Context, st *settings.Store, now time.Time, roots []string) (files, folders int, err error) {
	mm, err := st.MediaManagement(ctx)
	if err != nil {
		return 0, 0, err
	}
	if mm.RecycleDays == 0 || mm.RecycleBin == "" {
		return 0, 0, nil
	}
	return importer.EmptyRecycleBin(filepath.FromSlash(mm.RecycleBin), now, now.Add(-time.Duration(mm.RecycleDays)*24*time.Hour), roots)
}

// missingFiles gathers the files a disk scan found missing, so the scan
// says so once (how many, with the first as an example) instead of once
// per file: a share that drops thousands of files at once used to flood
// every open page with health.changed and refetches (found in v0.2.2).
type missingFiles struct {
	n     int
	first map[string]any
}

func (m *missingFiles) add(p map[string]any) {
	if m.n == 0 {
		m.first = p
	}
	m.n++
}

func (m *missingFiles) publish(bus *events.Bus) {
	if m.n == 0 || bus == nil {
		return
	}
	m.first["count"] = m.n
	bus.Publish("health.changed", events.Admins, m.first)
}

// retryCtx carries a search job's "tries" (how many times in a row it was
// queued again for indexers it missed, item 119) to retryLater.
func retryCtx(ctx context.Context, r *jobs.Run) context.Context {
	var t struct {
		Tries int `json:"tries"`
	}
	_ = r.Args(&t)
	return WithRetryTries(ctx, t.Tries)
}
