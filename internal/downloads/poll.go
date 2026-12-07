package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// --- Queue tracking ---

// Seen is one download in the queue as its client reported it in a poll:
// Found is false when the client no longer lists it.
type Seen struct {
	Client   dbgen.DownloadClient
	Download dbgen.Download
	Item     client.Item
	Found    bool
}

// Wake asks the poller to check the queue now.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run polls clients until ctx ends: every PollActive while anything is
// active, else every PollIdle.
func (s *Service) Run(ctx context.Context) {
	for {
		active, err := s.Poll(ctx)
		if err != nil && ctx.Err() == nil {
			s.Log.Warn("queue poll", "err", err)
		}
		wait := s.PollIdle
		if active > 0 {
			wait = s.PollActive
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.wake:
			t.Stop()
		case <-t.C:
		}
	}
}

// QueueItem is a download as Activity shows it.
type QueueItem struct {
	ID         int64   `json:"id"`
	ItemKind   string  `json:"itemKind"`
	ItemID     int64   `json:"itemId"`
	Label      string  `json:"label,omitempty"`
	EpisodeIDs []int64 `json:"episodeIds,omitempty"`
	Title      string  `json:"title"`
	Quality    string  `json:"quality"`
	Score      int64   `json:"score"`
	Indexer    string  `json:"indexer"`
	Client     string  `json:"client"`
	Protocol   string  `json:"protocol"`
	Status     string  `json:"status"`
	Progress   float64 `json:"progress"`
	Size       int64   `json:"size"`
	SizeLeft   int64   `json:"sizeLeft"`
	EtaS       int64   `json:"etaS"`
	SpeedBps   int64   `json:"speedBps"`
	Seeders    int64   `json:"seeders"`
	Error      string  `json:"error"`
	// Note says, in plain words, what the download is waiting for when that
	// isn't a problem (the client moving finished files, say).
	Note    string          `json:"note,omitempty"`
	Blocked json.RawMessage `json:"blocked,omitempty"`
	// Watch says what the autopilot is waiting for, in words ("No seeders
	// for 40 min: removed and searched again at 60 min", v0.4.0).
	Watch string `json:"watch,omitempty"`
	// Cleanup says what became of an imported download's files (item 124).
	Cleanup string `json:"cleanup,omitempty"`
	// Private: a private tracker's torrent (the stalled rescue can leave
	// those alone).
	Private bool `json:"private,omitempty"`
	// Heal is a held-up import the autopilot is retrying by itself (F13).
	Heal *Heal `json:"heal,omitempty"`
	// Import is the copy's progress while the importer places the files.
	Import *ImportProgress `json:"import,omitempty"`
	// Stalled: the client says the download is stuck (no peers sending,
	// missing files). The Overview's Arrivals board shows it as delayed.
	Stalled bool `json:"-"`
	// State is the harbour's word for it (harbour.go: waiting, inflight,
	// taxiing, delayed, landed, lost) and Reason the plain words behind
	// it, for owners and admins (v0.3.3: one shape everywhere).
	State      string `json:"state"`
	Reason     string `json:"reason,omitempty"`
	GrabbedAt  int64  `json:"grabbedAt"`
	UpdatedAt  int64  `json:"updatedAt"`
	FinishedAt int64  `json:"finishedAt"`
}

// Heal is a held-up import being retried by itself (F13): how many tries,
// the most it makes, when the next is and what was tried, in words.
type Heal struct {
	Tries    int      `json:"tries"`
	MaxTries int      `json:"maxTries"`
	NextAt   int64    `json:"nextAt"`
	Tried    []string `json:"tried"`
}

// ProgressEvent is the payload of download.progress.
type ProgressEvent struct {
	Items    []QueueItem `json:"items"`
	SpeedBps int64       `json:"speedBps"`
}

// Speed returns the last total throughput.
func (s *Service) Speed() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.speed
}

