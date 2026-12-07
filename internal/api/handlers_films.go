package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/bulk"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/images"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// fail maps service errors to plain-words responses.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	var p *library.Problem
	var ive *indexers.ValidationError
	var ite *indexers.TestError
	var fe *downloads.FieldError
	var nc downloads.ErrNoClient
	switch {
	case errors.As(err, &ite):
		indexerTestProblem(w, ite)
	case errors.As(err, &p):
		if p.Field != "" && p.Status == http.StatusUnprocessableEntity {
			writeProblem(w, apigen.Problem{Status: p.Status, Title: p.Title, Detail: p.Detail, Fix: strPtr(p.Fix),
				Fields: &[]apigen.FieldError{{Field: p.Field, Message: p.Detail}}})
			return
		}
		problem(w, p.Status, p.Title, p.Detail, p.Fix)
	case errors.Is(err, library.ErrNotFound), errors.Is(err, sql.ErrNoRows):
		problem(w, http.StatusNotFound, "Not found", "That item doesn't exist (any more).", "Go back and refresh the list.")
	case errors.As(err, &ive):
		fieldsProblem(w, []apigen.FieldError{{Field: ive.Field, Message: ive.Message}})
	case errors.As(err, &fe):
		fieldsProblem(w, []apigen.FieldError{{Field: fe.Field, Message: fe.Message}})
	case errors.As(err, &nc):
		problem(w, http.StatusUnprocessableEntity, "No download client", nc.Error()+".", "Add a client under Settings · Connections.")
	case errors.Is(err, tmdb.ErrNoKey):
		problem(w, http.StatusUnprocessableEntity, "TMDB isn't set up", "StayArrwhile needs your TMDB API key to look films up.",
			"Add the key under Settings · General · Metadata. It's free from themoviedb.org.")
	case errors.Is(err, acquire.ErrBusy):
		problem(w, http.StatusConflict, "Busy right now", "This title's files are being imported or moved right now.", "Grab it again once that has finished.")
	case errors.Is(err, acquire.ErrNotCached):
		problem(w, http.StatusConflict, "Search again", "That release isn't in the latest search results any more.", "Run the search again, then pick the release.")
	default:
		s.serverError(w, r, what, err)
	}
}

func (s *Server) filmDetail(ctx context.Context, f dbgen.Film) (apigen.FilmDetail, error) {
	d := apigen.FilmDetail{
		Id: f.ID, TmdbId: f.TmdbID, ImdbId: f.ImdbID, Title: f.Title, OriginalTitle: f.OriginalTitle, Year: f.Year,
		Overview: f.Overview, Runtime: f.Runtime, TmdbStatus: f.TmdbStatus, Studio: f.Studio, Certification: f.Certification,
		OriginalLanguage: f.OriginalLanguage, PosterPath: f.PosterPath, BackdropPath: f.BackdropPath, Rating: float32(f.Rating),
		Monitored: f.Monitored != 0, ProfileId: f.ProfileID, RootFolderId: f.RootFolderID, Path: f.Path,
		MinimumAvailability: f.MinimumAvailability, CinemaRelease: f.CinemaRelease, DigitalRelease: f.DigitalRelease,
		PhysicalRelease: f.PhysicalRelease, AvailableAt: f.AvailableAt, WantedEdition: f.WantedEdition, AddedAt: f.AddedAt,
		LastSearchAt: f.LastSearchAt, Genres: []string{}, AltTitles: []string{}, Tags: []int64{},
	}
	_ = json.Unmarshal([]byte(f.GenresJson), &d.Genres)
	_ = json.Unmarshal([]byte(f.AltTitlesJson), &d.AltTitles)
	tags, err := s.Films.Tags(ctx, f.ID)
	if err != nil {
		return d, err
	}
	if tags != nil {
		d.Tags = tags
	}
	prof, err := s.Profiles.Get(ctx, f.ProfileID)
	if err == nil {
		d.ProfileName = prof.Name
		d.Cutoff = prof.CutoffName()
	}
	if f.FileID != nil {
		if mf, err := s.DB.Q.GetMediaFile(ctx, *f.FileID); err == nil {
			file := mediaFile(mf)
			file.Fit, file.Replaced = s.fileFit(ctx, mf.ID), s.fileReplaced(ctx, "film", f.ID, mf.ID)
			d.File = &file
			ef := library.ExistingFromRow(mf)
			d.CutoffMet = decision.CutoffMet(prof, &ef)
			// "Your copy" (v0.3.2).
			d.Copy = s.fileCopy(ctx, mf, d.CutoffMet)
		}
	}
	state := apigen.FilmStateUpcoming
	if dl, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "film", ItemID: f.ID}); err == nil {
		qi := s.queueItem(ctx, dl)
		d.Download = &qi
		state = apigen.FilmStateDownloading
	} else if f.FileID != nil {
		state = apigen.FilmStateOndisk
	} else if f.Monitored == 0 {
		state = apigen.FilmStateUnmonitored
	} else if f.AvailableAt <= s.Clock.Now().UnixMilli() {
		state = apigen.FilmStateWanted
	}
	d.State = state
	var quals []int64
	if d.File != nil {
		quals = append(quals, int64(d.File.QualityId))
	}
	if fb, err := s.titleFallback(ctx, "film", f.ID, f.ProfileID, quals); err == nil {
		d.Fallback = &fb
	}
	if s.Bulk != nil {
		if to := s.Bulk.MovingTo(bulk.Films, f.ID); to != "" {
			d.MovingTo = &to
		}
	}
	return d, nil
}

