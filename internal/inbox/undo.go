package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
// then takes away the folders it made, while empty. The files it couldn't
// put back stay in the journal (with the folders made); it says where
// each of them is. A file found in neither place is never taken for put
// back (a share that went away reads as "not there"): it stays in the
// journal, said to be missing. A find counts only in a retry (putting
// right a unit that failed or was stopped earlier) with the music folder
// and the inbox there (here, asked after the file is read), and the file
// is let go only at its second such find in a row, the folders asked again
// right before.
func (s *Service) putBack(d Disk, j *Journal, retry bool, here func() bool) []string {
	var kept []Placed
	var where []string
	for i := len(j.Placed) - 1; i >= 0; i-- {
		p := j.Placed[i]
		w := ""
		switch {
		case inNeither(d, p):
			if retry && here() {
				if p.Missing >= 1 && here() {
					s.Log.Warn("music inbox: a file a filing couldn't put back was in neither place twice; it is let go", "file", p.From)
					continue
				}
				p.Missing++
			}
			w = fmt.Sprintf("%s is in neither the inbox nor %s (its share away? moved or deleted?); if it is gone for good, it is let go once it is found missing twice", filepath.Base(p.From), p.To)
		default:
			p.Missing = 0
			w = s.takeBack(d, p)
		}
		if w != "" {
			kept = append([]Placed{p}, kept...)
			where = append([]string{w}, where...)
		}
	}
	for i := len(j.MadeFolders) - 1; i >= 0; i-- {
		_ = os.Remove(j.MadeFolders[i]) // only while empty
	}
	j.Placed = kept
	return where
}

// inNeither says whether a placed file is at neither its new name nor its
// inbox name.
func inNeither(d Disk, p Placed) bool {
	_, errA := d.Lstat(p.From)
	_, errB := d.Lstat(p.To)
	return errors.Is(errA, fs.ErrNotExist) && errors.Is(errB, fs.ErrNotExist)
}

// rootsHere says whether a unit's music root folder and its inbox are
// there. A share not mounted yet (its mount point there, empty) holds
// neither the inbox nor the library's folders, and a file "not there"
// then says nothing: putting right waits until they are.
func (s *Service) rootsHere(ctx context.Context, row dbgen.MusicInbox) bool {
	return s.rootsCheck(ctx, row)()
}

// rootsCheck reads a unit's music root folder once and gives a check of
// whether it and its inbox are there, to ask again at each step.
func (s *Service) rootsCheck(ctx context.Context, row dbgen.MusicInbox) func() bool {
	root, err := s.DB.Q.GetRootFolder(ctx, row.RootFolderID)
	if err != nil {
		return func() bool { return false }
	}
	dirs := []string{filepath.FromSlash(root.Path), s.InboxOf(root.Path)}
	return func() bool {
		for _, dir := range dirs {
			if st, err := os.Stat(dir); err != nil || !st.IsDir() {
				return false
			}
		}
		return true
	}
}

