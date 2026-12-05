package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// JobArtists brings the Lidarr data phase 3 carried into the music tables.
const JobArtists = "migrate_artists"

// Lidarr shapes phase 8 reads from carried payloads.
type lArtistFull struct {
	lArtist
	SortName        string   `json:"sortName"`
	Overview        string   `json:"overview"`
	ArtistType      string   `json:"artistType"`
	Ended           bool     `json:"ended"`
	MonitorNewItems string   `json:"monitorNewItems"`
	Genres          []string `json:"genres"`
	Added           string   `json:"added"`
}

type lAlbum struct {
	ID             int             `json:"id"`
	Title          string          `json:"title"`
	ForeignAlbumID string          `json:"foreignAlbumId"`
	AlbumType      string          `json:"albumType"`
	SecondaryTypes json.RawMessage `json:"secondaryTypes"`
	ReleaseDate    string          `json:"releaseDate"`
	Monitored      bool            `json:"monitored"`
}

type lTrackFileFull struct {
	lTrackFile
	Quality   arrQualityModel `json:"quality"`
	DateAdded string          `json:"dateAdded"`
}

type carriedArtist struct {
	Artist          json.RawMessage `json:"artist"`
	Albums          json.RawMessage `json:"albums"`
	TrackFiles      json.RawMessage `json:"trackFiles"`
	LocalPath       string          `json:"localPath"`
	QualityProfile  string          `json:"qualityProfile"`
	MetadataProfile string          `json:"metadataProfile"`
	Tags            []string        `json:"tags"`
}

// ArtistsResult says what consuming the carried Lidarr data did.
type ArtistsResult struct {
	Artists      int      `json:"artists"`
	Albums       int      `json:"albums"`
	FilesLinked  int      `json:"filesLinked"`
	FilesMissing int      `json:"filesMissing"`
	Profiles     int      `json:"profiles"`
	Refreshes    int      `json:"refreshes"`
	Notes        []string `json:"notes"`
}

// PendingArtists counts carried Lidarr items not yet brought in.
func (s *Service) PendingArtists(ctx context.Context) int {
	n := 0
	for _, k := range []string{"artist", "music_profile", "metadata_profile"} {
		items, err := s.DB.Q.ListCarriedItems(ctx, k)
		if err == nil {
			n += len(items)
		}
	}
	return n
}

// RegisterArtists adds the job that brings carried Lidarr data in.
func (s *Service) RegisterArtists(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: JobArtists, Label: "Bring in artists from Lidarr", Pool: "migrate", Handler: s.artistsJob})
}

