package sonarrv3

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

func enqueueManual() jobs.EnqueueOptions { return jobs.EnqueueOptions{Trigger: jobs.TriggerManual} }

// parseWhen reads Sonarr's start/end: a date or an ISO date-time.
func (h *Handler) parseWhen(v string, def time.Time) time.Time {
	if v == "" {
		return def
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05.000Z", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t
		}
	}
	if t, err := time.ParseInLocation("2006-01-02", v, h.zone()); err == nil {
		return t
	}
	return def
}

// calendar lists episodes airing between start and end (Sonarr's default:
// today and tomorrow), with the series when asked.
func (h *Handler) calendar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	n := h.Clock.Now().In(h.zone())
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, h.zone())
	start := h.parseWhen(q.Get("start"), today)
	end := h.parseWhen(q.Get("end"), today.AddDate(0, 0, 2))
	if !strings.Contains(q.Get("end"), "T") && q.Get("end") != "" {
		end = end.AddDate(0, 0, 1) // a date covers its whole day
	}
	rows, err := h.DB.Q.ListEpisodesAiring(ctx, dbgen.ListEpisodesAiringParams{From: start.UnixMilli(), To: end.UnixMilli()})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	unmonitored := q.Get("unmonitored") == "true"
	withSeries := q.Get("includeSeries") == "true"
	withFile := q.Get("includeEpisodeFile") == "true"
	roots := h.roots(ctx)
	seriesCache := map[int64]map[string]any{}
	out := []map[string]any{}
	for _, row := range rows {
		e := row.Episode
		if !unmonitored && (e.Monitored == 0 || row.SeriesMonitored == 0) {
			continue
		}
		m := h.episodeJSON(e)
		if withSeries {
			sj, ok := seriesCache[e.SeriesID]
			if !ok {
				if sr, err := h.Series.Get(ctx, e.SeriesID); err == nil {
					sj = h.seriesJSON(sr, h.loadSeries(ctx, sr, roots))
					seriesCache[e.SeriesID] = sj
				}
			}
			m["series"] = sj
		}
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

func trackedState(status string) (state, dlStatus, trackedState string) {
	switch status {
	case "queued":
		return "queued", "ok", "downloading"
	case "downloading":
		return "downloading", "ok", "downloading"
	case "paused":
		return "paused", "ok", "downloading"
	case "completed":
		return "completed", "ok", "importPending"
	case "importing":
		return "completed", "ok", "importing"
	case "blocked":
		return "completed", "warning", "importBlocked"
	case "failed":
		return "failed", "error", "failedPending"
	}
	return "completed", "ok", "imported"
}

func timeleft(s int64) string {
	d := time.Duration(s) * time.Second
	return strconv.Itoa(int(d.Hours())/10) + strconv.Itoa(int(d.Hours())%10) + time.Unix(0, 0).UTC().Add(d%time.Hour).Format(":04:05")
}

// queueRecords builds one record per episode of each active series
// download, as Sonarr does.
func (h *Handler) queueRecords(ctx context.Context, r *http.Request, onlySeries int64, onlyEpisodes []int64) []map[string]any {
	items, err := h.Downloads.Queue(ctx)
	if err != nil {
		return []map[string]any{}
	}
	q := r.URL.Query()
	withSeries := q.Get("includeSeries") == "true"
	withEpisode := q.Get("includeEpisode") == "true"
	roots := h.roots(ctx)
	seriesCache := map[int64]map[string]any{}
	out := []map[string]any{}
	for _, it := range items {
		if it.ItemKind != "series" || (onlySeries != 0 && it.ItemID != onlySeries) {
			continue
		}
		d, err := h.DB.Q.GetDownload(ctx, it.ID)
		if err != nil {
			continue
		}
		var dec decision.Decision
		_ = json.Unmarshal([]byte(d.ReleaseJson), &dec)
		st, ts, tst := trackedState(it.Status)
		msgs := []map[string]any{}
		if it.Error != "" {
			msgs = append(msgs, map[string]any{"title": it.Title, "messages": []string{it.Error}})
		}
		for _, epID := range it.EpisodeIDs {
			if len(onlyEpisodes) > 0 && !containsID(onlyEpisodes, epID) {
				continue
			}
			ep, err := h.DB.Q.GetEpisode(ctx, epID)
			if err != nil {
				continue
			}
			rec := map[string]any{
				"id": it.ID*1000 + int64(len(out)%1000), "downloadQueueId": it.ID, "seriesId": it.ItemID, "episodeId": epID,
				"seasonNumber": ep.SeasonNumber, "title": it.Title, "status": st, "trackedDownloadStatus": ts, "trackedDownloadState": tst,
				"statusMessages": msgs, "size": float64(it.Size), "sizeleft": float64(it.SizeLeft), "protocol": it.Protocol,
				"downloadClient": it.Client, "indexer": it.Indexer, "downloadId": d.DownloadID, "outputPath": d.OutputPath,
				"quality": qualityModel(d.QualityID, dec.Revision), "language": map[string]any{"id": 1, "name": "English"},
				"languages": []map[string]any{{"id": 1, "name": "English"}}, "customFormats": []any{}, "customFormatScore": it.Score,
				"added": isoMs(it.GrabbedAt), "episodeHasFile": ep.FileID != nil,
			}
			if it.Error != "" {
				rec["errorMessage"] = it.Error
			}
			if it.EtaS > 0 {
				rec["timeleft"] = timeleft(it.EtaS)
				rec["estimatedCompletionTime"] = h.Clock.Now().Add(time.Duration(it.EtaS) * time.Second).UTC().Format(time.RFC3339)
			}
			if withEpisode {
				rec["episode"] = h.episodeJSON(ep)
			}
			if withSeries {
				sj, ok := seriesCache[it.ItemID]
				if !ok {
					if sr, err := h.Series.Get(ctx, it.ItemID); err == nil {
						sj = h.seriesJSON(sr, h.loadSeries(ctx, sr, roots))
						seriesCache[it.ItemID] = sj
					}
				}
				rec["series"] = sj
			}
			out = append(out, rec)
		}
	}
	return out
}

func containsID(ids []int64, id int64) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func (h *Handler) queue(w http.ResponseWriter, r *http.Request) {
	page, size := paging(r)
	if r.URL.Query().Get("pageSize") == "" {
		size = 10
	}
	writeJSON(w, http.StatusOK, pageOf(h.queueRecords(r.Context(), r, 0, nil), page, size, "timeleft", "ascending"))
}

func (h *Handler) queueDetails(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sid, _ := strconv.ParseInt(q.Get("seriesId"), 10, 64)
	var eps []int64
	for _, v := range q["episodeIds"] {
		eps = append(eps, idList(v)...)
	}
	writeJSON(w, http.StatusOK, h.queueRecords(r.Context(), r, sid, eps))
}

func (h *Handler) deleteQueue(w http.ResponseWriter, r *http.Request) {
	rec, _ := pathID(r)
	// The id is one of the queue's records (one per episode). Find the
	// download it came from in the queue as it is now; a bare download id
	// counts only for a download in the queue. Dividing by 1000 whenever no
	// download had the record's id removed another download, with its files,
	// once ids reached the thousands (field notes item 133, R9-4).
	id := int64(0)
	for _, x := range h.queueRecords(r.Context(), r, 0, nil) {
		if x["id"] == rec {
			id = x["downloadQueueId"].(int64)
			break
		}
	}
	if id == 0 {
		if items, err := h.Downloads.Queue(r.Context()); err == nil {
			for _, it := range items {
				if it.ItemKind == "series" && it.ID == rec {
					id = rec
				}
			}
		}
	}
	if id == 0 {
		writeErr(w, http.StatusNotFound, "That isn't in the queue any more")
		return
	}
	q := r.URL.Query()
	if err := h.Downloads.Remove(r.Context(), id, q.Get("removeFromClient") != "false", q.Get("blocklist") == "true", false); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

var eventTypes = map[string]string{
	"grabbed": "grabbed", "imported": "downloadFolderImported", "upgraded": "downloadFolderImported", "failed": "downloadFailed",
	"deleted": "episodeFileDeleted", "renamed": "episodeFileRenamed", "blocked": "downloadIgnored", "ignored": "downloadIgnored",
}

func (h *Handler) historyRecords(ctx context.Context, r *http.Request, rows []dbgen.History) []map[string]any {
	q := r.URL.Query()
	withSeries, withEpisode := q.Get("includeSeries") == "true", q.Get("includeEpisode") == "true"
	roots := h.roots(ctx)
	out := []map[string]any{}
	for _, hst := range rows {
		// Only what Sonarr has a word for (not a v0.4.1 bulk change).
		if _, ok := eventTypes[hst.Event]; hst.ItemKind != "episode" || !ok {
			continue
		}
		data := map[string]string{}
		raw := map[string]any{}
		_ = json.Unmarshal([]byte(hst.DataJson), &raw)
		for k, v := range raw {
			if b, err := json.Marshal(v); err == nil {
				data[k] = strings.Trim(string(b), `"`)
			}
		}
		dlID := ""
		if hst.DownloadID != nil {
			if d, err := h.DB.Q.GetDownload(ctx, *hst.DownloadID); err == nil {
				dlID = d.DownloadID
			}
		}
		rec := map[string]any{
			"id": hst.ID, "episodeId": hst.ItemID, "seriesId": hst.SeriesID, "sourceTitle": hst.SourceTitle,
			"quality": qualityModel(hst.QualityID, quality.Revision{Version: 1}), "customFormats": []any{}, "customFormatScore": 0,
			"qualityCutoffNotMet": false, "date": isoMs(hst.At), "downloadId": dlID, "eventType": eventTypes[hst.Event], "data": data,
			"languages": []map[string]any{{"id": 1, "name": "English"}},
		}
		if withEpisode {
			if e, err := h.DB.Q.GetEpisode(ctx, hst.ItemID); err == nil {
				rec["episode"] = h.episodeJSON(e)
			}
		}
		if withSeries {
			if sr, err := h.Series.Get(ctx, hst.SeriesID); err == nil {
				rec["series"] = h.seriesJSON(sr, h.loadSeries(ctx, sr, roots))
			}
		}
		out = append(out, rec)
	}
	return out
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page, size := paging(r)
	rows, err := h.DB.Q.ListHistory(ctx, dbgen.ListHistoryParams{ItemKind: "episode", Lim: int64(size), Off: int64((page - 1) * size)})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	total, _ := h.DB.Q.CountHistory(ctx, dbgen.CountHistoryParams{ItemKind: "episode"})
	writeJSON(w, http.StatusOK, map[string]any{"page": page, "pageSize": size, "sortKey": "date", "sortDirection": "descending",
		"totalRecords": total, "records": h.historyRecords(ctx, r, rows)})
}

func (h *Handler) historySeries(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.URL.Query().Get("seriesId"), 10, 64)
	rows, err := h.DB.Q.ListSeriesHistory(ctx, dbgen.ListSeriesHistoryParams{SeriesID: id, Lim: 500})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.historyRecords(ctx, r, rows))
}

