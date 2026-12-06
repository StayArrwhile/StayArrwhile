package api

import (
	"context"
	"net/http"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/bulk"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// F29 (v0.4.1): select many titles and change them together. Every
// change is planned first (dryRun: the confirm dialog's words), then made.

// BulkFilms implements POST /films/bulk.
func (s *Server) BulkFilms(w http.ResponseWriter, r *http.Request) { s.bulk(w, r, bulk.Films) }

// BulkSeries implements POST /series/bulk.
func (s *Server) BulkSeries(w http.ResponseWriter, r *http.Request) { s.bulk(w, r, bulk.Series) }

// BulkArtists implements POST /music/artists/bulk.
func (s *Server) BulkArtists(w http.ResponseWriter, r *http.Request) { s.bulk(w, r, bulk.Artists) }

func (s *Server) bulk(w http.ResponseWriter, r *http.Request, kind string) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if s.Bulk == nil {
		problem(w, http.StatusServiceUnavailable, "Bulk changes aren't set up", "This server was started without them.", "Restart StayArrwhile.")
		return
	}
	var in apigen.BulkInput
	if !decode(w, r, &in) {
		return
	}
	c := in.Change
	req := bulk.Request{Kind: kind, DryRun: in.DryRun != nil && *in.DryRun, Change: bulk.Change{Action: string(c.Action), Monitored: c.Monitored}}
	if c.ProfileId != nil {
		req.Change.ProfileID = *c.ProfileId
	}
	if c.SubtitleMode != nil {
		req.Change.SubtitleMode = string(*c.SubtitleMode)
	}
	if c.SubtitleProfileId != nil {
		req.Change.SubtitleProfileID = *c.SubtitleProfileId
	}
	if c.DeleteFiles != nil {
		req.Change.DeleteFiles = *c.DeleteFiles
	}
	if c.RootFolderId != nil {
		req.Change.RootFolderID = *c.RootFolderId
	}
	if in.Confirm != nil {
		req.Confirm = *in.Confirm
	}
	if in.Ids != nil {
		req.IDs = *in.Ids
	}
	if f := in.Filter; f != nil && len(req.IDs) == 0 {
		q := library.PageQuery{Now: s.Clock.Now().UnixMilli(), Search: deref(f.Search), Genre: deref(f.Genre)}
		if f.State != nil {
			q.State = string(*f.State)
		}
		if f.ProfileId != nil {
			q.ProfileID = *f.ProfileId
		}
		if f.QualityId != nil {
			q.QualityID = *f.QualityId
		}
		if f.Fit != nil {
			q.Fit = string(*f.Fit)
		}
		req.Filter = &q
	}
	res, err := s.Bulk.Run(r.Context(), req)
	if err != nil {
		s.fail(w, r, "change the titles", err)
		return
	}
	s.afterBulk(r.Context(), res)
	writeJSON(w, http.StatusOK, res)
}

// UndoBulk implements POST /bulk/undo.
func (s *Server) UndoBulk(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	var in apigen.UndoBulkJSONRequestBody
	if !decode(w, r, &in) {
		return
	}
	if s.Bulk == nil {
		problem(w, http.StatusGone, "Too late to undo", "Undo lasts a few minutes after a change.", "Make the change again the other way.")
		return
	}
	res, err := s.Bulk.Undo(r.Context(), in.Token)
	if err != nil {
		s.fail(w, r, "undo the change", err)
		return
	}
	s.afterBulk(r.Context(), res)
	writeJSON(w, http.StatusOK, res)
}

// afterBulk follows a bulk change: films or series moved to another
// profile (or back, undone) have their files scored and checked again
// against it. Other changes leave the files' verdicts as they are.
func (s *Server) afterBulk(ctx context.Context, res bulk.Result) {
	if res.Done && res.Changes > 0 && res.Action == bulk.ActProfile && res.Kind != bulk.Artists && s.Profiles != nil {
		s.Profiles.FilesChanged(ctx)
	}
}
