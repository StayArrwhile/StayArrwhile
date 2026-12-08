package downloads

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/qbittorrent"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// --- Grabbing ---

// ErrNoClient means no enabled client handles the protocol.
type ErrNoClient struct{ Protocol string }

func (e ErrNoClient) Error() string {
	if e.Protocol == "torrent" {
		return "no torrent client is set up; add qBittorrent under Settings · Connections"
	}
	return "no usenet client is set up; add SABnzbd under Settings · Connections"
}

func (s *Service) pickClient(ctx context.Context, protocol string) (dbgen.DownloadClient, error) {
	rows, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return dbgen.DownloadClient{}, err
	}
	for _, r := range rows {
		if r.Enabled != 0 && protocolOf(r.Kind) == protocol {
			return r, nil
		}
	}
	return dbgen.DownloadClient{}, ErrNoClient{protocol}
}

// HistoryTarget is one history row a download writes.
type HistoryTarget struct {
	Kind     string
	ID       int64
	SeriesID int64
	// ArtistID is set for album rows (phase 8); history.artist_id.
	ArtistID int64
}

// HistoryTargets lists the rows: one per episode for a series download
// (each naming the series), else the item itself.
func HistoryTargets(kind string, id int64, ids []int64) []HistoryTarget {
	if kind != "series" {
		return []HistoryTarget{{Kind: kind, ID: id}}
	}
	out := make([]HistoryTarget, 0, len(ids))
	for _, e := range ids {
		out = append(out, HistoryTarget{Kind: "episode", ID: e, SeriesID: id})
	}
	if len(out) == 0 {
		out = append(out, HistoryTarget{Kind: "series", ID: id, SeriesID: id})
	}
	return out
}

// Targets is HistoryTargets with album rows naming their artist.
func (s *Service) Targets(ctx context.Context, kind string, id int64, ids []int64) []HistoryTarget {
	out := HistoryTargets(kind, id, ids)
	if kind == "album" && s.AlbumArtist != nil {
		for i := range out {
			out[i].ArtistID = s.AlbumArtist(ctx, id)
		}
	}
	return out
}

// DownloadEpisodes reads a series download's episode ids.
func DownloadEpisodes(d dbgen.Download) []int64 {
	var ids []int64
	_ = json.Unmarshal([]byte(d.ItemIdsJson), &ids)
	return ids
}

// searchAgain queues a new automatic search for what a download was for.
func (s *Service) searchAgain(ctx context.Context, d dbgen.Download, trigger string) {
	if s.Jobs == nil {
		return
	}
	switch d.ItemKind {
	case "film":
		_, _, _ = s.Jobs.Enqueue(ctx, "film_search", map[string]any{"filmId": d.ItemID}, jobs.EnqueueOptions{Trigger: trigger})
	case "series":
		_, _, _ = s.Jobs.Enqueue(ctx, "episode_search", map[string]any{"seriesId": d.ItemID, "episodeIds": DownloadEpisodes(d)},
			jobs.EnqueueOptions{Trigger: trigger})
	case "album":
		_, _, _ = s.Jobs.Enqueue(ctx, "album_search", map[string]any{"albumId": d.ItemID}, jobs.EnqueueOptions{Trigger: trigger})
	}
}

// musicCategory is the client category for albums (rows from before
// phase 8 hold the column default).
func musicCategory(r dbgen.DownloadClient) string {
	if r.MusicCategory == "" {
		return "stayarr-music"
	}
	return r.MusicCategory
}

// CategoryFor is the client category a download of kind sits in.
func CategoryFor(r dbgen.DownloadClient, kind string) string {
	switch kind {
	case "series":
		return tvCategory(r)
	case "album":
		return musicCategory(r)
	}
	return r.Category
}

// tvCategory is the client category for series (rows from before phase 4
// or from the importer may hold "").
func tvCategory(r dbgen.DownloadClient) string {
	if r.TvCategory == "" {
		return "stayarr-tv"
	}
	return r.TvCategory
}

