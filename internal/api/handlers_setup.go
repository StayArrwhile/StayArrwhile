package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/naming"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// GetHealth implements GET /health.
// It answers 503 when the database doesn't answer, so the container's
// healthcheck (and a reverse proxy's) sees a stuck install, not just a
// listening port.
func (s *Server) GetHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var one int
	if err := s.DB.SQL.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		s.log.Warn("health: the database didn't answer", "err", err)
		problem(w, http.StatusServiceUnavailable, "Not ready", "The database isn't answering.", "Check the container's logs and the /config volume.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) setupStatus(r *http.Request) (apigen.SetupStatus, error) {
	need, err := s.Auth.NeedsOwner(r.Context())
	if err != nil {
		return apigen.SetupStatus{}, err
	}
	st, err := s.Settings.Setup(r.Context())
	if err != nil {
		return apigen.SetupStatus{}, err
	}
	// Steps 2 and 3 are done once a media server or a download client is
	// connected (they work outside the wizard too).
	steps := append([]int(nil), st.Steps...)
	has := func(n int) bool {
		for _, x := range steps {
			if x == n {
				return true
			}
		}
		return false
	}
	if ms, err := s.DB.Q.ListMediaServers(r.Context()); err == nil && len(ms) > 0 && !has(2) {
		steps = append(steps, 2)
	}
	if cs, err := s.DB.Q.ListDownloadClients(r.Context()); err == nil && len(cs) > 0 && !has(3) {
		steps = append(steps, 3)
	}
	sort.Ints(steps)
	return apigen.SetupStatus{
		NeedsOwner: need, Completed: st.Completed, Steps: steps,
		LibraryChoice: apigen.SetupStatusLibraryChoice(st.LibraryChoice),
	}, nil
}

