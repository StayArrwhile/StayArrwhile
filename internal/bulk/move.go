package bulk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
)

// Moving titles to another root folder (item 104). A root-folder change
// used to point the title at the new folder and leave its files behind.
// Now the title's folder moves with everything in it, in a job with
// progress: a rename on the same disk; across disks, a copy into a hidden
// folder beside the target, checked, renamed into place, and only then the
// old files deleted. The title (and its files' rows) point at the new
// folder in one transaction once the files are there; a failure before
// that leaves everything where it was.

// ActRootFolder is the bulk change that moves titles' folders.
const ActRootFolder = "rootFolder"

// MoveJobKind is the job that moves the folders; MovePool runs one at a
// time, since moves are bound by the disks.
const (
	MoveJobKind = "move_titles"
	MovePool    = "move"
)

// CopyRate is what the confirm's estimate assumes a copy between disks
// runs at, in bytes a second.
const CopyRate = 100 << 20

// movingPrefix names the hidden folder a copy goes into before it's
// checked and renamed into place (Found on disk skips dot folders).
const movingPrefix = ".stayarrwhile-moving-"

// Disk is the file work a move does. Its zero value uses the real disk
// (Rename never replaces: fsx.RenameNoReplace); tests swap parts of it.
type Disk struct {
	Rename func(from, to string) error
	// Remove deletes one file (or an empty folder).
	Remove func(path string) error
	// CopyFile copies one file, reporting bytes as they're written.
	CopyFile  func(ctx context.Context, from, to string, wrote func(n int64)) error
	FreeSpace func(path string) (int64, error)
	// SameDisk is for the confirm's estimate only: a move renames, else copies.
	SameDisk func(a, b string) bool
}

func (s *Service) disk() Disk {
	d := s.Disk
	if d.Rename == nil {
		d.Rename = fsx.RenameNoReplace
	}
	if d.Remove == nil {
		d.Remove = os.Remove
	}
	if d.CopyFile == nil {
		d.CopyFile = CopyFile
	}
	if d.FreeSpace == nil {
		d.FreeSpace = func(p string) (int64, error) {
			_, free, err := system.DiskUsage(p)
			return int64(free), err //nolint:gosec // disk sizes fit in int64
		}
	}
	if d.SameDisk == nil {
		d.SameDisk = sameDisk
	}
	return d
}

func (s *Service) floor(ctx context.Context) int64 {
	if s.Floor == nil {
		return 0
	}
	return s.Floor(ctx)
}

var rootKinds = map[string]string{Films: "film", Series: "tv", Artists: "music"}

func (s *Service) rootFolder(ctx context.Context, kind string, id int64) (dbgen.RootFolder, error) {
	r, err := s.DB.Q.GetRootFolder(ctx, id)
	if err != nil || r.Kind != rootKinds[kind] {
		return r, &Problem{Status: 422, Title: "Unknown root folder", Detail: fmt.Sprintf("That root folder doesn't exist or isn't for %s.", strings.TrimPrefix(noun(kind, 2), "2 ")),
			Fix: "Pick a root folder from the list.", Field: "change.rootFolderId"}
	}
	return r, nil
}

