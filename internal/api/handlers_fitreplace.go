package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// Replacing a file that doesn't fit its profile with a copy that does: the
// title page's dialog (a replace search and its grab), and Keep this file.

// replaceFilmReleases is GET /films/{id}/releases?replace=true.
func (s *Server) replaceFilmReleases(w http.ResponseWriter, r *http.Request, id int64, lower bool) {
	res, info, err := s.Acquire.ManualReplace(r.Context(), id, acquire.ReplaceOptions{Lower: lower})
	if err != nil {
		if !replaceProblem(w, err) {
			s.fail(w, r, "search for a copy that fits", err)
		}
		return
	}
	out := make([]decision.Decision, len(res.Decisions))
	copy(out, res.Decisions) // the service keeps these for the grab
	for i := range out {
		out[i].Candidate.DownloadURL = "" // may carry an indexer key
	}
	res.Decisions = out
	ri := s.replaceInfo(r.Context(), info)
	fit := toFileFit(info.Fit)
	ri.FileId, ri.Size, ri.Quality, ri.Release, ri.Fit = &info.FileID, &info.Size, &info.Quality, &info.Release, &fit
	writeJSON(w, http.StatusOK, map[string]any{"filmId": res.FilmID, "decisions": res.Decisions, "indexers": res.Indexers,
		"searchedAt": res.SearchedAt, "replace": ri})
}

// grabFunc grabs a release from a title's search.
type grabFunc = func(ctx context.Context, id int64, guid string, indexerID int) (dbgen.Download, error)

// filmReplaceGrab is a grab from a film's replace search, judged by the
// search with the lower choice its copy was picked from (GrabInput.lower):
// the server keeps one for each choice, and the dialog's two may end in
// either order.
func (s *Server) filmReplaceGrab(in apigen.GrabInput) grabFunc {
	opts := acquire.ReplaceOptions{Lower: in.Lower != nil && *in.Lower}
	return func(ctx context.Context, id int64, guid string, indexerID int) (dbgen.Download, error) {
		return s.Acquire.GrabReplace(ctx, id, guid, indexerID, opts)
	}
}

// seriesReplaceGrab is the same for a series, whose replace searches are
// kept for each episode, or season, too (GrabInput.episodeId or season): a
// search left running in one episode's dialog may end after the next's.
func (s *Server) seriesReplaceGrab(in apigen.GrabInput) grabFunc {
	opts := acquire.ReplaceOptions{Lower: in.Lower != nil && *in.Lower}
	var scope acquire.ReplaceScope
	switch {
	case in.EpisodeId != nil:
		scope.EpisodeID = *in.EpisodeId
	case in.Season != nil:
		scope.Season = *in.Season
	}
	return func(ctx context.Context, id int64, guid string, indexerID int) (dbgen.Download, error) {
		return s.Acquire.GrabSeriesReplace(ctx, id, guid, indexerID, opts, scope)
	}
}

// replaceInfo says how far a replace search went and where a replaced file
// goes.
func (s *Server) replaceInfo(ctx context.Context, info acquire.ReplaceInfo) apigen.ReplaceInfo {
	ri := apigen.ReplaceInfo{Lower: info.Lower, Resolution: info.Resolution, LowerTo: info.LowerTo}
	if mm, err := s.Settings.MediaManagement(ctx); err == nil {
		ri.RecycleBin, ri.RecycleDays = mm.RecycleBin, mm.RecycleDays
	}
	return ri
}

// replaceProblem answers a replace that can't go ahead, in words, and says
// whether it did (false: the caller answers the error as a search's or a
// grab's).
func replaceProblem(w http.ResponseWriter, err error) bool {
	var nc *acquire.ErrNotACopy
	switch {
	case errors.Is(err, acquire.ErrFits):
		problem(w, http.StatusConflict, "Nothing to replace", "The file fits its profile now.",
			"Search for an upgrade instead, if you want a better copy.")
	case errors.Is(err, acquire.ErrKept):
		problem(w, http.StatusConflict, "You keep this file as it is", "A file you keep isn't replaced.",
			"Stop keeping it on its page first, if you want a copy that fits.")
	case errors.As(err, &nc):
		problem(w, http.StatusUnprocessableEntity, "Can't replace the file with this one", strings.TrimSuffix(nc.Reason, ".")+".",
			"Pick a release the search marked as a copy that fits, or search again.")
	default:
		return false
	}
	return true
}

// KeepMisfit implements POST /fit/keep.
func (s *Server) KeepMisfit(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.FitKeepInput
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	var ids []int64
	switch in.Kind {
	case apigen.FitKeepInputKindFilm:
		f, err := s.Films.Get(ctx, in.Id)
		if err != nil {
			s.fail(w, r, "read the film", err)
			return
		}
		if f.FileID != nil {
			ids = append(ids, *f.FileID)
		}
	case apigen.FitKeepInputKindSeries:
		eps, err := s.DB.Q.ListEpisodes(ctx, in.Id)
		if err != nil {
			s.fail(w, r, "read the series", err)
			return
		}
		for _, e := range eps {
			if e.FileID != nil && !slices.Contains(ids, *e.FileID) && (in.EpisodeIds == nil || slices.Contains(*in.EpisodeIds, e.ID)) {
				ids = append(ids, *e.FileID)
			}
		}
	default:
		problem(w, http.StatusUnprocessableEntity, "Films or series", "Keep takes a film's file or a series' episode files.", "Send kind film or series.")
		return
	}
	n, err := s.Profiles.SetKept(ctx, ids, in.Kept)
	if err != nil {
		s.fail(w, r, "keep the file", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": n})
}