// takeBack undoes one placement, telling the file by its size and time as
// it left: a new name goes only while the inbox name still holds the file
// (the same file, or both as it left: a link, a copy a share made of one),
// or it is a placeholder a stopped move claimed; a file that was moved
// goes back. A new name that is the only name left of the file as it left
// (its inbox name replaced or changed since) stays, said to be there.
// Anything else at the new name isn't this filing's, and stays. It says
// where the file is when it couldn't be put back ("" when it was, or
// never left).
func (s *Service) takeBack(d Disk, p Placed) string {
	name := filepath.Base(p.To)
	src, errA := d.Lstat(p.From)
	dst, errB := d.Lstat(p.To)
	switch {
	case errors.Is(errB, fs.ErrNotExist):
		return "" // nothing at the new name: it never got there
	case errB != nil:
		return fmt.Sprintf("%s may be at %s (it couldn't be read there)", name, p.To)
	case errA == nil && (fsx.Same(src, dst) || p.is(src) && (p.is(dst) || fsx.LeftClaim(dst))):
		// The inbox name holds the file: the new name goes.
		if err := d.Remove(p.To); err != nil {
			s.Log.Error("music inbox: couldn't take a filed name back; the file is under both names", "to", p.To, "err", err)
			return fmt.Sprintf("%s is at %s as well as in the inbox", name, p.To)
		}
		return ""
	case !p.is(dst):
		if errA == nil {
			s.Log.Warn("music inbox: the file at a filed name isn't the one that left the inbox; it is left alone", "file", p.To)
			return "" // the inbox name holds a file; the new name's isn't this one
		}
		s.Log.Error("music inbox: a file isn't in the inbox, and the file at its filed name isn't it as it left", "file", p.To)
		return fmt.Sprintf("%s is not in the inbox, and the file at %s is not it as it left", name, p.To)
	case errors.Is(errA, fs.ErrNotExist):
		_ = os.MkdirAll(filepath.Dir(p.From), 0o755) //nolint:gosec // the inbox folder it came from, if it went meanwhile
		if err := d.Move(p.To, p.From); err != nil {
			s.Log.Error("music inbox: couldn't put a file back in the inbox; it is kept where it was put", "file", p.To, "inbox", p.From, "err", err)
			return fmt.Sprintf("%s is at %s", name, p.To)
		}
		return ""
	case errA == nil:
		// The new name is the only name of the file as it left: its inbox
		// name holds another file now (replaced, or changed, since).
		s.Log.Warn("music inbox: a filed name is the only copy of the file as it left; its inbox name changed since, so it stays", "file", p.To, "inbox", p.From)
		return fmt.Sprintf("%s, as it left the inbox, is at %s; the file at its inbox name changed since, so keep the one you want", name, p.To)
	default:
		return fmt.Sprintf("%s is at %s (its inbox name couldn't be read)", name, p.To)
	}
}

// stuckLine says where each file that couldn't be put back is.
func stuckLine(where []string, back string) string {
	n := len(where)
	return fmt.Sprintf("%d %s couldn't be put back %s: %s.", n, plural(n, "file", "files"), back, strings.Join(where, "; "))
}

const (
	putBackLater = "StayArrwhile puts them back once it can: at its next start, and at each look while the inbox is on; or move them back into the inbox yourself."
	refileLater  = "StayArrwhile files them again once it can: at its next start, and at each look while the inbox is on; or move them back to where they were filed yourself."
)

// putBackOrKeep puts back what a filing placed, then the unit as it was
// before, with note. Files it couldn't put back keep the unit "failed",
// its journal holding them and its note saying why, then where each is,
// until a look or a start puts them back (putRightFailed). more ends
// either note.
func (s *Service) putBackOrKeep(ctx context.Context, d Disk, row dbgen.MusicInbox, j *Journal, why, note, more string) []string {
	return s.putBackOr(ctx, d, row, j, false, why, note, more)
}

// putBackOr is putBackOrKeep, retry as putBack's.
func (s *Service) putBackOr(ctx context.Context, d Disk, row dbgen.MusicInbox, j *Journal, retry bool, why, note, more string) []string {
	left := s.putBack(d, j, retry, s.rootsCheck(ctx, row))
	if len(left) == 0 {
		s.restore(ctx, row, *j, note+more)
		return nil
	}
	j.Placing = false
	s.keepFailed(ctx, row, *j, why+", and "+stuckLine(left, "in the inbox")+" "+putBackLater+more)
	return left
}

// notAllBack is a filing that failed and couldn't put every file back.
func notAllBack(detail string, where []string, more string) *Problem {
	return &Problem{409, "Not filed, and not all put back", detail + " " + stuckLine(where, "in the inbox") + more, putBackLater}
}