func slashPath(p string) string { return strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/") }

// occupied reports whether a folder is there with something in it (or a
// file is there by that name).
func occupied(p string) bool {
	es, err := os.ReadDir(p)
	if err == nil {
		return len(es) > 0
	}
	_, err = os.Stat(p)
	return err == nil
}

// took is a copy's time in words.
func took(secs int64) string {
	switch {
	case secs < 60:
		return "under a minute"
	case secs < 90*60:
		return fmt.Sprintf("about %d minutes", (secs+59)/60)
	}
	return fmt.Sprintf("about %.1f hours", float64(secs)/3600)
}

// planMove is the confirm's words for moving titles to a root folder.
func (s *Service) planMove(ctx context.Context, req Request, sel []row, p *plan, skip func(string)) error {
	root, err := s.rootFolder(ctx, req.Kind, req.Change.RootFolderID)
	if err != nil {
		return err
	}
	dest := slashPath(root.Path)
	d := s.disk()
	var size, across int64
	for _, r := range sel {
		switch {
		case (r.rootID != nil && *r.rootID == root.ID) || path.Dir(r.path) == dest:
			skip("already in " + dest)
			continue
		case s.MovingTo(req.Kind, r.id) != "":
			skip("already moving")
			continue
		case occupied(filepath.FromSlash(path.Join(dest, path.Base(r.path)))):
			skip("a folder of that name is already in " + dest)
			continue
		case s.unmounted(ctx, r.path):
			skip(notThere)
			continue
		}
		p.change = append(p.change, r)
		size += r.size
		if !d.SameDisk(filepath.FromSlash(path.Dir(r.path)), filepath.FromSlash(dest)) {
			across += r.size
		}
	}
	p.dest = root
	k := len(p.change)
	p.res.Size = size
	p.res.Question = fmt.Sprintf("Move %s to %s?", noun(req.Kind, k), dest)
	p.res.ConfirmLabel = "Move " + noun(req.Kind, k)
	p.res.Detail = "Each folder moves with everything in it: renamed on the same disk, or copied and then deleted from the old one. " +
		"A title points at its new folder only once its files are all there; if a move fails, its files stay where they were. " +
		"Imports for a title wait while it moves, and Plex and Jellyfin are told to look again."
	switch {
	case across > 0:
		p.res.Cost = fmt.Sprintf("Copies %s to another disk: %s at 100 MB/s.", humanBytes(across), took(across/CopyRate))
		if floor := s.floor(ctx); floor > 0 {
			if free, err := d.FreeSpace(filepath.FromSlash(dest)); err == nil && free-across < floor {
				p.res.Cost += fmt.Sprintf(" Only %s would be left on %s, under the %s floor: the move stops before that, and the rest stay where they are.",
					humanBytes(max(free-across, 0)), dest, humanBytes(floor))
			}
		}
	case size > 0:
		p.res.Cost = fmt.Sprintf("Moves %s on the same disk, which takes a moment.", humanBytes(size))
	}
	if k > 1 && size > 0 {
		p.res.TypeToConfirm = strconv.Itoa(k)
	}
	return nil
}

func movingKey(kind string, id int64) string { return kind + ":" + strconv.FormatInt(id, 10) }

// movingMark is where a title's files are going, and the move job taking
// them there (0 until it's queued).
type movingMark struct {
	dest string
	job  int64
}

// MovingTo is the root folder a title's files are moving to while its move
// is queued or running, or "". A mark whose job has ended without running
// (cancelled while queued) doesn't count, and goes (item 156 M-4); when the
// job can't be read, the title still counts as moving.
func (s *Service) MovingTo(kind string, id int64) string {
	key := movingKey(kind, id)
	s.mu.Lock()
	m, ok := s.moving[key]
	s.mu.Unlock()
	if !ok || m.job == 0 || s.Jobs == nil {
		return m.dest
	}
	v, err := s.Jobs.Get(context.Background(), m.job)
	if err != nil || v.Status == jobs.StatusQueued || v.Status == jobs.StatusRunning {
		return m.dest
	}
	s.mu.Lock()
	if s.moving[key] == m {
		delete(s.moving, key)
	}
	s.mu.Unlock()
	return ""
}

func (s *Service) markMoving(kind string, ids []int64, dest string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.moving == nil {
		s.moving = map[string]movingMark{}
	}
	for _, id := range ids {
		s.moving[movingKey(kind, id)] = movingMark{dest: dest}
	}
}

// movingJob ties titles' marks to the job that moves them.
func (s *Service) movingJob(kind string, ids []int64, job int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		key := movingKey(kind, id)
		if m, ok := s.moving[key]; ok {
			m.job = job
			s.moving[key] = m
		}
	}
}

// unmarkMoving clears titles' marks that belong to this job (or to none
// yet): a later move's mark for the same title stays.
func (s *Service) unmarkMoving(kind string, ids []int64, job int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		key := movingKey(kind, id)
		if m, ok := s.moving[key]; ok && (m.job == 0 || m.job == job) {
			delete(s.moving, key)
		}
	}
}

