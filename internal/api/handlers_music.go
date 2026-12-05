package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/coverart"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Phase 8: music. The artist page, albums, MusicBrainz lookups, metadata
// profiles and covers. Library pages are open to signed-in users (as
// films and series are); changes are admin-only.

func (s *Server) musicReady(w http.ResponseWriter) bool {
	if s.Music == nil {
		problem(w, http.StatusServiceUnavailable, "Music isn't set up", "This server was started without the music module.", "Restart StayArrwhile.")
		return false
	}
	return true
}

// LookupArtists implements GET /music/lookup.
func (s *Server) LookupArtists(w http.ResponseWriter, r *http.Request, params apigen.LookupArtistsParams) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	res, err := s.Music.Lookup(r.Context(), params.Term)
	if err != nil {
		problem(w, http.StatusBadGateway, "MusicBrainz didn't answer", err.Error()+".",
			"Try again in a minute; MusicBrainz takes one request a second. Check the MusicBrainz server in Settings · General if it keeps failing.")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ListArtists implements GET /music/artists.
func (s *Server) ListArtists(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePage(w, r, users.PageMusic); !ok || !s.musicReady(w) {
		return
	}
	rows, err := s.Music.List(r.Context())
	if err != nil {
		s.fail(w, r, "read the music library", err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

// AddArtist implements POST /music/artists.
func (s *Server) AddArtist(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	var in apigen.AddArtistInput
	if !decode(w, r, &in) {
		return
	}
	add := library.AddArtist{MBID: in.Mbid, Monitored: boolOr(in.Monitored, true)}
	if in.ProfileId != nil {
		add.ProfileID = *in.ProfileId
	}
	if in.MetadataProfileId != nil {
		add.MetadataProfileID = *in.MetadataProfileId
	}
	if in.RootFolderId != nil {
		add.RootFolderID = *in.RootFolderId
	}
	if in.Monitor != nil {
		add.Monitor = string(*in.Monitor)
	}
	if in.MonitorNew != nil {
		add.MonitorNew = string(*in.MonitorNew)
	}
	// The search result on screen names the artist: add them at once, and
	// let the refresh job bring the albums (field notes item 6).
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		add.Known = &library.KnownArtist{Name: *in.Name, SortName: strOr(in.SortName), Type: strOr(in.Type), Country: strOr(in.Country),
			Disambiguation: strOr(in.Disambiguation)}
	}
	ctx := r.Context()
	ar, err := s.Music.Add(ctx, add)
	if err != nil {
		s.fail(w, r, "add the artist", err)
		return
	}
	// Releases, tracks and covers come next, at MusicBrainz's pace.
	args := map[string]any{"artistId": ar.ID, "search": boolOr(in.Search, false)}
	if add.Known != nil {
		first := add.Monitor
		if first == "" {
			first = "all"
		}
		args["firstMonitor"] = first
	}
	if _, _, err := s.Jobs.Enqueue(ctx, "refresh_artist", args,
		jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10}); err != nil {
		s.log.Warn("queue artist refresh", "artist_id", ar.ID, "err", err)
	}
	d, err := s.artistDetail(ctx, ar.ID)
	if err != nil {
		s.fail(w, r, "read the artist", err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

// GetArtist implements GET /music/artists/{id}.
func (s *Server) GetArtist(w http.ResponseWriter, r *http.Request, id int64) {
	p, ok := s.requirePage(w, r, users.PageMusic)
	if !ok || !s.musicReady(w) {
		return
	}
	d, err := s.artistDetail(r.Context(), id)
	if err != nil {
		s.fail(w, r, "read the artist", err)
		return
	}
	if !p.IsAdmin() {
		// Where it is on disk is the owner's and admins', as for films and
		// series (item 131, R7-5).
		d.Path = ""
	}
	writeJSON(w, http.StatusOK, d)
}

// UpdateArtist implements PUT /music/artists/{id}.
func (s *Server) UpdateArtist(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	var in apigen.UpdateArtistInput
	if !decode(w, r, &in) {
		return
	}
	up := library.UpdateArtist{Monitored: in.Monitored, AllowDiscography: in.AllowDiscography}
	if in.MonitorNew != nil {
		up.MonitorNew = string(*in.MonitorNew)
	}
	if in.ProfileId != nil {
		up.ProfileID = *in.ProfileId
	}
	if in.MetadataProfileId != nil {
		up.MetadataProfileID = *in.MetadataProfileId
	}
	if _, err := s.Music.Update(r.Context(), id, up); err != nil {
		s.fail(w, r, "save the artist", err)
		return
	}
	s.GetArtist(w, r, id)
}

// DeleteArtist implements DELETE /music/artists/{id}.
func (s *Server) DeleteArtist(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	// Item 156 M-3: in its albums' turns; a 409 while it is being moved.
	unlock, err := s.Music.Removing(r.Context(), id)
	if err != nil {
		s.fail(w, r, "remove the artist", err)
		return
	}
	defer unlock()
	if err := s.Music.Delete(r.Context(), id); err != nil {
		s.fail(w, r, "remove the artist", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) queueJob(w http.ResponseWriter, r *http.Request, kind string, args map[string]any) {
	job, _, err := s.Jobs.Enqueue(r.Context(), kind, args, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	if err != nil {
		s.fail(w, r, "queue the job", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(job))
}

// RefreshArtist implements POST /music/artists/{id}/refresh.
func (s *Server) RefreshArtist(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	if _, err := s.Music.Artist(r.Context(), id); err != nil {
		s.fail(w, r, "read the artist", err)
		return
	}
	s.queueJob(w, r, "refresh_artist", map[string]any{"artistId": id})
}

// SearchArtist implements POST /music/artists/{id}/search.
func (s *Server) SearchArtist(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	if _, err := s.Music.Artist(r.Context(), id); err != nil {
		s.fail(w, r, "read the artist", err)
		return
	}
	s.queueJob(w, r, "artist_search", map[string]any{"artistId": id})
}

// GetArtistHistory implements GET /music/artists/{id}/history.
func (s *Server) GetArtistHistory(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	rows, err := s.DB.Q.ListArtistHistory(r.Context(), dbgen.ListArtistHistoryParams{ArtistID: id, Lim: 100})
	if err != nil {
		s.fail(w, r, "read history", err)
		return
	}
	writeJSON(w, http.StatusOK, s.historyItems(r.Context(), rows))
}

// albumOut is an album's page with its fallback (F16, owner and admins).
type albumOut struct {
	library.AlbumDetail
	Fallback *apigen.TitleFallback `json:"fallback,omitempty"`
}

// GetAlbum implements GET /music/albums/{id}.
func (s *Server) GetAlbum(w http.ResponseWriter, r *http.Request, id int64) {
	p, ok := s.requirePage(w, r, users.PageMusic)
	if !ok || !s.musicReady(w) {
		return
	}
	v, err := s.Music.AlbumView(r.Context(), id)
	if err != nil {
		s.fail(w, r, "read the album", err)
		return
	}
	if !p.IsAdmin() {
		// The album's folder and each track's file are the owner's and
		// admins' (item 131, R7-5).
		v.Facts = slices.DeleteFunc(v.Facts, func(f library.AlbumFact) bool { return f.K == "path" })
		for i := range v.TrackRows {
			v.TrackRows[i].Path = ""
		}
	}
	out := albumOut{AlbumDetail: v}
	if p.IsAdmin() {
		if pid, quals, err := s.titleForFallback(r.Context(), "album", id); err == nil {
			if fb, err := s.titleFallback(r.Context(), "album", id, pid, quals); err == nil {
				out.Fallback = &fb
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// UpdateAlbum implements PUT /music/albums/{id}.
func (s *Server) UpdateAlbum(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	var in apigen.UpdateAlbumJSONBody
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	if in.Monitored != nil {
		if err := s.Music.SetAlbumMonitored(ctx, id, *in.Monitored); err != nil {
			s.fail(w, r, "save the album", err)
			return
		}
	}
	if in.ReleaseId != nil {
		if err := s.Music.ChooseRelease(ctx, id, *in.ReleaseId); err != nil {
			s.fail(w, r, "pick the edition", err)
			return
		}
	}
	s.GetAlbum(w, r, id)
}

// SearchAlbum implements POST /music/albums/{id}/search.
func (s *Server) SearchAlbum(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	if _, err := s.Music.Album(r.Context(), id); err != nil {
		s.fail(w, r, "read the album", err)
		return
	}
	s.queueJob(w, r, "album_search", map[string]any{"albumId": id})
}

// SearchAlbumReleases implements GET /music/albums/{id}/releases.
func (s *Server) SearchAlbumReleases(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	res, err := s.Acquire.ManualAlbum(r.Context(), id)
	if err != nil {
		s.fail(w, r, "search for the album", err)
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

// GrabAlbumRelease implements POST /music/albums/{id}/releases/grab.
func (s *Server) GrabAlbumRelease(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	var in apigen.GrabInput
	if !decode(w, r, &in) {
		return
	}
	d, err := s.Acquire.GrabAlbumManual(r.Context(), id, in.Guid, intOr(in.IndexerId, 0))
	if err != nil {
		s.grabFailed(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.queueItem(r.Context(), d))
}

// GetAlbumCover implements GET /music/albums/{id}/cover.
func (s *Server) GetAlbumCover(w http.ResponseWriter, r *http.Request, id int64, params apigen.GetAlbumCoverParams) {
	if _, ok := requireUser(w, r); !ok || !s.musicReady(w) {
		return
	}
	size := "250"
	if params.Size != nil && *params.Size == "500" {
		size = "500"
	}
	al, err := s.Music.Album(r.Context(), id)
	if err != nil {
		s.fail(w, r, "read the album", err)
		return
	}
	p, ok := s.Music.Covers.Cached(al.Mbid, size)
	if !ok && (al.CoverState != "none" || size == "500") {
		p, err = s.Music.Covers.Fetch(r.Context(), al.Mbid, size)
		ok = err == nil
		if errors.Is(err, coverart.ErrNoCover) && size == "250" {
			_ = s.DB.Q.SetAlbumCover(r.Context(), dbgen.SetAlbumCoverParams{ID: id, State: "none", At: s.Clock.Now().UnixMilli()})
		}
	}
	if !ok {
		problem(w, http.StatusNotFound, "No cover", "The Cover Art Archive has no front cover for this album yet.", "It is checked again on the next refresh.")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=604800")
	http.ServeFile(w, r, p)
}

// ListMetadataProfiles implements GET /music/metadata-profiles.
func (s *Server) ListMetadataProfiles(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	ps, err := s.Profiles.MetadataProfiles(r.Context())
	if err != nil {
		s.fail(w, r, "read metadata profiles", err)
		return
	}
	writeJSON(w, http.StatusOK, ps)
}

func (s *Server) saveMetadataProfile(w http.ResponseWriter, r *http.Request, id int64, status int) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.MetadataProfileInput
	if !decode(w, r, &in) {
		return
	}
	m := library.MetadataProfile{ID: id, Name: in.Name}
	for _, t := range in.Types {
		m.Types = append(m.Types, string(t))
	}
	out, err := s.Profiles.SaveMetadataProfile(r.Context(), m)
	if err != nil {
		s.fail(w, r, "save the metadata profile", err)
		return
	}
	writeJSON(w, status, out)
}

// CreateMetadataProfile implements POST /music/metadata-profiles.
func (s *Server) CreateMetadataProfile(w http.ResponseWriter, r *http.Request) {
	s.saveMetadataProfile(w, r, 0, http.StatusCreated)
}

// UpdateMetadataProfile implements PUT /music/metadata-profiles/{id}.
func (s *Server) UpdateMetadataProfile(w http.ResponseWriter, r *http.Request, id int64) {
	s.saveMetadataProfile(w, r, id, http.StatusOK)
}

// DeleteMetadataProfile implements DELETE /music/metadata-profiles/{id}.
func (s *Server) DeleteMetadataProfile(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.Profiles.DeleteMetadataProfile(r.Context(), id); err != nil {
		s.fail(w, r, "remove the metadata profile", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListMusicQualities implements GET /music/qualities.
func (s *Server) ListMusicQualities(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, append([]quality.Quality{quality.Unknown}, quality.Music...))
}

// GetMusicStatus implements GET /music/status.
func (s *Server) GetMusicStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok || !s.musicReady(w) {
		return
	}
	ctx := r.Context()
	base := s.Music.MB.BaseURL(ctx)
	st := s.Music.MB.Stats()
	interval := s.Music.MB.Interval(base)
	writeJSON(w, http.StatusOK, map[string]any{
		"server": base, "mirror": !strings.Contains(strings.ToLower(base), "musicbrainz.org") && interval < 1e9, "intervalMs": interval.Milliseconds(),
		"requests": st.Requests, "waited": st.Waited, "backOffs": st.BackOffs, "userAgent": s.Music.MB.UserAgent(),
	})
}

// libraryArtists finds library artists for ⌘K.
func (s *Server) libraryArtists(ctx context.Context, q string, limit int) []library.ArtistRow {
	if s.Music == nil {
		return []library.ArtistRow{}
	}
	key := parser.CleanTitle(q)
	if key == "" {
		return []library.ArtistRow{}
	}
	rows, err := s.Music.List(ctx)
	if err != nil {
		return []library.ArtistRow{}
	}
	out := []library.ArtistRow{}
	for _, a := range rows {
		if strings.Contains(parser.CleanTitle(a.Name), key) {
			out = append(out, a)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// albumTitles names an album's artist and title.
func (s *Server) albumTitles(ctx context.Context, albumID int64) (artist, album string) {
	al, err := s.DB.Q.GetAlbum(ctx, albumID)
	if err != nil {
		return "", ""
	}
	if ar, err := s.DB.Q.GetArtist(ctx, al.ArtistID); err == nil {
		artist = ar.Name
	}
	return artist, al.Title
}

// albumLabel gives an album download its line in Activity: the artist as
// the title, "album · Brightwater (2026)" under it.
func (s *Server) albumLabel(ctx context.Context, it *apigen.QueueItem) {
	if it.ItemKind != "album" {
		return
	}
	al, err := s.DB.Q.GetAlbum(ctx, it.ItemId)
	if err != nil {
		return
	}
	if ar, err := s.DB.Q.GetArtist(ctx, al.ArtistID); err == nil {
		it.ItemTitle = &ar.Name
	}
	label := "album · " + al.Title
	if al.Year > 0 {
		label += " (" + strconv.FormatInt(al.Year, 10) + ")"
	}
	it.Label = &label
}

// ListWantedAlbums implements GET /music/albums/wanted (field-notes item 18).
func (s *Server) ListWantedAlbums(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requirePage(w, r, users.PageMusic); !ok || !s.musicReady(w) {
		return
	}
	out, err := s.Music.Wanted(r.Context())
	if err != nil {
		s.fail(w, r, "list the missing albums", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// artistDetail is the artist page's data, plus the state of its refresh
// job: a refresh that is queued, running or waiting to try again (after
// MusicBrainz said it was busy) counts as refreshing, so an artist whose
// albums haven't arrived yet doesn't look finished and empty (field notes
// item 22).
func (s *Server) artistDetail(ctx context.Context, id int64) (library.ArtistDetail, error) {
	d, err := s.Music.Detail(ctx, id)
	if err != nil {
		return d, err
	}
	list, err := s.DB.Q.ActiveJobsOfKind(ctx, "refresh_artist")
	if err != nil {
		s.log.Warn("read artist refresh jobs", "artist_id", id, "err", err)
		return d, nil
	}
	for _, j := range list {
		var args struct {
			ArtistID int64 `json:"artistId"`
		}
		if json.Unmarshal([]byte(j.ArgsJson), &args) != nil || args.ArtistID != id {
			continue
		}
		d.Refreshing = true
		if w := refreshWait(j, s.Clock.Now()); w != nil {
			d.Waiting = w
			if d.AlbumCount == 0 {
				d.CoverageNote = w.Message
			}
		}
		break
	}
	return d, nil
}

// refreshWait describes a queued job that has failed before and waits for
// its next attempt; nil for anything else.
func refreshWait(j dbgen.Job, now time.Time) *library.RefreshWait {
	if j.Status != jobs.StatusQueued || j.Attempts == 0 {
		return nil
	}
	in := (j.RunAfter - now.UnixMilli() + 999) / 1000
	if in < 0 {
		in = 0
	}
	busy := strings.Contains(j.Message, "MusicBrainz is busy")
	who := "MusicBrainz didn't answer"
	if busy {
		who = "MusicBrainz is busy"
	}
	msg := who + ", trying again in " + strconv.FormatInt(in, 10) + " s."
	if in == 0 {
		msg = who + ", trying again now."
	}
	return &library.RefreshWait{RetryInS: in, Busy: busy, Message: msg}
}