// keepFailed marks a unit "failed", with the journal naming the files
// that aren't where they should be.
func (s *Service) keepFailed(ctx context.Context, row dbgen.MusicInbox, j Journal, note string) {
	s.Log.Error("music inbox: files couldn't be put back", "name", row.Name, "note", note)
	if err := s.journal(ctx, row.ID, StateFailed, note, j); err != nil {
		s.Log.Error("music inbox: couldn't note the files that couldn't be put back", "name", row.Name, "err", err)
	}
	s.changed()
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
	s.seen(ctx, row.ID)
	s.changed()
}

// seen counts a unit leaving filing (or failed) as seen now, so a look
// under way doesn't forget it: it was never listed by that look's key.
func (s *Service) seen(ctx context.Context, id int64) {
	if err := s.DB.Q.SetInboxSeen(context.WithoutCancel(ctx), dbgen.SetInboxSeenParams{ID: id, Now: s.Clock.Now().UnixMilli()}); err != nil {
		s.Log.Warn("music inbox: note a unit seen", "id", id, "err", err)
	}
}

// Recover puts right what a stop (a crash, a restart) or a failure left
// part-way, at the start of the server, before any job runs: a filing
// still "filing" (nothing of it was recorded: the records and the "filed"
// mark are one transaction) has every file it placed put back, from its
// journal; an Undo still "undoing" has its files filed again, as they
// were; a "failed" unit has its files put back, or filed again, as the
// failure couldn't (putRightFailed, which each look runs too); a filed
// unit whose inbox names weren't all removed has them removed. A unit
// whose music folder or inbox isn't there (a share not mounted yet) is
// left as it is; a stopped one becomes "failed", kept, so the first look
// once they are there puts it right.
func (s *Service) Recover(ctx context.Context) {
	d := s.Disk.orDefaults()
	s.finishFiled(ctx, d)
	for _, row := range s.inState(ctx, StateFiling) {
		j, ok := s.journalOf(row)
		if !ok {
			continue
		}
		if !s.rootsHere(ctx, row) {
			s.awaitRoots(ctx, row, j, false, "A filing was stopped part-way (a restart)")
			continue
		}
		n := len(j.Placed)
		left := s.putBackOr(ctx, d, row, &j, true, "A filing was stopped part-way (a restart)",
			fmt.Sprintf("A filing was stopped part-way (a restart); its %d placed %s went back, so nothing of it was filed. File it again.", n, plural(n, "file", "files")), "")
		s.Log.Warn("music inbox: a filing stopped part-way was put back", "name", row.Name, "files", n, "not_put_back", len(left))
	}
	for _, row := range s.inState(ctx, StateUndoing) {
		j, ok := s.journalOf(row)
		switch {
		case !ok:
		case !s.rootsHere(ctx, row):
			s.awaitRoots(ctx, row, j, true, "An Undo was stopped part-way (a restart)")
		default:
			s.refileAll(ctx, d, row, j, "An Undo was stopped part-way (a restart)",
				"An Undo was stopped part-way (a restart); its files went back to the library, as filed. Undo it again if you want.")
		}
	}
	s.putRightFailed(ctx, d, "at this start")
}

// awaitRoots keeps a stopped filing or Undo whose music folder or inbox
// isn't there, journal and all, as "failed": the first look once they are
// there puts it right.
func (s *Service) awaitRoots(ctx context.Context, row dbgen.MusicInbox, j Journal, undo bool, why string) {
	j.Placing, j.UndoFailed = false, undo
	s.keepFailed(ctx, row, j, why+", and its music folder or inbox wasn't there (a share not mounted yet?); it is put right once it is: at the next start, or the next look while the inbox is on.")
}

