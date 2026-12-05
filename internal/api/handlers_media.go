package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
)

func (s *Server) rootFolder(ctx context.Context, rf dbgen.RootFolder) apigen.RootFolder {
	c := s.Folders.Peek(rf.Path)
	out := apigen.RootFolder{
		Id: rf.ID, Path: rf.Path, Kind: apigen.RootFolderKind(rf.Kind), DefaultProfileId: rf.DefaultProfileID,
		Exists: c.Exists, Writable: c.Writable, FreeBytes: c.FreeBytes, TotalBytes: c.TotalBytes, Problem: c.Problem,
	}
	if u, err := s.rootUsage(ctx, rf); err == nil {
		out.ItemCount = u.itemsFor(rf.Kind)
		out.UsedBytes = u.Bytes
	}
	return out
}

// ListRootFolders implements GET /root-folders.
func (s *Server) ListRootFolders(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	rows, err := s.DB.Q.ListRootFolders(r.Context())
	if err != nil {
		s.fail(w, r, "list root folders", err)
		return
	}
	out := make([]apigen.RootFolder, 0, len(rows))
	for _, rf := range rows {
		out = append(out, s.rootFolder(r.Context(), rf))
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateRootFolder implements POST /root-folders.
func (s *Server) CreateRootFolder(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.RootFolderInput
	if !decode(w, r, &in) {
		return
	}
	p := strings.TrimRight(strings.TrimSpace(in.Path), `/\`)
	if !strings.HasPrefix(p, "/") && (len(p) <= 2 || p[1] != ':') {
		fieldsProblem(w, []apigen.FieldError{{Field: "path", Message: "Use an absolute path, such as /media/films."}})
		return
	}
	if in.CreateMissing != nil && *in.CreateMissing {
		if err := os.MkdirAll(p, 0o755); err != nil { //nolint:gosec // media servers in the group must read and traverse
			fieldsProblem(w, []apigen.FieldError{{Field: "path", Message: "Couldn't create the folder: " + err.Error()}})
			return
		}
	}
	if c := s.Folders.Verify(p); c.Problem != "" {
		fieldsProblem(w, []apigen.FieldError{{Field: "path", Message: c.Problem}})
		return
	}
	rf, err := s.DB.Q.CreateRootFolderFull(r.Context(), dbgen.CreateRootFolderFullParams{Path: p, Kind: string(in.Kind), DefaultProfileID: in.DefaultProfileId, Now: s.Clock.Now().UnixMilli()})
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			fieldsProblem(w, []apigen.FieldError{{Field: "path", Message: "That folder is already a root folder."}})
			return
		}
		s.fail(w, r, "add the root folder", err)
		return
	}
	writeJSON(w, http.StatusCreated, s.rootFolder(r.Context(), rf))
}

// UpdateRootFolder implements PUT /root-folders/{id}.
func (s *Server) UpdateRootFolder(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.UpdateRootFolderJSONBody
	if !decode(w, r, &in) {
		return
	}
	if in.DefaultProfileId != nil {
		cur, err := s.DB.Q.GetRootFolder(r.Context(), id)
		if err != nil {
			s.fail(w, r, "read the root folder", err)
			return
		}
		p, err := s.Profiles.Get(r.Context(), *in.DefaultProfileId)
		if err != nil || (p.Kind == "music") != (cur.Kind == "music") {
			msg := "Pick a film and series profile for this folder."
			if cur.Kind == "music" {
				msg = "Pick a music profile for this folder."
			}
			fieldsProblem(w, []apigen.FieldError{{Field: "defaultProfileId", Message: msg}})
			return
		}
	}
	if err := s.DB.Q.SetRootFolderProfile(r.Context(), dbgen.SetRootFolderProfileParams{ID: id, ProfileID: in.DefaultProfileId}); err != nil {
		s.fail(w, r, "save the root folder", err)
		return
	}
	rf, err := s.DB.Q.GetRootFolder(r.Context(), id)
	if err != nil {
		s.fail(w, r, "read the root folder", err)
		return
	}
	writeJSON(w, http.StatusOK, s.rootFolder(r.Context(), rf))
}

// DeleteRootFolder implements DELETE /root-folders/{id}.
func (s *Server) DeleteRootFolder(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	rf, err := s.DB.Q.GetRootFolder(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.fail(w, r, "check the root folder", err)
		return
	}
	u, err := s.rootUsage(r.Context(), rf)
	if err != nil {
		s.fail(w, r, "check the root folder", err)
		return
	}
	if u.total() > 0 {
		problem(w, http.StatusConflict, "Folder in use", "This root folder still holds "+u.describe()+".",
			"Move them to another root folder first, or remove them from StayArrwhile.")
		return
	}
	if err := s.DB.Q.DeleteRootFolder(r.Context(), id); err != nil {
		s.fail(w, r, "remove the root folder", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListTags implements GET /tags.
func (s *Server) ListTags(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	rows, err := s.DB.Q.ListTags(r.Context())
	if err != nil {
		s.fail(w, r, "list tags", err)
		return
	}
	out := make([]apigen.Tag, 0, len(rows))
	for _, t := range rows {
		out = append(out, apigen.Tag{Id: t.ID, Label: t.Label})
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateTag implements POST /tags.
func (s *Server) CreateTag(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.CreateTagJSONBody
	if !decode(w, r, &in) {
		return
	}
	label := strings.ToLower(strings.TrimSpace(in.Label))
	if label == "" || len(label) > 40 {
		fieldsProblem(w, []apigen.FieldError{{Field: "label", Message: "Use 1 to 40 characters."}})
		return
	}
	t, err := s.DB.Q.CreateTag(r.Context(), label)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			problem(w, http.StatusConflict, "Tag exists", "There's already a tag called "+label+".", "Use the existing tag.")
			return
		}
		s.fail(w, r, "create the tag", err)
		return
	}
	writeJSON(w, http.StatusCreated, apigen.Tag{Id: t.ID, Label: t.Label})
}

// DeleteTag implements DELETE /tags/{id}.
func (s *Server) DeleteTag(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if err := s.DB.Q.DeleteTag(r.Context(), id); err != nil {
		s.fail(w, r, "delete the tag", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func mmToAPI(m settings.MediaManagement) apigen.MediaManagementFull {
	return apigen.MediaManagementFull{
		SeriesPattern: m.SeriesPattern, FilmPattern: m.FilmPattern, Hardlinks: m.Hardlinks, RecycleBin: m.RecycleBin,
		RecycleDays: m.RecycleDays, RenameFilms: m.RenameFilms, FilmDots: m.FilmDots,
		ColonReplacement: apigen.MediaManagementFullColonReplacement(m.ColonReplacement), FreeSpaceFloorGb: m.FreeSpaceFloorGB,
		SetPermissions: m.SetPermissions, FileMode: m.FileMode, FolderMode: m.FolderMode, Group: m.Group,
		ImportExtras: m.ImportExtras, ExtraExtensions: m.ExtraExtensions, SampleSizeMb: m.SampleSizeMB,
		PropersAndRepacks: apigen.MediaManagementFullPropersAndRepacks(m.PropersAndRepacks), RetentionDays: m.RetentionDays,
		MinSeeders: m.MinSeeders, BlockHardSubs: m.BlockHardSubs, RenameEpisodes: m.RenameEpisodes, DailyPattern: m.DailyPattern,
		AnimePattern: m.AnimePattern, MultiEpisodeStyle: apigen.MediaManagementFullMultiEpisodeStyle(m.MultiEpisodeStyle),
		EpisodeDots: m.EpisodeDots, MusicPattern: &m.MusicPattern, FoundOnDisk: (*apigen.MediaManagementFullFoundOnDisk)(&m.FoundOnDisk),
		MusicInbox: (*apigen.MediaManagementFullMusicInbox)(&m.MusicInbox),
	}
}

func mmFromAPI(a apigen.MediaManagementFull) settings.MediaManagement {
	return settings.MediaManagement{
		SeriesPattern: a.SeriesPattern, FilmPattern: a.FilmPattern, Hardlinks: a.Hardlinks, RecycleBin: strings.TrimSpace(a.RecycleBin),
		RecycleDays: a.RecycleDays, RenameFilms: a.RenameFilms, FilmDots: a.FilmDots, ColonReplacement: string(a.ColonReplacement),
		FreeSpaceFloorGB: a.FreeSpaceFloorGb, SetPermissions: a.SetPermissions, FileMode: a.FileMode, FolderMode: a.FolderMode,
		Group: strings.TrimSpace(a.Group), ImportExtras: a.ImportExtras, ExtraExtensions: a.ExtraExtensions, SampleSizeMB: a.SampleSizeMb,
		PropersAndRepacks: string(a.PropersAndRepacks), RetentionDays: a.RetentionDays, MinSeeders: a.MinSeeders, BlockHardSubs: a.BlockHardSubs,
		RenameEpisodes: a.RenameEpisodes, DailyPattern: a.DailyPattern, AnimePattern: a.AnimePattern,
		MultiEpisodeStyle: string(a.MultiEpisodeStyle), EpisodeDots: a.EpisodeDots, MusicPattern: strOr(a.MusicPattern),
	}
}

func strOr(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func (s *Server) mediaView(ctx context.Context, m settings.MediaManagement) apigen.MediaManagementView {
	out := apigen.MediaManagementView{Settings: mmToAPI(m), Roots: []apigen.RootFolder{}, FilmTokens: naming.FilmTokens, SeriesTokens: naming.SeriesTokens}
	rows, _ := s.DB.Q.ListRootFolders(ctx)
	devs := map[string]bool{}
	for _, rf := range rows {
		out.Roots = append(out.Roots, s.rootFolder(ctx, rf))
		if d, ok := system.DeviceID(rf.Path); ok {
			devs[d] = true
		}
	}
	// Hardlinks work when every root folder shares one filesystem.
	out.HardlinksOk = len(devs) <= 1
	out.Previews.Series, out.Previews.Daily, out.Previews.Anime, out.Previews.Multi = SeriesPreviews(m)
	out.Previews.Film = naming.RenderPath(m.FilmPattern, naming.SampleFilm, naming.PathOptions{Colon: m.ColonReplacement, Dots: m.FilmDots}) + ".mkv"
	music := library.MusicPreview(m)
	out.Previews.Music = &music
	out.MusicTokens = &library.MusicTokens
	_ = filepath.WalkDir(filepath.FromSlash(m.RecycleBin), func(_ string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return nil //nolint:nilerr // best effort size
		}
		if info, err := de.Info(); err == nil {
			out.RecycleBinBytes += info.Size()
		}
		return nil
	})
	return out
}

// GetMediaManagement implements GET /settings/media-management.
func (s *Server) GetMediaManagement(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	m, err := s.Settings.MediaManagement(r.Context())
	if err != nil {
		s.fail(w, r, "read media settings", err)
		return
	}
	writeJSON(w, http.StatusOK, s.mediaView(r.Context(), m))
}

// UpdateMediaManagement implements PUT /settings/media-management.
func (s *Server) UpdateMediaManagement(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.MediaManagementFull
	if !decode(w, r, &in) {
		return
	}
	m := mmFromAPI(in)
	if in.FoundOnDisk != nil {
		m.FoundOnDisk = string(*in.FoundOnDisk)
	} else if cur, err := s.Settings.MediaManagement(r.Context()); err == nil {
		m.FoundOnDisk = cur.FoundOnDisk // a page from before v0.4.1 keeps it
	}
	if in.MusicInbox != nil {
		m.MusicInbox = string(*in.MusicInbox)
	} else if cur, err := s.Settings.MediaManagement(r.Context()); err == nil {
		m.MusicInbox = cur.MusicInbox // a page that doesn't show it keeps it
	}
	var fields []apigen.FieldError
	if bad := naming.UnknownTokens(m.TrackPattern(), library.MusicTokens); len(bad) > 0 {
		fields = append(fields, apigen.FieldError{Field: "musicPattern", Message: "Unknown token " + strings.Join(bad, ", ") + "; pick one of the token chips."})
	}
	if bad := naming.UnknownTokens(m.FilmPattern, naming.FilmTokens); len(bad) > 0 {
		fields = append(fields, apigen.FieldError{Field: "filmPattern", Message: "Unknown token " + strings.Join(bad, ", ") + "; pick one of the token chips."})
	}
	if err := m.Validate(); err != nil {
		var sv *settings.ValidationError
		if errors.As(err, &sv) {
			for _, f := range sv.Fields {
				fields = append(fields, apigen.FieldError{Field: f.Field, Message: f.Message})
			}
		}
	}
	// A bin that is, or holds, a root folder would empty the library into
	// nothing (item 137, W1-1).
	roots, err := s.rootPaths(r.Context())
	if err != nil {
		s.fail(w, r, "check the recycle bin", err)
		return
	}
	if p := importer.RecycleBinProblem(m.RecycleBin, roots); p != "" {
		fields = append(fields, apigen.FieldError{Field: "recycleBin", Message: p})
	}
	if len(fields) == 0 {
		// Create the recycle bin now, so a share that refuses it says so here
		// rather than at the first upgrade (field notes item 11).
		if p := s.Folders.VerifyRecycle(m.RecycleBin); p != "" {
			fields = append(fields, apigen.FieldError{Field: "recycleBin", Message: p})
		}
	}
	if len(fields) > 0 {
		fieldsProblem(w, fields)
		return
	}
	if err := s.Settings.SaveMediaManagement(r.Context(), nil, m); err != nil {
		s.fail(w, r, "save media settings", err)
		return
	}
	writeJSON(w, http.StatusOK, s.mediaView(r.Context(), m))
}

// PreviewNaming implements POST /settings/media-management/preview.
func (s *Server) PreviewNaming(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.PreviewNamingJSONBody
	if !decode(w, r, &in) {
		return
	}
	problems := []string{}
	if p := settings.PatternProblem(in.Pattern); p != "" {
		problems = append(problems, p)
	}
	colon := "spaceDash"
	if in.ColonReplacement != nil {
		colon = *in.ColonReplacement
	}
	dots := in.Dots != nil && *in.Dots
	var out string
	root := "/media/films"
	switch {
	case in.Kind == apigen.PreviewNamingJSONBodyKindMusic:
		// Phase 8: the fixture track, Brightwater · Saltglass.
		if bad := naming.UnknownTokens(in.Pattern, library.MusicTokens); len(bad) > 0 {
			problems = append(problems, "Unknown token "+strings.Join(bad, ", "))
		}
		out = library.MusicPreview(settings.MediaManagement{MusicPattern: in.Pattern, ColonReplacement: colon})
		root = "/media/music"
	case in.Kind != apigen.PreviewNamingJSONBodyKindFilm:
		if bad := naming.UnknownTokens(in.Pattern, naming.SeriesTokens); len(bad) > 0 {
			problems = append(problems, "Unknown token "+strings.Join(bad, ", "))
		}
		sample := map[apigen.PreviewNamingJSONBodyKind]naming.Episode{
			apigen.PreviewNamingJSONBodyKindSeries: naming.SampleEpisode, apigen.PreviewNamingJSONBodyKindDaily: naming.SampleDaily,
			apigen.PreviewNamingJSONBodyKindAnime: naming.SampleAnime, apigen.PreviewNamingJSONBodyKindMulti: naming.SampleMulti,
		}[in.Kind]
		style := "prefixedRange"
		if in.MultiEpisodeStyle != nil && *in.MultiEpisodeStyle != "" {
			style = *in.MultiEpisodeStyle
		}
		o := naming.PathOptions{Colon: colon, Dots: dots}
		out = naming.SeriesFolder(in.Pattern, naming.EpisodeValues(sample), o) + "/" + naming.EpisodePath(in.Pattern, sample, style, true, o) + ".mkv"
		root = "/media/tv"
	default:
		if bad := naming.UnknownTokens(in.Pattern, naming.FilmTokens); len(bad) > 0 {
			problems = append(problems, "Unknown token "+strings.Join(bad, ", "))
		}
		out = naming.RenderPath(in.Pattern, naming.SampleFilm, naming.PathOptions{Colon: colon, Dots: dots}) + ".mkv"
	}
	full := root + "/" + out
	if len(full) > 255 {
		problems = append(problems, "The full path is longer than 255 characters, which some filesystems refuse.")
	}
	writeJSON(w, http.StatusOK, apigen.NamingPreview{Path: out, Length: len(full), Problems: problems})
}

// EmptyRecycleBin implements POST /settings/recycle-bin/empty.
func (s *Server) EmptyRecycleBin(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	m, err := s.Settings.MediaManagement(r.Context())
	if err != nil {
		s.fail(w, r, "read media settings", err)
		return
	}
	roots, err := s.rootPaths(r.Context())
	if err != nil {
		s.fail(w, r, "check the recycle bin", err)
		return
	}
	now := s.Clock.Now()
	n, folders, err := importer.EmptyRecycleBin(filepath.FromSlash(m.RecycleBin), now, now.AddDate(100, 0, 0), roots)
	var be *importer.BinError
	if errors.As(err, &be) {
		problem(w, http.StatusConflict, "Not emptied: the bin holds your library", be.Msg,
			"Set a recycle bin folder of its own in Files and naming, save, then empty it.")
		return
	}
	if err != nil {
		s.fail(w, r, "empty the recycle bin", err)
		return
	}
	s.log.Info("recycle bin emptied", "files", n, "folders", folders)
	writeJSON(w, http.StatusOK, map[string]int{"removed": n, "folders": folders})
}

func (s *Server) tmdbStatus(ctx context.Context) apigen.TMDBKeyStatus {
	k, err := s.Secrets.Get(ctx, s.TMDBKeyRef)
	if err != nil || k == "" {
		return apigen.TMDBKeyStatus{Configured: false, Last4: ""}
	}
	last := k
	if len(last) > 4 {
		last = last[len(last)-4:]
	}
	return apigen.TMDBKeyStatus{Configured: true, Last4: last}
}

// GetTMDBKey implements GET /settings/tmdb.
func (s *Server) GetTMDBKey(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.tmdbStatus(r.Context()))
}

// SetTMDBKey implements PUT /settings/tmdb: the key is checked against TMDB
// before it is stored (encrypted).
func (s *Server) SetTMDBKey(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.SetTMDBKeyJSONBody
	if !decode(w, r, &in) {
		return
	}
	key := strings.TrimSpace(in.ApiKey)
	if key == "" {
		if err := s.Secrets.Delete(r.Context(), s.TMDBKeyRef); err != nil {
			s.fail(w, r, "remove the TMDB key", err)
			return
		}
		writeJSON(w, http.StatusOK, s.tmdbStatus(r.Context()))
		return
	}
	probe := *s.TMDB
	probe.Key = func(context.Context) string { return key }
	probe.Cache = nil
	if err := probe.Check(r.Context()); err != nil {
		fieldsProblem(w, []apigen.FieldError{{Field: "apiKey", Message: "TMDB didn't accept this key: " + err.Error()}})
		return
	}
	if err := s.Secrets.Put(r.Context(), s.TMDBKeyRef, key); err != nil {
		s.fail(w, r, "save the TMDB key", err)
		return
	}
	s.log.Info("TMDB API key saved")
	writeJSON(w, http.StatusOK, s.tmdbStatus(r.Context()))
}

// rootPaths are the root folders' paths, which the recycle bin must never
// be or hold (item 137, W1-1).
func (s *Server) rootPaths(ctx context.Context) ([]string, error) {
	rfs, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the root folders: %w", err)
	}
	out := make([]string, 0, len(rfs))
	for _, rf := range rfs {
		out = append(out, rf.Path)
	}
	return out, nil
}
