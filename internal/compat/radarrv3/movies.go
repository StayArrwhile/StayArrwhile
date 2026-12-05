package radarrv3

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

func radarrStatus(f dbgen.Film, now time.Time) string {
	today := now.UTC().Format("2006-01-02")
	switch {
	case (f.DigitalRelease != "" && f.DigitalRelease <= today) || (f.PhysicalRelease != "" && f.PhysicalRelease <= today) || f.TmdbStatus == "Released" && f.CinemaRelease != "" && f.CinemaRelease <= today && f.DigitalRelease == "":
		return "released"
	case f.CinemaRelease != "" && f.CinemaRelease <= today:
		return "inCinemas"
	case f.TmdbStatus == "Canceled":
		return "deleted"
	}
	return "announced"
}

func images(posterPath, backdropPath string) []map[string]any {
	out := []map[string]any{}
	if posterPath != "" {
		out = append(out, map[string]any{"coverType": "poster", "url": "/api/v1/images/w342" + posterPath, "remoteUrl": "https://image.tmdb.org/t/p/original" + posterPath})
	}
	if backdropPath != "" {
		out = append(out, map[string]any{"coverType": "fanart", "url": "/api/v1/images/w1280" + backdropPath, "remoteUrl": "https://image.tmdb.org/t/p/original" + backdropPath})
	}
	return out
}

func (h *Handler) movieFile(mf dbgen.MediaFile, f dbgen.Film) map[string]any {
	var langs []string
	_ = json.Unmarshal([]byte(mf.LanguagesJson), &langs)
	ls := []map[string]any{}
	for _, l := range langs {
		ls = append(ls, languageJSON(l))
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(mf.Path, f.Path), "/")
	return map[string]any{
		"id": mf.ID, "movieId": f.ID, "relativePath": rel, "path": mf.Path, "size": mf.Size, "dateAdded": isoMs(mf.DateAdded),
		"sceneName": mf.SceneName, "releaseGroup": mf.ReleaseGroup, "edition": mf.Edition, "languages": ls,
		"quality":           qualityModel(mf.QualityID, quality.Revision{Version: int(mf.RevisionVersion), Real: int(mf.RevisionReal), IsRepack: mf.IsRepack != 0}),
		"customFormatScore": mf.CfScore, "customFormats": []any{}, "indexerFlags": 0, "qualityCutoffNotMet": false,
		"mediaInfo":        map[string]any{},
		"originalFilePath": mf.SceneName,
	}
}