// putRightFailed tries again, at a start or a look ("when"), what failed
// units' journals name: the files a failed filing couldn't put back go back
// to the inbox, the files a failed Undo couldn't file again go back to the
// library. Each in its album's turn (one that can't be had is left for the
// next time), with the unit read again in it; only while its music folder
// and inbox are there (rootsHere), so a share that isn't mounted is never
// taken for files put back.
func (s *Service) putRightFailed(ctx context.Context, d Disk, when string) {
	for _, r := range s.inState(ctx, StateFailed) {
		j, ok := s.journalOf(r)
		if !ok || !s.rootsHere(ctx, r) || !s.begin() {
			continue
		}
		func() {
			defer s.inflight.Done()
			unlock, ok := s.turn(ctx, j.AlbumID)
			if !ok {
				s.Log.Info("music inbox: a failed unit's album is busy; it is put right next time", "name", r.Name)
				return
			}
			defer unlock()
			row, err := s.DB.Q.GetInboxUnit(ctx, r.ID)
			if err != nil || row.State != StateFailed {
				return
			}
			if j, ok = s.journalOf(row); !ok {
				return
			}
			if j.UndoFailed {
				s.refileAll(ctx, d, row, j, "An Undo failed part-way",
					"An Undo failed part-way; the files it couldn't file again then went back to the library "+when+", as filed. Undo it again if you want.")
				return
			}
			more := ""
			if left := s.leaveRecorded(ctx, &j); len(left) > 0 {
				more = fmt.Sprintf(" %d %s the library has recorded since stay%s there: %s.", len(left), plural(len(left), "file", "files"),
					plural(len(left), "s", ""), strings.Join(left, "; "))
			}
			back, found := whatsFound(d, j.Placed)
			why := "A filing failed"
			if len(found) > 0 {
				why += "; " + when + " " + strings.Join(found, "; ")
			}
			if back > 0 {
				found = append([]string{fmt.Sprintf("%d %s put back in the inbox", back, plural(back, "file was", "files were"))}, found...)
			}
			if len(found) == 0 {
				found = []string{"nothing was out of place any more"}
			}
			s.putBackOr(ctx, d, row, &j, true, why,
				"A filing failed; "+when+" "+strings.Join(found, "; ")+". Nothing of it was filed: file it again.", more)
		}()
	}
}

// whatsFound says what putting back a failed filing's files finds, before
// anything moves: how many are at their new names (to go back to the
// inbox), and which are already back in it, which have a changed file at
// their inbox names, and which, in neither place a second time, are let
// go (one missing the first time is kept: putBack says so).
func whatsFound(d Disk, placed []Placed) (int, []string) {
	var back int
	var already, changed, neither []string
	for _, p := range placed {
		name := filepath.Base(p.From)
		if _, err := d.Lstat(p.To); !errors.Is(err, fs.ErrNotExist) {
			back++
			continue
		}
		switch src, err := d.Lstat(p.From); {
		case err == nil && p.is(src):
			already = append(already, name)
		case err == nil:
			changed = append(changed, name)
		case p.Missing >= 1:
			neither = append(neither, name)
		}
	}
	var out []string
	if len(already) > 0 {
		out = append(out, fmt.Sprintf("%s %s already back in the inbox", strings.Join(already, ", "), plural(len(already), "was", "were")))
	}
	if len(changed) > 0 {
		out = append(out, fmt.Sprintf("%s %s no longer filed, and the inbox holds a changed file of that name", strings.Join(changed, ", "), plural(len(changed), "was", "were")))
	}
	if len(neither) > 0 {
		out = append(out, fmt.Sprintf("%s %s in neither place again (moved or deleted), so let go", strings.Join(neither, ", "), plural(len(neither), "was", "were")))
	}
	return back, out
}

func (s *Service) inState(ctx context.Context, state string) []dbgen.MusicInbox {
	rows, err := s.DB.Q.ListInboxInState(ctx, state)
	if err != nil {
		s.Log.Warn("music inbox: look for units to put right", "state", state, "err", err)
	}
	return rows
}

func (s *Service) journalOf(row dbgen.MusicInbox) (Journal, bool) {
	var j Journal
	if err := json.Unmarshal([]byte(row.PlanJson), &j); err != nil {
		s.Log.Error("music inbox: a unit to put right has no journal; its files are left as they are", "name", row.Name, "state", row.State, "err", err)
		return j, false
	}
	return j, true
}

