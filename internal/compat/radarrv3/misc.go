package radarrv3

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// --- root folders and tags ---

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
		if rf.Kind == "film" {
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
	p := strings.TrimRight(strings.TrimSpace(in.Path), "/")
	if c := h.Folders.Verify(p); c.Problem != "" {
		validationErr(w, "path", c.Problem)
		return
	}
	rf, err := h.DB.Q.CreateRootFolderFull(r.Context(), dbgen.CreateRootFolderFullParams{Path: p, Kind: "film", Now: h.Clock.Now().UnixMilli()})
	if err != nil {
		validationErr(w, "path", "That folder is already a root folder")
		return
	}
	writeJSON(w, http.StatusCreated, h.rootFolderJSON(rf))
}

func (h *Handler) deleteRootFolder(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	if n, _ := h.DB.Q.CountFilmsInRoot(r.Context(), &id); n > 0 {
		validationErr(w, "path", "Films still live in this root folder")
		return
	}
	if err := h.DB.Q.DeleteRootFolder(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (h *Handler) listTags(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Q.ListTags(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, t := range rows {
		out = append(out, map[string]any{"id": t.ID, "label": t.Label})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) getTag(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	t, err := h.DB.Q.GetTag(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Tag not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": t.ID, "label": t.Label})
}

func (h *Handler) addTag(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Label string `json:"label"`
	}
	if !decode(w, r, &in) {
		return
	}
	label := strings.ToLower(strings.TrimSpace(in.Label))
	if label == "" {
		validationErr(w, "label", "A tag needs a label")
		return
	}
	rows, _ := h.DB.Q.ListTags(r.Context())
	for _, t := range rows {
		if t.Label == label {
			writeJSON(w, http.StatusCreated, map[string]any{"id": t.ID, "label": t.Label})
			return
		}
	}
	t, err := h.DB.Q.CreateTag(r.Context(), label)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": t.ID, "label": t.Label})
}

func (h *Handler) updateTag(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	var in struct {
		Label string `json:"label"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := h.DB.Q.UpdateTag(r.Context(), dbgen.UpdateTagParams{ID: id, Label: strings.ToLower(strings.TrimSpace(in.Label))}); err != nil {
		h.fail(w, r, err)
		return
	}
	h.getTag(w, r)
}

func (h *Handler) deleteTag(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	if err := h.DB.Q.DeleteTag(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// --- queue and history ---

func paging(r *http.Request) (page, size int) {
	page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	size, _ = strconv.Atoi(r.URL.Query().Get("pageSize"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 1000 {
		size = 20
	}
	return page, size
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

func (h *Handler) queue(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	items, err := h.Downloads.Queue(ctx)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	page, size := paging(r)
	recs := []map[string]any{}
	for _, q := range items {
		if q.ItemKind != "film" {
			continue
		}
		st, ts, tst := trackedState(q.Status)
		d, _ := h.DB.Q.GetDownload(ctx, q.ID)
		msgs := []map[string]any{}
		if q.Error != "" {
			msgs = append(msgs, map[string]any{"title": q.Title, "messages": []string{q.Error}})
		}
		rec := map[string]any{
			"id": q.ID, "movieId": q.ItemID, "title": q.Title, "status": st, "trackedDownloadStatus": ts,
			"trackedDownloadState": tst, "statusMessages": msgs, "size": q.Size, "sizeleft": q.SizeLeft,
			"protocol": q.Protocol, "downloadClient": q.Client, "indexer": q.Indexer, "downloadId": d.DownloadID,
			"quality": qualityModel(d.QualityID, quality.Revision{Version: 1}), "customFormats": []any{},
			"customFormatScore": q.Score, "outputPath": d.OutputPath, "added": isoMs(q.GrabbedAt), "languages": []any{},
		}
		if q.EtaS > 0 {
			rec["timeleft"] = time.Duration(q.EtaS * int64(time.Second)).String()
			rec["estimatedCompletionTime"] = h.Clock.Now().Add(time.Duration(q.EtaS) * time.Second).UTC().Format(time.RFC3339)
		}
		recs = append(recs, rec)
	}
	total := len(recs)
	start := min((page-1)*size, total)
	end := min(start+size, total)
	writeJSON(w, http.StatusOK, map[string]any{"page": page, "pageSize": size, "sortKey": "timeleft", "sortDirection": "ascending",
		"totalRecords": total, "records": recs[start:end]})
}

func (h *Handler) deleteQueue(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	// Only a film download in the queue: any other id removed whatever
	// download had it, with its files (field notes item 133, R9-4).
	inQueue := false
	if items, err := h.Downloads.Queue(r.Context()); err == nil {
		for _, it := range items {
			inQueue = inQueue || (it.ItemKind == "film" && it.ID == id)
		}
	}
	if !inQueue {
		writeErr(w, http.StatusNotFound, "That isn't in the queue any more")
		return
	}
	q := r.URL.Query()
	remove := q.Get("removeFromClient") != "false"
	block := q.Get("blocklist") == "true"
	if err := h.Downloads.Remove(r.Context(), id, remove, block, false); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

var eventTypes = map[string]string{
	"grabbed": "grabbed", "imported": "downloadFolderImported", "upgraded": "downloadFolderImported", "failed": "downloadFailed",
	"deleted": "movieFileDeleted", "renamed": "movieFileRenamed", "blocked": "downloadIgnored", "ignored": "downloadIgnored",
}

func historyRecord(hst dbgen.History, downloadID string) map[string]any {
	data := map[string]any{}
	_ = json.Unmarshal([]byte(hst.DataJson), &data)
	str := map[string]string{}
	for k, v := range data {
		if b, err := json.Marshal(v); err == nil {
			str[k] = strings.Trim(string(b), `"`)
		}
	}
	return map[string]any{
		"id": hst.ID, "movieId": hst.ItemID, "sourceTitle": hst.SourceTitle, "quality": qualityModel(hst.QualityID, quality.Revision{Version: 1}),
		"customFormats": []any{}, "customFormatScore": 0, "qualityCutoffNotMet": false, "date": isoMs(hst.At),
		"downloadId": downloadID, "eventType": eventTypes[hst.Event], "data": str, "languages": []any{},
	}
}

func (h *Handler) historyRecords(r *http.Request, rows []dbgen.History) []map[string]any {
	out := []map[string]any{}
	for _, hst := range rows {
		// Only what Radarr has a word for: a bulk change (v0.4.1) or a
		// subtitle line isn't one of Radarr's events.
		if _, ok := eventTypes[hst.Event]; hst.ItemKind != "film" || !ok {
			continue
		}
		did := ""
		if hst.DownloadID != nil {
			if d, err := h.DB.Q.GetDownload(r.Context(), *hst.DownloadID); err == nil {
				did = d.DownloadID
			}
		}
		out = append(out, historyRecord(hst, did))
	}
	return out
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	page, size := paging(r)
	q := r.URL.Query()
	p := dbgen.ListHistoryParams{ItemKind: "film", Lim: int64(size), Off: int64((page - 1) * size)}
	if id, err := strconv.ParseInt(q.Get("movieId"), 10, 64); err == nil {
		p.ItemID = id
	}
	rows, err := h.DB.Q.ListHistory(r.Context(), p)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	total, _ := h.DB.Q.CountHistory(r.Context(), dbgen.CountHistoryParams{ItemKind: "film", ItemID: p.ItemID})
	writeJSON(w, http.StatusOK, map[string]any{"page": page, "pageSize": size, "sortKey": "date", "sortDirection": "descending",
		"totalRecords": total, "records": h.historyRecords(r, rows)})
}

func (h *Handler) historyMovie(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("movieId"), 10, 64)
	rows, err := h.DB.Q.ListHistory(r.Context(), dbgen.ListHistoryParams{ItemKind: "film", ItemID: id, Lim: 500})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.historyRecords(r, rows))
}

// --- commands ---

var commandKinds = map[string]string{
	"moviessearch": "film_search", "moviesearch": "film_search", "refreshmovie": "refresh_film",
	"rsssync": "rss_sync", "missingmoviessearch": "missing_search", "cutoffunmetmoviessearch": "upgrade_search",
	"downloadedmoviesscan": "disk_scan", "rescanmovie": "disk_scan", "refreshmonitoreddownloads": "",
}

func commandJSON(v jobs.View, name string) map[string]any {
	status := v.Status
	if status == "done" {
		status = "completed"
	}
	return map[string]any{
		"id": v.ID, "name": name, "commandName": name, "message": v.Message, "status": status, "result": "unknown",
		"queued": isoMs(v.CreatedAt), "started": isoMs(v.StartedAt), "ended": isoMs(v.FinishedAt),
		"trigger": "manual", "priority": "normal", "stateChangeTime": isoMs(max(v.CreatedAt, v.StartedAt, v.FinishedAt)), "sendUpdatesToClient": true,
		"updateScheduledTask": true, "body": map[string]any{"name": name},
	}
}

func (h *Handler) command(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string  `json:"name"`
		MovieIDs []int64 `json:"movieIds"`
		MovieID  int64   `json:"movieId"`
	}
	if !decode(w, r, &in) {
		return
	}
	kind, ok := commandKinds[strings.ToLower(in.Name)]
	if !ok {
		validationErr(w, "name", "StayArrwhile doesn't run the "+in.Name+" command")
		return
	}
	ctx := r.Context()
	if in.MovieID != 0 {
		in.MovieIDs = append(in.MovieIDs, in.MovieID)
	}
	var first *jobs.View
	enqueue := func(args any) {
		v, _, err := h.Jobs.Enqueue(ctx, kind, args, jobs.EnqueueOptions{Trigger: jobs.TriggerManual})
		if err == nil && first == nil {
			first = &v
		}
	}
	switch kind {
	case "":
		// Polling the clients happens all the time; nothing to queue.
		writeJSON(w, http.StatusCreated, map[string]any{"id": 0, "name": in.Name, "commandName": in.Name, "status": "completed"})
		return
	case "film_search", "refresh_film":
		if len(in.MovieIDs) == 0 {
			validationErr(w, "movieIds", "Give at least one movie id")
			return
		}
		for _, id := range in.MovieIDs {
			enqueue(map[string]any{"filmId": id})
		}
	default:
		enqueue(nil)
	}
	if first == nil {
		writeErr(w, http.StatusInternalServerError, "The command couldn't be queued")
		return
	}
	writeJSON(w, http.StatusCreated, commandJSON(*first, in.Name))
}