// GetSetupStatus implements GET /setup/status.
func (s *Server) GetSetupStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.setupStatus(r)
	if err != nil {
		s.serverError(w, r, "read the setup state", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func meFrom(u dbgen.User, via string) apigen.Me {
	pages, landing := users.AccessOf(u)
	ps := make([]apigen.Page, 0, len(pages))
	for _, p := range pages {
		ps = append(ps, apigen.Page(p))
	}
	return apigen.Me{
		Id: u.ID, Username: u.Username, DisplayName: u.DisplayName, Email: u.Email,
		Role: apigen.Role(u.Role), Via: apigen.MeVia(via), Pages: ps, LandingPage: apigen.Page(landing),
	}
}

// CreateOwner implements POST /setup/owner.
func (s *Server) CreateOwner(w http.ResponseWriter, r *http.Request) {
	var in apigen.NewOwner
	if !decode(w, r, &in) {
		return
	}
	email := ""
	if in.Email != nil {
		email = *in.Email
	}
	u, err := s.Auth.CreateOwner(r.Context(), auth.NewOwner{
		DisplayName: in.DisplayName, Username: in.Username, Email: email, Password: in.Password,
	})
	if err != nil {
		if !errorFor(w, err, s.loc()) {
			s.serverError(w, r, "create the owner account", err)
		}
		return
	}
	if _, err := s.Settings.MarkSetupStep(r.Context(), 1); err != nil {
		s.serverError(w, r, "record setup progress", err)
		return
	}
	tok, err := s.Auth.NewSession(r.Context(), u.ID, s.clientIP(r), r.UserAgent())
	if err != nil {
		s.serverError(w, r, "sign you in", err)
		return
	}
	s.setSessionCookie(w, r, tok)
	s.Bus.Publish(events.SetupChanged, events.Everyone, map[string]int{"step": 1})
	writeJSON(w, http.StatusCreated, meFrom(u, "session"))
}

var kindLabel = map[apigen.RootFolderKind]string{apigen.RootFolderKindTv: "Series", apigen.RootFolderKindFilm: "Films", apigen.RootFolderKindMusic: "Music"}

func (s *Server) defaultRoots() []dbgen.RootFolder {
	media := strings.TrimRight(filepath.ToSlash(s.cfg.MediaDir), "/")
	return []dbgen.RootFolder{
		{Kind: "tv", Path: path.Join(media, "tv")},
		{Kind: "film", Path: path.Join(media, "films")},
		{Kind: "music", Path: path.Join(media, "music")},
	}
}

func (s *Server) pathsSetup(roots []dbgen.RootFolder, mm settings.MediaManagement) apigen.PathsSetup {
	out := apigen.PathsSetup{Roots: []apigen.RootFolderCheck{}}
	for _, rf := range roots {
		c := s.Folders.Peek(rf.Path)
		out.Roots = append(out.Roots, apigen.RootFolderCheck{
			Kind: apigen.RootFolderKind(rf.Kind), Path: rf.Path, Exists: c.Exists, Writable: c.Writable,
			FreeBytes: c.FreeBytes, TotalBytes: c.TotalBytes, Problem: c.Problem,
		})
	}
	out.Media = apigen.MediaManagement{
		SeriesPattern: mm.SeriesPattern, FilmPattern: mm.FilmPattern, Hardlinks: mm.Hardlinks,
		RecycleBin: mm.RecycleBin, RecycleDays: mm.RecycleDays,
	}
	out.Previews.Series = naming.Preview(mm.SeriesPattern, naming.SampleSeries)
	out.Previews.Film = naming.Preview(mm.FilmPattern, naming.SampleFilm)
	return out
}

// GetSetupPaths implements GET /setup/paths.
func (s *Server) GetSetupPaths(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	roots, err := s.DB.Q.ListRootFolders(r.Context())
	if err != nil {
		s.serverError(w, r, "load root folders", err)
		return
	}
	if len(roots) == 0 {
		roots = s.defaultRoots()
	}
	mm, err := s.Settings.MediaManagement(r.Context())
	if err != nil {
		s.serverError(w, r, "load naming settings", err)
		return
	}
	writeJSON(w, http.StatusOK, s.pathsSetup(roots, mm))
}

// PutSetupPaths implements PUT /setup/paths.
func (s *Server) PutSetupPaths(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.PathsSetupInput
	if !decode(w, r, &in) {
		return
	}
	create := in.CreateMissing != nil && *in.CreateMissing
	var fields []apigen.FieldError
	seen := map[string]bool{}
	roots := make([]dbgen.RootFolder, 0, len(in.Roots))
	for i, rt := range in.Roots {
		field := fmt.Sprintf("roots.%d.path", i)
		p := strings.TrimSpace(rt.Path)
		if p != "/" {
			p = strings.TrimRight(p, `/\`)
		}
		if _, ok := kindLabel[rt.Kind]; !ok {
			fields = append(fields, apigen.FieldError{Field: fmt.Sprintf("roots.%d.kind", i), Message: "Pick Series, Films or Music."})
			continue
		}
		if seen[p] {
			fields = append(fields, apigen.FieldError{Field: field, Message: "This folder is already used above. Give each section its own folder."})
			continue
		}
		seen[p] = true
		c := s.Folders.Verify(p)
		if !c.Exists && create && c.Problem != "" && filepath.IsAbs(p) {
			if st, err := os.Stat(filepath.Dir(p)); err == nil && st.IsDir() {
				// 0775: other containers (Jellyfin, clients) in the media group need write access.
				if err := os.Mkdir(p, 0o775); err != nil { //nolint:gosec // see above
					s.log.Warn("could not create root folder", "path", p, "err", err)
				} else {
					s.log.Info("created root folder", "path", p)
				}
				c = s.Folders.Verify(p)
			}
		}
		if c.Problem != "" {
			fields = append(fields, apigen.FieldError{Field: field, Message: c.Problem})
			continue
		}
		roots = append(roots, dbgen.RootFolder{Kind: string(rt.Kind), Path: p})
	}
	if len(in.Roots) == 0 {
		fields = append(fields, apigen.FieldError{Field: "roots", Message: "Add at least one root folder."})
	}
	mm, err := s.Settings.MediaManagement(r.Context())
	if err != nil {
		s.serverError(w, r, "read media settings", err)
		return
	}
	mm.SeriesPattern, mm.FilmPattern, mm.Hardlinks = in.Media.SeriesPattern, in.Media.FilmPattern, in.Media.Hardlinks
	mm.RecycleBin, mm.RecycleDays = strings.TrimSpace(in.Media.RecycleBin), in.Media.RecycleDays
	if err := mm.Validate(); err != nil {
		var sv *settings.ValidationError
		if errors.As(err, &sv) {
			for _, f := range sv.Fields {
				fields = append(fields, apigen.FieldError{Field: "media." + f.Field, Message: f.Message})
			}
		}
	} else if p := setupBinProblem(mm.RecycleBin, roots); p != "" {
		// Not one of the root folders above, nor holding one (item 137, W1-1).
		fields = append(fields, apigen.FieldError{Field: "media.recycleBin", Message: p})
	} else if p := s.Folders.VerifyRecycle(mm.RecycleBin); p != "" {
		// The recycle bin must be creatable on this share (field notes 11).
		fields = append(fields, apigen.FieldError{Field: "media.recycleBin", Message: p})
	}
	if len(fields) > 0 {
		fieldsProblem(w, fields)
		return
	}

	// A root left out of the list goes only if nothing is in it: films,
	// series or artists, the same check as Delete root folder. Counting films
	// alone deleted a tv or music root still holding what the import brought
	// over (field notes item 131, R7-9).
	inUse := map[int64]bool{}
	if existing, err := s.DB.Q.ListRootFolders(r.Context()); err == nil {
		for _, ex := range existing {
			u, err := s.rootUsage(r.Context(), ex)
			inUse[ex.ID] = err != nil || u.total() > 0
		}
	}
	now := s.Clock.Now().UnixMilli()
	err = s.DB.Tx(r.Context(), func(q *dbgen.Queries) error {
		// Upsert by path: films point at root folders, so existing rows
		// stay; folders no longer listed go only if nothing uses them.
		existing, err := q.ListRootFolders(r.Context())
		if err != nil {
			return err
		}
		keep := map[string]bool{}
		for _, rf := range roots {
			keep[rf.Kind+"|"+rf.Path] = true
		}
		have := map[string]bool{}
		for _, ex := range existing {
			have[ex.Kind+"|"+ex.Path] = true
			if keep[ex.Kind+"|"+ex.Path] {
				continue
			}
			if used, known := inUse[ex.ID]; used || !known {
				continue
			}
			if err := q.DeleteRootFolder(r.Context(), ex.ID); err != nil {
				return err
			}
		}
		for _, rf := range roots {
			if have[rf.Kind+"|"+rf.Path] {
				continue
			}
			if _, err := q.CreateRootFolder(r.Context(), dbgen.CreateRootFolderParams{Path: rf.Path, Kind: rf.Kind, Now: now}); err != nil {
				return err
			}
		}
		return s.Settings.SaveMediaManagement(r.Context(), q, mm)
	})
	if err != nil {
		s.serverError(w, r, "save paths and naming", err)
		return
	}
	if _, err := s.Settings.MarkSetupStep(r.Context(), 5); err != nil {
		s.serverError(w, r, "record setup progress", err)
		return
	}
	s.Bus.Publish(events.SetupChanged, events.Admins, map[string]int{"step": 5})
	writeJSON(w, http.StatusOK, s.pathsSetup(roots, mm))
}

// CompleteSetup implements POST /setup/complete.
func (s *Server) CompleteSetup(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.CompleteSetupJSONBody
	if !decode(w, r, &in) {
		return
	}
	switch in.LibraryChoice {
	case apigen.CompleteSetupJSONBodyLibraryChoiceEmpty, apigen.CompleteSetupJSONBodyLibraryChoiceLater, apigen.CompleteSetupJSONBodyLibraryChoiceImport:
	default:
		fieldsProblem(w, []apigen.FieldError{{Field: "libraryChoice", Message: "Choose an empty library, the import, or decide later."}})
		return
	}
	if _, err := s.Settings.CompleteSetup(r.Context(), string(in.LibraryChoice)); err != nil {
		s.serverError(w, r, "finish setup", err)
		return
	}
	st, err := s.setupStatus(r)
	if err != nil {
		s.serverError(w, r, "read the setup state", err)
		return
	}
	s.Bus.Publish(events.SetupChanged, events.Everyone, map[string]bool{"completed": true})
	writeJSON(w, http.StatusOK, st)
}

// setupBinProblem checks setup's recycle bin against the root folders the
// same step saves.
func setupBinProblem(bin string, roots []dbgen.RootFolder) string {
	paths := make([]string, 0, len(roots))
	for _, r := range roots {
		paths = append(paths, r.Path)
	}
	return importer.RecycleBinProblem(bin, paths)
}