// MoveFolder is one title's root-folder change from its settings: the
// same move job, for that title. It returns false when there's nothing on
// disk to move: the caller then just points the title at the new folder.
// A dry run only checks; a move already on its way there is left to go on.
func (s *Service) MoveFolder(ctx context.Context, kind string, id, rootID int64, dryRun bool) (bool, error) {
	f, err := s.folderOf(ctx, kind, id)
	if err != nil {
		return false, err
	}
	if s.unmounted(ctx, f.path) {
		return false, notTherePr(f.path)
	}
	if _, err := os.Stat(filepath.FromSlash(f.path)); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if to := s.MovingTo(kind, id); to != "" {
		if root, err := s.rootFolder(ctx, kind, rootID); err == nil && slashPath(root.Path) == to {
			return true, nil
		}
	}
	res, err := s.Run(ctx, Request{Kind: kind, IDs: []int64{id}, Change: Change{Action: ActRootFolder, RootFolderID: rootID}, DryRun: dryRun})
	if err != nil {
		return false, err
	}
	if res.Changes > 0 {
		return true, nil
	}
	why := ""
	if len(res.Skipped) > 0 {
		why = res.Skipped[0].Reason
	}
	switch {
	case why == "already moving":
		return false, &Problem{Status: 409, Title: "Already moving", Detail: "Its files are on their way to " + s.MovingTo(kind, id) + ".",
			Fix: "Wait for the move to finish (Activity shows it), then change the folder again.", Field: "rootFolderId"}
	case why == notThere:
		return false, notTherePr(f.path)
	case strings.HasPrefix(why, "a folder of that name"):
		return false, &Problem{Status: 422, Title: "A folder of that name is there", Detail: "There's " + why + ", and StayArrwhile won't mix two titles' files.",
			Fix: "Rename or remove that folder, or pick another root folder.", Field: "rootFolderId"}
	}
	return false, nil
}

// notThere is why a title whose files are on record isn't moved when its
// folder is missing.
const notThere = "its folder isn't there (is its disk or share mounted?)"

// unmounted reports whether a title's folder is missing though files under
// it are on record: its disk or share isn't mounted, or isn't readable.
// Such a title is never pointed elsewhere, or the next disk scan finds
// nothing at the new paths and its files are searched for again (item 156
// M-1). A lookup that fails counts as unmounted: nothing moves on a guess.
func (s *Service) unmounted(ctx context.Context, dir string) bool {
	if _, err := os.Stat(filepath.FromSlash(dir)); err == nil {
		return false
	}
	has, err := s.DB.Q.HasMediaFilesUnder(ctx, dir)
	return err != nil || has
}

func notTherePr(dir string) *Problem {
	return &Problem{Status: 409, Title: "Its folder isn't there", Detail: dir + " isn't there, though its files are on record, so nothing moved.",
		Fix: "Check that its disk or share is mounted, then change the folder again.", Field: "rootFolderId"}
}

type folder struct {
	path   string
	rootID *int64
}

func (s *Service) folderOf(ctx context.Context, kind string, id int64) (folder, error) {
	switch kind {
	case Films:
		f, err := s.DB.Q.GetFilm(ctx, id)
		return folder{f.Path, f.RootFolderID}, err
	case Series:
		f, err := s.DB.Q.GetSeries(ctx, id)
		return folder{f.Path, f.RootFolderID}, err
	}
	f, err := s.DB.Q.GetArtist(ctx, id)
	return folder{f.Path, f.RootFolderID}, err
}

// lockTitle holds a title against imports while its files move: the
// importer takes the same lock for each film, series or album it imports.
func (s *Service) lockTitle(ctx context.Context, kind string, id int64) func() {
	if s.LockItem == nil {
		return func() {}
	}
	switch kind {
	case Films:
		return s.LockItem("film", id)
	case Series:
		return s.LockItem("series", id)
	}
	albums, _ := s.DB.Q.ListAlbumsForArtist(ctx, id)
	sort.Slice(albums, func(i, j int) bool { return albums[i].ID < albums[j].ID })
	unlocks := make([]func(), 0, len(albums))
	for _, a := range albums {
		unlocks = append(unlocks, s.LockItem("album", a.ID))
	}
	return func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
}