func (h *Handler) getCommand(w http.ResponseWriter, r *http.Request) {
	id, _ := pathID(r)
	v, err := h.Jobs.Get(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Command not found")
		return
	}
	writeJSON(w, http.StatusOK, commandJSON(v, v.Label))
}

func (h *Handler) listCommands(w http.ResponseWriter, r *http.Request) {
	vs, err := h.Jobs.Active(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, v := range vs {
		out = append(out, commandJSON(v, v.Label))
	}
	writeJSON(w, http.StatusOK, out)
}

// --- naming and media management ---

func colonToRadarr(c string) string {
	switch c {
	case "dash":
		return "dash"
	case "delete":
		return "delete"
	}
	return "spaceDash"
}

func (h *Handler) namingJSON(m settings.MediaManagement) map[string]any {
	folder, file := "{Movie Title} ({Release Year})", m.FilmPattern
	if i := strings.LastIndex(m.FilmPattern, "/"); i >= 0 {
		folder, file = m.FilmPattern[:i], m.FilmPattern[i+1:]
	}
	return map[string]any{"id": 1, "renameMovies": m.RenameFilms, "replaceIllegalCharacters": true,
		"colonReplacementFormat": colonToRadarr(m.ColonReplacement), "standardMovieFormat": file, "movieFolderFormat": folder}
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
		RenameMovies           *bool  `json:"renameMovies"`
		ColonReplacementFormat string `json:"colonReplacementFormat"`
		StandardMovieFormat    string `json:"standardMovieFormat"`
		MovieFolderFormat      string `json:"movieFolderFormat"`
	}
	if !decode(w, r, &in) {
		return
	}
	m, err := h.Settings.MediaManagement(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if in.RenameMovies != nil {
		m.RenameFilms = *in.RenameMovies
	}
	switch in.ColonReplacementFormat {
	case "dash", "delete":
		m.ColonReplacement = in.ColonReplacementFormat
	case "spaceDash", "spaceDashSpace", "smart":
		m.ColonReplacement = "spaceDash"
	}
	if in.StandardMovieFormat != "" || in.MovieFolderFormat != "" {
		cur := h.namingJSON(m)
		folder, file := cur["movieFolderFormat"].(string), cur["standardMovieFormat"].(string)
		if in.MovieFolderFormat != "" {
			folder = in.MovieFolderFormat
		}
		if in.StandardMovieFormat != "" {
			file = in.StandardMovieFormat
		}
		m.FilmPattern = folder + "/" + file
	}
	if err := h.Settings.SaveMediaManagement(r.Context(), nil, m); err != nil {
		validationErr(w, "standardMovieFormat", err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, h.namingJSON(m))
}

func (h *Handler) mediaJSON(m settings.MediaManagement) map[string]any {
	return map[string]any{"id": 1, "downloadPropersAndRepacks": m.PropersAndRepacks, "copyUsingHardlinks": m.Hardlinks,
		"recycleBin": m.RecycleBin, "recycleBinCleanupDays": m.RecycleDays, "importExtraFiles": m.ImportExtras,
		"extraFileExtensions": m.ExtraExtensions, "setPermissionsLinux": m.SetPermissions, "chmodFolder": m.FolderMode,
		"chownGroup": m.Group, "minimumFreeSpaceWhenImporting": m.FreeSpaceFloorGB * 1024, "autoUnmonitorPreviouslyDownloadedMovies": false,
		"createEmptyMovieFolders": false, "deleteEmptyFolders": false, "fileDate": "none", "skipFreeSpaceCheckWhenImporting": false,
		"enableMediaInfo": false, "rescanAfterRefresh": "always", "autoRenameFolders": false, "pathsDefaultStatic": false}
}

func (h *Handler) getMediaManagement(w http.ResponseWriter, r *http.Request) {
	m, err := h.Settings.MediaManagement(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.mediaJSON(m))
}

func (h *Handler) putMediaManagement(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	if !decode(w, r, &in) {
		return
	}
	m, err := h.Settings.MediaManagement(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if v, ok := in["downloadPropersAndRepacks"].(string); ok {
		m.PropersAndRepacks = v
	}
	if v, ok := in["copyUsingHardlinks"].(bool); ok {
		m.Hardlinks = v
	}
	if v, ok := in["importExtraFiles"].(bool); ok {
		m.ImportExtras = v
	}
	if v, ok := in["extraFileExtensions"].(string); ok {
		m.ExtraExtensions = v
	}
	if err := h.Settings.SaveMediaManagement(r.Context(), nil, m); err != nil {
		validationErr(w, "downloadPropersAndRepacks", err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, h.mediaJSON(m))
}