// GrabRequest is a release to send for an item. Series grabs use ItemKind
// "series", the series id and ItemIDs for the episodes the release covers.
type GrabRequest struct {
	ItemKind string
	ItemID   int64
	ItemIDs  []int64
	ItemName string
	Decision decision.Decision
	// Manual is true when a person chose the release.
	Manual bool
}

// GrabbedEvent is the payload of release.grabbed.
type GrabbedEvent struct {
	DownloadID int64  `json:"downloadId"`
	ItemKind   string `json:"itemKind"`
	ItemID     int64  `json:"itemId"`
	ItemName   string `json:"itemName"`
	Title      string `json:"title"`
	Quality    string `json:"quality"`
	Score      int    `json:"score"`
	Indexer    string `json:"indexer"`
	Client     string `json:"client"`
	Manual     bool   `json:"manual"`
}

// FetchError is a release its indexer didn't hand over (item 163): the
// indexer's doing, not the download client's.
type FetchError struct {
	Indexer string
	Err     error
}

func (e *FetchError) Error() string {
	return fmt.Sprintf("couldn't fetch the release from %s: %v", e.Indexer, e.Err)
}

func (e *FetchError) Unwrap() error { return e.Err }

// ErrAlreadyQueued means the client's download for this release is already
// recorded: something else grabbed the same release first.
var ErrAlreadyQueued = errors.New("this release is already in the queue")

// InClientError says, in plain words, that a release is already in the
// download client under a category StayArrwhile doesn't follow, and what
// to do about it (field notes item 59).
type InClientError struct {
	Client, Title string
	// Want is the category StayArrwhile follows for this kind.
	Want string
	In   *client.InClient
}

func (e *InClientError) Error() string {
	where := fmt.Sprintf("in the category %q", e.In.Category)
	if e.In.Category == "" {
		where = "with no category"
	}
	return fmt.Sprintf("%s is already in %s, %s: added earlier, by hand or by another app. StayArrwhile follows only its own category, %q. "+
		"Move it to %q in %s and it's imported as usual, or remove it from %s and search again",
		e.Title, e.Client, where, e.Want, e.Want, e.Client, e.Client)
}

func (e *InClientError) Unwrap() error { return e.In }

