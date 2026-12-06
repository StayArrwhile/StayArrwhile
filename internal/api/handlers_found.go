package api

import (
	"net/http"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/found"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// Found on disk (v0.4.1, field notes item 97).

func (s *Server) foundReady(w http.ResponseWriter) bool {
	if s.Found == nil {
		problem(w, http.StatusServiceUnavailable, "Found on disk isn't set up", "This server was started without it.", "Restart StayArrwhile.")
		return false
	}
	return true
}

// ListFoundOnDisk implements GET /library/found.
func (s *Server) ListFoundOnDisk(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok || !s.foundReady(w) {
		return
	}
	items, err := s.Found.List(r.Context())
	if err != nil {
		s.fail(w, r, "list what's on disk", err)
		return
	}
	adding, err := s.Found.AddingAll(r.Context())
	if err != nil {
		s.fail(w, r, "list what's on disk", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mode": s.Found.Mode(r.Context()), "newCount": s.Found.CountNew(r.Context()), "items": items,
		"adding": toAPIAddingAll(adding)})
}

func toAPIAddingAll(rs []found.AddAllRunning) []apigen.FoundAddAll {
	out := make([]apigen.FoundAddAll, len(rs))
	for i, r := range rs {
		out[i] = apigen.FoundAddAll{Kind: apigen.FoundAddAllKind(r.Kind), Job: toAPIJob(r.Job)}
	}
	return out
}

// AddAllFoundOnDisk implements POST /library/found/add-all: a section's
// sure matches, as one background job.
func (s *Server) AddAllFoundOnDisk(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok || !s.foundReady(w) {
		return
	}
	var in apigen.AddAllFoundOnDiskJSONRequestBody
	if !decode(w, r, &in) {
		return
	}
	a := found.AddAllArgs{Kind: string(in.Kind)}
	if in.Monitor != nil {
		a.Monitor = string(*in.Monitor)
	}
	run, err := s.Found.StartAddAll(r.Context(), a, jobs.TriggerManual)
	if err != nil {
		s.fail(w, r, "start adding them", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIAddingAll([]found.AddAllRunning{run})[0])
}

// GetFoundForTitle implements GET /library/found/title.
func (s *Server) GetFoundForTitle(w http.ResponseWriter, r *http.Request, params apigen.GetFoundForTitleParams) {
	if _, ok := requireAdmin(w, r); !ok || !s.foundReady(w) {
		return
	}
	it, ok := s.Found.ForTitle(r.Context(), string(params.Kind), params.TmdbId)
	if !ok {
		s.fail(w, r, "find it on disk", library.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, it)
}

// AddFoundOnDisk implements POST /library/found/{id}/add.
func (s *Server) AddFoundOnDisk(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.foundReady(w) {
		return
	}
	var in apigen.AddFoundOnDiskJSONRequestBody
	if !decode(w, r, &in) {
		return
	}
	a := found.AddInput{}
	if in.TmdbId != nil {
		a.TMDbID = *in.TmdbId
	}
	if in.Mbid != nil {
		a.MBID = *in.Mbid
	}
	if in.ProfileId != nil {
		a.ProfileID = *in.ProfileId
	}
	if in.MoveIntoFolder != nil {
		a.MoveIntoFolder = *in.MoveIntoFolder
	}
	if in.Monitor != nil {
		a.Monitor = *in.Monitor
	}
	res, err := s.Found.Add(r.Context(), id, a)
	if err != nil {
		s.fail(w, r, "add it to the library", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// IgnoreFoundOnDisk implements POST /library/found/{id}/ignore.
func (s *Server) IgnoreFoundOnDisk(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.foundReady(w) {
		return
	}
	var in apigen.IgnoreFoundOnDiskJSONRequestBody
	if !decode(w, r, &in) {
		return
	}
	it, err := s.Found.Ignore(r.Context(), id, in.Ignore)
	if err != nil {
		s.fail(w, r, "change it", err)
		return
	}
	writeJSON(w, http.StatusOK, it)
}

// ScanFoundOnDisk implements POST /library/found/scan ("Look now").
func (s *Server) ScanFoundOnDisk(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok || !s.foundReady(w) {
		return
	}
	job, _, err := s.Jobs.Enqueue(r.Context(), found.JobKind, map[string]any{}, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	if err != nil {
		s.fail(w, r, "queue the look", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(job))
}
