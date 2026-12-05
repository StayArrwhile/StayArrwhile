package requests

import (
	"context"
	"fmt"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Undo returns a decided request to pending. A title this request added
// to the library is removed again if nothing has been downloaded for it
// yet (files are never deleted).
func (s *Service) Undo(ctx context.Context, actor users.User, id int64) (View, error) {
	if !s.canDecide(actor) {
		return View{}, problem(403, "Not available to your account", "Only the owner and admins can undo a decision.", "Ask the owner.")
	}
	r, err := s.get(ctx, id)
	if err != nil {
		return View{}, err
	}
	if r.Status == Pending {
		return s.View(ctx, actor, r)
	}
	if r.Status == Available {
		return View{}, problem(409, "Already available", r.Title+" is already on disk, so the decision can't be undone.", "")
	}
	// What this request added is removed after the request itself is back
	// to pending: the reset is a compare-and-set, and removing the title
	// first would let its own "item deleted" event change the request under
	// it (v0.2.3, hardening R4).
	removeAdded := func() error { return nil }
	// The title is removed in its turn, taken before the request changes
	// (item 156 M-3, F35): while it is being moved, nothing is undone.
	unlock := func() {}
	defer func() { unlock() }()
	turn := func(take func(context.Context, int64) (func(), error), id int64) error {
		u, err := take(ctx, id)
		if err != nil {
			return err
		}
		unlock = u
		return nil
	}
	if r.AddedItem != 0 && r.ItemID != nil {
		switch r.Kind {
		case "film":
			if f, err := s.Films.Get(ctx, *r.ItemID); err == nil && f.FileID == nil {
				if dl, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "film", ItemID: f.ID}); err == nil {
					return View{}, problem(409, "Already downloading", fmt.Sprintf("%s is downloading (%s), so it stays.", r.Title, dl.Title), "Remove the download in Activity first.")
				}
				if err := turn(s.Films.Removing, f.ID); err != nil {
					return View{}, err
				}
				// Read again in the turn (item 181c): an import that ended while
				// the turn was awaited gave it a file, and then it stays; a
				// download that started meanwhile keeps it too.
				now, err := s.Films.Get(ctx, f.ID)
				if err != nil || now.FileID != nil {
					break
				}
				if dl, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "film", ItemID: f.ID}); err == nil {
					return View{}, problem(409, "Already downloading", fmt.Sprintf("%s is downloading (%s), so it stays.", r.Title, dl.Title), "Remove the download in Activity first.")
				}
				removeAdded = func() error { _, err := s.Films.Delete(ctx, f.ID); return err }
			}
		case "series":
			if sr, err := s.Series.Get(ctx, *r.ItemID); err == nil {
				eps, _ := s.DB.Q.ListEpisodes(ctx, sr.ID)
				hasFile := false
				for _, e := range eps {
					if e.FileID != nil {
						hasFile = true
					}
				}
				// As for films: a series whose download is on its way stays
				// (removing it left the download with nowhere to import,
				// item 134 R10-2).
				if dl, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "series", ItemID: sr.ID}); err == nil && !hasFile {
					return View{}, problem(409, "Already downloading", fmt.Sprintf("%s is downloading (%s), so it stays.", r.Title, dl.Title), "Remove the download in Activity first.")
				}
				if !hasFile {
					if err := turn(s.Series.Removing, sr.ID); err != nil {
						return View{}, err
					}
					// Read again in the turn (item 181c), as for films.
					eps, _ = s.DB.Q.ListEpisodes(ctx, sr.ID)
					for _, e := range eps {
						if e.FileID != nil {
							hasFile = true
						}
					}
					if hasFile {
						break
					}
					if dl, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "series", ItemID: sr.ID}); err == nil {
						return View{}, problem(409, "Already downloading", fmt.Sprintf("%s is downloading (%s), so it stays.", r.Title, dl.Title), "Remove the download in Activity first.")
					}
					removeAdded = func() error { _, err := s.Series.Delete(ctx, sr.ID); return err }
				}
			}
		}
	}
	if n, err := s.DB.Q.ResetRequest(ctx, dbgen.ResetRequestParams{Now: s.Clock.Now().UnixMilli(), ID: r.ID, FromStatus: r.Status}); err != nil {
		return View{}, fmt.Errorf("undo: %w", err)
	} else if n == 0 {
		return View{}, problem(409, "It changed meanwhile", r.Title+" moved on while you were undoing it (it may have just arrived).", "Reload Requests to see where it is now.")
	}
	if err := removeAdded(); err != nil {
		return View{}, err
	}
	s.Log.Info("request decision undone", "request_id", r.ID, "by", actor.ID)
	r, _ = s.DB.Q.GetRequest(ctx, r.ID)
	s.publish(EventChanged, r, nil)
	return s.View(ctx, actor, r)
}
