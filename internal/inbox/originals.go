package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// After a filing is recorded: the inbox names of its linked files go, and
// the folders that held them, once empty.

// removeOriginals takes the inbox names of linked files away, now the
// filing is recorded, then the folders that held the unit's files and are
// now empty, deepest first: only inside the inbox, never the inbox itself.
// A name that can't be removed now is tried again at the next start.
func (s *Service) removeOriginals(ctx context.Context, d Disk, row dbgen.MusicInbox, j *Journal, summary string) {
	all := true
	// Only while the music folder and the inbox are there, asked at each
	// file: a share that went away reads as "not there", and a name read
	// so is never marked removed (it is tried again at the next start).
	here := s.rootsCheck(ctx, row)
	for i := range j.Placed {
		if p := &j.Placed[i]; !p.Removed && (!here() || !s.removeOriginal(d, p, here)) {
			all = false
		}
	}
	if all {
		root := s.inboxRootOf(row)
		dirs := map[string]bool{}
		for _, p := range j.Placed {
			for dir := filepath.Dir(p.From); inside(root, dir) && filepath.Clean(dir) != filepath.Clean(root); dir = filepath.Dir(dir) {
				dirs[dir] = true
			}
		}
		list := make([]string, 0, len(dirs))
		for dir := range dirs {
			list = append(list, dir)
		}
		sort.Slice(list, func(a, b int) bool { return len(list[a]) > len(list[b]) }) // deepest first
		for _, dir := range list {
			_ = os.Remove(dir) // only an empty folder goes: anything in it, hidden files included, keeps it
		}
	}
	j.OriginalsRemoved = all
	if n, audio := filesUnder(filepath.FromSlash(row.Path)); n > 0 && row.Loose == 0 && all {
		what := "covers, notes"
		if audio > 0 {
			what = fmt.Sprintf("%d of them audio that matched no track or couldn't be read", audio)
		}
		summary += fmt.Sprintf("; %d other %s in its inbox folder (%s)", n, plural(n, "file stays", "files stay"), what)
	}
	// Only while it is still filed: an Undo that finished meanwhile is never
	// turned back into "filed".
	b, err := json.Marshal(j)
	if err == nil {
		_, err = s.DB.Q.SetInboxJournalIf(ctx, dbgen.SetInboxJournalIfParams{ID: row.ID, State: StateFiled, Note: summary, PlanJson: string(b), Was: StateFiled})
	}
	if err != nil {
		s.Log.Warn("music inbox: note the originals removed", "name", row.Name, "err", err)
	}
}

// removeOriginal deals with one file's inbox name; false when it is to be
// tried again. Only while both names are the file that was filed (its size
// and time, and fsx.Same) does the inbox name go.
func (s *Service) removeOriginal(d Disk, p *Placed, here func() bool) bool {
	if p.How != "link" {
		p.Removed = true // a move left no inbox name
		return true
	}
	a, errA := d.Lstat(p.From)
	if errors.Is(errA, fs.ErrNotExist) && here() { // gone, with the share there
		p.Removed = true
		return true
	}
	b, errB := d.Lstat(p.To)
	switch {
	case errA != nil:
		return false // the share didn't answer: next time
	case errors.Is(errB, fs.ErrNotExist) && here(), errB == nil && (!p.is(a) || !fsx.Same(a, b)):
		p.Removed = true // not the filed file any more: left alone
		return true
	case errB != nil:
		return false
	}
	if err := d.Remove(p.From); err != nil {
		s.Log.Warn("music inbox: a filed file's inbox name couldn't be removed; it is tried again at the next start", "file", p.From, "err", err)
		return false
	}
	p.Removed = true
	return true
}

// filesUnder counts the files left under a folder (0 when it's gone), and
// how many of them are audio.
func filesUnder(dir string) (n, audio int) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
			if parser.IsAudioExtension(filepath.Ext(d.Name())) {
				audio++
			}
		}
		return nil
	})
	return n, audio
}

// inboxRootOf is the inbox a unit is in.
func (s *Service) inboxRootOf(row dbgen.MusicInbox) string {
	root, err := s.DB.Q.GetRootFolder(context.Background(), row.RootFolderID)
	if err != nil {
		return filepath.FromSlash(row.Path)
	}
	return s.InboxOf(root.Path)
}