// leaveRecorded drops from a failed filing's put-back the files the
// library has recorded at their new names since (an artist's refresh
// takes in what is in its folders): they are its now. It says where they
// are.
func (s *Service) leaveRecorded(ctx context.Context, j *Journal) []string {
	kept := j.Placed[:0]
	var left []string
	for _, p := range j.Placed {
		if _, err := s.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(p.To)); err == nil {
			s.Log.Warn("music inbox: a file a filing couldn't put back is in the library's records since; it stays there", "file", p.To)
			left = append(left, p.To)
			continue
		}
		kept = append(kept, p)
	}
	j.Placed = kept
	return left
}

// refileAll files again, as they were, the files an Undo had moved back to
// the inbox when it was stopped or failed part-way. The unit is filed
// again, with note (its records were never removed: that is the Undo's
// last step, in one transaction), or "failed", saying why, then where
// each file it couldn't file again is, until a start files them again.
func (s *Service) refileAll(ctx context.Context, d Disk, row dbgen.MusicInbox, j Journal, why, note string) []string {
	var where []string
	for i := len(j.Placed) - 1; i >= 0; i-- {
		if w := s.refile(d, j.Placed[i]); w != "" {
			where = append([]string{w}, where...)
		}
	}
	if len(where) > 0 {
		j.UndoFailed = true
		s.keepFailed(ctx, row, j, why+", and "+stuckLine(where, "in the library")+" "+refileLater)
		return where
	}
	j.UndoFailed = false
	b, err := json.Marshal(j)
	if err == nil {
		err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
			// Filed again: its key given up again, as a filed unit's is.
			if _, err := q.SetInboxUnitKey(ctx, dbgen.SetInboxUnitKeyParams{ID: row.ID, UnitKey: filedKey(row.ID, j.UnitKey)}); err != nil {
				return err
			}
			return q.SetInboxJournal(ctx, dbgen.SetInboxJournalParams{ID: row.ID, State: StateFiled, Note: note, PlanJson: string(b)})
		})
	}
	if err != nil {
		s.Log.Error("music inbox: mark a unit filed again", "name", row.Name, "err", err)
	}
	s.Log.Warn("music inbox: an Undo that didn't finish was put back as filed", "name", row.Name)
	s.changed()
	return nil
}

// refile moves one file an Undo had put in the inbox back to its filed
// name. It says where the file is when it couldn't ("" when it is there).
func (s *Service) refile(d Disk, p Placed) string {
	name := filepath.Base(p.To)
	src, errA := d.Lstat(p.From)
	dst, errB := d.Lstat(p.To)
	switch {
	case errB == nil && p.is(dst):
		// Never left, or back. A move back stopped part-way can have left
		// its inbox name as well: an empty, marked placeholder its claim
		// made, or a second name of the file itself (where a move is a
		// link, then a removal). It goes, so the inbox isn't left with a
		// stray that changes the album's stamp.
		if errA == nil && (fsx.LeftClaim(src) || fsx.Same(src, dst)) {
			if err := d.Remove(p.From); err != nil {
				s.Log.Warn("music inbox: couldn't remove what a stopped Undo left at a file's inbox name", "file", p.From, "err", err)
			}
		}
		return ""
	case errA == nil && p.is(src) && (errors.Is(errB, fs.ErrNotExist) || errB == nil && fsx.LeftClaim(dst)):
		if errB == nil {
			_ = d.Remove(p.To) // the placeholder a stopped move claimed
		}
		if err := d.Move(p.From, p.To); err != nil {
			s.Log.Error("music inbox: a file couldn't go back to the library after an Undo that didn't finish; it is in the inbox", "file", p.From, "err", err)
			return fmt.Sprintf("%s is at %s", name, p.From)
		}
		return ""
	case errB == nil && dst.Mode().IsRegular() && errors.Is(errA, fs.ErrNotExist):
		// At its filed name, changed there since (retagged in the library):
		// it is where it belongs, and its record with it.
		s.Log.Info("music inbox: a file of an Undo that didn't finish was changed in the library since; it stays there", "file", p.To)
		return ""
	case errA == nil && p.is(src) && errB == nil:
		return fmt.Sprintf("%s is in the inbox as it was filed, and another file is at %s", name, p.To)
	case errors.Is(errA, fs.ErrNotExist) && errors.Is(errB, fs.ErrNotExist):
		s.Log.Error("music inbox: after an Undo that didn't finish, a file is in neither place", "file", p.To)
		return fmt.Sprintf("%s is in neither the inbox nor %s (moved or deleted?)", name, p.To)
	default:
		s.Log.Error("music inbox: after an Undo that didn't finish, a file is neither where it was filed nor in the inbox as it was", "file", p.To)
		return fmt.Sprintf("%s is neither at %s, as filed, nor at %s, as it was", name, p.To, p.From)
	}
}