// QueueArtists queues bringing the carried Lidarr data in, when there is any.
func (s *Service) QueueArtists(ctx context.Context) {
	if s.PendingArtists(ctx) == 0 || s.Jobs == nil {
		return
	}
	if _, _, err := s.Jobs.Enqueue(ctx, JobArtists, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err != nil && !errors.Is(err, sql.ErrNoRows) {
		s.Log.Warn("couldn't queue bringing artists in from Lidarr", "err", err)
	}
}

func (s *Service) artistsJob(ctx context.Context, r *jobs.Run) error {
	res, err := s.ConsumeArtists(ctx)
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("%d artists and %d albums brought in from Lidarr · %d files linked in place", res.Artists, res.Albums, res.FilesLinked)
	if res.FilesMissing > 0 {
		msg += fmt.Sprintf(" · %d files not found (wanted)", res.FilesMissing)
	}
	if res.Refreshes > 0 {
		msg += fmt.Sprintf(" · track lists follow from MusicBrainz (%d artists, one request a second)", res.Refreshes)
	}
	if len(res.Notes) > 0 {
		msg += " · " + strings.Join(res.Notes, " ")
	}
	r.Progress(ctx, 1, msg)
	return nil
}

// ConsumeArtists turns the Lidarr data phase 3 carried into real rows:
// music quality profiles, artists with their albums (monitored as in
// Lidarr) and their track files, linked in place (Stat only, never
// opened, moved or retagged). Track lists come from MusicBrainz in a
// refresh job per artist, which links each file to its track. It is
// idempotent: consumed rows are marked and skipped next time.
func (s *Service) ConsumeArtists(ctx context.Context) (ArtistsResult, error) {
	res := ArtistsResult{Notes: []string{}}
	metas, err := s.DB.Q.ListCarriedItems(ctx, "metadata_profile")
	if err != nil {
		return res, err
	}
	for _, it := range metas {
		var m struct {
			Target string `json:"target"`
		}
		_ = json.Unmarshal([]byte(it.PayloadJson), &m)
		name := library.MetadataProfileFor(m.Target)
		var target *int64
		if row, err := s.DB.Q.GetMetadataProfileByName(ctx, name); err == nil {
			target = &row.ID
		}
		if err := s.consume(ctx, it, target, "mapped to “"+name+"”"); err != nil {
			return res, err
		}
	}
	profiles, err := s.DB.Q.ListCarriedItems(ctx, "music_profile")
	if err != nil {
		return res, err
	}
	for _, it := range profiles {
		if err := s.consumeMusicProfile(ctx, it, &res); err != nil {
			return res, err
		}
	}
	artists, err := s.DB.Q.ListCarriedItems(ctx, "artist")
	if err != nil {
		return res, err
	}
	for _, it := range artists {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		id, err := s.consumeOneArtist(ctx, it, &res)
		if err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			if err := s.notBroughtIn(ctx, it, err, &res.Notes); err != nil {
				return res, err
			}
			continue
		}
		if id > 0 && s.Jobs != nil {
			if _, _, err := s.Jobs.Enqueue(ctx, "refresh_artist", map[string]any{"artistId": id}, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err == nil {
				res.Refreshes++
			}
		}
	}
	if res.Artists > 0 {
		s.Log.Info("artists brought in from Lidarr", "artists", res.Artists, "albums", res.Albums, "files_linked", res.FilesLinked,
			"files_missing", res.FilesMissing)
	}
	return res, nil
}

func (s *Service) consumeMusicProfile(ctx context.Context, it dbgen.MigrateItem, res *ArtistsResult) error {
	var p arrProfile
	if err := json.Unmarshal([]byte(it.PayloadJson), &p); err != nil {
		return s.consume(ctx, it, nil, "couldn't be read")
	}
	if row, err := s.DB.Q.GetQualityProfileByName(ctx, p.Name); err == nil {
		if row.Kind == "music" {
			return s.consume(ctx, it, &row.ID, "StayArrwhile already has a music profile of this name; it's used as it is")
		}
	}
	// Lidarr's ladder (best last), mapped by name onto the music catalogue.
	ladder := decision.MusicLadder()
	var allow []int
	var flat func(items []arrProfileItem, allowed bool)
	flat = func(items []arrProfileItem, allowed bool) {
		for _, x := range items {
			if x.Quality != nil {
				if q, ok := quality.FromLidarr(x.Quality.ID, x.Quality.Name); ok && (allowed || x.Allowed) {
					allow = append(allow, q.ID)
				}
			}
			flat(x.Items, allowed && x.Allowed)
		}
	}
	flat(p.Items, true)
	cutoff := quality.FLAC.ID
	for _, x := range p.Items {
		if x.Quality != nil && x.Quality.ID == p.Cutoff {
			if q, ok := quality.FromLidarr(x.Quality.ID, x.Quality.Name); ok {
				cutoff = q.ID
			}
		}
	}
	if len(allow) == 0 {
		allow = []int{quality.FLAC.ID}
	}
	if !slices.Contains(allow, cutoff) {
		cutoff = allow[len(allow)-1]
	}
	name := p.Name
	if _, err := s.DB.Q.GetQualityProfileByName(ctx, name); err == nil {
		name += " (music)" // a film or series profile has the name
	}
	saved, err := s.Profiles.Save(ctx, decision.Profile{Name: name, Kind: "music", UpgradeAllowed: p.UpgradeAllowed, Cutoff: cutoff,
		Items: decision.Allow(ladder, allow...), Language: "any", FormatScores: map[int]int{}, MinFormatScore: p.MinFormatScore,
		CutoffFormatScore: p.CutoffFormatScore})
	if err != nil {
		res.Notes = append(res.Notes, fmt.Sprintf("Lidarr profile %q couldn't be brought in: %v.", p.Name, err))
		return s.consume(ctx, it, nil, "couldn't be brought in: "+err.Error())
	}
	res.Profiles++
	id := int64(saved.ID)
	return s.consume(ctx, it, &id, "created as a music profile")
}

func (s *Service) consumeOneArtist(ctx context.Context, it dbgen.MigrateItem, res *ArtistsResult) (int64, error) {
	var payload carriedArtist
	if err := json.Unmarshal([]byte(it.PayloadJson), &payload); err != nil {
		return 0, s.consume(ctx, it, nil, "the carried data couldn't be read")
	}
	var la lArtistFull
	_ = json.Unmarshal(payload.Artist, &la)
	var albums []lAlbum
	_ = json.Unmarshal(payload.Albums, &albums)
	var files []lTrackFileFull
	_ = json.Unmarshal(payload.TrackFiles, &files)
	mbid := strings.ToLower(la.ForeignArtistID)
	if existing, err := s.DB.Q.GetArtistByMBID(ctx, mbid); err == nil {
		return 0, s.consume(ctx, it, &existing.ID, "already in the library")
	}
	local := strings.ReplaceAll(payload.LocalPath, `\`, "/")
	if local == "" {
		local = la.Path
	}
	if s.rootUnseen(local, len(files), &res.Notes, it.Title) {
		return 0, nil // stays carried: brought in once the folder can be seen
	}
	profileID := int64(0)
	if p, err := s.DB.Q.GetQualityProfileByName(ctx, payload.QualityProfile); err == nil && p.Kind == "music" {
		profileID = p.ID
	} else if p, err := s.DB.Q.GetQualityProfileByName(ctx, payload.QualityProfile+" (music)"); err == nil {
		profileID = p.ID
	} else {
		ps, _ := s.Profiles.MusicProfiles(ctx)
		for _, p := range ps {
			if profileID == 0 || p.Name == decision.ProfileLossless {
				profileID = int64(p.ID)
			}
		}
	}
	if profileID == 0 {
		return 0, fmt.Errorf("no music quality profile to use")
	}
	metaID := int64(0)
	if row, err := s.DB.Q.GetMetadataProfileByName(ctx, library.MetadataProfileFor(payload.MetadataProfile)); err == nil {
		metaID = row.ID
	} else if id, err := s.Profiles.DefaultMetadataProfileID(ctx); err == nil {
		metaID = id
	}
	var rootID *int64
	if roots, err := s.DB.Q.ListRootFolders(ctx); err == nil {
		for _, r := range roots {
			rp := strings.TrimRight(strings.ReplaceAll(r.Path, `\`, "/"), "/")
			if r.Kind == "music" && strings.HasPrefix(local, rp+"/") {
				id := r.ID
				rootID = &id
			}
		}
	}
	added := s.Clock.Now().UnixMilli()
	if t, err := time.Parse(time.RFC3339, la.Added); err == nil {
		added = t.UnixMilli()
	}
	monitorNew := "all"
	if la.MonitorNewItems == "none" {
		monitorNew = "none"
	}
	sortName := la.SortName
	if sortName == "" {
		sortName = library.SortTitle(la.ArtistName)
	}
	genres, _ := json.Marshal(nonEmpty(la.Genres))
	tx, err := s.DB.SQL.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.DB.Q.WithTx(tx)
	ar, err := q.CreateArtist(ctx, dbgen.CreateArtistParams{
		Mbid: mbid, Name: la.ArtistName, SortName: sortName, CleanName: parser.CleanTitle(la.ArtistName), ArtistType: la.ArtistType,
		Overview: la.Overview, GenresJson: string(genres), AltNamesJson: "[]", Ended: b2i(la.Ended), Monitored: b2i(la.Monitored),
		MonitorNew: monitorNew, ProfileID: profileID, MetadataProfileID: metaID, RootFolderID: rootID, Path: local, AddedAt: added,
	})
	if err != nil {
		return 0, fmt.Errorf("create artist: %w", err)
	}
	albumIDs := map[int]int64{}
	for _, a := range albums {
		date := a.ReleaseDate
		if len(date) >= 10 {
			date = date[:10]
		}
		at := int64(0)
		if t, err := time.ParseInLocation("2006-01-02", date, time.Local); err == nil {
			at = t.UnixMilli()
		}
		var sec []string
		var named []struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(a.SecondaryTypes, &sec) != nil {
			_ = json.Unmarshal(a.SecondaryTypes, &named)
			for _, n := range named {
				sec = append(sec, n.Name)
			}
		}
		for i := range sec {
			sec[i] = strings.ToLower(sec[i])
		}
		sj, _ := json.Marshal(nonEmpty(sec))
		year := int64(0)
		if len(date) >= 4 {
			fmt.Sscanf(date[:4], "%d", &year) //nolint:errcheck // a date we cut
		}
		row, err := q.CreateAlbum(ctx, dbgen.CreateAlbumParams{
			ArtistID: ar.ID, Mbid: strings.ToLower(a.ForeignAlbumID), Title: a.Title, CleanTitle: parser.CleanTitle(a.Title),
			PrimaryType: strings.ToLower(orDefault(a.AlbumType, "album")), SecondaryTypesJson: string(sj), ReleaseDate: date, ReleaseAt: at,
			Year: year, Monitored: b2i(a.Monitored), AddedAt: added,
		})
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				res.Notes = append(res.Notes, fmt.Sprintf("%s by %s is already in the library under another artist.", a.Title, la.ArtistName))
				continue
			}
			return 0, fmt.Errorf("album %s: %w", a.Title, err)
		}
		albumIDs[a.ID] = row.ID
		res.Albums++
	}
	// Files are linked in place (Stat only). They join their tracks when
	// the track lists arrive from MusicBrainz.
	for _, f := range files {
		albumID, ok := albumIDs[f.AlbumID]
		if !ok {
			continue
		}
		p := strings.ReplaceAll(f.Path, `\`, "/")
		// Lidarr's path, seen through the root folder mapping.
		if src := strings.TrimRight(strings.ReplaceAll(la.Path, `\`, "/"), "/"); src != "" && strings.HasPrefix(p, src+"/") {
			p = local + p[len(src):]
		}
		if _, err := s.fsys().Stat(p); err != nil {
			res.FilesMissing++
			continue
		}
		qq, _ := quality.FromLidarr(f.Quality.Quality.ID, f.Quality.Quality.Name)
		addedAt := added
		if t, err := time.Parse(time.RFC3339, f.DateAdded); err == nil {
			addedAt = t.UnixMilli()
		}
		if _, err := q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{
			Kind: "track", ItemID: albumID, Path: p, Size: f.Size, QualityID: int64(qq.ID),
			RevisionVersion: int64(max(f.Quality.Revision.Version, 1)), RevisionReal: int64(f.Quality.Revision.Real),
			IsRepack: b2i(f.Quality.Revision.IsRepack), LanguagesJson: "[]", MediainfoJson: `{"reader":"lidarr"}`, DateAdded: addedAt,
		}); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				continue
			}
			return 0, fmt.Errorf("link %s: %w", path.Base(p), err)
		}
		res.FilesLinked++
	}
	for _, label := range payload.Tags {
		tag, err := q.CreateTag(ctx, label)
		if err != nil {
			tags, _ := q.ListTags(ctx)
			for _, t := range tags {
				if strings.EqualFold(t.Label, label) {
					tag = t
				}
			}
		}
		if tag.ID != 0 {
			if err := q.AddItemTag(ctx, dbgen.AddItemTagParams{ItemKind: "artist", ItemID: ar.ID, TagID: tag.ID}); err != nil {
				return 0, fmt.Errorf("tag the artist: %w", err)
			}
		}
	}
	if err := q.ConsumeCarriedItem(ctx, dbgen.ConsumeCarriedItemParams{Now: s.Clock.Now().UnixMilli(), TargetID: &ar.ID,
		Reason: fmt.Sprintf("brought in: %d albums, %d files linked in place", len(albumIDs), len(files)),
		Source: it.Source, Kind: it.Kind, SourceID: it.SourceID}); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	res.Artists++
	return ar.ID, nil
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
