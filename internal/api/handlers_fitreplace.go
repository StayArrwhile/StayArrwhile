package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// Replacing files that don't fit their profile with a copy that does: the
// title page's dialog (a replace search and its grab), Keep this file, and
// Select mode's or Replace all's request, which the replace job carries out
// a few at a time.

// replaceFilmReleases is GET /films/{id}/releases?replace=true.
func (s *Server) replaceFilmReleases(w http.ResponseWriter, r *http.Request, id int64, lower bool) {
	res, info, err := s.Acquire.ManualReplace(r.Context(), id, acquire.ReplaceOptions{Lower: lower})
	if err != nil {
		s.replaceFailed(w, r, err)
		return
	}
	out := make([]decision.Decision, len(res.Decisions))
	copy(out, res.Decisions) // the service keeps these for the grab
	for i := range out {
		out[i].Candidate.DownloadURL = "" // may carry an indexer key
	}
	res.Decisions = out
	ri := s.replaceInfo(r.Context(), lower)
	fit := toFileFit(info.Fit)
	ri.FileId, ri.Size, ri.Quality, ri.Release, ri.Fit = &info.FileID, &info.Size, &info.Quality, &info.Release, &fit
	writeJSON(w, http.StatusOK, map[string]any{"filmId": res.FilmID, "decisions": res.Decisions, "indexers": res.Indexers,
		"searchedAt": res.SearchedAt, "replace": ri})
}

// replaceInfo says where a replaced file goes.
func (s *Server) replaceInfo(ctx context.Context, lower bool) apigen.ReplaceInfo {
	ri := apigen.ReplaceInfo{Lower: lower}
	if mm, err := s.Settings.MediaManagement(ctx); err == nil {
		ri.RecycleBin, ri.RecycleDays = mm.RecycleBin, mm.RecycleDays
	}
	return ri
}

// replaceFailed answers a replace that can't go ahead, in words.
func (s *Server) replaceFailed(w http.ResponseWriter, r *http.Request, err error) {
	var nc *acquire.ErrNotACopy
	switch {
	case errors.Is(err, acquire.ErrFits):
		problem(w, http.StatusConflict, "Nothing to replace", "The file fits its profile now.",
			"Search for an upgrade instead, if you want a better copy.")
	case errors.As(err, &nc):
		problem(w, http.StatusUnprocessableEntity, "Can't replace the file with this one", strings.TrimSuffix(nc.Reason, ".")+".",
			"Pick a release the search marked as a copy that fits, or search again.")
	default:
		s.grabFailed(w, r, err)
	}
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

// ReplaceMisfits implements POST /fit/replace.
func (s *Server) ReplaceMisfits(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.FitReplaceInput
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	picked, err := s.replacePicked(ctx, in)
	if err != nil {
		s.fail(w, r, "read the titles", err)
		return
	}
	ms, err := s.Profiles.Misfits(ctx)
	if err != nil {
		s.fail(w, r, "list the files that don't fit", err)
		return
	}
	above := in.Above != nil && *in.Above
	lower := (in.Lower != nil && *in.Lower) || above // a copy that fits a file above its profile is lower
	plan := apigen.FitReplacePlan{Skipped: map[string]int{}}
	ri := s.replaceInfo(ctx, lower)
	plan.RecycleBin, plan.RecycleDays = ri.RecycleBin, ri.RecycleDays
	var ids []int64
	var taken []library.Misfit
	titles := map[string]bool{}
	for _, m := range ms {
		title := fmt.Sprintf("%s:%d", m.Kind, m.FilmID+m.SeriesID)
		if !picked(m) {
			continue
		}
		if why := m.Skip(s.Clock.Now(), above); why != "" {
			plan.Skipped[why]++
			continue
		}
		ids = append(ids, m.FileID)
		taken = append(taken, m)
		plan.Size += m.Size
		titles[title] = true
	}
	plan.Files, plan.Titles = len(ids), len(titles)
	plan.Summary = replaceWords(plan, lower)
	if lower {
		plan.Summary += s.lowerWords(ctx, taken)
	}
	if in.DryRun != nil && *in.DryRun {
		writeJSON(w, http.StatusOK, plan)
		return
	}
	n, err := s.Profiles.WantReplace(ctx, ids, lower)
	if err != nil {
		s.fail(w, r, "ask for copies that fit", err)
		return
	}
	plan.Asked = int(n)
	if n > 0 {
		if _, _, err := s.Jobs.Enqueue(ctx, acquire.JobFitReplace, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerManual}); err != nil {
			s.log.Warn("queue the search for copies that fit", "err", err)
		}
	}
	writeJSON(w, http.StatusOK, plan)
}

// replacePicked says which files the request takes: by film or series id,
// or by the Films page's filters.
func (s *Server) replacePicked(ctx context.Context, in apigen.FitReplaceInput) (func(library.Misfit) bool, error) {
	kind := "film"
	if in.Kind == apigen.FitReplaceInputKindSeries {
		kind = "episode"
	}
	var ids []int64
	switch {
	case in.Ids != nil:
		ids = *in.Ids
	case kind == "film" && in.Filter != nil:
		q := library.PageQuery{Now: s.Clock.Now().UnixMilli(), Search: deref(in.Filter.Search), Genre: deref(in.Filter.Genre), Fit: "misfit"}
		if in.Filter.ProfileId != nil {
			q.ProfileID = *in.Filter.ProfileId
		}
		if in.Filter.QualityId != nil {
			q.QualityID = *in.Filter.QualityId
		}
		var err error
		if ids, err = s.Films.MatchingIDs(ctx, q); err != nil {
			return nil, err
		}
	}
	return func(m library.Misfit) bool {
		return m.Kind == kind && slices.Contains(ids, m.FilmID+m.SeriesID)
	}, nil
}

// replaceWords is a replace request's plan in words, for its confirm.
func replaceWords(p apigen.FitReplacePlan, lower bool) string {
	if p.Files == 0 {
		return "None of these files can be replaced now: " + skippedWords(p.Skipped) + "."
	}
	how := "at each file's own resolution"
	if lower {
		how = "a lower quality where nothing fits at the file's own"
	}
	out := fmt.Sprintf("Looks for the best copy that fits for %d %s (%s now), %s, %d downloading at a time. What each copy weighs is known once it's found.",
		p.Files, map[bool]string{true: "file", false: "files"}[p.Files == 1], decision.ShownBytes(p.Size), how, acquire.MaxReplacesInFlight)
	if p.RecycleBin != "" {
		out += fmt.Sprintf(" The files they replace go to the recycle bin (%s) for %d days.", p.RecycleBin, p.RecycleDays)
	}
	if len(p.Skipped) > 0 {
		out += " Left alone: " + skippedWords(p.Skipped) + "."
	}
	return out
}

func skippedWords(skipped map[string]int) string {
	words := map[string]string{
		library.SkipKept: "kept as they are", library.SkipReplaced: "came in by a replace (replace those from their page)",
		library.SkipAbove: "a quality above their profile (tick to include them)", library.SkipRecent: "nothing fitted in the last week",
		library.SkipWanted: "a copy is on its way",
	}
	var out []string
	for _, k := range []string{library.SkipKept, library.SkipReplaced, library.SkipAbove, library.SkipRecent, library.SkipWanted} {
		if n := skipped[k]; n > 0 {
			out = append(out, fmt.Sprintf("%d %s", n, words[k]))
		}
	}
	if len(out) == 0 {
		return "none of them has a file that doesn't fit"
	}
	return strings.Join(out, ", ")
}