// Grab sends a release to the right client, records it and publishes
// release.grabbed.
func (s *Service) Grab(ctx context.Context, g GrabRequest) (dbgen.Download, error) {
	c := g.Decision.Candidate
	cfg, err := s.pickClient(ctx, string(c.Protocol))
	if err != nil {
		return dbgen.Download{}, err
	}
	add := client.Add{Title: c.Title, URL: strings.TrimSpace(c.DownloadURL), Category: CategoryFor(cfg, g.ItemKind)}
	// A magnet goes through the indexer that listed it too, which counts it
	// as a grab, against its limit (field notes item 132, R8-5).
	magnetLink := strings.HasPrefix(strings.ToLower(c.DownloadURL), "magnet:")
	if !magnetLink || (s.FetchRelease != nil && c.IndexerID > 0) {
		fetch := func() ([]byte, string, string, error) { return s.fetchRelease(ctx, c.DownloadURL) }
		if s.FetchRelease != nil && c.IndexerID > 0 {
			fetch = func() ([]byte, string, string, error) { return s.FetchRelease(ctx, int64(c.IndexerID), c.DownloadURL) }
		}
		data, name, magnet, err := fetch()
		if err != nil {
			return dbgen.Download{}, &FetchError{Indexer: c.Indexer, Err: err}
		}
		if magnet != "" {
			add.URL = strings.TrimSpace(magnet)
		} else {
			add.Data, add.FileName = data, name
		}
	}
	// Only the release itself, or one magnet link for a torrent client, goes
	// to the download client, never a link for it to fetch: that fetch could
	// reach this machine or the local network, past the guard every fetch
	// here keeps (fetchguard). A "magnet" with a second line would carry one
	// (qBittorrent reads each line of its links as a link of its own).
	switch {
	case len(bytes.TrimSpace(add.Data)) > 0:
	case c.Protocol == decision.Torrent && qbittorrent.IsMagnet(add.URL):
	case strings.HasPrefix(strings.ToLower(add.URL), "magnet:"):
		return dbgen.Download{}, &FetchError{Indexer: c.Indexer, Err: errNotOneMagnet}
	default:
		return dbgen.Download{}, &FetchError{Indexer: c.Indexer, Err: errNothingCameBack}
	}
	if err := s.sameFailedTorrent(ctx, g, add); err != nil {
		return dbgen.Download{}, err
	}
	id, err := s.client(ctx, cfg).Add(ctx, add)
	var in *client.InClient
	switch {
	case errors.As(err, &in):
		// Field notes item 59: the client has it already, in a category
		// StayArrwhile doesn't follow. The client itself is fine, and
		// adding it again can never work, so it isn't retried.
		s.Log.Info("release already in the client under another category", "client", cfg.Name, "title", c.Title,
			"client_category", in.Category, "category", add.Category)
		return dbgen.Download{}, jobs.Permanent(&InClientError{Client: cfg.Name, Title: c.Title, Want: add.Category, In: in})
	case errors.Is(err, client.ErrRefused):
		return dbgen.Download{}, jobs.Permanent(fmt.Errorf("%s didn't accept the release: %w", cfg.Name, err))
	case err != nil:
		s.publishClientStatus(cfg, err)
		return dbgen.Download{}, fmt.Errorf("%s didn't accept the release: %w", cfg.Name, err)
	}
	rel := Release{Decision: g.Decision, OwnerChose: g.Manual}.JSON()
	itemIDs := g.ItemIDs
	if len(itemIDs) == 0 {
		itemIDs = []int64{g.ItemID}
	}
	ids, _ := json.Marshal(itemIDs)
	// A private tracker's torrent says so in its info dictionary; a magnet
	// can't, so its indexer's kind is asked too (F8 can leave those alone).
	// It goes in with the row: a poll or a look at the queue between the
	// insert and a later update would see an ordinary torrent.
	var private int64
	if c.Protocol == "torrent" && ((len(add.Data) > 0 && qbittorrent.IsPrivate(add.Data)) ||
		(s.PrivateIndexer != nil && c.IndexerID > 0 && s.PrivateIndexer(ctx, int64(c.IndexerID)))) {
		private = 1
	}
	params := dbgen.CreateDownloadParams{
		ClientID: cfg.ID, DownloadID: id, Protocol: string(c.Protocol), ItemKind: g.ItemKind, ItemID: g.ItemID,
		ItemIdsJson: string(ids), Title: c.Title, Indexer: c.Indexer, IndexerID: int64(c.IndexerID), ReleaseJson: rel,
		QualityID: int64(g.Decision.Quality.ID), CfScore: int64(g.Decision.Score), Size: c.Size, Now: s.Clock.Now().UnixMilli(),
		Private: private,
	}
	dl, again, err := s.record(ctx, params)
	if errors.Is(err, ErrAlreadyQueued) && g.Manual {
		// Chosen by hand all the same: the download already queued is marked
		// as the owner's choice, so the size check asks rather than removes.
		if ex, gerr := s.DB.Q.GetDownloadByClientID(ctx, dbgen.GetDownloadByClientIDParams{ClientID: cfg.ID, DownloadID: id}); gerr != nil {
			s.Log.Warn("find the queued download a grab by hand chose; it isn't marked as chosen", "client", cfg.Name, "title", c.Title, "err", gerr)
		} else if _, merr := s.DB.Q.MarkDownloadChosen(ctx, dbgen.MarkDownloadChosenParams{ID: ex.ID, Now: s.Clock.Now().UnixMilli()}); merr != nil {
			s.Log.Warn("mark a download chosen by hand", "download_id", ex.ID, "err", merr)
		}
	}
	if err != nil {
		return dbgen.Download{}, err
	}
	if s.AfterAdd != nil {
		s.AfterAdd(ctx, cfg, id, c.Title)
	}
	hist := map[string]any{
		"indexer": c.Indexer, "client": cfg.Name, "size": c.Size, "score": g.Decision.Score, "protocol": c.Protocol,
		"manual": g.Manual, "formats": g.Decision.Formats,
	}
	if again {
		hist["again"] = true
	}
	data, _ := json.Marshal(hist)
	for _, h := range s.Targets(ctx, g.ItemKind, g.ItemID, itemIDs) {
		if _, err := s.DB.Q.AddHistory(ctx, dbgen.AddHistoryParams{
			At: s.Clock.Now().UnixMilli(), ItemKind: h.Kind, ItemID: h.ID, SeriesID: h.SeriesID, ArtistID: h.ArtistID, Event: "grabbed", SourceTitle: c.Title,
			QualityID: int64(g.Decision.Quality.ID), DataJson: string(data), DownloadID: &dl.ID,
		}); err != nil {
			return dl, fmt.Errorf("write history: %w", err)
		}
		_ = s.DB.Q.ClearPendingForItem(ctx, dbgen.ClearPendingForItemParams{ItemKind: h.Kind, ItemID: h.ID})
	}
	s.Log.Info("release grabbed", "item_kind", g.ItemKind, "item_id", g.ItemID, "title", c.Title,
		"quality", g.Decision.Quality.Name, "score", g.Decision.Score, "indexer", c.Indexer, "client", cfg.Name, "manual", g.Manual, "again", again)
	s.Bus.Publish(EventGrabbed, events.Admins, GrabbedEvent{
		DownloadID: dl.ID, ItemKind: g.ItemKind, ItemID: g.ItemID, ItemName: g.ItemName, Title: c.Title,
		Quality: g.Decision.Quality.Name, Score: g.Decision.Score, Indexer: c.Indexer, Client: cfg.Name, Manual: g.Manual,
	})
	s.Wake()
	return dl, nil
}