// finishFiled takes away the inbox names a recorded filing left when it
// was stopped, or couldn't remove, before (its files are also under their
// new names); not while its music folder or inbox isn't there.
func (s *Service) finishFiled(ctx context.Context, d Disk) {
	for _, row := range s.inState(ctx, StateFiled) {
		var j Journal
		if json.Unmarshal([]byte(row.PlanJson), &j) != nil || j.OriginalsRemoved || !s.rootsHere(ctx, row) {
			continue
		}
		s.removeOriginals(ctx, d, row, &j, row.Note)
	}
}

// Undo puts a filed unit's files back in the inbox, within UndoFor, if
// nothing has changed them since: each is still where it was put, the same
// size and time, still the record the filing made, and its inbox name is
// free (inbox names the filing couldn't remove are taken away first: they
// are its own files). Their records go, the album is monitored again only
// if it was before, and the album folders the filing made go, while empty.
// An artist the filing added stays (Undo never removes an artist), and so
// does their folder; they follow nothing, so nothing downloads. The unit
// stays in the inbox, unsure: Automatic never files it again by itself
// while its files are as they were (Ignore keeps it there for good).
func (s *Service) Undo(ctx context.Context, id int64) (string, error) {
	if !s.begin() {
		return "", errStopping
	}
	defer s.inflight.Done()
	_, first, err := s.filedUnit(ctx, id)
	if err != nil {
		return "", err
	}
	unlock, ok := s.turn(ctx, first.AlbumID)
	if !ok {
		return "", &Problem{409, "Busy right now", "The album's files are being imported or moved right now.", "Undo it once that has finished."}
	}
	defer unlock()
	// Read again in the album's turn: another Undo may have finished while
	// this one waited for it.
	row, j, err := s.filedUnit(ctx, id)
	if err != nil {
		return "", err
	}
	d := s.Disk.orDefaults()
	if !j.OriginalsRemoved {
		s.removeOriginals(ctx, d, row, &j, row.Note)
	}
	if err := s.undoable(ctx, d, j); err != nil {
		return "", err
	}
	if !s.working(row.ID, true) {
		return "", &Problem{409, "Being undone", "It is being undone right now.", "Wait a moment."}
	}
	defer s.working(row.ID, false)
	if n, err := s.DB.Q.ClaimInboxUndo(ctx, dbgen.ClaimInboxUndoParams{ID: row.ID, Note: "Being undone", UnitKey: j.UnitKey}); err != nil || n == 0 {
		return "", &Problem{409, "Being undone", "It is being undone right now, or was undone already.", "Try again in a moment."}
	}
	// From here a cancel waits for the end; a stop is put right at the
	// next start (Recover).
	ctx = context.WithoutCancel(ctx)
	asWas := func(p *Problem) (string, error) {
		if where := s.refileAll(ctx, d, row, j, "An Undo failed part-way ("+strings.TrimSuffix(p.Detail, ".")+")", row.Note); len(where) > 0 {
			p.Title, p.Detail, p.Fix = "Not undone, and not all filed again", p.Detail+" "+stuckLine(where, "in the library"), refileLater
		}
		return "", p
	}
	moved := 0
	for _, p := range j.Placed {
		if err := os.MkdirAll(filepath.Dir(p.From), 0o755); err != nil { //nolint:gosec // the inbox's own folders
			return asWas(&Problem{409, "Not undone", fmt.Sprintf("The inbox folder for %s couldn't be made again: %v.", filepath.Base(p.To), err), "Nothing was moved back. Try again."})
		}
		if err := d.Move(p.To, p.From); err != nil {
			return asWas(&Problem{409, "Not undone", fmt.Sprintf("%s couldn't go back: %v.", filepath.Base(p.To), err), "Nothing was moved back. Try again."})
		}
		moved++
	}
	note := fmt.Sprintf("Undone: its %d %s are back in the inbox. It isn't filed again by itself while its files stay as they are; Ignore it to keep it in the inbox for good.", moved, plural(moved, "file", "files"))
	if j.ArtistAdded {
		note += " The artist the filing added stays in the library, following nothing."
	}
	// Its folder as it is now, read before the write lock: the unit keeps
	// this stamp, so the next look sees no change and leaves it undone.
	stamp := row.Stamp
	if root, err := s.DB.Q.GetRootFolder(ctx, row.RootFolderID); err == nil {
		if units, err := Units(ctx, s.InboxOf(root.Path), s.Audio); err == nil {
			for _, u := range units {
				if u.Key == j.UnitKey {
					stamp = u.Stamp
				}
			}
		}
	}
	err = s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		for _, p := range j.Placed {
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
		// Its key back (the claim took it back already, when it could): from
		// a unit a look made of what the filing left in the folder, too,
		// which goes, as this unit is that folder again. Never from one
		// being filed, filed, being undone or failed.
		if _, err := q.TakeInboxKeyFrom(ctx, dbgen.TakeInboxKeyFromParams{ID: row.ID, UnitKey: j.UnitKey}); err != nil {
			return err
		}
		if _, err := q.SetInboxUnitKey(ctx, dbgen.SetInboxUnitKeyParams{ID: row.ID, UnitKey: j.UnitKey}); err != nil {
			return err
		}
		// Seen now, with its folder's stamp as it is now: a look under way
		// doesn't forget it, and the next doesn't take it for a change.
		if err := q.SetInboxStamp(ctx, dbgen.SetInboxStampParams{ID: row.ID, Stamp: stamp}); err != nil {
			return err
		}
		if err := q.SetInboxSeen(ctx, dbgen.SetInboxSeenParams{ID: row.ID, Now: s.Clock.Now().UnixMilli()}); err != nil {
			return err
		}
		// Unsure, not new: a look doesn't identify it again (its files are
		// as they were), and Automatic never files it again by itself.
		return q.SetInboxState(ctx, dbgen.SetInboxStateParams{ID: row.ID, State: StateUnsure, Note: note})
	})
	if err != nil {
		return asWas(&Problem{500, "Not undone", fmt.Sprintf("It couldn't be recorded: %v.", err), "Its files went back to the library. Try again."})
	}
	// The folders the filing made, now empty, go, deepest first; never the
	// artist's own folder (or one holding it): the artist stays.
	keep := ""
	if ar, err := s.DB.Q.GetArtist(ctx, j.ArtistID); err == nil && ar.Path != "" {
		keep = filepath.Clean(filepath.FromSlash(ar.Path))
	}
	for i := len(j.MadeFolders) - 1; i >= 0; i-- {
		if keep != "" && inside(j.MadeFolders[i], keep) {
			continue
		}
		_ = os.Remove(j.MadeFolders[i]) // only while empty
	}
	s.Log.Info("music inbox: a filing undone", "name", row.Name, "files", moved)
	s.changed()
	return note, nil
}

