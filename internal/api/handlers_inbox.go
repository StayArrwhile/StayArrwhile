package api

import (
	"net/http"

	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// The music inbox (#93). While it's being built it is off unless
// STAYARR_MUSIC_INBOX=1, and these answer 404.

func (s *Server) inboxReady(w http.ResponseWriter) bool {
	if s.Inbox == nil {
		problem(w, http.StatusNotFound, "The music inbox isn't on", "It is still being built, and is off in this version.",
			"Nothing to do: it arrives in a later version.")
		return false
	}
	return true
}

// ListMusicInbox implements GET /music/inbox.
func (s *Server) ListMusicInbox(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok || !s.inboxReady(w) {
		return
	}
	items, err := s.Inbox.List(r.Context())
	if err != nil {
		s.fail(w, r, "list the music inbox", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// LookInMusicInbox implements POST /music/inbox/look.
func (s *Server) LookInMusicInbox(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok || !s.inboxReady(w) {
		return
	}
	job, _, err := s.Jobs.Enqueue(r.Context(), inbox.LookJob, map[string]any{}, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	if err != nil {
		s.fail(w, r, "queue the look", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(job))
}
