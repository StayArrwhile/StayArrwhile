package api

import (
	"errors"
	"net/http"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/autopilot"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
)

// Left in the download folder (v0.4.3, item 124).

type leftoversView struct {
	downloads.Leftovers
	Mode string `json:"mode"`
}

// GetLeftovers implements GET /downloads/leftovers.
func (s *Server) GetLeftovers(w http.ResponseWriter, r *http.Request, params apigen.GetLeftoversParams) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	found, err := s.Downloads.FindLeftovers(r.Context(), params.Fresh != nil && *params.Fresh)
	if err != nil {
		s.fail(w, r, "look at the download folders", err)
		return
	}
	mode := autopilot.Defaults().Leftovers.Mode
	if s.Autopilot != nil {
		mode = s.Autopilot.Load(r.Context()).Leftovers.Mode
	}
	writeJSON(w, http.StatusOK, leftoversView{Leftovers: found, Mode: mode})
}

// RemoveLeftovers implements POST /downloads/leftovers/remove.
func (s *Server) RemoveLeftovers(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.RemoveLeftoversJSONBody
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	var removed, kept []downloads.Leftover
	var err error
	switch {
	case in.Imported != nil && *in.Imported:
		removed, kept, err = s.Downloads.RemoveImportedLeftovers(ctx, "a person")
	case in.Path != nil && *in.Path != "":
		var l downloads.Leftover
		if l, err = s.Downloads.RemoveLeftover(ctx, *in.Path); err == nil {
			removed = []downloads.Leftover{l}
		}
	default:
		problem(w, http.StatusUnprocessableEntity, "Nothing chosen", "Say which leftover to delete, or all the imported ones.", "Pick Remove on a row, or Remove all imported.")
		return
	}
	if errors.Is(err, downloads.ErrNotLeftover) {
		problem(w, http.StatusNotFound, "Not left over any more", "It isn't in the download folders' leftovers now: a download may be using it, or it is gone.", "Look again.")
		return
	}
	var keptNow *downloads.KeptError
	if errors.As(err, &keptNow) {
		// Changed since the look: kept on purpose, nothing failed.
		problem(w, http.StatusUnprocessableEntity, "Kept for now", keptNow.Name+" was kept, because "+keptNow.Why+".", "Look again.")
		return
	}
	if err != nil && len(removed) == 0 {
		problem(w, http.StatusUnprocessableEntity, "Couldn't delete it", err.Error(), "Check StayArrwhile may delete in that folder, or delete it by hand.")
		return
	}
	if err != nil {
		s.Log.Warn("delete leftovers in the download folder", "removed", len(removed), "err", err)
	}
	var freed int64
	for _, l := range removed {
		freed += l.Size
	}
	if removed == nil {
		removed = []downloads.Leftover{}
	}
	if kept == nil {
		kept = []downloads.Leftover{}
	}
	// Kept: imported ones that wait, each with why and until when (item 154).
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed, "kept": kept, "freed": freed})
}