func (h *Handler) movie(f dbgen.Film, tags []int64, roots map[int64]string, file *dbgen.MediaFile) map[string]any {
	var genres, alts []string
	_ = json.Unmarshal([]byte(f.GenresJson), &genres)
	_ = json.Unmarshal([]byte(f.AltTitlesJson), &alts)
	alt := []map[string]any{}
	for _, a := range alts {
		alt = append(alt, map[string]any{"sourceType": "tmdb", "movieMetadataId": f.ID, "title": a, "cleanTitle": parser.CleanTitle(a)})
	}
	root := ""
	if f.RootFolderID != nil {
		root = roots[*f.RootFolderID]
	}
	now := h.Clock.Now()
	m := map[string]any{
		"id": f.ID, "title": f.Title, "originalTitle": f.OriginalTitle, "originalLanguage": languageJSON(f.OriginalLanguage),
		"alternateTitles": alt, "sortTitle": f.SortTitle, "sizeOnDisk": 0, "status": radarrStatus(f, now), "overview": f.Overview,
		"inCinemas": isoDate(f.CinemaRelease), "physicalRelease": isoDate(f.PhysicalRelease), "digitalRelease": isoDate(f.DigitalRelease),
		"images": images(f.PosterPath, f.BackdropPath), "website": "", "year": f.Year, "youTubeTrailerId": "", "studio": f.Studio,
		"path": f.Path, "qualityProfileId": f.ProfileID, "hasFile": f.FileID != nil, "monitored": f.Monitored != 0,
		"minimumAvailability": f.MinimumAvailability, "isAvailable": f.AvailableAt <= now.UnixMilli(),
		"folderName": f.Path, "runtime": f.Runtime, "cleanTitle": f.CleanTitle, "imdbId": f.ImdbID, "tmdbId": f.TmdbID,
		"titleSlug": strconv.FormatInt(f.TmdbID, 10), "rootFolderPath": root, "certification": f.Certification,
		"genres": nonNilStrings(genres), "tags": tagIDs(tags), "added": isoMs(f.AddedAt),
		"ratings":    map[string]any{"tmdb": map[string]any{"votes": 0, "value": f.Rating, "type": "user"}},
		"popularity": 0, "movieFileId": 0,
		"statistics": map[string]any{"movieFileCount": 0, "sizeOnDisk": 0, "releaseGroups": []string{}},
	}
	if f.FileID != nil {
		m["movieFileId"] = *f.FileID
	}
	if file != nil {
		m["sizeOnDisk"] = file.Size
		m["movieFile"] = h.movieFile(*file, f)
		m["statistics"] = map[string]any{"movieFileCount": 1, "sizeOnDisk": file.Size, "releaseGroups": []string{file.ReleaseGroup}}
	}
	return m
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (h *Handler) files(ctx context.Context) map[int64]dbgen.MediaFile {
	rows, _ := h.DB.Q.ListMediaFiles(ctx, "film")
	out := make(map[int64]dbgen.MediaFile, len(rows))
	for _, r := range rows {
		out[r.ID] = r
	}
	return out
}

func (h *Handler) listMovies(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	films, err := h.DB.Q.ListAllFilms(ctx)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	tmdb, _ := strconv.ParseInt(r.URL.Query().Get("tmdbId"), 10, 64)
	tags, roots, files := h.itemTags(ctx), h.roots(ctx), h.files(ctx)
	out := make([]map[string]any, 0, len(films))
	for _, f := range films {
		if tmdb != 0 && f.TmdbID != tmdb {
			continue
		}
		var file *dbgen.MediaFile
		if f.FileID != nil {
			if mf, ok := files[*f.FileID]; ok {
				file = &mf
			}
		}
		out = append(out, h.movie(f, tags[f.ID], roots, file))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) movieByID(ctx context.Context, id int64) (map[string]any, error) {
	f, err := h.Films.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	var file *dbgen.MediaFile
	if f.FileID != nil {
		if mf, err := h.DB.Q.GetMediaFile(ctx, *f.FileID); err == nil {
			file = &mf
		}
	}
	tags, _ := h.Films.Tags(ctx, id)
	return h.movie(f, tags, h.roots(ctx), file), nil
}

func (h *Handler) getMovie(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, http.StatusNotFound, "Not found")
		return
	}
	m, err := h.movieByID(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

type movieInput struct {
	ID                  int64          `json:"id"`
	TmdbID              int            `json:"tmdbId"`
	Title               string         `json:"title"`
	QualityProfileID    int64          `json:"qualityProfileId"`
	RootFolderPath      string         `json:"rootFolderPath"`
	Path                string         `json:"path"`
	Monitored           *bool          `json:"monitored"`
	MinimumAvailability string         `json:"minimumAvailability"`
	Tags                []int64        `json:"tags"`
	AddOptions          map[string]any `json:"addOptions"`
}

func (h *Handler) rootByPath(ctx context.Context, p string) int64 {
	rows, _ := h.DB.Q.ListRootFolders(ctx)
	p = strings.TrimRight(p, "/")
	for _, r := range rows {
		if r.Kind == "film" && strings.TrimRight(r.Path, "/") == p {
			return r.ID
		}
	}
	return 0
}

func (h *Handler) addMovie(w http.ResponseWriter, r *http.Request) {
	var in movieInput
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	if in.TmdbID == 0 {
		validationErr(w, "tmdbId", "A TMDB id is required")
		return
	}
	mon := in.Monitored == nil || *in.Monitored
	add := library.AddFilm{TMDbID: in.TmdbID, ProfileID: in.QualityProfileID, Monitored: mon, MinimumAvailability: in.MinimumAvailability, Tags: in.Tags}
	if in.RootFolderPath != "" {
		add.RootFolderID = h.rootByPath(ctx, in.RootFolderPath)
		if add.RootFolderID == 0 {
			validationErr(w, "rootFolderPath", "That isn't one of StayArrwhile's film root folders")
			return
		}
	}
	if add.MinimumAvailability == "tba" || add.MinimumAvailability == "preDB" {
		add.MinimumAvailability = "released"
	}
	f, err := h.Films.Add(ctx, add)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if search, _ := in.AddOptions["searchForMovie"].(bool); search && mon {
		_, _, _ = h.Jobs.Enqueue(ctx, "film_search", map[string]any{"filmId": f.ID}, jobs.EnqueueOptions{Trigger: jobs.TriggerManual})
	}
	m, err := h.movieByID(ctx, f.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (h *Handler) updateMovie(w http.ResponseWriter, r *http.Request) {
	var in movieInput
	if !decode(w, r, &in) {
		return
	}
	id, ok := pathID(r)
	if !ok {
		id = in.ID
	}
	ctx := r.Context()
	cur, err := h.Films.Get(ctx, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	up := library.UpdateFilm{Monitored: cur.Monitored != 0, ProfileID: cur.ProfileID, MinimumAvailability: cur.MinimumAvailability, WantedEdition: cur.WantedEdition, Tags: in.Tags}
	if in.Monitored != nil {
		up.Monitored = *in.Monitored
	}
	if in.QualityProfileID != 0 {
		up.ProfileID = in.QualityProfileID
	}
	if in.MinimumAvailability != "" && in.MinimumAvailability != "tba" {
		up.MinimumAvailability = in.MinimumAvailability
	}
	if in.Path != "" && path.Dir(strings.TrimRight(in.Path, "/")) != path.Dir(cur.Path) {
		up.RootFolderID = h.rootByPath(ctx, path.Dir(strings.TrimRight(in.Path, "/")))
	}
	if _, err := h.Films.Update(ctx, id, up); err != nil {
		h.fail(w, r, err)
		return
	}
	m, err := h.movieByID(ctx, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, m)
}

func (h *Handler) deleteMovie(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, http.StatusNotFound, "Not found")
		return
	}
	// Files are never deleted through the compat API: deleteFiles is ignored
	// and the files stay on disk (StayArrwhile's own UI recycles them).
	// Item 156 M-3: in the film's turn, never while it is being moved.
	unlock, err := h.Films.Removing(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	defer unlock()
	if _, err := h.Films.Delete(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (h *Handler) lookupResults(ctx context.Context, term string) ([]map[string]any, error) {
	res, err := h.Films.Lookup(ctx, term)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(res))
	for _, l := range res {
		if l.FilmID != 0 {
			if m, err := h.movieByID(ctx, l.FilmID); err == nil {
				out = append(out, m)
				continue
			}
		}
		out = append(out, map[string]any{
			"title": l.Title, "originalTitle": l.Title, "sortTitle": library.SortTitle(l.Title), "status": "released",
			"overview": l.Overview, "images": images(l.PosterPath, l.BackdropPath), "year": l.Year, "tmdbId": l.TMDbID,
			"imdbId": l.IMDbID, "titleSlug": strconv.Itoa(l.TMDbID), "monitored": false, "hasFile": false,
			"qualityProfileId": 0, "added": "0001-01-01T00:00:00Z", "genres": []string{}, "tags": []int{},
			"ratings": map[string]any{"tmdb": map[string]any{"value": l.Rating, "votes": 0}}, "popularity": l.Popularity,
			"originalLanguage": languageJSON(""), "alternateTitles": []any{}, "folder": l.Title, "isAvailable": true,
		})
	}
	return out, nil
}

func (h *Handler) lookup(w http.ResponseWriter, r *http.Request) {
	out, err := h.lookupResults(r.Context(), r.URL.Query().Get("term"))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "TMDB lookup failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) lookupTMDB(w http.ResponseWriter, r *http.Request) {
	out, err := h.lookupResults(r.Context(), "tmdb:"+r.URL.Query().Get("tmdbId"))
	if err != nil || len(out) == 0 {
		writeErr(w, http.StatusNotFound, "Movie not found")
		return
	}
	writeJSON(w, http.StatusOK, out[0])
}

func (h *Handler) lookupIMDB(w http.ResponseWriter, r *http.Request) {
	out, err := h.lookupResults(r.Context(), r.URL.Query().Get("imdbId"))
	if err != nil || len(out) == 0 {
		writeErr(w, http.StatusNotFound, "Movie not found")
		return
	}
	writeJSON(w, http.StatusOK, out[0])
}

func (h *Handler) listMovieFiles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	ids := map[int64]bool{}
	for _, s := range append(q["movieId"], strings.Split(q.Get("movieFileIds"), ",")...) {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			ids[n] = true
		}
	}
	files, err := h.DB.Q.ListMediaFiles(ctx, "film")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	byMovie := len(q["movieId"]) > 0
	for _, mf := range files {
		if byMovie && !ids[mf.ItemID] || !byMovie && len(ids) > 0 && !ids[mf.ID] {
			continue
		}
		f, err := h.Films.Get(ctx, mf.ItemID)
		if err != nil {
			continue
		}
		out = append(out, h.movieFile(mf, f))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getMovieFile(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	mf, err := h.DB.Q.GetMediaFile(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Movie file not found")
		return
	}
	f, err := h.Films.Get(r.Context(), mf.ItemID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.movieFile(mf, f))
}

func (h *Handler) deleteMovieFile(w http.ResponseWriter, _ *http.Request) {
	// Deleting files through a third-party tool is refused: StayArrwhile only
	// ever moves files to its recycle bin, from its own UI.
	writeErr(w, http.StatusMethodNotAllowed, "StayArrwhile doesn't delete files through the Radarr API; remove the film from StayArrwhile instead")
}

func (h *Handler) calendar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	parse := func(s string, def time.Time) string {
		for _, layout := range []string{time.RFC3339, "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC().Format("2006-01-02")
			}
		}
		return def.Format("2006-01-02")
	}
	now := h.Clock.Now().UTC()
	from, to := parse(q.Get("start"), now), parse(q.Get("end"), now.AddDate(0, 0, 2))
	unmonitored := q.Get("unmonitored") == "true"
	films, err := h.DB.Q.ListUpcomingFilms(ctx, dbgen.ListUpcomingFilmsParams{From: from, To: to})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	tags, roots := h.itemTags(ctx), h.roots(ctx)
	out := []map[string]any{}
	for _, f := range films {
		if f.Monitored == 0 && !unmonitored {
			continue
		}
		out = append(out, h.movie(f, tags[f.ID], roots, nil))
	}
	writeJSON(w, http.StatusOK, out)
}
