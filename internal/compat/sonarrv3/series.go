package sonarrv3

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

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

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if ('a' <= r && r <= 'z') || ('0' <= r && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// seriesData is what a series projection needs beyond its row.
type seriesData struct {
	eps   []dbgen.Episode
	files map[int64]dbgen.MediaFile
	tags  []int64
	roots map[int64]string
}

func (h *Handler) loadSeries(ctx context.Context, sr dbgen.Series, roots map[int64]string) seriesData {
	d := seriesData{files: map[int64]dbgen.MediaFile{}, roots: roots, tags: []int64{}}
	d.eps, _ = h.DB.Q.ListEpisodes(ctx, sr.ID)
	if fs, err := h.DB.Q.ListSeriesFiles(ctx, sr.ID); err == nil {
		for _, f := range fs {
			d.files[f.ID] = f
		}
	}
	if t, err := h.Series.Tags(ctx, sr.ID); err == nil && t != nil {
		d.tags = t
	}
	return d
}

func (h *Handler) roots(ctx context.Context) map[int64]string {
	rows, _ := h.DB.Q.ListRootFolders(ctx)
	out := map[int64]string{}
	for _, r := range rows {
		out[r.ID] = r.Path
	}
	return out
}

func stats(eps []dbgen.Episode, files map[int64]dbgen.MediaFile, now int64, season *int64) map[string]any {
	epCount, fileCount, total := 0, 0, 0
	var size int64
	var prev, next int64
	seen := map[int64]bool{}
	for _, e := range eps {
		if season != nil && e.SeasonNumber != *season {
			continue
		}
		if season == nil && e.SeasonNumber == 0 {
			continue
		}
		total++
		aired := e.AirDateUtc > 0 && e.AirDateUtc <= now
		if e.Monitored != 0 && (aired || e.FileID != nil) {
			epCount++
		}
		if e.FileID != nil {
			fileCount++
			if f, ok := files[*e.FileID]; ok && !seen[f.ID] {
				seen[f.ID] = true
				size += f.Size
			}
		}
		if aired && e.AirDateUtc > prev {
			prev = e.AirDateUtc
		}
		if !aired && e.AirDateUtc > 0 && (next == 0 || e.AirDateUtc < next) {
			next = e.AirDateUtc
		}
	}
	pct := 0.0
	if epCount > 0 {
		pct = float64(fileCount) / float64(epCount) * 100
	}
	out := map[string]any{"episodeFileCount": fileCount, "episodeCount": epCount, "totalEpisodeCount": total,
		"sizeOnDisk": size, "percentOfEpisodes": pct, "releaseGroups": []string{}}
	if prev > 0 {
		out["previousAiring"] = isoMs(prev)
	}
	if next > 0 {
		out["nextAiring"] = isoMs(next)
	}
	return out
}

func (h *Handler) seriesJSON(sr dbgen.Series, d seriesData) map[string]any {
	now := h.Clock.Now().UnixMilli()
	status := library.SeriesStatus(sr.TmdbStatus)
	alts := []map[string]any{}
	for _, a := range library.AltTitles(sr) {
		m := map[string]any{"title": a.Title}
		if a.Season >= 0 {
			m["sceneSeasonNumber"] = a.Season
		}
		alts = append(alts, m)
	}
	seasonNos := map[int64]bool{}
	for _, e := range d.eps {
		seasonNos[e.SeasonNumber] = true
	}
	seasonMon := map[int64]bool{}
	if rows, err := h.DB.Q.ListSeasons(context.Background(), sr.ID); err == nil {
		for _, se := range rows {
			seasonNos[se.Number] = true
			seasonMon[se.Number] = se.Monitored != 0
		}
	}
	var ns []int64
	for n := range seasonNos {
		ns = append(ns, n)
	}
	sort.Slice(ns, func(i, j int) bool { return ns[i] < ns[j] })
	seasons := []map[string]any{}
	for _, n := range ns {
		n := n
		seasons = append(seasons, map[string]any{"seasonNumber": n, "monitored": seasonMon[n], "statistics": stats(d.eps, d.files, now, &n), "images": []any{}})
	}
	st := stats(d.eps, d.files, now, nil)
	st["seasonCount"] = len(ns)
	if seasonNos[0] {
		st["seasonCount"] = len(ns) - 1
	}
	var genres []string
	_ = json.Unmarshal([]byte(sr.GenresJson), &genres)
	if genres == nil {
		genres = []string{}
	}
	root := path.Dir(sr.Path)
	if sr.RootFolderID != nil {
		if p, ok := d.roots[*sr.RootFolderID]; ok {
			root = p
		}
	}
	first, last := "", ""
	for _, e := range d.eps {
		if e.SeasonNumber == 0 || e.AirDateUtc == 0 {
			continue
		}
		t := time.UnixMilli(e.AirDateUtc).UTC().Format("2006-01-02T15:04:05Z")
		if first == "" || t < first {
			first = t
		}
		if e.AirDateUtc <= now && t > last {
			last = t
		}
	}
	out := map[string]any{
		"id": sr.ID, "title": sr.Title, "alternateTitles": alts, "sortTitle": sr.SortTitle, "status": status,
		"ended": status == "ended", "overview": sr.Overview, "network": sr.Network, "airTime": sr.AirTime,
		"images": images(sr.PosterPath, sr.BackdropPath), "originalLanguage": map[string]any{"id": 1, "name": "English"},
		"seasons": seasons, "year": sr.Year, "path": sr.Path, "qualityProfileId": sr.ProfileID, "languageProfileId": 1,
		"seasonFolder": sr.SeasonFolder != 0, "monitored": sr.Monitored != 0, "monitorNewItems": sr.MonitorNew,
		"useSceneNumbering": false, "runtime": sr.Runtime, "tvdbId": sr.TvdbID, "tvRageId": 0, "tvMazeId": 0, "tmdbId": max(sr.TmdbID, 0),
		"seriesType": sr.SeriesType, "cleanTitle": sr.CleanTitle, "imdbId": sr.ImdbID, "titleSlug": slug(sr.Title),
		"rootFolderPath": root, "folder": path.Base(sr.Path), "certification": sr.Certification, "genres": genres, "tags": d.tags,
		"added": isoMs(sr.AddedAt), "ratings": map[string]any{"votes": 0, "value": sr.Rating}, "statistics": st,
		"languageProfile": 1,
	}
	if sr.PosterPath != "" {
		out["remotePoster"] = "https://image.tmdb.org/t/p/original" + sr.PosterPath
	}
	if first != "" {
		out["firstAired"] = first
	}
	if last != "" {
		out["lastAired"] = last
		out["previousAiring"] = st["previousAiring"]
	}
	if v, ok := st["nextAiring"]; ok {
		out["nextAiring"] = v
	}
	return out
}

func (h *Handler) listSeries(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	all, err := h.DB.Q.ListAllSeries(ctx)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	roots := h.roots(ctx)
	tvdb, _ := strconv.Atoi(r.URL.Query().Get("tvdbId"))
	out := []map[string]any{}
	for _, sr := range all {
		if tvdb != 0 && int(sr.TvdbID) != tvdb {
			continue
		}
		out = append(out, h.seriesJSON(sr, h.loadSeries(ctx, sr, roots)))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) seriesByID(ctx context.Context, id int64) (map[string]any, error) {
	sr, err := h.Series.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return h.seriesJSON(sr, h.loadSeries(ctx, sr, h.roots(ctx))), nil
}

func (h *Handler) getSeries(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	out, err := h.seriesByID(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type seriesIn struct {
	ID               int64  `json:"id"`
	Title            string `json:"title"`
	TvdbID           int    `json:"tvdbId"`
	TmdbID           int    `json:"tmdbId"`
	QualityProfileID int64  `json:"qualityProfileId"`
	RootFolderPath   string `json:"rootFolderPath"`
	Path             string `json:"path"`
	SeasonFolder     *bool  `json:"seasonFolder"`
	Monitored        *bool  `json:"monitored"`
	MonitorNewItems  string `json:"monitorNewItems"`
	SeriesType       string `json:"seriesType"`
	Tags             []int64
	Seasons          []struct {
		SeasonNumber int64 `json:"seasonNumber"`
		Monitored    bool  `json:"monitored"`
	} `json:"seasons"`
	AddOptions struct {
		Monitor                  string `json:"monitor"`
		SearchForMissingEpisodes bool   `json:"searchForMissingEpisodes"`
	} `json:"addOptions"`
}

// monitorOption maps Sonarr's addOptions.monitor to StayArrwhile's.
func monitorOption(m string) string {
	switch m {
	case "future", "missing", "existing", "firstSeason", "latestSeason", "none":
		return m
	case "pilot", "recent", "lastSeason":
		return "latestSeason"
	}
	return "all"
}

func (h *Handler) rootByPath(ctx context.Context, p string) int64 {
	rows, _ := h.DB.Q.ListRootFolders(ctx)
	p = strings.TrimRight(p, "/")
	for _, rf := range rows {
		if rf.Kind == "tv" && strings.TrimRight(rf.Path, "/") == p {
			return rf.ID
		}
	}
	return 0
}

func (h *Handler) addSeries(w http.ResponseWriter, r *http.Request) {
	var in seriesIn
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	tmdbID := in.TmdbID
	if tmdbID == 0 && in.TvdbID > 0 {
		res, err := h.Series.Lookup(ctx, fmt.Sprintf("tvdb:%d", in.TvdbID))
		if err == nil && len(res) > 0 {
			tmdbID = res[0].TMDbID
		}
	}
	if tmdbID == 0 {
		validationErr(w, "tvdbId", "StayArrwhile couldn't find this series on TMDB")
		return
	}
	monitored := in.Monitored == nil || *in.Monitored
	add := library.AddSeries{TMDbID: tmdbID, ProfileID: in.QualityProfileID, Monitored: monitored, SeasonFolder: in.SeasonFolder,
		Monitor: monitorOption(in.AddOptions.Monitor), MonitorNew: in.MonitorNewItems, SeriesType: in.SeriesType, Tags: in.Tags}
	// Overseerr and Jellyseerr say which seasons they want in seasons[],
	// with no addOptions.monitor: monitor just those, as Sonarr does. "All"
	// monitored and searched the whole series for a one-season request
	// (field notes item 133, R9-1).
	bySeason := in.AddOptions.Monitor == "" && len(in.Seasons) > 0
	if bySeason {
		add.Monitor = "none"
	}
	if in.MonitorNewItems != "none" {
		add.MonitorNew = "all"
	}
	if in.RootFolderPath != "" {
		add.RootFolderID = h.rootByPath(ctx, in.RootFolderPath)
		if add.RootFolderID == 0 {
			validationErr(w, "rootFolderPath", "That root folder isn't a series root folder in StayArrwhile")
			return
		}
	}
	sr, err := h.Series.Add(ctx, add)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if bySeason {
		for _, se := range in.Seasons {
			if err := h.Series.SetSeasonMonitored(ctx, sr.ID, se.SeasonNumber, se.Monitored); err != nil {
				h.fail(w, r, err)
				return
			}
		}
	}
	// A series search looks only for monitored episodes.
	if in.AddOptions.SearchForMissingEpisodes && monitored {
		_, _, _ = h.Jobs.Enqueue(ctx, "series_search", map[string]any{"seriesId": sr.ID}, enqueueManual())
	}
	out, err := h.seriesByID(ctx, sr.ID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (h *Handler) updateSeries(w http.ResponseWriter, r *http.Request) {
	var in seriesIn
	if !decode(w, r, &in) {
		return
	}
	id, ok := pathID(r)
	if !ok {
		id = in.ID
	}
	ctx := r.Context()
	sr, err := h.Series.Get(ctx, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	up := library.UpdateSeries{Monitored: sr.Monitored != 0, MonitorNew: sr.MonitorNew, ProfileID: sr.ProfileID, SeriesType: sr.SeriesType,
		SeasonFolder: sr.SeasonFolder != 0, AirTime: sr.AirTime, Timezone: sr.Timezone, SeasonPack: sr.SeasonPack,
		IncludeSpecials: sr.IncludeSpecials != 0, Tags: in.Tags}
	if in.Monitored != nil {
		up.Monitored = *in.Monitored
	}
	if in.QualityProfileID != 0 {
		up.ProfileID = in.QualityProfileID
	}
	if in.SeriesType != "" {
		up.SeriesType = in.SeriesType
	}
	if in.SeasonFolder != nil {
		up.SeasonFolder = *in.SeasonFolder
	}
	if in.MonitorNewItems == "all" || in.MonitorNewItems == "none" {
		up.MonitorNew = in.MonitorNewItems
	}
	if in.RootFolderPath != "" {
		up.RootFolderID = h.rootByPath(ctx, in.RootFolderPath)
	}
	if _, err := h.Series.Update(ctx, id, up); err != nil {
		h.fail(w, r, err)
		return
	}
	seasons, _ := h.DB.Q.ListSeasons(ctx, id)
	cur := map[int64]bool{}
	for _, se := range seasons {
		cur[se.Number] = se.Monitored != 0
	}
	for _, se := range in.Seasons {
		if was, ok := cur[se.SeasonNumber]; !ok || was != se.Monitored {
			if err := h.Series.SetSeasonMonitored(ctx, id, se.SeasonNumber, se.Monitored); err != nil {
				h.fail(w, r, err)
				return
			}
		}
	}
	out, err := h.seriesByID(ctx, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, out)
}

func (h *Handler) deleteSeries(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	if r.URL.Query().Get("deleteFiles") == "true" {
		writeErr(w, http.StatusBadRequest, "StayArrwhile doesn't delete files through the Sonarr API; remove the series in StayArrwhile to recycle its files")
		return
	}
	// Item 156 M-3: in the series' turn, never while it is being moved.
	unlock, err := h.Series.Removing(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	defer unlock()
	if _, err := h.Series.Delete(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (h *Handler) lookup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	term := strings.TrimSpace(r.URL.Query().Get("term"))
	res, err := h.Series.Lookup(ctx, term)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	roots := h.roots(ctx)
	for i, l := range res {
		if l.SeriesID != 0 {
			if sr, err := h.Series.Get(ctx, l.SeriesID); err == nil {
				out = append(out, h.seriesJSON(sr, h.loadSeries(ctx, sr, roots)))
				continue
			}
		}
		m := map[string]any{
			"title": l.Title, "sortTitle": library.SortTitle(l.Title), "status": "continuing", "overview": l.Overview,
			"images": images(l.PosterPath, l.BackdropPath), "year": l.Year, "tmdbId": l.TMDbID, "tvdbId": 0, "seasons": []any{},
			"titleSlug": slug(l.Title), "monitored": false, "seasonFolder": true, "seriesType": "standard", "tags": []int64{},
			"ratings": map[string]any{"votes": 0, "value": l.Rating}, "genres": []string{}, "added": "0001-01-01T00:00:00Z",
			"statistics": map[string]any{"seasonCount": 0, "episodeFileCount": 0, "episodeCount": 0, "totalEpisodeCount": 0, "sizeOnDisk": 0, "percentOfEpisodes": 0},
		}
		if l.PosterPath != "" {
			m["remotePoster"] = "https://image.tmdb.org/t/p/original" + l.PosterPath
		}
		// Request apps add by TVDB id: the top results carry it.
		if i < 5 {
			if t, err := h.Series.TMDB.TV(ctx, l.TMDbID); err == nil {
				m["tvdbId"] = t.ExternalIDs.TVDbID
				m["imdbId"] = t.ExternalIDs.IMDbID
				m["network"] = t.Network()
				m["runtime"] = t.Runtime()
				m["genres"] = t.GenreNames()
				seasons := []map[string]any{}
				for _, s := range t.Seasons {
					seasons = append(seasons, map[string]any{"seasonNumber": s.SeasonNumber, "monitored": s.SeasonNumber > 0})
				}
				m["seasons"] = seasons
				m["status"] = library.SeriesStatus(t.Status)
			}
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

// --- episodes and files ---

func (h *Handler) episodeJSON(e dbgen.Episode) map[string]any {
	out := map[string]any{
		"id": e.ID, "seriesId": e.SeriesID, "tvdbId": 0, "episodeFileId": 0, "seasonNumber": e.SeasonNumber, "episodeNumber": e.EpisodeNumber,
		"title": e.Title, "overview": e.Overview, "hasFile": e.FileID != nil, "monitored": e.Monitored != 0, "runtime": e.Runtime,
		"unverifiedSceneNumbering": false, "images": []any{},
	}
	if e.FileID != nil {
		out["episodeFileId"] = *e.FileID
	}
	if e.AirDate != "" {
		out["airDate"] = e.AirDate
	}
	if e.AirDateUtc > 0 {
		out["airDateUtc"] = isoMs(e.AirDateUtc)
	}
	if e.AbsoluteNumber > 0 {
		out["absoluteEpisodeNumber"] = e.AbsoluteNumber
	}
	switch e.Finale {
	case "season", "series":
		out["finaleType"] = e.Finale
	case "mid_season":
		out["finaleType"] = "midseason"
	}
	return out
}

func (h *Handler) fileJSON(mf dbgen.MediaFile, sr dbgen.Series) map[string]any {
	var langs []string
	_ = json.Unmarshal([]byte(mf.LanguagesJson), &langs)
	ls := []map[string]any{}
	for _, l := range langs {
		ls = append(ls, map[string]any{"id": decision.LanguageID(l), "name": decision.LanguageTitle(l)})
	}
	if len(ls) == 0 {
		ls = append(ls, map[string]any{"id": 1, "name": "English"})
	}
	eps, _ := h.DB.Q.ListEpisodesByFile(context.Background(), &mf.ID)
	season := int64(0)
	if len(eps) > 0 {
		season = eps[0].SeasonNumber
	}
	return map[string]any{
		"id": mf.ID, "seriesId": sr.ID, "seasonNumber": season, "relativePath": strings.TrimPrefix(strings.TrimPrefix(mf.Path, sr.Path), "/"),
		"path": mf.Path, "size": mf.Size, "dateAdded": isoMs(mf.DateAdded), "sceneName": mf.SceneName, "releaseGroup": mf.ReleaseGroup,
		"languages": ls, "quality": qualityModel(mf.QualityID, quality.Revision{Version: int(mf.RevisionVersion), Real: int(mf.RevisionReal), IsRepack: mf.IsRepack != 0}),
		"customFormats": []any{}, "customFormatScore": mf.CfScore, "indexerFlags": 0, "releaseType": "singleEpisode",
		"mediaInfo": map[string]any{}, "qualityCutoffNotMet": false,
	}
}

func idList(v string) []int64 {
	var out []int64
	for _, s := range strings.Split(v, ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func (h *Handler) listEpisodes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	var eps []dbgen.Episode
	switch {
	case q.Get("seriesId") != "":
		id, _ := strconv.ParseInt(q.Get("seriesId"), 10, 64)
		eps, _ = h.DB.Q.ListEpisodes(ctx, id)
		if sn := q.Get("seasonNumber"); sn != "" {
			n, _ := strconv.ParseInt(sn, 10, 64)
			var keep []dbgen.Episode
			for _, e := range eps {
				if e.SeasonNumber == n {
					keep = append(keep, e)
				}
			}
			eps = keep
		}
	case q.Get("episodeIds") != "" || len(q["episodeIds"]) > 0:
		for _, v := range q["episodeIds"] {
			for _, id := range idList(v) {
				if e, err := h.DB.Q.GetEpisode(ctx, id); err == nil {
					eps = append(eps, e)
				}
			}
		}
	case q.Get("episodeFileId") != "":
		id, _ := strconv.ParseInt(q.Get("episodeFileId"), 10, 64)
		eps, _ = h.DB.Q.ListEpisodesByFile(ctx, &id)
	default:
		writeErr(w, http.StatusBadRequest, "seriesId or episodeIds must be provided")
		return
	}
	out := []map[string]any{}
	withFile := q.Get("includeEpisodeFile") == "true"
	for _, e := range eps {
		m := h.episodeJSON(e)
		if withFile && e.FileID != nil {
			if mf, err := h.DB.Q.GetMediaFile(ctx, *e.FileID); err == nil {
				if sr, err := h.Series.Get(ctx, e.SeriesID); err == nil {
					m["episodeFile"] = h.fileJSON(mf, sr)
				}
			}
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getEpisode(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	e, err := h.DB.Q.GetEpisode(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Episode not found")
		return
	}
	m := h.episodeJSON(e)
	if sr, err := h.seriesByID(r.Context(), e.SeriesID); err == nil {
		m["series"] = sr
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) updateEpisode(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	var in struct {
		Monitored bool `json:"monitored"`
	}
	if !decode(w, r, &in) {
		return
	}
	e, err := h.Series.SetEpisodeMonitored(r.Context(), id, in.Monitored)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, h.episodeJSON(e))
}

func (h *Handler) monitorEpisodes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		EpisodeIDs []int64 `json:"episodeIds"`
		Monitored  bool    `json:"monitored"`
	}
	if !decode(w, r, &in) {
		return
	}
	for _, id := range in.EpisodeIDs {
		if _, err := h.Series.SetEpisodeMonitored(r.Context(), id, in.Monitored); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]any{})
}

func (h *Handler) listEpisodeFiles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.URL.Query().Get("seriesId"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "seriesId must be provided")
		return
	}
	sr, err := h.Series.Get(ctx, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	files, _ := h.DB.Q.ListSeriesFiles(ctx, id)
	out := []map[string]any{}
	for _, f := range files {
		out = append(out, h.fileJSON(f, sr))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getEpisodeFile(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	mf, err := h.DB.Q.GetMediaFile(r.Context(), id)
	if err != nil || mf.Kind != "episode" {
		writeErr(w, http.StatusNotFound, "Episode file not found")
		return
	}
	sr, err := h.Series.Get(r.Context(), mf.ItemID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.fileJSON(mf, sr))
}

func (h *Handler) deleteEpisodeFile(w http.ResponseWriter, _ *http.Request) {
	writeErr(w, http.StatusMethodNotAllowed, "StayArrwhile doesn't delete files through the Sonarr API; use StayArrwhile itself")
}

// --- root folders ---

func (h *Handler) rootFolderJSON(rf dbgen.RootFolder) map[string]any {
	c := h.Folders.Peek(rf.Path)
	// The folders no title owns (v0.4.1, item 97: Found on disk).
	unmapped := []any{}
	if rows, err := h.DB.Q.ListFoundForRoot(context.Background(), rf.ID); err == nil {
		for _, f := range rows {
			unmapped = append(unmapped, map[string]any{"name": f.Name, "path": f.Path, "relativePath": f.Name})
		}
	}
	return map[string]any{"id": rf.ID, "path": rf.Path, "accessible": c.Writable, "freeSpace": c.FreeBytes, "unmappedFolders": unmapped}
}

func (h *Handler) listRootFolders(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Q.ListRootFolders(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, rf := range rows {
		if rf.Kind == "tv" {
			out = append(out, h.rootFolderJSON(rf))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) addRootFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if !decode(w, r, &in) {
		return
	}
	p := strings.TrimSpace(in.Path)
	if !path.IsAbs(strings.ReplaceAll(p, `\`, "/")) && (len(p) <= 2 || p[1] != ':') {
		validationErr(w, "path", "Use an absolute path")
		return
	}
	rf, err := h.DB.Q.CreateRootFolderFull(r.Context(), dbgen.CreateRootFolderFullParams{Path: p, Kind: "tv"})
	if err != nil {
		validationErr(w, "path", "That folder is already a root folder")
		return
	}
	writeJSON(w, http.StatusCreated, h.rootFolderJSON(rf))
}

func (h *Handler) deleteRootFolder(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	for _, sr := range mustSeries(h, r) {
		if sr.RootFolderID != nil && *sr.RootFolderID == id {
			writeErr(w, http.StatusBadRequest, "Series still use this root folder")
			return
		}
	}
	if err := h.DB.Q.DeleteRootFolder(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func mustSeries(h *Handler, r *http.Request) []dbgen.Series {
	all, _ := h.DB.Q.ListAllSeries(r.Context())
	return all
}