// filedUnit reads a unit that is to be undone: filed, within UndoFor.
func (s *Service) filedUnit(ctx context.Context, id int64) (dbgen.MusicInbox, Journal, error) {
	var j Journal
	row, err := s.DB.Q.GetInboxUnit(ctx, id)
	if err != nil || row.State != StateFiled {
		return row, j, &Problem{404, "Nothing to undo", "That album wasn't filed from the inbox (or was undone already).", "Reload the music inbox."}
	}
	if err := json.Unmarshal([]byte(row.PlanJson), &j); err != nil {
		return row, j, fmt.Errorf("read the filing: %w", err)
	}
	if s.Clock.Now().Sub(msTime(j.FiledAt)) > UndoFor {
		return row, j, &Problem{410, "Too late to undo", fmt.Sprintf("Undo lasts %d days after a filing.", int(UndoFor.Hours()/24)), "Move the files yourself."}
	}
	return row, j, nil
}

// undoable checks, before anything moves, that every filed file is as it
// was filed and its inbox name is free.
func (s *Service) undoable(ctx context.Context, d Disk, j Journal) error {
	changed := func(what string) error {
		return &Problem{409, "Changed since", what, "Move the files yourself."}
	}
	for _, p := range j.Placed {
		st, err := d.Lstat(p.To)
		switch {
		case err != nil:
			return changed(fmt.Sprintf("%s isn't where it was filed any more.", filepath.Base(p.To)))
		case !p.is(st):
			return changed(fmt.Sprintf("%s has changed since it was filed.", filepath.Base(p.To)))
		}
		if _, err := d.Lstat(p.From); err == nil {
			if p.How == "link" && !p.Removed {
				return &Problem{409, "Not finished filing", fmt.Sprintf("%s is still in the inbox too: its name there couldn't be removed after the filing (that is tried again at the next start).",
					filepath.Base(p.From)), "Check the inbox can be written to, then undo again."}
			}
			return &Problem{409, "Something is in the way", fmt.Sprintf("Something is already at %s in the inbox.", p.From), "Move it aside, then undo."}
		}
		if mf, err := s.DB.Q.GetMediaFileByPath(ctx, filepath.ToSlash(p.To)); err != nil || mf.ID != p.MediaFileID {
			return changed(fmt.Sprintf("%s isn't the record the filing made any more.", filepath.Base(p.To)))
		}
	}
	return nil
}

