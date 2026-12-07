package acquire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
)

// Music job kinds (phase 8):
//   - album_search: search one album now (Search now / Search early)
//   - artist_search: every wanted album of an artist (Search missing)
//   - refresh_artist: releases, tracks and covers from MusicBrainz and the
//     Cover Art Archive (queued when an artist is added; search: true then
//     searches the wanted albums)
func (j *Jobs) registerMusic(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: "album_search", Label: "Album search", Pool: "search", Handler: j.albumSearch, Rerun: true})
	q.Register(jobs.Kind{Name: "artist_search", Label: "Artist search", Pool: "search", Handler: j.artistSearch, Rerun: true})
	q.Register(jobs.Kind{Name: "refresh_artist", Label: "Refresh artist", Pool: "metadata", Handler: j.refreshArtist})
}

func (j *Jobs) albumSearch(ctx context.Context, r *jobs.Run) error {
	ctx = retryCtx(ctx, r)
	var a struct {
		AlbumID int64 `json:"albumId"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	if j.S.Music == nil {
		return jobs.Permanent(errors.New("music isn't set up"))
	}
	al, err := j.S.Music.Album(ctx, a.AlbumID)
	if errors.Is(err, library.ErrNotFound) {
		return jobs.Permanent(fmt.Errorf("album %d isn't in the library", a.AlbumID))
	}
	if err != nil {
		return err
	}
	r.Progress(ctx, 0.1, "Searching indexers for "+al.Title)
	res, err := j.S.AutoAlbum(ctx, a.AlbumID)
	if err != nil {
		var nc downloads.ErrNoClient
		if errors.As(err, &nc) {
			return jobs.Permanent(err)
		}
		return err
	}
	r.Progress(ctx, 1, autoMessage(al.Title, res))
	return nil
}

func autoMessage(title string, res AutoResult) string {
	switch {
	case res.Grabbed != "":
		return fmt.Sprintf("%s · %d found · grabbed %s", title, res.Found, res.Grabbed)
	case res.Pending != "":
		return fmt.Sprintf("%s · %d found · holding %s for the delay profile", title, res.Found, res.Pending)
	}
	msg := fmt.Sprintf("%s · %d found · %d acceptable", title, res.Found, res.Accepted)
	if res.Reason != "" {
		msg += " · " + res.Reason
	}
	return msg
}

func (j *Jobs) artistSearch(ctx context.Context, r *jobs.Run) error {
	var a struct {
		ArtistID int64 `json:"artistId"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	if j.S.Music == nil {
		return jobs.Permanent(errors.New("music isn't set up"))
	}
	ar, err := j.S.Music.Artist(ctx, a.ArtistID)
	if errors.Is(err, library.ErrNotFound) {
		return jobs.Permanent(fmt.Errorf("artist %d isn't in the library", a.ArtistID))
	}
	if err != nil {
		return err
	}
	r.Progress(ctx, 0.1, "Searching for "+ar.Name+"'s wanted albums")
	n, got, err := j.S.SearchArtist(ctx, a.ArtistID)
	if err != nil {
		var nc downloads.ErrNoClient
		if errors.As(err, &nc) {
			return jobs.Permanent(err)
		}
		return err
	}
	r.Progress(ctx, 1, fmt.Sprintf("%s · searched %d wanted albums · %d grabbed", ar.Name, n, got))
	return nil
}

func (j *Jobs) refreshArtist(ctx context.Context, r *jobs.Run) error {
	var a struct {
		ArtistID int64 `json:"artistId"`
		Search   bool  `json:"search"`
		// FirstMonitor: the monitoring chosen when the artist was added at
		// once from a search result (v0.1.3); its albums come in now.
		FirstMonitor string `json:"firstMonitor"`
		// BusyTry: the nightly refresh met a busy MusicBrainz, and this is
		// try n later the same day (item 114).
		BusyTry int `json:"busyTry"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	if j.S.Music == nil {
		return jobs.Permanent(errors.New("music isn't set up"))
	}
	ar, err := j.S.Music.Artist(ctx, a.ArtistID)
	if errors.Is(err, library.ErrNotFound) {
		return jobs.Permanent(fmt.Errorf("artist %d isn't in the library", a.ArtistID))
	}
	if err != nil {
		return err
	}
	r.Progress(ctx, 0.05, "Reading "+ar.Name+" from MusicBrainz (one request a second)")
	res, err := j.S.Music.RefreshWith(ctx, a.ArtistID, library.RefreshOptions{FirstMonitor: a.FirstMonitor,
		Progress: func(frac float64, msg string) { r.Progress(ctx, frac*0.7, msg) }})
	if errors.Is(err, musicbrainz.ErrNotFound) {
		r.Progress(ctx, 1, j.artistGone(ctx, ar)) // a fact about the artist, not a failed job
		return nil
	}
	if errors.Is(err, musicbrainz.ErrBusy) && a.BusyTry > 0 {
		if at, ok := j.retryBusyArtist(ctx, ar, a.BusyTry+1); ok {
			r.Progress(ctx, 1, fmt.Sprintf("%s · MusicBrainz is still busy; trying again at %s", ar.Name, at.In(time.Local).Format("15:04")))
			return nil
		}
		return jobs.Permanent(fmt.Errorf("%s: %w; the next refresh tries again", ar.Name, err))
	}
	if err != nil {
		return err
	}
	j.artistBack(ctx, ar)
	msg := fmt.Sprintf("%s · %d albums · %d releases · %d tracks · %d covers", ar.Name, res.Albums, res.Releases, res.Tracks, res.Covers)
	if res.NewAlbums > 0 {
		msg += fmt.Sprintf(" · %d new albums", res.NewAlbums)
	}
	if n := j.retryWaitingImports(ctx, a.ArtistID); n > 0 {
		msg += fmt.Sprintf(" · %d waiting imports tried again", n)
	}
	if a.Search {
		r.Progress(ctx, 0.7, msg+" · searching wanted albums")
		n, got, err := j.S.SearchArtist(ctx, a.ArtistID)
		if err != nil {
			j.S.Log.Warn("search after adding an artist", "artist_id", a.ArtistID, "err", err)
		}
		msg += fmt.Sprintf(" · searched %d albums · %d grabbed", n, got)
	}
	j.afterRefresh(ctx)
	r.Progress(ctx, 1, msg)
	return nil
}

// refreshAllArtists refreshes every artist (Refresh metadata schedule).
func (j *Jobs) refreshAllArtists(ctx context.Context, r *jobs.Run, done, total int) (failed int) {
	artists, err := j.S.DB.Q.ListArtists(ctx)
	if err != nil {
		return 0
	}
	for i, ar := range artists {
		if ctx.Err() != nil {
			return failed
		}
		// One MusicBrainz no longer has is left alone: its own Refresh asks again.
		if !j.S.Music.Gone(ctx, ar) {
			_, err := j.S.Music.Refresh(ctx, ar.ID)
			switch {
			case errors.Is(err, musicbrainz.ErrNotFound):
				j.artistGone(ctx, ar)
			case err != nil:
				failed++
				j.S.Log.Warn("refresh artist", "artist_id", ar.ID, "name", ar.Name, "err", err)
				if errors.Is(err, musicbrainz.ErrBusy) {
					j.retryBusyArtist(ctx, ar, 1)
				}
			}
		}
		r.Progress(ctx, float64(done+i+1)/float64(total), fmt.Sprintf("%d of %d · %s", done+i+1, total, ar.Name))
	}
	return failed
}

// artistGone notes that MusicBrainz no longer has an artist (merged into
// another, or removed), logs it once, and says so in the job's words.
func (j *Jobs) artistGone(ctx context.Context, ar dbgen.Artist) string {
	news, err := j.S.Music.MarkGone(ctx, ar)
	if err != nil {
		j.S.Log.Warn("note that MusicBrainz no longer has an artist", "artist_id", ar.ID, "err", err)
	}
	if news {
		j.S.Log.Warn("MusicBrainz no longer has this artist; its albums aren't refreshed until its own Refresh finds it again",
			"artist_id", ar.ID, "name", ar.Name, "mbid", ar.Mbid)
	}
	return fmt.Sprintf("MusicBrainz no longer has %s (%s); its albums aren't refreshed", ar.Name, ar.Mbid)
}

// artistBack forgets that note: MusicBrainz has the artist again.
func (j *Jobs) artistBack(ctx context.Context, ar dbgen.Artist) {
	if err := j.S.Music.ClearGone(ctx, ar); err != nil {
		j.S.Log.Warn("clear the note that MusicBrainz no longer had an artist", "artist_id", ar.ID, "err", err)
	}
}

// busyRetries are when an artist the nightly refresh found MusicBrainz too
// busy for is tried again: an hour later, then three hours after that, not
// the next night (item 114).
var busyRetries = []time.Duration{time.Hour, 3 * time.Hour}

// retryBusyArtist queues try n of an artist MusicBrainz was busy for, and
// says when; false when it has had its tries.
func (j *Jobs) retryBusyArtist(ctx context.Context, ar dbgen.Artist, n int) (time.Time, bool) {
	if j.queue == nil || n < 1 || n > len(busyRetries) {
		return time.Time{}, false
	}
	at := j.S.Clock.Now().Add(busyRetries[n-1])
	if _, _, err := j.queue.Enqueue(ctx, "refresh_artist", map[string]any{"artistId": ar.ID, "busyTry": n},
		jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, RunAfter: at}); err != nil {
		j.S.Log.Warn("queue a busy artist's refresh for later", "artist_id", ar.ID, "err", err)
		return time.Time{}, false
	}
	j.S.Log.Info("MusicBrainz was busy; the artist is refreshed again later", "artist_id", ar.ID, "name", ar.Name, "at", at, "try", n)
	return at, true
}

// retryWaitingImports imports again this artist's downloads that waited
// for a track list ("no_tracks"): an album grabbed before its first
// refresh (a Lidarr import's wanted albums) goes through by itself once
// MusicBrainz's track list is in. It returns how many it tried.
func (j *Jobs) retryWaitingImports(ctx context.Context, artistID int64) int {
	if j.Importer == nil {
		return 0
	}
	active, err := j.S.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		j.S.Log.Warn("list downloads waiting for a track list", "err", err)
		return 0
	}
	n := 0
	for _, d := range active {
		if d.ItemKind != "album" || d.Status != "blocked" || d.BlockedJson == "" {
			continue
		}
		var b struct {
			Code string `json:"code"`
		}
		if json.Unmarshal([]byte(d.BlockedJson), &b) != nil || b.Code != "no_tracks" {
			continue
		}
		al, err := j.S.DB.Q.GetAlbum(ctx, d.ItemID)
		if err != nil || al.ArtistID != artistID {
			continue
		}
		n++
		// A new block (say, a doubtful match) is recorded by Import itself.
		if err := j.Importer.Import(ctx, d.ID, importer.Options{}); err != nil {
			j.S.Log.Warn("import after the track list arrived", "download_id", d.ID, "err", err)
		}
	}
	return n
}