// Poll checks every client once and returns how many downloads are active.
func (s *Service) Poll(ctx context.Context) (int, error) {
	// Before any client is asked: a VPN guard resume numbered above this
	// may have come after a client's answer (pausedByGuard).
	asOf := s.resumeCount()
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return 0, fmt.Errorf("list queue: %w", err)
	}
	// Imported downloads waiting for "Remove after import" (item 14).
	waiting, err := s.DB.Q.ListCleanupDownloads(ctx)
	if err != nil {
		return 0, fmt.Errorf("list downloads to clean up: %w", err)
	}
	if len(rows) == 0 {
		s.mu.Lock()
		s.speed = 0
		s.mu.Unlock()
		if len(waiting) == 0 {
			return 0, nil
		}
	}
	byClient := map[int64][]dbgen.Download{}
	for _, d := range rows {
		byClient[d.ClientID] = append(byClient[d.ClientID], d)
	}
	cleanByClient := map[int64][]dbgen.Download{}
	for _, d := range waiting {
		cleanByClient[d.ClientID] = append(cleanByClient[d.ClientID], d)
		if _, ok := byClient[d.ClientID]; !ok {
			byClient[d.ClientID] = nil
		}
	}
	var total int64
	changed := false
	var seen []Seen
	for cid, dls := range byClient {
		cfg, err := s.DB.Q.GetDownloadClient(ctx, cid)
		if err != nil {
			continue
		}
		// Films, series and albums sit in their own categories.
		cats := []string{cfg.Category}
		for _, d := range append(append([]dbgen.Download{}, dls...), cleanByClient[cid]...) {
			if c := CategoryFor(cfg, d.ItemKind); !slices.Contains(cats, c) {
				cats = append(cats, c)
			}
		}
		var items []client.Item
		for _, cat := range cats {
			var got []client.Item
			got, err = s.client(ctx, cfg).Items(ctx, cat)
			if err != nil {
				break
			}
			items = append(items, got...)
		}
		if err != nil {
			s.Log.Warn("download client unreachable", "client", cfg.Name, "err", err)
			s.publishClientStatus(cfg, err)
			continue
		}
		byID := map[string]client.Item{}
		for _, it := range items {
			byID[strings.ToLower(it.ID)] = it
		}
		// A download missing from its own category is looked for in every
		// category. If that request fails, the client hasn't said it is
		// gone: it is unknown this poll, never "dropped" or "disappeared"
		// (item 157 D-3: its folder was deleted while it still seeded).
		lookup := s.findElsewhere(ctx, cfg, byID, append(append([]dbgen.Download{}, dls...), cleanByClient[cid]...))
		if lookup != nil {
			s.Log.Warn("download client didn't list every category; downloads missing from their own wait for the next poll",
				"client", cfg.Name, "err", lookup)
		}
		for _, d := range dls {
			it, ok := byID[strings.ToLower(d.DownloadID)]
			if !ok && lookup != nil {
				continue
			}
			if s.track(ctx, cfg, d, it, ok) {
				changed = true
			}
			if ok && it.State == client.Downloading {
				total += it.SpeedBps
			}
			if ok && it.Private && d.Private == 0 {
				if err := s.DB.Q.SetDownloadPrivate(ctx, dbgen.SetDownloadPrivateParams{ID: d.ID, Private: 1}); err == nil {
					d.Private = 1
				}
			}
			seen = append(seen, Seen{Client: cfg, Download: d, Item: it, Found: ok})
		}
		for _, d := range cleanByClient[cid] {
			it, ok := byID[strings.ToLower(d.DownloadID)]
			if !ok && lookup != nil {
				continue
			}
			s.cleanUp(ctx, cfg, d, it, ok, asOf)
		}
	}
	s.mu.Lock()
	s.speed = total
	s.mu.Unlock()
	// With nothing in the queue too: a removal still owed may have landed
	// (owed.go), and the card about it goes.
	if s.AfterPoll != nil && (len(seen) > 0 || len(waiting) > 0) {
		s.AfterPoll(ctx, seen)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	q, err := s.Queue(ctx)
	if err == nil {
		s.Bus.Publish(EventProgress, events.Admins, ProgressEvent{Items: q, SpeedBps: total})
	}
	_ = changed
	return len(rows), nil
}

// blockedGrace is how long a blocked download the client no longer lists,
// with its files gone, waits for a person before it is failed.
const blockedGrace = 30 * time.Minute

// blockedAndGone fails a blocked download the client no longer lists and
// whose files are gone, once it has waited blockedGrace, and searches the
// title again: nothing could ever import it, and it held every release of
// its title (item 113: Pluribus S01E09 stayed "Download folder not found"
// for good). It reports whether it failed it.
func (s *Service) blockedAndGone(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download) bool {
	if s.Clock.Now().UnixMilli()-d.UpdatedAt < int64(blockedGrace/time.Millisecond) {
		return false
	}
	if d.OutputPath != "" && !filesGone(filepath.FromSlash(s.LocalPath(ctx, d.ClientID, d.OutputPath))) {
		return false // the files are there, or it can't be told: a person decides
	}
	s.failFrom(ctx, d, "blocked", cfg.Name+" no longer has this download and its files are gone.", false)
	return true
}