func (h *Handler) wantedMissing(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	page, size := paging(r)
	now := h.Clock.Now().UnixMilli()
	total, _ := h.DB.Q.CountWantedEpisodes(ctx, now)
	rows, err := h.DB.Q.ListWantedEpisodesPage(ctx, dbgen.ListWantedEpisodesPageParams{Now: now, Lim: int64(size), Off: int64((page - 1) * size)})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	withSeries := r.URL.Query().Get("includeSeries") == "true"
	roots := h.roots(ctx)
	recs := []map[string]any{}
	for _, row := range rows {
		m := h.episodeJSON(row.Episode)
		if withSeries {
			if sr, err := h.Series.Get(ctx, row.Episode.SeriesID); err == nil {
				m["series"] = h.seriesJSON(sr, h.loadSeries(ctx, sr, roots))
			}
		}
		recs = append(recs, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"page": page, "pageSize": size, "sortKey": "airDateUtc", "sortDirection": "descending",
		"totalRecords": total, "records": recs})
}

// --- commands ---

func commandJSON(v jobs.View, name string, body map[string]any) map[string]any {
	status := v.Status
	if status == "done" {
		status = "completed"
	}
	if body == nil {
		body = map[string]any{}
	}
	body["name"] = name
	return map[string]any{
		"id": v.ID, "name": name, "commandName": name, "message": v.Message, "status": status, "result": "unknown",
		"queued": isoMs(v.CreatedAt), "started": isoMs(v.StartedAt), "ended": isoMs(v.FinishedAt), "trigger": "manual",
		"priority": "normal", "stateChangeTime": isoMs(max(v.CreatedAt, v.StartedAt, v.FinishedAt)), "sendUpdatesToClient": true,
		"updateScheduledTask": true, "body": body,
	}
}