// repoint points a title at its new folder, and its files' rows at their
// new paths, in one transaction, with a History line.
func (s *Service) repoint(ctx context.Context, kind string, x row, rootID int64, from, to string) error {
	err := s.DB.Tx(ctx, func(q *dbgen.Queries) error {
		var n int64
		var err error
		switch kind {
		case Films:
			n, err = q.SetFilmFolder(ctx, dbgen.SetFilmFolderParams{RootFolderID: &rootID, Path: to, ID: x.id})
		case Series:
			n, err = q.SetSeriesFolder(ctx, dbgen.SetSeriesFolderParams{RootFolderID: &rootID, Path: to, ID: x.id})
		default:
			n, err = q.SetArtistFolder(ctx, dbgen.SetArtistFolderParams{RootFolderID: &rootID, Path: to, ID: x.id})
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return errTitleGone
		}
		// Subtitles first: they are found through their videos' old paths.
		if err := q.MoveSubtitleFilePaths(ctx, dbgen.MoveSubtitleFilePathsParams{NewDir: to, OldDir: from}); err != nil {
			return err
		}
		if err := q.MoveMediaFilePaths(ctx, dbgen.MoveMediaFilePathsParams{NewDir: to, OldDir: from}); err != nil {
			return err
		}
		dj, _ := json.Marshal(map[string]any{"what": ActRootFolder, "from": from, "to": to})
		h := dbgen.AddHistoryParams{At: s.Clock.Now().UnixMilli(), ItemKind: historyKind(kind), ItemID: x.id, Event: "changed", SourceTitle: x.title, DataJson: string(dj)}
		switch kind {
		case Series:
			h.SeriesID = x.id
		case Artists:
			h.ArtistID = x.id
		}
		_, err = q.AddHistory(ctx, h)
		return err
	})
	if err != nil {
		return fmt.Errorf("point %s at %s: %w", x.title, to, err)
	}
	return nil
}

// errTitleGone: the title left the library while its folder moved (item
// 156 M-3). Its files aren't the library's any more: the copy made for it
// goes, and it counts as gone, not moved.
var errTitleGone = errors.New("it was removed from the library meanwhile")

// mover is one run of the move job.
type mover struct {
	s     *Service
	r     *jobs.Run
	a     followArgs
	d     Disk
	root  dbgen.RootFolder
	dest  string
	floor int64

	i, n        int
	total, done int64
	moved       int
	already     int
	gone        int
	failed      []string
	notes       []string
	stopped     string
}

func (s *Service) moveTitles(ctx context.Context, r *jobs.Run) error {
	var a followArgs
	if err := r.Args(&a); err != nil {
		return err
	}
	defer s.unmarkMoving(a.Kind, a.IDs, r.Job.ID)
	root, err := s.rootFolder(ctx, a.Kind, a.RootFolderID)
	if err != nil {
		r.Progress(ctx, 1, a.Summary+" · that root folder is gone, so nothing moved")
		return nil
	}
	all, err := s.rows(ctx, a.Kind)
	if err != nil {
		return err
	}
	byID := make(map[int64]row, len(all))
	for _, x := range all {
		byID[x.id] = x
	}
	m := &mover{s: s, r: r, a: a, d: s.disk(), root: root, dest: slashPath(root.Path), floor: s.floor(ctx), n: len(a.IDs)}
	for _, id := range a.IDs {
		m.total += byID[id].size
	}
	// Each title's page follows its move as it ends: every event names its
	// title (item 160 W-2: a kind-only event left an open film page saying
	// "Moving to …" until it was opened again).
	announced := make(map[int64]bool, len(a.IDs))
	announce := func(id int64) {
		if _, ok := byID[id]; ok && s.Bus != nil && !announced[id] {
			announced[id] = true
			s.Bus.Publish(library.EventItemUpdated, events.Everyone, library.ItemEvent{Kind: a.Kind, ID: id, Title: byID[id].title})
		}
	}
	for i, id := range a.IDs {
		if ctx.Err() != nil {
			m.stopped = fmt.Sprintf("stopped after %d of %d", i, m.n)
			break
		}
		x, ok := byID[id]
		if !ok {
			m.gone++
			continue
		}
		m.i = i
		stop := m.one(ctx, x)
		s.unmarkMoving(a.Kind, []int64{id}, r.Job.ID)
		announce(id)
		m.done += x.size
		if stop {
			break
		}
	}
	r.Progress(ctx, 1, m.summary())
	s.Log.Info("titles moved", "kind", a.Kind, "to", m.dest, "moved", m.moved, "failed", len(m.failed), "stopped", m.stopped)
	// The rest (stopped before they were reached) aren't moving either.
	s.unmarkMoving(a.Kind, a.IDs, r.Job.ID)
	for _, id := range a.IDs {
		announce(id)
	}
	return nil
}