func mediaFile(mf dbgen.MediaFile) apigen.MediaFile {
	q, _ := quality.ByID(int(mf.QualityID))
	out := apigen.MediaFile{
		Id: mf.ID, Path: mf.Path, Size: mf.Size, QualityId: int(mf.QualityID), Quality: q.Name,
		Revision: apigen.Revision{Version: int(mf.RevisionVersion), Real: int(mf.RevisionReal), IsRepack: mf.IsRepack != 0},
		CfScore:  int(mf.CfScore), ReleaseGroup: mf.ReleaseGroup, SceneName: mf.SceneName, Edition: mf.Edition,
		Languages: []string{}, DateAdded: mf.DateAdded,
	}
	_ = json.Unmarshal([]byte(mf.LanguagesJson), &out.Languages)
	return out
}

func (s *Server) queueItem(ctx context.Context, d dbgen.Download) apigen.QueueItem {
	items, _ := s.Downloads.Queue(ctx)
	for _, it := range items {
		if it.ID == d.ID {
			return toQueueItem(it, d.Title)
		}
	}
	recent, _ := s.Downloads.Recent(ctx, 200)
	for _, it := range recent {
		if it.ID == d.ID {
			return toQueueItem(it, d.Title)
		}
	}
	q := downloads.QueueItem{ID: d.ID, ItemKind: d.ItemKind, ItemID: d.ItemID, Title: d.Title, Status: d.Status}
	q.Harbour()
	return toQueueItem(q, d.Title)
}