// record writes a grab's download row. The client names a download by its
// torrent hash (or usenet id), and one row per client and id is kept. When
// the row already there is finished with (removed, failed or imported),
// its id is freed and this grab gets a row of its own: again is true, and
// History says "grabbed again" (field notes item 69: F8's rescue removes
// and grabs again). A row still in the queue is ErrAlreadyQueued.
func (s *Service) record(ctx context.Context, p dbgen.CreateDownloadParams) (dl dbgen.Download, again bool, err error) {
	dl, err = s.DB.Q.CreateDownload(ctx, p)
	if err == nil {
		return dl, false, nil
	}
	if !strings.Contains(err.Error(), "UNIQUE") {
		return dl, false, fmt.Errorf("record download: %w", err)
	}
	n, ferr := s.DB.Q.FreeDownloadHash(ctx, dbgen.FreeDownloadHashParams{ClientID: p.ClientID, DownloadID: p.DownloadID})
	if ferr != nil {
		return dl, false, fmt.Errorf("record download: %w", ferr)
	}
	if n == 0 {
		return dl, false, ErrAlreadyQueued
	}
	dl, err = s.DB.Q.CreateDownload(ctx, p)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			// Another grab of the same release got there in between.
			return dl, false, ErrAlreadyQueued
		}
		return dl, false, fmt.Errorf("record download: %w", err)
	}
	return dl, true, nil
}

