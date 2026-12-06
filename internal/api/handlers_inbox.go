package api

import (
	"errors"
	"net/http"
	"strings"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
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

// inboxFail answers an inbox refusal in its own words, else as any error.
func (s *Server) inboxFail(w http.ResponseWriter, r *http.Request, what string, err error) {
	var p *inbox.Problem
	if errors.As(err, &p) {
		problem(w, p.Status, p.Title, p.Detail, p.Fix)
		return
	}
	s.fail(w, r, what, err)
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
	writeJSON(w, http.StatusOK, map[string]any{"mode": s.Inbox.Mode(r.Context()), "items": items})
}

// LookInMusicInbox implements POST /music/inbox/look.
func (s *Server) LookInMusicInbox(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok || !s.inboxReady(w) {
		return
	}
	s.queueInboxJob(w, r, inbox.LookJob, map[string]any{})
}

// inboxFiles says whether filing is on: Off refuses it (the jobs refuse
// too, for one queued before), while Undo and Ignore still work.
func (s *Server) inboxFiles(w http.ResponseWriter, r *http.Request) bool {
	if s.Inbox.Mode(r.Context()) == inbox.Off {
		p := inbox.OffProblem()
		problem(w, p.Status, p.Title, p.Detail, p.Fix)
		return false
	}
	return true
}

// FileSureFromMusicInbox implements POST /music/inbox/file-sure.
func (s *Server) FileSureFromMusicInbox(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok || !s.inboxReady(w) || !s.inboxFiles(w, r) {
		return
	}
	s.queueInboxJob(w, r, inbox.FileSureJob, map[string]any{})
}

// FileFromMusicInbox implements POST /music/inbox/{id}/file: a job, since
// filing looks the album up again on MusicBrainz and moves its files, and
// must run to its end whether or not the browser waits. The match picked
// is named by its release group and artist, as the owner saw it, never by
// its place in a list that a fresh look-up may order differently.
func (s *Server) FileFromMusicInbox(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.inboxReady(w) {
		return
	}
	var in apigen.FileFromMusicInboxJSONRequestBody
	if !decodeOptional(w, r, &in) {
		return
	}
	a := inbox.FileArgs{ID: id}
	if in.GroupMbid != nil {
		a.GroupMBID = strings.TrimSpace(*in.GroupMbid)
	}
	if in.ArtistMbid != nil {
		a.ArtistMBID = strings.TrimSpace(*in.ArtistMbid)
	}
	if (a.GroupMBID == "") != (a.ArtistMBID == "") {
		problem(w, http.StatusBadRequest, "Half a match", "A picked match needs both its groupMbid and its artistMbid.",
			"Send both, from one of the album's guesses, or neither to file it as its best guess.")
		return
	}
	if !s.inboxFiles(w, r) {
		return
	}
	if _, err := s.Inbox.DB.Q.GetInboxUnit(r.Context(), id); err != nil {
		problem(w, http.StatusNotFound, "Not in the inbox", "That album isn't in the music inbox (any more).", "Look in the inbox again.")
		return
	}
	s.queueInboxJob(w, r, inbox.FileJob, a)
}

func (s *Server) queueInboxJob(w http.ResponseWriter, r *http.Request, kind string, args any) {
	job, _, err := s.Jobs.Enqueue(r.Context(), kind, args, jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10})
	if err != nil {
		s.fail(w, r, "queue it", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toAPIJob(job))
}

// IgnoreInMusicInbox implements POST /music/inbox/{id}/ignore.
func (s *Server) IgnoreInMusicInbox(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.inboxReady(w) {
		return
	}
	// "ignore" is required: left out, it would read as "bring it back".
	var in struct {
		Ignore *bool `json:"ignore"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Ignore == nil {
		problem(w, http.StatusBadRequest, "Ignore or bring back?", `The body needs "ignore": true to ignore the album, or false to bring it back.`,
			`Send {"ignore": true} or {"ignore": false}.`)
		return
	}
	it, err := s.Inbox.Ignore(r.Context(), id, *in.Ignore)
	if err != nil {
		s.inboxFail(w, r, "change it", err)
		return
	}
	writeJSON(w, http.StatusOK, it)
}

// UndoMusicInboxFiling implements POST /music/inbox/{id}/undo.
func (s *Server) UndoMusicInboxFiling(w http.ResponseWriter, r *http.Request, id int64) {
	if _, ok := requireAdmin(w, r); !ok || !s.inboxReady(w) {
		return
	}
	summary, err := s.Inbox.Undo(r.Context(), id)
	if err != nil {
		s.inboxFail(w, r, "undo the filing", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": summary})
}