// filesGone says whether a download's files are gone from a place
// StayArrwhile sees (item 113): local isn't there, and its folder is, or
// the one above is. A one-file torrent is named by its file inside a folder
// of its own (qBittorrent's content_path), and removing it took that folder
// too, so only the category folder above is left; it stayed blocked for good
// (item 157 D-5). Neither there, or only a volume's root, is a folder
// StayArrwhile can't see at all (a client elsewhere, no remote path
// mapping), which may still hold the files: that can't be told.
func filesGone(local string) bool {
	if _, err := os.Stat(local); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	for p, up := filepath.Dir(local), 0; up < 2; p, up = filepath.Dir(p), up+1 {
		if filepath.Dir(p) == p {
			return false // a volume's root says nothing of the download's folders
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}

// findElsewhere looks up, by hash in every category, the downloads the
// client didn't list in their own category, and adds those it finds to
// byID. The category may have changed since the grab (in Settings, or in
// the client): a download in flight was read as gone, failed and searched
// again while it kept downloading in the old category (audit R2-5). It
// asks the client only when something is missing. An error means the
// client didn't answer: what is missing is unknown, not gone (item 157
// D-3).
func (s *Service) findElsewhere(ctx context.Context, cfg dbgen.DownloadClient, byID map[string]client.Item, dls []dbgen.Download) error {
	missing := false
	for _, d := range dls {
		if _, ok := byID[strings.ToLower(d.DownloadID)]; !ok {
			missing = true
			break
		}
	}
	if !missing {
		return nil
	}
	all, err := s.client(ctx, cfg).Items(ctx, "")
	if err != nil {
		return fmt.Errorf("list every category: %w", err)
	}
	for _, it := range all {
		if _, ok := byID[strings.ToLower(it.ID)]; !ok {
			byID[strings.ToLower(it.ID)] = it
		}
	}
	return nil
}

// track applies a client's view of one download; it returns true when the
// status changed. The write applies only if the download's status is still
// the one read (d.Status): the importer or a person may have changed it
// since, and the next poll looks again (field notes item 28).
func (s *Service) track(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, it client.Item, found bool) bool {
	return s.trackFrom(ctx, cfg, d, it, found, d.Status)
}

// trackFrom is track with the status the row must still have for the write
// to apply (Refresh tracks a download as downloading while it is stored as
// completed or blocked).
func (s *Service) trackFrom(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, it client.Item, found bool, from string) bool {
	now := s.Clock.Now().UnixMilli()
	switch d.Status {
	case "importing":
		// The importer owns it now.
		return false
	case "blocked", "completed":
		// A person or the import job owns it, but the client may still move
		// the files (qBittorrent moves finished torrents out of its
		// incomplete folder; a person can "Set location"). Keep the path
		// current so Inspect and Try again look in the right place.
		if found {
			s.refreshPath(ctx, d, it)
			return false
		}
		if d.Status == "blocked" {
			return s.blockedAndGone(ctx, cfg, d)
		}
	}
	if !found {
		// Gone from the client before we imported it.
		if d.Status == "completed" {
			return false
		}
		if now-d.GrabbedAt < int64(2*time.Minute/time.Millisecond) {
			return false // the client may not list it yet
		}
		s.failFrom(ctx, d, from, "The download disappeared from "+cfg.Name+" before it finished.", false)
		return true
	}
	status := d.Status
	errMsg := ""
	switch it.State {
	case client.Queued:
		status = "queued"
	case client.Downloading:
		status = "downloading"
	case client.Paused:
		status = "paused"
	case client.Warning:
		status = "downloading"
		errMsg = it.Message
	case client.Moving:
		// Complete, but the client is still moving the files to their
		// final folder: importing now would find nothing (field notes 12).
		status = "downloading"
	case client.Failed:
		s.failFrom(ctx, d, from, cfg.Name+" reports the download failed: "+it.Message, true)
		return true
	case client.Completed:
		status = "completed"
	}
	size := it.Size
	if size == 0 {
		size = d.Size
	}
	n, err := s.DB.Q.UpdateDownloadProgress(ctx, dbgen.UpdateDownloadProgressParams{
		ID: d.ID, Status: status, Progress: it.Progress, Size: size, SizeLeft: it.Left, EtaS: int64(it.ETA / time.Second),
		SpeedBps: it.SpeedBps, Seeders: int64(it.Seeders), OutputPath: it.OutputPath, ClientState: string(it.State),
		Error: errMsg, Now: now, FromStatus: from,
	})
	if err != nil {
		s.Log.Warn("record download progress", "download_id", d.ID, "err", err)
		return false
	}
	if n == 0 {
		// Blocked, claimed for import or removed since this poll read it.
		s.Log.Debug("download changed during the poll; left for the next one", "download_id", d.ID, "read_as", from)
		return false
	}
	if status == "completed" && d.Status != "completed" {
		s.Log.Info("download finished", "download_id", d.ID, "title", d.Title, "path", it.OutputPath)
		s.Bus.Publish(EventCompleted, events.Admins, map[string]any{"downloadId": d.ID, "title": d.Title, "itemKind": d.ItemKind, "itemId": d.ItemID})
		if s.Jobs != nil {
			if _, _, err := s.Jobs.Enqueue(ctx, "import", map[string]any{"downloadId": d.ID}, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: 5}); err != nil {
				s.Log.Warn("queue import", "download_id", d.ID, "err", err)
			}
		}
		return true
	}
	return status != d.Status
}

// failFrom marks a download failed (if its status is still from), writes
// history, optionally blocklists the release and asks for a new search.
func (s *Service) failFrom(ctx context.Context, d dbgen.Download, from, reason string, blocklist bool) {
	s.failWith(ctx, d, from, reason, blocklist, nil, false)
}

// Rescue removes a stuck download (F8): it is marked failed with the
// reason, removed from its client with its data, the release is
// blocklisted on every indexer and a new search is queued. History says it
// was rescued. As for Refuse, any status still in the client's queue will
// do: the row is read afresh, and again if a poll changes it in between (a
// torrent going from downloading to paused; failing from the status its
// caller read, a card's Rescue now did nothing, and said nothing). false
// with no error means it left the queue meanwhile (finished, removed by a
// person); false with an error that it is still in the queue and wasn't
// removed. true with an error: it was failed, blocklisted and searched
// again, but its client didn't remove it (a *NotRemoved); the removal is
// owed, and each poll tries it again until the client no longer has it
// (owed.go).
func (s *Service) Rescue(ctx context.Context, d dbgen.Download, reason string) (bool, error) {
	return s.removeQueued(ctx, d, reason, map[string]any{"rescue": true}, true)
}

// Refuse removes a download its client says is a size the profile turns
// down (#184: an indexer page showed another size), as Rescue does: it
// is marked failed with the reason, removed from its client with its data,
// the release is blocklisted on every indexer and a new search is queued.
// History says it was refused for its size. Any status still in the
// client's queue will do: the row is read afresh, and again if a poll
// changes it in between (a download the size check has just paused goes
// from downloading to paused at the next poll; failing from the status read
// before, "Remove and search again" did nothing). byHand says the owner
// asked for it (a card's Remove and search again); a refusal they didn't ask
// for never applies once they have chosen the release (a grab by hand),
// however late that lands, and answers ErrChosen. false with no error means
// it left the queue meanwhile (finished, removed by a person); false with an
// error that it is still in the queue and wasn't removed. true with an
// error, as for Rescue: failed, but the removal from its client is owed.
func (s *Service) Refuse(ctx context.Context, d dbgen.Download, reason string, byHand bool) (bool, error) {
	return s.removeQueued(ctx, d, reason, map[string]any{"refused": "size"}, byHand)
}

// removeQueued is Rescue and Refuse: the row is read afresh, up to three
// times, and removed from whatever status it has in the client's queue.
// evenChosen: removed even when the owner has chosen its release.
func (s *Service) removeQueued(ctx context.Context, d dbgen.Download, reason string, extra map[string]any, evenChosen bool) (bool, error) {
	for try := 0; try < 3; try++ {
		cur, err := s.DB.Q.GetDownload(ctx, d.ID)
		if err != nil {
			return false, fmt.Errorf("read the download: %w", err)
		}
		if cur.Status != "queued" && cur.Status != "downloading" && cur.Status != "paused" {
			return false, nil
		}
		if !evenChosen && ReleaseOf(cur).OwnerChose {
			return false, ErrChosen
		}
		if done, err := s.removeBlocked(ctx, cur, reason, extra, evenChosen); done {
			return true, err
		}
	}
	return false, ErrKeptChanging
}

// ErrKeptChanging: a download kept changing in its client while it was
// being removed, and is still in the queue.
var ErrKeptChanging = errors.New("it kept changing in the download client while it was being removed; try again")

// ErrChosen: a removal the owner didn't ask for found that they have chosen
// the download's release (a grab by hand), so it is still in the queue.
var ErrChosen = errors.New("you chose it yourself, so it wasn't removed")

// removeBlocked is Rescue and Refuse: fail, blocklist on every indexer,
// search again, then remove from the client with the data. A removal the
// client doesn't make is owed (oweRemoval): the row is failed by then, so
// nothing else would look at it again, and the download it stopped would
// go on downloading in the client.
func (s *Service) removeBlocked(ctx context.Context, d dbgen.Download, reason string, extra map[string]any, evenChosen bool) (bool, error) {
	if d.Status != "queued" && d.Status != "downloading" && d.Status != "paused" {
		return false, nil
	}
	if beforeFail != nil {
		beforeFail(d)
	}
	if !s.failWith(ctx, d, d.Status, reason, true, extra, !evenChosen) {
		return false, nil
	}
	_, err := s.removeFromClient(ctx, d)
	return true, err
}

// beforeFail lets a test change the row between a removal's read and its
// write.
var beforeFail func(d dbgen.Download)

// failWith is failFrom with extra history data; it returns whether the
// download was marked failed. unchosen: only while the owner hasn't chosen
// its release.
func (s *Service) failWith(ctx context.Context, d dbgen.Download, from, reason string, blocklist bool, extra map[string]any, unchosen bool) bool {
	now := s.Clock.Now().UnixMilli()
	var n int64
	var err error
	if unchosen {
		n, err = s.DB.Q.SetDownloadStatusFromUnchosen(ctx, dbgen.SetDownloadStatusFromUnchosenParams{ID: d.ID, Status: "failed", Error: reason,
			Now: now, FinishedAt: now, FromStatus: from})
	} else {
		n, err = s.DB.Q.SetDownloadStatusFrom(ctx, dbgen.SetDownloadStatusFromParams{ID: d.ID, Status: "failed", Error: reason,
			Now: now, FinishedAt: now, FromStatus: from})
	}
	if err != nil || n == 0 {
		// Changed meanwhile (removed by a person, say): nothing to fail.
		return false
	}
	hist := map[string]any{"reason": reason, "indexer": d.Indexer}
	for k, v := range extra {
		hist[k] = v
	}
	data, _ := json.Marshal(hist)
	for _, h := range s.Targets(ctx, d.ItemKind, d.ItemID, DownloadEpisodes(d)) {
		_, _ = s.DB.Q.AddHistory(ctx, dbgen.AddHistoryParams{
			At: s.Clock.Now().UnixMilli(), ItemKind: h.Kind, ItemID: h.ID, SeriesID: h.SeriesID, ArtistID: h.ArtistID, Event: "failed", SourceTitle: d.Title,
			QualityID: d.QualityID, DataJson: string(data), DownloadID: &d.ID,
		})
	}
	if blocklist {
		// A rescued (stalled) torrent is the same swarm on every indexer
		// that lists it, so its release is blocked on all of them (audit
		// R2-3); a refused one is the same files, too big or too small on
		// every indexer.
		s.blocklist(ctx, d, reason, extra["rescue"] == true || extra["refused"] != nil)
	}
	s.Log.Warn("download failed", "download_id", d.ID, "title", d.Title, "reason", reason, "rescue", extra["rescue"] == true)
	s.Bus.Publish(EventFailed, events.Admins, map[string]any{"downloadId": d.ID, "title": d.Title, "reason": reason})
	s.searchAgain(ctx, d, jobs.TriggerSystem)
	return true
}

// Blocklist adds a download's release to the blocklist.
func (s *Service) Blocklist(ctx context.Context, d dbgen.Download, reason string) {
	s.blocklist(ctx, d, reason, false)
}

// blocklist adds a download's release to the blocklist: for its own
// indexer, or for any indexer (indexer id 0) when anyIndexer.
func (s *Service) blocklist(ctx context.Context, d dbgen.Download, reason string, anyIndexer bool) {
	var dec decision.Decision
	_ = json.Unmarshal([]byte(d.ReleaseJson), &dec)
	indexerID := d.IndexerID
	if anyIndexer {
		indexerID = 0
	}
	_, err := s.DB.Q.AddBlocklist(ctx, dbgen.AddBlocklistParams{
		ItemKind: d.ItemKind, ItemID: d.ItemID, SourceTitle: d.Title, IndexerID: indexerID, Indexer: d.Indexer,
		Protocol: d.Protocol, QualityID: d.QualityID, Size: d.Size, Guid: dec.Candidate.GUID, Reason: reason,
		AddedAt: s.Clock.Now().UnixMilli(),
	})
	if err != nil {
		s.Log.Warn("blocklist", "download_id", d.ID, "err", err)
	}
}