func (h *Handler) command(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name         string  `json:"name"`
		SeriesID     int64   `json:"seriesId"`
		SeriesIDs    []int64 `json:"seriesIds"`
		SeasonNumber *int64  `json:"seasonNumber"`
		EpisodeIDs   []int64 `json:"episodeIds"`
	}
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	if in.SeriesID != 0 {
		in.SeriesIDs = append(in.SeriesIDs, in.SeriesID)
	}
	var first *jobs.View
	enqueue := func(kind string, args any) {
		v, _, err := h.Jobs.Enqueue(ctx, kind, args, enqueueManual())
		if err == nil && first == nil {
			first = &v
		}
	}
	body := map[string]any{}
	switch strings.ToLower(in.Name) {
	case "seriessearch":
		for _, id := range in.SeriesIDs {
			enqueue("series_search", map[string]any{"seriesId": id})
		}
		body["seriesId"] = in.SeriesID
	case "seasonsearch":
		if in.SeasonNumber == nil || len(in.SeriesIDs) == 0 {
			validationErr(w, "seasonNumber", "Give the series and the season")
			return
		}
		enqueue("season_search", map[string]any{"seriesId": in.SeriesIDs[0], "season": *in.SeasonNumber})
		body["seriesId"], body["seasonNumber"] = in.SeriesIDs[0], *in.SeasonNumber
	case "episodesearch":
		if len(in.EpisodeIDs) == 0 {
			validationErr(w, "episodeIds", "Give at least one episode id")
			return
		}
		enqueue("episode_search", map[string]any{"episodeIds": in.EpisodeIDs})
		body["episodeIds"] = in.EpisodeIDs
	case "refreshseries":
		if len(in.SeriesIDs) == 0 {
			enqueue("refresh_metadata", nil)
		}
		for _, id := range in.SeriesIDs {
			enqueue("refresh_series", map[string]any{"seriesId": id})
		}
	case "rsssync":
		enqueue("rss_sync", nil)
	case "missingepisodesearch":
		enqueue("missing_search", nil)
	case "cutoffunmetepisodesearch":
		enqueue("upgrade_search", nil)
	case "rescanseries", "downloadedepisodesscan":
		enqueue("disk_scan", nil)
	case "refreshmonitoreddownloads":
		writeJSON(w, http.StatusCreated, map[string]any{"id": 0, "name": in.Name, "commandName": in.Name, "status": "completed"})
		return
	default:
		validationErr(w, "name", "StayArrwhile doesn't run the "+in.Name+" command")
		return
	}
	if first == nil {
		writeErr(w, http.StatusInternalServerError, "The command couldn't be queued")
		return
	}
	writeJSON(w, http.StatusCreated, commandJSON(*first, in.Name, body))
}

