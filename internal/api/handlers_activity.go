package api

import (
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// GetQueue implements GET /queue.
func (s *Server) GetQueue(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ctx := r.Context()
	active, err := s.Downloads.Queue(ctx)
	if err != nil {
		s.fail(w, r, "read the queue", err)
		return
	}
	recent, err := s.Downloads.Recent(ctx, 20)
	if err != nil {
		s.fail(w, r, "read recent downloads", err)
		return
	}
	titles := map[int64]string{}
	seriesTitles := map[int64]string{}
	title := func(kind string, id int64) string {
		switch kind {
		case "film":
			if t, ok := titles[id]; ok {
				return t
			}
			if f, err := s.DB.Q.GetFilm(ctx, id); err == nil {
				titles[id] = f.Title
			}
			return titles[id]
		case "series":
			if t, ok := seriesTitles[id]; ok {
				return t
			}
			if sr, err := s.DB.Q.GetSeries(ctx, id); err == nil {
				seriesTitles[id] = sr.Title
			}
			return seriesTitles[id]
		case "episode":
			return s.episodeTitle(ctx, id)
		case "album":
			t, _ := s.albumTitles(ctx, id)
			return t
		}
		return ""
	}
	out := apigen.Queue{Items: []apigen.QueueItem{}, Recent: []apigen.QueueItem{}, Pending: []apigen.PendingRelease{}, SpeedBps: s.Downloads.Speed()}
	// Where each title's page is and its poster (v0.3.3: the FlightCard).
	pages := map[string]flightTitle{}
	page := func(it *apigen.QueueItem) {
		k := it.ItemKind + ":" + strconv.FormatInt(it.ItemId, 10)
		t, ok := pages[k]
		if !ok {
			switch it.ItemKind {
			case "film":
				if f, err := s.DB.Q.GetFilm(ctx, it.ItemId); err == nil {
					t = flightTitle{f.Title, f.PosterPath, libraryTitleHref("film", f.ID, f.TmdbID), f.TmdbID}
				}
			case "series":
				if sr, err := s.DB.Q.GetSeries(ctx, it.ItemId); err == nil {
					t = flightTitle{sr.Title, sr.PosterPath, libraryTitleHref("series", sr.ID, sr.TmdbID), sr.TmdbID}
				}
			case "album":
				if al, err := s.DB.Q.GetAlbum(ctx, it.ItemId); err == nil {
					t.href = "/music/" + strconv.FormatInt(al.ArtistID, 10) + "?album=" + strconv.FormatInt(al.ID, 10)
				}
			}
			pages[k] = t
		}
		if t.href != "" {
			h := t.href
			it.Href = &h
		}
		if t.poster != "" {
			p := t.poster
			it.PosterPath = &p
		}
		if t.tmdbID > 0 {
			id := t.tmdbID
			it.TmdbId = &id
		}
	}
	for _, q := range active {
		it := toQueueItem(q, "")
		t := title(q.ItemKind, q.ItemID)
		it.ItemTitle = &t
		s.albumLabel(ctx, &it)
		page(&it)
		out.Items = append(out.Items, it)
	}
	for _, q := range recent {
		it := toQueueItem(q, "")
		t := title(q.ItemKind, q.ItemID)
		it.ItemTitle = &t
		s.albumLabel(ctx, &it)
		page(&it)
		out.Recent = append(out.Recent, it)
	}
	pend, err := s.DB.Q.ListPending(ctx)
	if err == nil {
		for _, p := range pend {
			out.Pending = append(out.Pending, apigen.PendingRelease{
				ItemKind: p.ItemKind, ItemId: p.ItemID, ItemTitle: title(p.ItemKind, p.ItemID), Title: p.Title,
				PendingUntil: p.PendingUntil, AddedAt: p.AddedAt,
			})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func boolOr(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// RemoveQueueItem implements DELETE /queue/{id}.
func (s *Server) RemoveQueueItem(w http.ResponseWriter, r *http.Request, id int64, params apigen.RemoveQueueItemParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Downloads.Remove(r.Context(), id, boolOr(params.RemoveFromClient, true), boolOr(params.Blocklist, false), boolOr(params.Search, false)); err != nil {
		s.fail(w, r, "remove the download", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ResolveQueueItem implements POST /queue/{id}/resolve.
func (s *Server) ResolveQueueItem(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.ResolveQueueItemJSONBody
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	d, err := s.DB.Q.GetDownload(ctx, id)
	if err != nil {
		s.fail(w, r, "read the download", err)
		return
	}
	switch in.Action {
	case apigen.BlocklistSearch:
		err = s.Downloads.Remove(ctx, id, true, true, true)
	case apigen.Remove:
		err = s.Downloads.Remove(ctx, id, true, false, false)
	case apigen.Retry, apigen.ImportAnyway, apigen.ReplaceDelete:
		if d.Status != "blocked" && d.Status != "completed" {
			problem(w, http.StatusUnprocessableEntity, "Nothing to import", "This download isn't waiting to be imported.", "Refresh Activity to see its current state.")
			return
		}
		if in.Action == apigen.ReplaceDelete {
			s.Log.Info("replace without keeping the old file chosen", "download_id", id, "title", d.Title)
		}
		// Compare-and-set: an import that started since the check above (the
		// automatic retry, or this button pressed twice) keeps the download,
		// and no second import is queued beside it (v0.2.3, hardening D5).
		// Import anyway (Replace anyway) and Replace without keeping the old
		// file answer the card: its code joins the answers the download
		// carries, and each settles its own card's check on every later try
		// of the import (Try again's, the autopilot's, one after a restart),
		// and nothing else. Only a button the card on record offers answers
		// it: one pressed on a card that has changed since (another device,
		// an old page) answers nothing.
		answer := string(in.Action)
		if in.Action == apigen.Retry {
			answer = ""
		}
		if ok, rerr := s.Downloads.RetryImport(ctx, id, answer); errors.Is(rerr, downloads.ErrNotOffered) {
			problem(w, http.StatusUnprocessableEntity, "Not one of the card's choices", "That isn't one of the offered choices: the card has changed since it was shown.",
				"Refresh Activity to see the card as it is now.")
			return
		} else if rerr != nil {
			s.fail(w, r, "queue the import", rerr)
			return
		} else if !ok {
			problem(w, http.StatusUnprocessableEntity, "Already being imported", "This download is being imported right now, or was just removed.", "Refresh Activity to see its current state.")
			return
		}
		_, _, err = s.Jobs.Enqueue(ctx, "import", map[string]any{"downloadId": id},
			jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	default:
		problem(w, http.StatusUnprocessableEntity, "Unknown action", "That isn't one of the offered choices.", "Pick one of the buttons on the card.")
		return
	}
	if err != nil {
		s.fail(w, r, "resolve the download", err)
		return
	}
	d, _ = s.DB.Q.GetDownload(ctx, id)
	writeJSON(w, http.StatusAccepted, s.queueItem(ctx, d))
}

// InspectQueueItem implements GET /queue/{id}/files.
func (s *Server) InspectQueueItem(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ctx := r.Context()
	d, err := s.DB.Q.GetDownload(ctx, id)
	if err != nil {
		s.fail(w, r, "read the download", err)
		return
	}
	root := filepath.FromSlash(s.Downloads.LocalPath(ctx, d.ClientID, d.OutputPath))
	files := []apigen.DownloadFile{}
	st, err := os.Stat(root)
	if err != nil {
		problem(w, http.StatusNotFound, "Files not found", "StayArrwhile can't see "+filepath.ToSlash(root)+".",
			"If the client runs elsewhere, add a remote path mapping under Settings · Connections.")
		return
	}
	if !st.IsDir() {
		files = append(files, apigen.DownloadFile{Name: filepath.Base(root), Size: st.Size()})
	} else {
		_ = filepath.WalkDir(root, func(p string, de os.DirEntry, err error) error {
			if err != nil || de.IsDir() {
				return nil //nolint:nilerr // best effort listing
			}
			info, err := de.Info()
			if err != nil {
				return nil //nolint:nilerr // vanished
			}
			rel, _ := filepath.Rel(root, p)
			files = append(files, apigen.DownloadFile{Name: filepath.ToSlash(rel), Size: info.Size()})
			return nil
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Size > files[j].Size })
	writeJSON(w, http.StatusOK, files)
}

// ListHistory implements GET /history.
func (s *Server) ListHistory(w http.ResponseWriter, r *http.Request, params apigen.ListHistoryParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	p := dbgen.ListHistoryParams{Lim: int64(intOr(params.Limit, 50)), Off: int64(intOr(params.Offset, 0))}
	if params.ItemKind != nil {
		p.ItemKind = *params.ItemKind
	}
	if params.ItemId != nil {
		p.ItemID = *params.ItemId
	}
	if params.Event != nil {
		p.Event = *params.Event
	}
	rows, err := s.DB.Q.ListHistory(r.Context(), p)
	if err != nil {
		s.fail(w, r, "read history", err)
		return
	}
	total, err := s.DB.Q.CountHistory(r.Context(), dbgen.CountHistoryParams{ItemKind: p.ItemKind, ItemID: p.ItemID, Event: p.Event})
	if err != nil {
		s.fail(w, r, "count history", err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.HistoryPage{Items: s.historyItems(r.Context(), rows), Total: int(total)})
}

// ListBlocklist implements GET /blocklist.
func (s *Server) ListBlocklist(w http.ResponseWriter, r *http.Request, params apigen.ListBlocklistParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	rows, err := s.DB.Q.ListBlocklist(r.Context(), dbgen.ListBlocklistParams{Lim: int64(intOr(params.Limit, 100)), Off: int64(intOr(params.Offset, 0))})
	if err != nil {
		s.fail(w, r, "read the blocklist", err)
		return
	}
	out := make([]apigen.BlocklistItem, 0, len(rows))
	for _, b := range rows {
		q, _ := quality.ByID(int(b.QualityID))
		out = append(out, apigen.BlocklistItem{Id: b.ID, ItemKind: b.ItemKind, ItemId: b.ItemID, SourceTitle: b.SourceTitle,
			Indexer: b.Indexer, Protocol: b.Protocol, Quality: q.Name, Reason: b.Reason, AddedAt: b.AddedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

// DeleteBlocklistItem implements DELETE /blocklist/{id}.
func (s *Server) DeleteBlocklistItem(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.DB.Q.DeleteBlocklist(r.Context(), id); err != nil {
		s.fail(w, r, "remove from the blocklist", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PauseQueueItem implements POST /queue/{id}/pause.
func (s *Server) PauseQueueItem(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.PauseQueueItemJSONBody
	if !decode(w, r, &in) {
		return
	}
	if err := s.Downloads.SetPaused(r.Context(), id, in.Paused); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			s.fail(w, r, "", err)
			return
		}
		problem(w, http.StatusBadGateway, "The client didn't respond", err.Error(), "Check the client under Settings · Connections.")
		return
	}
	d, err := s.DB.Q.GetDownload(r.Context(), id)
	if err != nil {
		s.fail(w, r, "read the download", err)
		return
	}
	writeJSON(w, http.StatusAccepted, s.queueItem(r.Context(), d))
}