func toQueueItem(q downloads.QueueItem, _ string) apigen.QueueItem {
	out := apigen.QueueItem{
		Id: q.ID, ItemKind: q.ItemKind, ItemId: q.ItemID, Title: q.Title, Quality: q.Quality, Score: q.Score,
		Indexer: q.Indexer, Client: q.Client, Protocol: q.Protocol, Status: apigen.QueueItemStatus(q.Status),
		Progress: float32(q.Progress), Size: q.Size, SizeLeft: q.SizeLeft, EtaS: q.EtaS, SpeedBps: q.SpeedBps,
		Seeders: q.Seeders, Error: q.Error, GrabbedAt: q.GrabbedAt, UpdatedAt: q.UpdatedAt, FinishedAt: q.FinishedAt,
		State: apigen.QueueItemState(q.State),
	}
	if q.Reason != "" {
		r := q.Reason
		out.Reason = &r
	}
	if q.Label != "" {
		l := q.Label
		out.Label = &l
	}
	if len(q.EpisodeIDs) > 0 {
		ids := q.EpisodeIDs
		out.EpisodeIds = &ids
	}
	if len(q.Blocked) > 0 {
		var b apigen.BlockedImport
		if json.Unmarshal(q.Blocked, &b) == nil {
			out.Blocked = &b
		}
	}
	if q.Note != "" {
		n := q.Note
		out.Note = &n
	}
	if q.Cleanup != "" {
		c := q.Cleanup
		out.Cleanup = &c
	}
	if q.Watch != "" {
		w := q.Watch
		out.Watch = &w
	}
	if q.Private {
		p := true
		out.Private = &p
	}
	if q.Heal != nil {
		h := apigen.QueueHeal{Tries: q.Heal.Tries, MaxTries: q.Heal.MaxTries, NextAt: q.Heal.NextAt, Tried: q.Heal.Tried}
		if h.Tried == nil {
			h.Tried = []string{}
		}
		out.Heal = &h
	}
	if q.Import != nil {
		i := q.Import
		p := apigen.ImportProgress{Bytes: i.Bytes, Total: i.Total, SpeedBps: i.SpeedBps, EtaS: i.EtaS, Method: i.Method, File: i.File, Files: i.Files, FileNo: i.FileNo}
		out.Import = &p
	}
	return out
}

