package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// Recover puts right a filing a crash or a restart stopped part-way: its
// unit is still "filing", so nothing of it was recorded (the records and
// the "filed" mark are one transaction). Every file it placed goes back,
// as a failure would have put it back. Run it at start, before any job.
func (s *Service) Recover(ctx context.Context) {
	rows, err := s.DB.Q.ListInboxInState(ctx, StateFiling)
	if err != nil {
		s.Log.Warn("music inbox: look for a filing stopped part-way", "err", err)
		return
	}
	d := s.Disk.orDefaults()
	s.finishFiled(ctx, d)
	for _, row := range rows {
		var j Journal
		if err := json.Unmarshal([]byte(row.PlanJson), &j); err != nil {
			s.Log.Error("music inbox: a filing stopped part-way has no journal; its files are left as they are", "name", row.Name, "err", err)
			continue
		}
		// Which moves happened: a linked file is under both names; a moved
		// one is at its new name and gone from the inbox.
		j.Placed = nil
		for _, m := range j.Moves {
			a, errA := os.Stat(m.From)
			b, errB := os.Stat(m.To)
			switch {
			case errA == nil && errB == nil && os.SameFile(a, b):
				j.Placed = append(j.Placed, Placed{From: m.From, To: m.To, How: "link", Size: a.Size()})
			case errors.Is(errA, fs.ErrNotExist) && errB == nil:
				j.Placed = append(j.Placed, Placed{From: m.From, To: m.To, How: "move", Size: b.Size()})
			}
		}
		n := len(j.Placed)
		s.putBack(d, &j)
		s.restore(ctx, row, j, fmt.Sprintf("A filing was stopped part-way (a restart); its %d placed %s went back, so nothing of it was filed. File it again.",
			n, plural(n, "file", "files")))
		s.Log.Warn("music inbox: a filing stopped part-way was put back", "name", row.Name, "files", n)
	}
}

// finishFiled takes away the inbox names a recorded filing left when it
// was stopped before it could (its files are also under their new names).
func (s *Service) finishFiled(ctx context.Context, d Disk) {
	rows, err := s.DB.Q.ListInboxInState(ctx, StateFiled)
	if err != nil {
		return
	}
	for _, row := range rows {
		var j Journal
		if json.Unmarshal([]byte(row.PlanJson), &j) != nil || j.OriginalsRemoved {
			continue
		}
		s.removeOriginals(ctx, d, row, &j, row.Note)
	}
}

// Undo puts a filed unit's files back in the inbox, within UndoFor, if
// nothing has changed them since: each is still where it was put, the same
// size, and its inbox name is free. Their records go, and the album is
// monitored again only if it was before. An artist the filing added stays
// (Undo never removes an artist); it follows nothing, so nothing downloads.
func (s *Service) Undo(ctx context.Context, id int64) (string, error) {
	row, err := s.DB.Q.GetInboxUnit(ctx, id)
	if err != nil || row.State != StateFiled {
		return "", &Problem{404, "Nothing to undo", "That album wasn't filed from the inbox (or was undone already).", "Look again."}
	}
	var j Journal
	if err := json.Unmarshal([]byte(row.PlanJson), &j); err != nil {
		return "", fmt.Errorf("read the filing: %w", err)
	}
	if s.Clock.Now().Sub(msTime(j.FiledAt)) > UndoFor {
		return "", &Problem{410, "Too late to undo", fmt.Sprintf("Undo lasts %d days after a filing.", int(UndoFor.Hours()/24)), "Move the files yourself."}
	}
	unlock, ok := s.turn(ctx, j.AlbumID)
	if !ok {
		return "", &Problem{409, "Busy right now", "The album's files are being imported or moved right now.", "Undo it once that has finished."}
	}
	defer unlock()
	for _, p := range j.Placed {
		st, err := os.Stat(p.To)
		switch {
		case err != nil:
			return "", &Problem{409, "Changed since", fmt.Sprintf("%s isn't where it was filed any more.", filepath.Base(p.To)), "Move the files yourself."}
		case st.Size() != p.Size:
			return "", &Problem{409, "Changed since", fmt.Sprintf("%s has changed since it was filed.", filepath.Base(p.To)), "Move the files yourself."}
		}
		if _, err := os.Lstat(p.From); err == nil {
			return "", &Problem{409, "Something is in the way", fmt.Sprintf("Something is already at %s in the inbox.", p.From), "Move it aside, then undo."}
		}
		if mf, err := s.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(p.To)); err != nil || mf.ItemID != j.AlbumID {
			return "", &Problem{409, "Changed since", fmt.Sprintf("%s isn't the filed album's file any more.", filepath.Base(p.To)), "Move the files yourself."}
		}
	}
	ctx = context.WithoutCancel(ctx)
	d := s.Disk.orDefaults()
	var back []Placed
	for _, p := range j.Placed {
		if err := os.MkdirAll(filepath.Dir(p.From), 0o755); err != nil { //nolint:gosec // the inbox's own folders
			s.redo(d, back)
			return "", fmt.Errorf("make the inbox folder back: %w", err)
		}
		if err := d.Move(p.To, p.From); err != nil {
			s.redo(d, back)
			return "", &Problem{409, "Not undone", fmt.Sprintf("%s couldn't go back: %v", filepath.Base(p.To), err), "Nothing was moved back. Try again."}
		}
		back = append(back, p)
	}
	note := fmt.Sprintf("Undone: its %d %s are back in the inbox.", len(back), plural(len(back), "file", "files"))
	if j.ArtistAdded {
		note += " The artist the filing added stays in the library, following nothing."
	}
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		for _, p := range back {
			if mf, err := q.GetMediaFileByPath(ctx, filepath.ToSlash(p.To)); err == nil {
				// Its tracks let go of it with it (ON DELETE SET NULL).
				if err := q.DeleteMediaFile(ctx, mf.ID); err != nil {
					return err
				}
			}
		}
		if err := q.SetAlbumMonitored(ctx, dbgen.SetAlbumMonitoredParams{ID: j.AlbumID, Monitored: b2i(j.MonitoredBefore)}); err != nil {
			return err
		}
		data, _ := json.Marshal(map[string]any{"what": "inbox", "undone": true, "unit": row.ID, "label": note})
		if _, err := q.AddHistory(ctx, dbgen.AddHistoryParams{At: s.Clock.Now().UnixMilli(), ItemKind: "album", ItemID: j.AlbumID, ArtistID: j.ArtistID,
			Event: "changed", SourceTitle: row.Name, DataJson: string(data)}); err != nil {
			return err
		}
		return q.SetInboxState(ctx, dbgen.SetInboxStateParams{ID: row.ID, State: StateNew, Note: note})
	})
	if err != nil {
		s.redo(d, back)
		return "", fmt.Errorf("record the undo: %w", err)
	}
	s.Log.Info("music inbox: a filing undone", "name", row.Name, "files", len(back))
	s.changed()
	return note, nil
}

func msTime(ms int64) time.Time { return time.UnixMilli(ms) }

// redo files again what an Undo had moved back, when the Undo fails.
func (s *Service) redo(d Disk, back []Placed) {
	for i := len(back) - 1; i >= 0; i-- {
		if err := d.Move(back[i].From, back[i].To); err != nil {
			s.Log.Error("music inbox: an undo failed half-way and a file couldn't go back to the library; it is in the inbox", "file", back[i].From, "err", err)
		}
	}
}