func (h *Handler) getCommand(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	v, err := h.Jobs.Get(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Command not found")
		return
	}
	writeJSON(w, http.StatusOK, commandJSON(v, v.Label, nil))
}

func (h *Handler) listCommands(w http.ResponseWriter, r *http.Request) {
	vs, err := h.Jobs.Active(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, v := range vs {
		out = append(out, commandJSON(v, v.Label, nil))
	}
	writeJSON(w, http.StatusOK, out)
}

// --- releases (manual search) ---

func (h *Handler) releases(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	var seriesID, episodeID int64
	season := 0
	if v := q.Get("episodeId"); v != "" {
		episodeID, _ = strconv.ParseInt(v, 10, 64)
		e, err := h.DB.Q.GetEpisode(ctx, episodeID)
		if err != nil {
			writeErr(w, http.StatusNotFound, "Episode not found")
			return
		}
		seriesID = e.SeriesID
	} else {
		seriesID, _ = strconv.ParseInt(q.Get("seriesId"), 10, 64)
		season, _ = strconv.Atoi(q.Get("seasonNumber"))
		if seriesID == 0 || q.Get("seasonNumber") == "" {
			writeErr(w, http.StatusBadRequest, "episodeId, or seriesId and seasonNumber, must be provided")
			return
		}
	}
	res, err := h.Acquire.ManualSeries(ctx, seriesID, season, episodeID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	h.mu.Lock()
	for _, d := range res.Decisions {
		h.released[d.Candidate.GUID] = seriesID
	}
	h.mu.Unlock()
	now := h.Clock.Now()
	for _, d := range res.Decisions {
		c := d.Candidate
		rej := []string{}
		for _, x := range d.Rejections {
			rej = append(rej, x.Message)
		}
		age := c.Age(now)
		out = append(out, map[string]any{
			"guid": c.GUID, "title": c.Title, "indexer": c.Indexer, "indexerId": c.IndexerID, "protocol": c.Protocol, "size": c.Size,
			"seeders": c.Seeders, "leechers": c.Leechers, "age": int(age.Hours() / 24), "ageHours": age.Hours(), "ageMinutes": age.Minutes(),
			"publishDate": c.PublishDate.UTC().Format(time.RFC3339), "quality": qualityModel(int64(d.Quality.ID), d.Revision),
			"customFormatScore": d.Score, "customFormats": []any{}, "approved": d.Accepted(), "temporarilyRejected": d.TemporarilyRejected(),
			"rejected": !d.Accepted(), "rejections": rej, "downloadAllowed": len(d.EpisodeIDs) > 0, "seriesTitle": d.Parsed.Title,
			"seasonNumber": d.Parsed.Season, "episodeNumbers": nonNilInts(d.Parsed.Episodes), "fullSeason": d.Parsed.IsSeasonPack,
			"releaseGroup": d.Parsed.ReleaseGroup, "infoUrl": c.InfoURL, "mappedEpisodeInfo": []any{}, "languages": []map[string]any{{"id": 1, "name": "English"}},
			"releaseWeight": 0, "mappedSeriesId": seriesID,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func nonNilInts(s []int) []int {
	if s == nil {
		return []int{}
	}
	return s
}

func (h *Handler) grabRelease(w http.ResponseWriter, r *http.Request) {
	var in struct {
		GUID      string `json:"guid"`
		IndexerID int    `json:"indexerId"`
	}
	if !decode(w, r, &in) {
		return
	}
	h.mu.Lock()
	sid := h.released[in.GUID]
	h.mu.Unlock()
	if sid == 0 {
		writeErr(w, http.StatusNotFound, "That release isn't in a recent search; search again")
		return
	}
	if _, err := h.Acquire.GrabSeriesManual(r.Context(), sid, in.GUID, in.IndexerID); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"guid": in.GUID, "approved": true})
}

// --- naming and series sizes ---

var multiStyleIDs = map[string]int{"extend": 0, "duplicate": 1, "repeat": 2, "scene": 3, "range": 4, "prefixedRange": 5}

func split(p string) (folder, season, file string) {
	segs := strings.Split(p, "/")
	switch len(segs) {
	case 1:
		return "", "", segs[0]
	case 2:
		return segs[0], "", segs[1]
	}
	return segs[0], strings.Join(segs[1:len(segs)-1], "/"), segs[len(segs)-1]
}

func (h *Handler) namingJSON(m settings.MediaManagement) map[string]any {
	folder, season, std := split(m.SeriesPattern)
	_, _, daily := split(m.DailyPattern)
	_, _, anime := split(m.AnimePattern)
	return map[string]any{
		"id": 1, "renameEpisodes": m.RenameEpisodes, "replaceIllegalCharacters": true, "colonReplacementFormat": 4,
		"multiEpisodeStyle": multiStyleIDs[m.MultiEpisodeStyle], "standardEpisodeFormat": std, "dailyEpisodeFormat": daily,
		"animeEpisodeFormat": anime, "seriesFolderFormat": folder, "seasonFolderFormat": season, "specialsFolderFormat": "Specials",
	}
}

func (h *Handler) getNaming(w http.ResponseWriter, r *http.Request) {
	m, err := h.Settings.MediaManagement(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.namingJSON(m))
}

func (h *Handler) putNaming(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RenameEpisodes        *bool  `json:"renameEpisodes"`
		MultiEpisodeStyle     *int   `json:"multiEpisodeStyle"`
		StandardEpisodeFormat string `json:"standardEpisodeFormat"`
		DailyEpisodeFormat    string `json:"dailyEpisodeFormat"`
		AnimeEpisodeFormat    string `json:"animeEpisodeFormat"`
		SeriesFolderFormat    string `json:"seriesFolderFormat"`
		SeasonFolderFormat    string `json:"seasonFolderFormat"`
	}
	if !decode(w, r, &in) {
		return
	}
	m, err := h.Settings.MediaManagement(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	folder, season, std := split(m.SeriesPattern)
	if in.SeriesFolderFormat != "" {
		folder = in.SeriesFolderFormat
	}
	if in.SeasonFolderFormat != "" {
		season = in.SeasonFolderFormat
	}
	join := func(file string) string {
		parts := []string{}
		for _, p := range []string{folder, season, file} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		return strings.Join(parts, "/")
	}
	if in.StandardEpisodeFormat != "" {
		std = in.StandardEpisodeFormat
	}
	m.SeriesPattern = join(std)
	if in.DailyEpisodeFormat != "" {
		m.DailyPattern = join(in.DailyEpisodeFormat)
	}
	if in.AnimeEpisodeFormat != "" {
		m.AnimePattern = join(in.AnimeEpisodeFormat)
	}
	if in.RenameEpisodes != nil {
		m.RenameEpisodes = *in.RenameEpisodes
	}
	if in.MultiEpisodeStyle != nil {
		for name, id := range multiStyleIDs {
			if id == *in.MultiEpisodeStyle {
				m.MultiEpisodeStyle = name
			}
		}
	}
	if err := m.Validate(); err != nil {
		validationErr(w, "standardEpisodeFormat", err.Error())
		return
	}
	if err := h.Settings.SaveMediaManagement(r.Context(), nil, m); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, h.namingJSON(m))
}

func definitionJSON(d decision.QualityDefinition) map[string]any {
	q, _ := quality.ByID(d.QualityID)
	out := map[string]any{"id": SonarrID(d.QualityID), "quality": qualityJSON(q), "title": d.Title, "weight": SonarrID(d.QualityID),
		"minSize": d.MinSize, "preferredSize": d.PreferredSize}
	if d.MaxSize > 0 {
		out["maxSize"] = d.MaxSize
	} else {
		out["maxSize"] = nil
	}
	return out
}

func (h *Handler) listDefinitions(w http.ResponseWriter, r *http.Request) {
	defs, err := h.Profiles.TVDefinitionList(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, d := range defs {
		out = append(out, definitionJSON(d))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i]["id"].(int) < out[j]["id"].(int) })
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getDefinition(w http.ResponseWriter, r *http.Request) {
	id, idOK := pathInt(r)
	defs, err := h.Profiles.TVDefinitions(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	d, ok := defs[FromSonarrID(id)]
	if !idOK || !ok {
		writeErr(w, http.StatusNotFound, "Quality definition not found")
		return
	}
	writeJSON(w, http.StatusOK, definitionJSON(d))
}

type defIn struct {
	ID            int      `json:"id"`
	Title         string   `json:"title"`
	MinSize       float64  `json:"minSize"`
	MaxSize       *float64 `json:"maxSize"`
	PreferredSize *float64 `json:"preferredSize"`
	Quality       struct {
		ID int `json:"id"`
	} `json:"quality"`
}

func (h *Handler) saveDef(ctx context.Context, in defIn) error {
	id := in.ID
	if in.Quality.ID != 0 {
		id = in.Quality.ID
	}
	d := decision.QualityDefinition{QualityID: FromSonarrID(id), Title: in.Title, MinSize: in.MinSize}
	if in.MaxSize != nil {
		d.MaxSize = *in.MaxSize
	}
	if in.PreferredSize != nil {
		d.PreferredSize = *in.PreferredSize
	}
	return h.Profiles.SaveTVDefinition(ctx, d)
}

func (h *Handler) updateDefinition(w http.ResponseWriter, r *http.Request) {
	if _, ok := pathInt(r); !ok {
		writeErr(w, http.StatusBadRequest, badPathID)
		return
	}
	var in defIn
	if !decode(w, r, &in) {
		return
	}
	if err := h.saveDef(r.Context(), in); err != nil {
		h.fail(w, r, err)
		return
	}
	h.getDefinition(w, r)
}

func (h *Handler) updateDefinitions(w http.ResponseWriter, r *http.Request) {
	var in []defIn
	if !decode(w, r, &in) {
		return
	}
	for _, d := range in {
		if err := h.saveDef(r.Context(), d); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	h.listDefinitions(w, r)
}

// languageProfiles answers Sonarr v3 clients that still ask for language
// profiles (v4 dropped them): one "English" profile.
func (h *Handler) languageProfiles(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []map[string]any{{"id": 1, "name": "English", "upgradeAllowed": false,
		"cutoff": map[string]any{"id": 1, "name": "English"}, "languages": []map[string]any{{"language": map[string]any{"id": 1, "name": "English"}, "allowed": true}}}})
}
