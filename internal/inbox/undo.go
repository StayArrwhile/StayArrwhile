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
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
)

// begin counts a filing or an Undo in, unless the service is stopping.
func (s *Service) begin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.inflight.Add(1)
	return true
}

// Close lets the filings and Undos under way finish (their files can't
// stop half-way), and starts no more. Call it before the database closes.
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.inflight.Wait()
}

// putBack undoes what place did, file by file, newest first (takeBack),
// then takes away the folders it made, while empty.
func (s *Service) putBack(d Disk, j *Journal) {
	for i := len(j.Placed) - 1; i >= 0; i-- {
		s.takeBack(d, j.Placed[i])
	}
	for i := len(j.MadeFolders) - 1; i >= 0; i-- {
		_ = os.Remove(j.MadeFolders[i]) // only while empty
	}
	j.Placed = nil
}

// takeBack undoes one placement, telling the file by its size and time as
// it left: a new name whose source is still in the inbox goes (a link, a
// copy a share made of one, or a placeholder a stopped move claimed); a
// file that was moved goes back. Anything else at the new name isn't this
// filing's, and stays.
func (s *Service) takeBack(d Disk, p Placed) {
	src, errA := os.Lstat(p.From)
	dst, errB := os.Lstat(p.To)
	switch {
	case errB != nil:
		// Nothing at the new name: it never got there.
	case errA == nil && p.is(src) && (p.is(dst) || fsx.LeftClaim(dst)):
		if err := d.Remove(p.To); err != nil {
			s.Log.Error("music inbox: couldn't take a filed name back; the file is under both names", "to", p.To, "err", err)
		}
	case errors.Is(errA, fs.ErrNotExist) && p.is(dst):
		if err := d.Move(p.To, p.From); err != nil {
			s.Log.Error("music inbox: couldn't put a file back in the inbox; it is kept where it was put", "file", p.To, "inbox", p.From, "err", err)
		}
	default:
		s.Log.Warn("music inbox: the file at a filed name isn't the one that left the inbox; it is left alone", "file", p.To)
	}
}

// restore puts the unit back as it was before the filing, saying why.
func (s *Service) restore(ctx context.Context, row dbgen.MusicInbox, j Journal, why string) {
	j.Placed, j.MadeFolders, j.Placing = nil, nil, false
	state := j.PreviousState
	if state == "" {
		state = StateNew // claimed, stopped before its journal: looked at again
	}
	if err := s.journal(ctx, row.ID, state, why, j); err != nil {
		s.Log.Error("music inbox: couldn't mark a filing put back", "name", row.Name, "err", err)
	}
	s.changed()
}

// Recover puts right what a stop (a crash, a restart) left part-way, at
// the start of the server, before any job runs: a filing still "filing"
// (nothing of it was recorded: the records and the "filed" mark are one
// transaction) has every file it placed put back, from its journal; an
// Undo still "undoing" has its files filed again, as they were; a filed
// unit whose inbox names weren't all removed has them removed.
func (s *Service) Recover(ctx context.Context) {
	d := s.Disk.orDefaults()
	s.finishFiled(ctx, d)
	filing, err := s.DB.Q.ListInboxInState(ctx, StateFiling)
	if err != nil {
		s.Log.Warn("music inbox: look for a filing stopped part-way", "err", err)
	}
	for _, row := range filing {
		var j Journal
		if err := json.Unmarshal([]byte(row.PlanJson), &j); err != nil {
			s.Log.Error("music inbox: a filing stopped part-way has no journal; its files are left as they are", "name", row.Name, "err", err)
			continue
		}
		n := len(j.Placed)
		s.putBack(d, &j)
		s.restore(ctx, row, j, fmt.Sprintf("A filing was stopped part-way (a restart); its %d placed %s went back, so nothing of it was filed. File it again.",
			n, plural(n, "file", "files")))
		s.Log.Warn("music inbox: a filing stopped part-way was put back", "name", row.Name, "files", n)
	}
	undoing, err := s.DB.Q.ListInboxInState(ctx, StateUndoing)
	if err != nil {
		s.Log.Warn("music inbox: look for an Undo stopped part-way", "err", err)
	}
	for _, row := range undoing {
		s.refileStopped(ctx, d, row)
	}
}

// refileStopped puts an Undo a stop left part-way back as it was: every
// file it had moved to the inbox goes back to its filed name, and the unit
// is filed again (its records were never removed: that is the Undo's last
// step, in one transaction).
func (s *Service) refileStopped(ctx context.Context, d Disk, row dbgen.MusicInbox) {
	var j Journal
	if err := json.Unmarshal([]byte(row.PlanJson), &j); err != nil {
		s.Log.Error("music inbox: an Undo stopped part-way has no journal; its files are left as they are", "name", row.Name, "err", err)
		return
	}
	stuck := 0
	for _, p := range j.Placed {
		if !s.refile(d, p) {
			stuck++
		}
	}
	note := "An Undo was stopped part-way (a restart); its files went back to the library, as filed. Undo it again if you want."
	if stuck > 0 {
		note = fmt.Sprintf("An Undo was stopped part-way (a restart); %d %s couldn't go back to the library and %s in the inbox.",
			stuck, plural(stuck, "file", "files"), plural(stuck, "is", "are"))
	}
	if _, err := s.DB.Q.SetInboxStateIf(ctx, dbgen.SetInboxStateIfParams{ID: row.ID, State: StateFiled, Note: note, Was: StateUndoing}); err != nil {
		s.Log.Error("music inbox: mark an Undo put back", "name", row.Name, "err", err)
	}
	s.Log.Warn("music inbox: an Undo stopped part-way was put back", "name", row.Name, "stuck", stuck)
	s.changed()
}