func (m *mover) summary() string {
	what := "Moved " + noun(m.a.Kind, m.moved) + " to " + m.dest
	parts := []string{what}
	if m.already > 0 {
		parts = append(parts, fmt.Sprintf("%d already there", m.already))
	}
	if m.gone > 0 {
		parts = append(parts, fmt.Sprintf("%d no longer in the library", m.gone))
	}
	if len(m.failed) > 0 {
		parts = append(parts, fmt.Sprintf("%d couldn't be: %s", len(m.failed), strings.Join(m.failed, "; ")))
	}
	parts = append(parts, m.notes...)
	if m.stopped != "" {
		parts = append(parts, m.stopped)
	}
	return strings.Join(parts, " · ")
}

func (m *mover) progress(ctx context.Context, title string, copied, of int64) {
	frac := float64(m.i) / float64(max(m.n, 1))
	if m.total > 0 {
		frac = float64(m.done+copied) / float64(m.total)
	}
	msg := fmt.Sprintf("%s · %d of %d · %s", m.a.Summary, m.i+1, m.n, title)
	if of > 0 {
		msg += fmt.Sprintf(" · %s of %s copied", humanBytes(copied), humanBytes(of))
	}
	m.r.Progress(ctx, min(frac, 0.99), msg)
}

func (m *mover) fail(title, why string) {
	m.failed = append(m.failed, title+": "+why)
	m.s.Log.Warn("move", "title", title, "to", m.dest, "why", why)
}

// one moves one title's folder. It returns true when the job should stop
// (the destination is at its free-space floor).
func (m *mover) one(ctx context.Context, x row) bool {
	defer m.s.lockTitle(ctx, m.a.Kind, x.id)()
	// Read it again: it may have changed while the job waited its turn.
	cur, err := m.s.folderOf(ctx, m.a.Kind, x.id)
	if err != nil {
		m.gone++
		return false
	}
	if (cur.rootID != nil && *cur.rootID == m.root.ID) || path.Dir(cur.path) == m.dest {
		m.already++
		return false
	}
	fromS, toS := cur.path, path.Join(m.dest, path.Base(cur.path))
	from, to := filepath.FromSlash(fromS), filepath.FromSlash(toS)
	old := path.Dir(fromS)
	m.progress(ctx, x.title, 0, 0)
	if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
		if m.s.unmounted(ctx, fromS) {
			m.fail(x.title, notThere+"; nothing moved")
			return false
		}
		// Nothing on disk yet: the title just points at the new folder.
		if err := m.s.repoint(ctx, m.a.Kind, x, m.root.ID, fromS, toS); err != nil {
			if errors.Is(err, errTitleGone) {
				m.gone++
				return false
			}
			m.fail(x.title, err.Error())
			return false
		}
		m.moved++
		return false
	}
	if occupied(to) {
		m.fail(x.title, "a folder of that name is already in "+m.dest+"; its files stay in "+old)
		return false
	}
	_ = os.Remove(to) // an empty one, in the way of a rename
	err = m.d.Rename(from, to)
	switch {
	case err == nil:
		if err := m.s.repoint(ctx, m.a.Kind, x, m.root.ID, fromS, toS); err != nil {
			if errors.Is(err, errTitleGone) {
				// Its folder goes back where the owner left it.
				if back := m.d.Rename(to, from); back != nil {
					m.s.Log.Warn("move: a removed title's folder couldn't be put back", "title", x.title, "from", fromS, "to", toS, "err", back)
				}
				m.gone++
				return false
			}
			if back := m.d.Rename(to, from); back != nil {
				m.s.Log.Error("move: the folder moved, the library wasn't updated, and it couldn't be put back", "title", x.title, "from", fromS, "to", toS, "err", err, "back", back)
				m.fail(x.title, "its folder is now in "+m.dest+" but the library still says "+old+" ("+err.Error()+"): change its root folder again")
				return false
			}
			m.fail(x.title, "the library couldn't be updated, so its folder was put back ("+err.Error()+")")
			return false
		}
		m.refresh(ctx, x.title, fromS, toS)
		m.moved++
		return false
	case !crossDevice(err):
		m.fail(x.title, inWords(err)+"; its files stay in "+old)
		return false
	}
	return m.across(ctx, x, from, to, fromS, toS)
}