func intOr(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

// ListFilms implements GET /films.
func (s *Server) ListFilms(w http.ResponseWriter, r *http.Request, params apigen.ListFilmsParams) {
	p, ok := s.requirePage(w, r, users.PageFilms)
	if !ok {
		return
	}
	vf := s.viewFilter(r.Context(), p)
	q := library.PageQuery{Offset: intOr(params.Offset, 0), Limit: intOr(params.Limit, 100), Now: s.Clock.Now().UnixMilli(), Sort: "title"}
	if params.Search != nil {
		q.Search = *params.Search
	}
	if params.State != nil {
		q.State = string(*params.State)
	}
	if params.ProfileId != nil {
		q.ProfileID = *params.ProfileId
	}
	if params.Sort != nil {
		q.Sort = string(*params.Sort)
	}
	if params.Dir != nil {
		q.Dir = string(*params.Dir)
	}
	if params.QualityId != nil {
		q.QualityID = *params.QualityId
	}
	if params.Genre != nil {
		q.Genre = *params.Genre
	}
	// Whether files fit, and their scores, are the owner's and admins'.
	q.Admin = p.IsAdmin()
	if params.Fit != nil && q.Admin {
		q.Fit = string(*params.Fit)
	}
	if !vf.Unlimited() {
		q.CertFilter, q.Certs = true, users.AllowedCerts(vf.Country, vf.Limit)
	}
	rows, total, err := s.Films.Page(r.Context(), q)
	if err != nil {
		s.fail(w, r, "list films", err)
		return
	}
	var counts map[string]int
	if q.CertFilter {
		counts, err = s.Films.StateCountsFor(r.Context(), q.Now, q.Certs)
	} else {
		counts, err = s.Films.StateCounts(r.Context(), q.Now)
	}
	if err != nil {
		s.fail(w, r, "count films", err)
		return
	}
	misfits := 0
	if q.Admin {
		if misfits, err = s.Films.MisfitCount(r.Context(), q.CertFilter, q.Certs); err != nil {
			s.fail(w, r, "count films", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": rows, "total": total, "counts": counts, "misfits": misfits, "nextSearchAt": s.nextMissingSearch(r.Context())})
}

// ListFilmGenres implements GET /films/genres.
func (s *Server) ListFilmGenres(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePage(w, r, users.PageFilms); !ok {
		return
	}
	gs, err := s.Films.Genres(r.Context())
	if err != nil {
		s.fail(w, r, "list genres", err)
		return
	}
	writeJSON(w, http.StatusOK, gs)
}

// PauseAllQueue implements POST /queue/pause-all.
func (s *Server) PauseAllQueue(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.PauseAllQueueJSONBody
	if !decode(w, r, &in) {
		return
	}
	n, failed, err := s.Downloads.SetAllPaused(r.Context(), in.Paused)
	if err != nil {
		s.fail(w, r, "pause the queue", err)
		return
	}
	if failed == nil {
		failed = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": n, "failed": failed})
}

// AddFilm implements POST /films.
func (s *Server) AddFilm(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.AddFilmInput
	if !decode(w, r, &in) {
		return
	}
	add := library.AddFilm{TMDbID: in.TmdbId, Monitored: in.Monitored}
	if in.ProfileId != nil {
		add.ProfileID = *in.ProfileId
	}
	if in.RootFolderId != nil {
		add.RootFolderID = *in.RootFolderId
	}
	if in.MinimumAvailability != nil {
		add.MinimumAvailability = string(*in.MinimumAvailability)
	}
	if in.Tags != nil {
		add.Tags = *in.Tags
	}
	f, err := s.Films.Add(r.Context(), add)
	if err != nil {
		s.fail(w, r, "add the film", err)
		return
	}
	if in.Search && in.Monitored {
		if _, _, err := s.Jobs.Enqueue(r.Context(), "film_search", map[string]any{"filmId": f.ID}, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10}); err != nil {
			s.log.Warn("queue search after add", "film_id", f.ID, "err", err)
		}
	}
	d, err := s.filmDetail(r.Context(), f)
	if err != nil {
		s.fail(w, r, "read the film", err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

// LookupFilms implements GET /films/lookup.
func (s *Server) LookupFilms(w http.ResponseWriter, r *http.Request, params apigen.LookupFilmsParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	res, err := s.Films.Lookup(r.Context(), params.Term)
	if err != nil {
		if errors.Is(err, tmdb.ErrNoKey) {
			s.fail(w, r, "", err)
			return
		}
		problem(w, http.StatusBadGateway, "TMDB didn't answer", err.Error(), "Check your connection and the TMDB API key, then try again.")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// GetFilm implements GET /films/{id}.
func (s *Server) GetFilm(w http.ResponseWriter, r *http.Request, id int64) {
	p, ok := s.requirePage(w, r, users.PageFilms)
	if !ok {
		return
	}
	f, err := s.Films.Get(r.Context(), id)
	if err == nil {
		if vf := s.viewFilter(r.Context(), p); !vf.Unlimited() && !vf.Allows(f.Certification) {
			err = library.ErrNotFound
		}
	}
	if err != nil {
		s.fail(w, r, "read the film", err)
		return
	}
	d, err := s.filmDetail(r.Context(), f)
	if err != nil {
		s.fail(w, r, "read the film", err)
		return
	}
	if !p.IsAdmin() {
		householdFilm(&d)
	}
	writeJSON(w, http.StatusOK, d)
}

// UpdateFilm implements PUT /films/{id}.
func (s *Server) UpdateFilm(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.UpdateFilmInput
	if !decode(w, r, &in) {
		return
	}
	up := library.UpdateFilm{Monitored: in.Monitored, ProfileID: in.ProfileId, MinimumAvailability: string(in.MinimumAvailability)}
	if in.WantedEdition != nil {
		up.WantedEdition = *in.WantedEdition
	}
	if in.Tags != nil {
		up.Tags = *in.Tags
	}
	if in.RootFolderId != nil {
		up.RootFolderID = *in.RootFolderId
	}
	f, err := s.Films.Update(r.Context(), id, up)
	if err != nil {
		s.fail(w, r, "update the film", err)
		return
	}
	d, err := s.filmDetail(r.Context(), f)
	if err != nil {
		s.fail(w, r, "read the film", err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// DeleteFilm implements DELETE /films/{id}. Files go to the recycle bin.
func (s *Server) DeleteFilm(w http.ResponseWriter, r *http.Request, id int64, params apigen.DeleteFilmParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	// Item 156 M-3: in the film's turn; a 409 while it is being moved.
	unlock, err := s.Films.Removing(r.Context(), id)
	if err != nil {
		s.fail(w, r, "remove the film", err)
		return
	}
	defer unlock()
	// Read in the turn (item 181c): an import that ended while the turn was
	// awaited gave the film a file, which was left on disk, untracked.
	f, err := s.Films.Get(r.Context(), id)
	if err != nil {
		s.fail(w, r, "read the film", err)
		return
	}
	if params.DeleteFiles != nil && *params.DeleteFiles && f.FileID != nil {
		if mf, err := s.DB.Q.GetMediaFile(r.Context(), *f.FileID); err == nil {
			if _, err := s.Importer.Recycle(r.Context(), filepath.FromSlash(f.Path), filepath.FromSlash(mf.Path)); err != nil && !errors.Is(err, os.ErrNotExist) {
				problem(w, http.StatusConflict, "Couldn't recycle the file", err.Error(), "Check the recycle bin folder in Media management, then try again.")
				return
			}
			if err := s.DB.Q.DeleteMediaFile(r.Context(), mf.ID); err != nil {
				// Item 172: a record left would point at a recycled file.
				s.fail(w, r, "forget the film's file (it is in the recycle bin)", err)
				return
			}
		}
	}
	if _, err := s.Films.Delete(r.Context(), id); err != nil {
		s.fail(w, r, "remove the film", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) enqueueFilm(w http.ResponseWriter, r *http.Request, id int64, kind string) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if _, err := s.Films.Get(r.Context(), id); err != nil {
		s.fail(w, r, "read the film", err)
		return
	}
	v, _, err := s.Jobs.Enqueue(r.Context(), kind, map[string]any{"filmId": id}, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	if err != nil {
		s.fail(w, r, "queue the job", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(v))
}

// SearchFilm implements POST /films/{id}/search.
func (s *Server) SearchFilm(w http.ResponseWriter, r *http.Request, id int64) {
	s.enqueueFilm(w, r, id, "film_search")
}

// RefreshFilm implements POST /films/{id}/refresh.
func (s *Server) RefreshFilm(w http.ResponseWriter, r *http.Request, id int64) {
	s.enqueueFilm(w, r, id, "refresh_film")
}

// SearchFilmReleases implements GET /films/{id}/releases (manual search).
func (s *Server) SearchFilmReleases(w http.ResponseWriter, r *http.Request, id int64, params apigen.SearchFilmReleasesParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if params.Replace != nil && *params.Replace {
		s.replaceFilmReleases(w, r, id, params.Lower != nil && *params.Lower) // handlers_fitreplace.go
		return
	}
	res, err := s.Acquire.Manual(r.Context(), id)
	if err != nil {
		s.fail(w, r, "search for releases", err)
		return
	}
	// Copy before blanking: the service caches these for "grab this one".
	out := make([]decision.Decision, len(res.Decisions))
	copy(out, res.Decisions)
	for i := range out {
		out[i].Candidate.DownloadURL = "" // may carry an indexer key
	}
	res.Decisions = out
	writeJSON(w, http.StatusOK, res)
}

// GrabFilmRelease implements POST /films/{id}/releases/grab.
func (s *Server) GrabFilmRelease(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.GrabInput
	if !decode(w, r, &in) {
		return
	}
	idx := 0
	if in.IndexerId != nil {
		idx = *in.IndexerId
	}
	grab := s.Acquire.GrabManual
	if in.Replace != nil && *in.Replace {
		grab = replaceGrab(s.Acquire.GrabReplace, in) // a copy from the replace search, over a file that doesn't fit
	}
	dl, err := grab(r.Context(), id, in.Guid, idx)
	if err != nil {
		if !replaceProblem(w, err) {
			s.grabFailed(w, r, err)
		}
		return
	}
	writeJSON(w, http.StatusCreated, s.queueItem(r.Context(), dl))
}

// GetFilmHistory implements GET /films/{id}/history.
func (s *Server) GetFilmHistory(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	rows, err := s.DB.Q.ListHistory(r.Context(), dbgen.ListHistoryParams{ItemKind: "film", ItemID: id, Event: "", Lim: 200})
	if err != nil {
		s.fail(w, r, "read history", err)
		return
	}
	writeJSON(w, http.StatusOK, s.withOrigin(r.Context(), s.historyItems(r.Context(), rows), "film", id))
}

// arrNames are the old apps' names as shown.
var arrNames = map[string]string{"radarr": "Radarr", "sonarr": "Sonarr", "lidarr": "Lidarr"}

// withOrigin ends a title's history with where it came from when it was
// brought over from Radarr or Sonarr (field notes F24: "Nothing has
// happened to this series yet" for a series imported from Sonarr).
func (s *Server) withOrigin(ctx context.Context, items []apigen.HistoryItem, kind string, id int64) []apigen.HistoryItem {
	m, err := s.DB.Q.GetMigratedItem(ctx, dbgen.GetMigratedItemParams{Kind: kind, TargetID: &id})
	if err != nil {
		return items
	}
	app := arrNames[strings.ToLower(m.App)]
	if app == "" {
		app = m.App
	}
	return append(items, apigen.HistoryItem{Id: 0, At: m.At, ItemKind: kind, ItemId: id, ItemTitle: m.Title,
		Event: apigen.HistoryItemEvent("migrated"), Data: map[string]any{"app": app}})
}

func (s *Server) historyItems(ctx context.Context, rows []dbgen.History) []apigen.HistoryItem {
	titles := map[int64]string{}
	out := make([]apigen.HistoryItem, 0, len(rows))
	for _, h := range rows {
		q, _ := quality.ByID(int(h.QualityID))
		it := apigen.HistoryItem{
			Id: h.ID, At: h.At, ItemKind: h.ItemKind, ItemId: h.ItemID, Event: apigen.HistoryItemEvent(h.Event),
			SourceTitle: h.SourceTitle, Quality: q.Name, Data: map[string]any{}, DownloadId: h.DownloadID,
		}
		_ = json.Unmarshal([]byte(h.DataJson), &it.Data)
		switch h.ItemKind {
		case "film":
			t, ok := titles[h.ItemID]
			if !ok {
				if f, err := s.DB.Q.GetFilm(ctx, h.ItemID); err == nil {
					t = f.Title
				}
				titles[h.ItemID] = t
			}
			it.ItemTitle = t
		case "episode":
			it.ItemTitle = s.episodeTitle(ctx, h.ItemID)
		case "series":
			if sr, err := s.DB.Q.GetSeries(ctx, h.ItemID); err == nil {
				it.ItemTitle = sr.Title
			}
		case "album":
			// A removed album has no title (like a removed film); the row keeps its release name.
			if artist, album := s.albumTitles(ctx, h.ItemID); album != "" {
				it.ItemTitle = artist + " · " + album
			}
		}
		out = append(out, it)
	}
	return out
}

// CommandSearch implements GET /search (⌘K).
func (s *Server) CommandSearch(w http.ResponseWriter, r *http.Request, params apigen.CommandSearchParams) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(params.Q)
	out := map[string]any{"library": []library.FilmRow{}, "tmdb": []library.LookupResult{}, "series": []apigen.SeriesRow{}, "tmdbSeries": []library.SeriesLookup{},
		"artists": []library.ArtistRow{}}
	if q == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	vf := s.viewFilter(r.Context(), p)
	pq := library.PageQuery{Search: q, Limit: 8, Now: s.Clock.Now().UnixMilli(), Sort: "title", Admin: p.IsAdmin()}
	if !vf.Unlimited() {
		pq.CertFilter, pq.Certs = true, users.AllowedCerts(vf.Country, vf.Limit)
	}
	// A member only finds titles on the pages they may open (F7).
	ctx0 := r.Context()
	if s.canSee(ctx0, p, users.PageFilms) {
		rows, _, err := s.Films.Page(ctx0, pq)
		if err != nil {
			s.fail(w, r, "search the library", err)
			return
		}
		out["library"] = rows
	}
	if s.canSee(ctx0, p, users.PageMusic) {
		out["artists"] = s.libraryArtists(ctx0, q, 8)
	}
	if s.Series != nil && s.canSee(ctx0, p, users.PageSeries) {
		out["series"] = s.filterSeriesRows(ctx0, vf, s.librarySeries(ctx0, q, 8))
	}
	if !p.IsAdmin() {
		// Members find new titles through "Ask for something" (/requests/search).
		writeJSON(w, http.StatusOK, out)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if s.Series != nil {
		if tv, err := s.Series.Lookup(ctx, q); err == nil {
			if len(tv) > 8 {
				tv = tv[:8]
			}
			out["tmdbSeries"] = tv
		}
	}
	res, err := s.Films.Lookup(ctx, q)
	switch {
	case errors.Is(err, tmdb.ErrNoKey):
		out["tmdbError"] = "Add your TMDB API key in Settings · General to find new films."
	case err != nil:
		out["tmdbError"] = "TMDB didn't answer: " + err.Error()
	default:
		if len(res) > 8 {
			res = res[:8]
		}
		out["tmdb"] = res
	}
	writeJSON(w, http.StatusOK, out)
}

// GetImage implements GET /images/{size}/{name}.
func (s *Server) GetImage(w http.ResponseWriter, r *http.Request, size string, name string) {
	if _, ok := requireUser(w, r); !ok {
		return
	}
	p, err := s.Images.Path(r.Context(), size, name)
	if err != nil {
		if errors.Is(err, images.ErrBadRequest) {
			problem(w, http.StatusNotFound, "No such image", "That artwork size or name isn't served.", "Use a size such as w342.")
			return
		}
		problem(w, http.StatusNotFound, "Artwork unavailable", "The artwork couldn't be fetched from TMDB.", "It will be tried again next time.")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=604800, immutable")
	http.ServeFile(w, r, p)
}

// alreadyQueued answers a grab of a release that is already downloading:
// an automatic search (or another tab) got to it a moment earlier. Nothing
// is wrong with the download client, so it doesn't get the 502 that says to
// check it (v0.2.3).
// grabFailed answers a grab by hand that didn't happen, with what to do
// next for each reason (item 163): a refused release is a 422 saying why
// (it was a 502 that blamed the download client); a release its indexer
// didn't hand over, or the client turned down, says so; only a client that
// failed is told to check the client.
func (s *Server) grabFailed(w http.ResponseWriter, r *http.Request, err error) {
	var nc downloads.ErrNoClient
	var refused *acquire.RefusedError
	var fetch *downloads.FetchError
	switch {
	case errors.Is(err, acquire.ErrNotCached) || errors.Is(err, acquire.ErrBusy) || errors.As(err, &nc):
		s.fail(w, r, "grab the release", err)
	case alreadyQueued(w, err):
	case errors.As(err, &refused):
		problem(w, http.StatusUnprocessableEntity, "Not for this "+refused.Kind, strings.TrimSuffix(refused.Reason, ".")+".",
			"Pick another release. One for another title is never sent, so it can't be overridden.")
	case errors.As(err, &fetch):
		problem(w, http.StatusBadGateway, "Couldn't fetch the release", fetch.Error()+".",
			"Pick another release, or check "+fetch.Indexer+" under Indexers if every release from it fails.")
	case errors.Is(err, client.ErrRefused):
		problem(w, http.StatusBadGateway, "The download client turned it down", err.Error()+".",
			"Pick another release; if the client turns every one down, check it under Settings · Connections.")
	default:
		problem(w, http.StatusBadGateway, "Couldn't grab the release", err.Error(), "Check the download client under Settings · Connections, then try again.")
	}
}

func alreadyQueued(w http.ResponseWriter, err error) bool {
	var in *downloads.InClientError
	if errors.As(err, &in) {
		// Field notes item 59: in the client already, in another category.
		problem(w, http.StatusConflict, "Already in "+in.Client, in.Error()+".", "Move it to \""+in.Want+"\" in "+in.Client+", or remove it there and search again.")
		return true
	}
	if !errors.Is(err, downloads.ErrAlreadyQueued) {
		return false
	}
	problem(w, http.StatusConflict, "Already downloading", "That release is already in the queue: it was grabbed a moment ago.", "See it in Activity.")
	return true
}