// refile moves one file an Undo had put in the inbox back to its filed
// name; true when it is there.
func (s *Service) refile(d Disk, p Placed) bool {
	src, errA := os.Lstat(p.From)
	dst, errB := os.Lstat(p.To)
	switch {
	case errB == nil && p.is(dst):
		// Never left. A move back stopped inside its claim can have left an
		// empty, marked placeholder at the inbox name: it goes, so the inbox
		// isn't left with a stray that changes the album's stamp.
		if errA == nil && fsx.LeftClaim(src) {
			if err := d.Remove(p.From); err != nil {
				s.Log.Warn("music inbox: couldn't remove a placeholder a stopped Undo left in the inbox", "file", p.From, "err", err)
			}
		}
		return true
	case errA == nil && p.is(src) && (errors.Is(errB, fs.ErrNotExist) || errB == nil && fsx.LeftClaim(dst)):
		if errB == nil {
			_ = d.Remove(p.To) // the placeholder a stopped move claimed
		}
		if err := d.Move(p.From, p.To); err != nil {
			s.Log.Error("music inbox: an Undo stopped part-way, and a file couldn't go back to the library; it is in the inbox", "file", p.From, "err", err)
			return false
		}
		return true
	default:
		s.Log.Error("music inbox: an Undo stopped part-way, and a file is neither where it was filed nor in the inbox as it was", "file", p.To)
		return false
	}
}

// finishFiled takes away the inbox names a recorded filing left when it
// was stopped, or couldn't remove, before (its files are also under their
// new names).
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
// size and time, still the record the filing made, and its inbox name is
// free. Their records go, and the album is monitored again only if it was
// before. An artist the filing added stays (Undo never removes an artist);
// it follows nothing, so nothing downloads.
func (s *Service) Undo(ctx context.Context, id int64) (string, error) {
	if !s.begin() {
		return "", errStopping
	}
	defer s.inflight.Done()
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
	if err := s.undoable(ctx, j); err != nil {
		return "", err
	}
	if n, err := s.DB.Q.ClaimInboxUndo(ctx, dbgen.ClaimInboxUndoParams{ID: row.ID, Note: "Being undone"}); err != nil || n == 0 {
		return "", &Problem{409, "Being undone", "It is being undone right now, or was undone already.", "Look again in a moment."}
	}
	// From here a cancel waits for the end; a stop is put right at the
	// next start (refileStopped).
	ctx = context.WithoutCancel(ctx)
	d := s.Disk.orDefaults()
	asWas := func(back []Placed) {
		s.redo(d, back)
		if _, err := s.DB.Q.SetInboxStateIf(ctx, dbgen.SetInboxStateIfParams{ID: row.ID, State: StateFiled, Note: row.Note, Was: StateUndoing}); err != nil {
			s.Log.Error("music inbox: mark an Undo that didn't happen", "name", row.Name, "err", err)
		}
	}
	var back []Placed
	for _, p := range j.Placed {
		if err := os.MkdirAll(filepath.Dir(p.From), 0o755); err != nil { //nolint:gosec // the inbox's own folders
			asWas(back)
			return "", fmt.Errorf("make the inbox folder back: %w", err)
		}
		if err := d.Move(p.To, p.From); err != nil {
			asWas(back)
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
			// Its tracks let go of it with it (ON DELETE SET NULL).
			if err := q.DeleteMediaFile(ctx, p.MediaFileID); err != nil {
				return err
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
		// Its key back, while no unit dropped since has it.
		if _, err := q.SetInboxUnitKey(ctx, dbgen.SetInboxUnitKeyParams{ID: row.ID, UnitKey: j.UnitKey}); err != nil {
			return err
		}
		return q.SetInboxState(ctx, dbgen.SetInboxStateParams{ID: row.ID, State: StateNew, Note: note})
	})
	if err != nil {
		asWas(back)
		return "", fmt.Errorf("record the undo: %w", err)
	}
	s.Log.Info("music inbox: a filing undone", "name", row.Name, "files", len(back))
	s.changed()
	return note, nil
}

// undoable checks, before anything moves, that every filed file is as it
// was filed and its inbox name is free.
func (s *Service) undoable(ctx context.Context, j Journal) error {
	changed := func(what string) error {
		return &Problem{409, "Changed since", what, "Move the files yourself."}
	}
	for _, p := range j.Placed {
		st, err := os.Lstat(p.To)
		switch {
		case err != nil:
			return changed(fmt.Sprintf("%s isn't where it was filed any more.", filepath.Base(p.To)))
		case !p.is(st):
			return changed(fmt.Sprintf("%s has changed since it was filed.", filepath.Base(p.To)))
		}
		if _, err := os.Lstat(p.From); err == nil {
			return &Problem{409, "Something is in the way", fmt.Sprintf("Something is already at %s in the inbox.", p.From), "Move it aside, then undo."}
		}
		if mf, err := s.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(p.To)); err != nil || mf.ID != p.MediaFileID {
			return changed(fmt.Sprintf("%s isn't the record the filing made any more.", filepath.Base(p.To)))
		}
	}
	return nil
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