func msTime(ms int64) time.Time { return time.UnixMilli(ms) }

// working marks a unit as being filed or undone by this server now (on),
// or no longer; false when it already was. A unit "filing" or "undoing"
// that isn't is one a write that failed (or a stop) left so.
func (s *Service) working(id int64, on bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil {
		s.active = map[int64]bool{}
	}
	switch {
	case on && s.active[id]:
		return false
	case on:
		s.active[id] = true
	default:
		delete(s.active, id)
	}
	return true
}

func (s *Service) isWorking(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active[id]
}

// putRightStale puts right, at a look, a unit left "filing" or "undoing"
// with nothing under way (a database write that failed part-way), as the
// next start would: in its album's turn, read again in it, while its music
// folder and inbox are there.
func (s *Service) putRightStale(ctx context.Context, d Disk) {
	for _, state := range []string{StateFiling, StateUndoing} {
		for _, r := range s.inState(ctx, state) {
			j, ok := s.journalOf(r)
			if !ok || s.isWorking(r.ID) || !s.rootsHere(ctx, r) || !s.begin() {
				continue
			}
			func() {
				defer s.inflight.Done()
				unlock, ok := s.turn(ctx, j.AlbumID)
				if !ok {
					return
				}
				defer unlock()
				row, err := s.DB.Q.GetInboxUnit(ctx, r.ID)
				if err != nil || row.State != state || s.isWorking(row.ID) {
					return
				}
				if j, ok = s.journalOf(row); !ok {
					return
				}
				if state == StateUndoing {
					s.refileAll(ctx, d, row, j, "An Undo didn't finish", "An Undo didn't finish; its files went back to the library at this look, as filed. Undo it again if you want.")
					return
				}
				s.putBackOr(ctx, d, row, &j, true, "A filing didn't finish",
					"A filing didn't finish; at this look its placed files went back, so nothing of it was filed. File it again.", "")
			}()
		}
	}
}