// across copies a title's folder to another disk, then deletes the old
// one's files.
func (m *mover) across(ctx context.Context, x row, from, to, fromS, toS string) bool {
	old := path.Dir(fromS)
	size, err := treeSize(from)
	if err != nil {
		m.fail(x.title, "its folder couldn't be read ("+inWords(err)+")")
		return false
	}
	if m.floor > 0 {
		if free, err := m.d.FreeSpace(filepath.Dir(to)); err == nil && free-size < m.floor {
			m.stopped = fmt.Sprintf("stopped before %s: only %s would be left on %s, under the %s free-space floor. The rest stay in %s; free some space and move them again",
				x.title, humanBytes(max(free-size, 0)), m.dest, humanBytes(m.floor), old)
			return true
		}
	}
	tmp := filepath.Join(filepath.Dir(to), movingPrefix+filepath.Base(to))
	_ = os.RemoveAll(tmp) // a copy an earlier run left
	copied, err := m.copyTree(ctx, x.title, from, tmp, size)
	if err == nil {
		// Item 156 M-2: what landed in the old folder during the copy
		// (new, or changed since its copy) is copied too, before the title
		// points at the new folder.
		err = m.catchUp(ctx, x.title, from, tmp, copied)
	}
	if err == nil {
		err = sameTree(tmp, copied)
	}
	if err == nil {
		err = m.d.Rename(tmp, to)
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
		switch {
		case ctx.Err() != nil:
			m.fail(x.title, "stopped during the copy; its files stay in "+old)
		case diskFull(err):
			m.fail(x.title, m.dest+" filled up during the copy; its files stay in "+old)
		default:
			m.fail(x.title, "the copy failed ("+inWords(err)+"); its files stay in "+old)
		}
		return false
	}
	if err := m.s.repoint(ctx, m.a.Kind, x, m.root.ID, fromS, toS); err != nil {
		_ = os.RemoveAll(to)
		if errors.Is(err, errTitleGone) {
			// Item 156 M-3: removed during the copy. The copy goes, and
			// whatever is left in the old folder stays as the owner left it.
			m.s.Log.Info("move: the title was removed during the copy; its copy was removed", "title", x.title, "copy", toS)
			m.gone++
			return false
		}
		m.fail(x.title, "the library couldn't be updated, so the copy was removed ("+err.Error()+"); its files stay in "+old)
		return false
	}
	// The title points at its new folder: the old files go, only those
	// copied and unchanged since, so nothing written there meanwhile is lost.
	if left := m.removeCopied(from, copied); left > 0 {
		m.notes = append(m.notes, fmt.Sprintf("%d %s stayed in %s's old folder %s (in use, or new since the copy): delete them yourself",
			left, map[bool]string{true: "file", false: "files"}[left == 1], x.title, fromS))
	}
	m.refresh(ctx, x.title, fromS, toS)
	m.moved++
	return false
}

// refresh asks the media servers to look again at both folders. The
// servers rescan the folder holding each file they're given, so a name
// inside each title folder stands for it.
func (m *mover) refresh(ctx context.Context, title, from, to string) {
	if m.s.Refresh != nil {
		m.s.Refresh(ctx, title, []string{from + "/-", to + "/-"})
	}
}

// copiedFile is a file as it was copied: its size (-1 for a link) and
// its modification time. A file changed since (the same size, say: a
// subtitle shifted in time) is told apart by the time (item 156 M-2).
type copiedFile struct {
	size int64
	mod  time.Time
}

// same reports whether info is still the file that was copied.
func (c copiedFile) same(info fs.FileInfo) bool {
	return c.size < 0 || (info.Size() == c.size && info.ModTime().Equal(c.mod))
}