// fetchRelease downloads a .torrent or .nzb. A redirect to a magnet link
// returns the magnet instead.
func (s *Service) fetchRelease(ctx context.Context, link string) (data []byte, name, magnet string, err error) {
	if link == "" {
		return nil, "", "", errors.New("the release has no download link")
	}
	hc := *s.HTTP
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return nil
	}
	// A link no indexer fetched for us reaches no local address (fetchguard).
	tr := s.guards.For(hc.Transport)
	hc.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp, err := tr.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		if loc := resp.Header.Get("Location"); resp.StatusCode/100 == 3 && strings.HasPrefix(strings.ToLower(loc), "magnet:") {
			_ = resp.Body.Close()
			return nil, magnetRedirect(loc)
		}
		return resp, nil
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, "", "", err
	}
	resp, err := httpx.Do(&hc, nil, "", req)
	if err != nil {
		var mr magnetRedirect
		var ue *url.Error
		if errors.As(err, &ue) && errors.As(ue.Err, &mr) {
			return nil, "", string(mr), nil
		}
		if errors.As(err, &mr) {
			return nil, "", string(mr), nil
		}
		return nil, "", "", errors.New(redactQuery(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, "", "", err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, "", "", errNothingCameBack
	}
	name = path.Base(resp.Request.URL.Path)
	if cd := resp.Header.Get("Content-Disposition"); strings.Contains(cd, "filename=") {
		name = strings.Trim(strings.SplitN(cd, "filename=", 2)[1], `"; `)
	}
	return b, name, "", nil
}

// errNothingCameBack is a fetch that answered with nothing: there is no
// release to hand to the download client, and it isn't handed the link.
var errNothingCameBack = errors.New("the link answered with nothing, not the release, and the download client isn't given links to fetch itself")

// errNotOneMagnet is a magnet link that isn't one torrent client's single
// line: one holding more than one line, or one for a Usenet release.
var errNotOneMagnet = errors.New("the magnet link isn't a single link for a torrent client, so it wasn't sent to the download client")

type magnetRedirect string

func (m magnetRedirect) Error() string { return "redirected to a magnet link" }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// redactQuery hides query strings (they often carry API keys) in errors.
func redactQuery(s string) string {
	if i := strings.Index(s, "?"); i >= 0 {
		end := strings.IndexAny(s[i:], `" `)
		if end < 0 {
			return s[:i] + "?…"
		}
		return s[:i] + "?…" + s[i+end:]
	}
	return s
}

// sameFailedTorrent refuses an automatic grab of a torrent (by info hash)
// that already failed for the item, under whatever name or indexer: the
// same dead swarm would only stall again (audit R2-3). A person's own
// choice still goes through.
func (s *Service) sameFailedTorrent(ctx context.Context, g GrabRequest, add client.Add) error {
	if g.Manual || g.Decision.Candidate.Protocol != decision.Torrent {
		return nil
	}
	hash := qbittorrent.HashFromMagnet(add.URL)
	if hash == "" && len(add.Data) > 0 {
		hash, _ = qbittorrent.InfoHash(add.Data)
	}
	if hash == "" {
		return nil
	}
	n, err := s.DB.Q.CountFailedWithHash(ctx, dbgen.CountFailedWithHashParams{ItemKind: g.ItemKind, ItemID: g.ItemID, Hash: strings.ToLower(hash)})
	if err != nil || n == 0 {
		return nil
	}
	return jobs.Permanent(fmt.Errorf("%w: %s is the same torrent as one that already failed for %s, so it isn't grabbed again by itself; pick it in a manual search to try it anyway",
		ErrSameFailed, g.Decision.Candidate.Title, g.ItemName))
}

// ErrSameFailed is an automatic grab refused because the torrent already
// failed for the title (audit R2-3): a search moves on to its next release
// (item 157 D-1).
var ErrSameFailed = errors.New("the same torrent already failed")

// ReleaseRefused says whether a grab failed for that one release, so the
// next release may still be grabbed (item 157 D-1): a torrent that already
// failed here, one its indexer didn't hand over, one the client turned
// down. A client that is down, or none, fails them all alike.
func ReleaseRefused(err error) bool {
	var fetch *FetchError
	return errors.Is(err, ErrSameFailed) || errors.As(err, &fetch) || errors.Is(err, client.ErrRefused)
}
