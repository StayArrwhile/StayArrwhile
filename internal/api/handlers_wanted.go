package api

import (
	"context"
	"net/http"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// nextMissingSearch is when the scheduled missing search runs next (0
// when it is off), for the lists' "next search" (field-notes item 17).
func (s *Server) nextMissingSearch(ctx context.Context) int64 {
	if s.Scheduler == nil {
		return 0
	}
	v, err := s.Scheduler.Get(ctx, "missing_search")
	if err != nil || !v.Enabled {
		return 0
	}
	return v.NextRun
}

// SearchWanted implements POST /search/wanted: one automatic search for
// exactly the wanted films, series or albums a list shows (item 17).
func (s *Server) SearchWanted(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.WantedSearchInput
	if !decode(w, r, &in) {
		return
	}
	var ids []int64
	if in.Ids != nil {
		ids = *in.Ids
	}
	switch in.Kind {
	case apigen.WantedSearchInputKindFilm:
		if in.Filter != nil && len(ids) == 0 {
			q := library.PageQuery{Now: s.Clock.Now().UnixMilli()}
			if f := in.Filter; f != nil {
				q.Search = deref(f.Search)
				q.Genre = deref(f.Genre)
				if f.ProfileId != nil {
					q.ProfileID = *f.ProfileId
				}
				if f.QualityId != nil {
					q.QualityID = *f.QualityId
				}
			}
			var err error
			if ids, err = s.Films.WantedIDs(r.Context(), q); err != nil {
				s.fail(w, r, "list the wanted films", err)
				return
			}
		}
	case apigen.WantedSearchInputKindSeries, apigen.WantedSearchInputKindAlbum:
	default:
		fieldsProblem(w, []apigen.FieldError{{Field: "kind", Message: "Pick film, series or album."}})
		return
	}
	if len(ids) == 0 {
		problem(w, http.StatusUnprocessableEntity, "Nothing to search", "Nothing in this list is wanted right now.", "Change the filters, or wait for the next release.")
		return
	}
	if len(ids) > 5000 {
		fieldsProblem(w, []apigen.FieldError{{Field: "ids", Message: "Search at most 5,000 at a time."}})
		return
	}
	job, _, err := s.Jobs.Enqueue(r.Context(), "wanted_search", map[string]any{"kind": string(in.Kind), "ids": ids},
		jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	if err != nil {
		s.fail(w, r, "queue the search", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(job))
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