// copyTree copies a folder, returning each file's path (relative, slash
// form), size and time; a link's size is -1.
func (m *mover) copyTree(ctx context.Context, title, from, to string, size int64) (map[string]copiedFile, error) {
	copied := map[string]copiedFile{}
	var wrote int64
	err := filepath.WalkDir(from, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		info, err := e.Info()
		if err != nil {
			return err
		}
		switch {
		case e.IsDir():
			return os.MkdirAll(dst, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			copied[filepath.ToSlash(rel)] = copiedFile{size: -1}
			return os.Symlink(link, dst) //nolint:gosec // dst is inside the hidden copy this move just made
		case !info.Mode().IsRegular():
			return nil // sockets, devices: not media
		}
		if err := m.d.CopyFile(ctx, p, dst, func(n int64) {
			wrote += n
			m.progress(ctx, title, wrote, size)
		}); err != nil {
			return err
		}
		copied[filepath.ToSlash(rel)] = copiedFile{size: info.Size(), mod: info.ModTime()}
		return nil
	})
	return copied, err
}

// catchUp copies the old folder's files that are new or changed since
// copyTree saw them into the copy (one pass: anything later stays in the
// old folder, and removeCopied says so).
func (m *mover) catchUp(ctx context.Context, title, from, to string, copied map[string]copiedFile) error {
	return filepath.WalkDir(from, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		key, dst := filepath.ToSlash(rel), filepath.Join(to, rel)
		switch {
		case e.IsDir():
			return os.MkdirAll(dst, info.Mode().Perm()|0o700)
		case !info.Mode().IsRegular():
			return nil // links were copied as they were; sockets, devices: not media
		}
		if c, ok := copied[key]; ok && c.same(info) {
			return nil
		}
		_ = os.Remove(dst) // its earlier copy
		if err := m.d.CopyFile(ctx, p, dst, func(int64) {}); err != nil {
			return err
		}
		m.s.Log.Info("move: a file new or changed during the copy was copied too", "title", title, "file", key)
		copied[key] = copiedFile{size: info.Size(), mod: info.ModTime()}
		return nil
	})
}

// sameTree checks a copy: every file there, at its size.
func sameTree(dir string, want map[string]copiedFile) error {
	seen := 0
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		c, ok := want[filepath.ToSlash(rel)]
		size := c.size
		if !ok {
			return fmt.Errorf("the copy has %s, which wasn't copied", rel)
		}
		if size >= 0 {
			info, err := e.Info()
			if err != nil {
				return err
			}
			if info.Size() != size {
				return fmt.Errorf("the copy of %s is %d bytes, not %d", rel, info.Size(), size)
			}
		}
		seen++
		return nil
	})
	if err == nil && seen != len(want) {
		err = fmt.Errorf("the copy has %d files, not %d", seen, len(want))
	}
	return err
}

// removeCopied deletes the old folder's files that were copied and haven't
// changed since (by size and time: item 156 M-2), then its empty folders.
// It returns how many files stay.
func (m *mover) removeCopied(from string, copied map[string]copiedFile) int {
	for rel, c := range copied {
		p := filepath.Join(from, filepath.FromSlash(rel))
		info, err := os.Lstat(p)
		if err != nil || !c.same(info) {
			continue
		}
		if err := m.d.Remove(p); err != nil {
			m.s.Log.Warn("move: an old file stayed", "path", p, "err", err)
		}
	}
	var dirs []string
	left := 0
	_ = filepath.WalkDir(from, func(p string, e fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil
		case e.IsDir():
			dirs = append(dirs, p)
		default:
			left++
		}
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		_ = os.Remove(d) // only empty ones go
	}
	return left
}

func treeSize(dir string) (int64, error) {
	var n int64
	err := filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			n += info.Size()
		}
		return nil
	})
	return n, err
}

// CopyFile copies one file, keeping its mode and modified time (the
// default Disk.CopyFile).
func CopyFile(ctx context.Context, from, to string, wrote func(n int64)) (err error) {
	in, err := os.Open(from) //nolint:gosec // a library file
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm()) //nolint:gosec // inside the destination root
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
	}()
	buf := make([]byte, 4<<20)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			wrote(int64(n))
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if err := out.Sync(); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}

// inWords is a file error without Go's wrapping: "rename /a /b: Access is
// denied." says "Access is denied".
func inWords(err error) string {
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err.Error()
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error() + " (" + pe.Path + ")"
	}
	return err.Error()
}
