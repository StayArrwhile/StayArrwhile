package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// Queue lists active downloads plus the last few finished ones.
func (s *Service) Queue(ctx context.Context) ([]QueueItem, error) {
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	cl, _ := s.DB.Q.ListDownloadClients(ctx)
	for _, c := range cl {
		names[c.ID] = c.Name
	}
	out := make([]QueueItem, 0, len(rows))
	for _, d := range rows {
		out = append(out, s.item(d, names))
	}
	return out, nil
}

// Recent lists finished downloads, newest first.
func (s *Service) Recent(ctx context.Context, n int) ([]QueueItem, error) {
	rows, err := s.DB.Q.ListRecentFinishedDownloads(ctx, int64(n))
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	cl, _ := s.DB.Q.ListDownloadClients(ctx)
	for _, c := range cl {
		names[c.ID] = c.Name
	}
	out := make([]QueueItem, 0, len(rows))
	for _, d := range rows {
		out = append(out, s.item(d, names))
	}
	return out, nil
}

func (s *Service) item(d dbgen.Download, names map[int64]string) QueueItem {
	q := QueueItem{
		ID: d.ID, ItemKind: d.ItemKind, ItemID: d.ItemID, Title: d.Title, Score: d.CfScore, Indexer: d.Indexer,
		Client: names[d.ClientID], Protocol: d.Protocol, Status: d.Status, Progress: d.Progress, Size: d.Size,
		SizeLeft: d.SizeLeft, EtaS: d.EtaS, SpeedBps: d.SpeedBps, Seeders: d.Seeders, Error: d.Error,
		GrabbedAt: d.GrabbedAt, UpdatedAt: d.UpdatedAt, FinishedAt: d.FinishedAt, Cleanup: d.CleanupNote,
	}
	if qq, ok := qualityName(d.QualityID); ok {
		q.Quality = qq
	}
	// Only a held download has a card: one tried again carries its answers
	// alone in blocked_json (answers.go).
	if d.Status == "blocked" && d.BlockedJson != "" {
		q.Blocked = json.RawMessage(d.BlockedJson)
	}
	// Completed too: the client reports a finished torrent before it moves
	// the files, so the download is often completed (its import queued)
	// while the move runs (field notes item 27).
	if d.ClientState == string(client.Moving) && (d.Status == "downloading" || d.Status == "queued" || d.Status == "completed") {
		name := names[d.ClientID]
		if name == "" {
			name = "The client"
		}
		q.Note = name + " is moving the finished files to its save folder; the import starts once they're there."
	}
	q.Stalled = d.ClientState == string(client.Warning) && (d.Status == "downloading" || d.Status == "queued")
	q.Private = d.Private != 0
	if s.Annotate != nil {
		s.Annotate(d, &q)
	}
	if p, ok := s.importProgress(d.ID); ok {
		q.Import = &p
	}
	if d.ItemKind == "series" {
		q.EpisodeIDs = DownloadEpisodes(d)
		var dec struct {
			Label string `json:"label"`
		}
		_ = json.Unmarshal([]byte(d.ReleaseJson), &dec)
		q.Label = dec.Label
	}
	harbour(&q)
	return q
}

// Remove removes a queue item: from the client (with its data, unless
// another download uses it), optionally blocklisting it and searching
// again. The download is marked removed before the client is asked: a poll
// that finds it gone from the client must not take it for one that
// disappeared, mark it failed and search again (v0.2.3, hardening D2). A
// person's Remove wins over any status, so this write is unconditional. A
// removal the client doesn't make is owed (owed.go), and each poll tries it
// again: it was only written to the log, and the download went on in the
// client. Remove answers nil then, as the queue item is removed; RemoveOwing
// says so.
func (s *Service) Remove(ctx context.Context, id int64, fromClient, blocklist, search bool) error {
	var owed *NotRemoved
	if err := s.RemoveOwing(ctx, id, fromClient, blocklist, search); err != nil && !errors.As(err, &owed) {
		return err
	}
	return nil
}

// RemoveOwing is Remove, and its error is a *NotRemoved when the client
// didn't remove the download: it is blocklisted and searched again as
// asked, and its removal is owed (the autopilot's Block and search again
// says so, rather than "Removed with its data").
func (s *Service) RemoveOwing(ctx context.Context, id int64, fromClient, blocklist, search bool) error {
	d, err := s.DB.Q.GetDownload(ctx, id)
	if err != nil {
		return err
	}
	if err := s.DB.Q.SetDownloadStatus(ctx, dbgen.SetDownloadStatusParams{ID: id, Status: "removed", Error: "Removed from the queue", Now: s.Clock.Now().UnixMilli(), FinishedAt: s.Clock.Now().UnixMilli()}); err != nil {
		return err
	}
	var owed error
	switch {
	case fromClient:
		withData, err := s.removeFromClient(ctx, d)
		owed = err
		if withData && d.Protocol == "usenet" && d.OutputPath != "" {
			if kept := s.removeOwnFolder(ctx, d, d.OutputPath); kept != "" {
				s.Log.Info("removed a download; its folder was kept", "download_id", id, "reason", kept)
			}
		}
	case d.Cleanup == "waiting":
		// Out of the queue only, at a person's word: a removal owed, or an
		// import's clean-up waiting, is left to them in the client.
		s.cleanMu.Lock()
		s.setCleanup(ctx, d, "kept", "Removed from the queue only, so it was left in its download client")
		s.cleanMu.Unlock()
	}
	if blocklist {
		s.Blocklist(ctx, d, "Removed and blocklisted by a person")
	}
	if search {
		s.searchAgain(ctx, d, jobs.TriggerManual)
	}
	s.Wake()
	return owed
}

// SetPaused pauses or resumes a download in its client.
func (s *Service) SetPaused(ctx context.Context, id int64, paused bool) error {
	d, err := s.DB.Q.GetDownload(ctx, id)
	if err != nil {
		return err
	}
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil {
		return err
	}
	if err := s.client(ctx, cfg).SetPaused(ctx, d.DownloadID, paused); err != nil {
		return fmt.Errorf("%s didn't %s the download: %w", cfg.Name, map[bool]string{true: "pause", false: "resume"}[paused], err)
	}
	s.Wake()
	return nil
}

// SetAllPaused pauses every active download (or resumes every paused
// one) in its client: Activity's "Pause all" (phase 9). It returns how
// many changed and, in words, any that didn't.
func (s *Service) SetAllPaused(ctx context.Context, paused bool) (int, []string, error) {
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return 0, nil, err
	}
	n := 0
	var failed []string
	for _, d := range rows {
		want := d.Status == "queued" || d.Status == "downloading"
		if !paused {
			want = d.Status == "paused"
		}
		if !want {
			continue
		}
		if err := s.SetPaused(ctx, d.ID, paused); err != nil {
			failed = append(failed, err.Error())
			continue
		}
		n++
	}
	s.Log.Info("queue "+map[bool]string{true: "paused", false: "resumed"}[paused], "changed", n, "failed", len(failed))
	return n, failed, nil
}
