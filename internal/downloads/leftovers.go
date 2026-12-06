package downloads

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// Kinds of leftover.
const (
	// LeftImported was imported, and every file the import placed is
	// still in the library: safe to remove.
	LeftImported = "imported"
	// LeftPartial is a download that never finished.
	LeftPartial = "partial"
	// LeftUnknown is anything else: StayArrwhile can't say the library has
	// it, so it is never removed automatically.
	LeftUnknown = "unknown"
)

// Leftover is a file or folder in a download client's folder that no
// download in the client matches (item 124: qBittorrent's share limit
// removed torrents by itself and left their files for ever).
type Leftover struct {
	Path string `json:"path"` // on this machine, with forward slashes
	Name string `json:"name"`
	Kind string `json:"kind"` // imported | partial | unknown
	Size int64  `json:"size"`
	// Client is the download client whose folder it is in.
	Client string `json:"client"`
	// DownloadID and Title are the download it was, when known.
	DownloadID int64  `json:"downloadId,omitempty"`
	Title      string `json:"title,omitempty"`
	// Note says why it is what it is, in words.
	Note string `json:"note"`
	// ModifiedAt is the last change anywhere in it (a file written, added
	// or removed), in Unix milliseconds.
	ModifiedAt int64 `json:"modifiedAt"`
	// Wait says, for an imported one that isn't removed on its own yet, why
	// and until when (item 154); "" when it may go now. WaitUntil is when
	// (0: not until its date is behind this computer's clock).
	Wait      string `json:"wait,omitempty"`
	WaitUntil int64  `json:"waitUntil,omitempty"`
}

// Leftovers is what a look at the download folders found.
type Leftovers struct {
	Items []Leftover `json:"items"`
	// Total is every item's size; Imported the imported ones'.
	Total    int64 `json:"total"`
	Imported int64 `json:"imported"`
	// Skipped says, per client, why its folders weren't looked at.
	Skipped   []string `json:"skipped"`
	CheckedAt int64    `json:"checkedAt"`
}

// leftoverQuiet is how long a folder must have been left alone before
// StayArrwhile deletes it on its own (Automatic, Remove all imported, and a
// dropped download's clean-up): one that changed more recently may be a new
// download writing into it, whatever the records say (v0.4.3).
const leftoverQuiet = 30 * time.Minute

// leftoversTTL is how long a look is reused (Activity asks on every
// change).
const leftoversTTL = 2 * time.Minute

// FindLeftovers looks at the folders StayArrwhile's downloads went to, for
// files and folders no download in the client matches. The folders looked
// at are the ones holding a download's own folder or file (named after
// it), outside the library. A look made in the last two minutes is reused
// unless fresh.
func (s *Service) FindLeftovers(ctx context.Context, fresh bool) (Leftovers, error) {
	s.leftMu.Lock()
	defer s.leftMu.Unlock()
	if !fresh && s.leftAt != 0 && s.Clock.Now().UnixMilli()-s.leftAt < leftoversTTL.Milliseconds() {
		return s.left, nil
	}
	out, err := s.findLeftovers(ctx)
	if err != nil {
		return Leftovers{}, err
	}
	s.left, s.leftAt = out, s.Clock.Now().UnixMilli()
	return out, nil
}

func (s *Service) findLeftovers(ctx context.Context) (Leftovers, error) {
	out := Leftovers{Items: []Leftover{}, Skipped: []string{}, CheckedAt: s.Clock.Now().UnixMilli()}
	clients, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return out, fmt.Errorf("read the download clients: %w", err)
	}
	// Every download's files, any client's: a folder holding another
	// download's is never one download's own (ownEntry).
	rowsOf := map[int64][]dbgen.Download{}
	var all []entryAt
	for _, cfg := range clients {
		rows, err := s.DB.Q.ListDownloadsOfClient(ctx, cfg.ID)
		if err != nil {
			return out, fmt.Errorf("read %s's downloads: %w", cfg.Name, err)
		}
		rowsOf[cfg.ID] = rows
		for _, d := range rows {
			if d.OutputPath != "" {
				all = append(all, entryAt{d.ID, pathKey(s.LocalPath(ctx, cfg.ID, d.OutputPath)), isActive(d.Status)})
			}
		}
	}
	held := holders(all)
	// Every folder each client saves into: never a leftover, and never one
	// download's own (ownEntry).
	guards := map[int64]ownGuard{}
	var saves ownGuard
	for _, cfg := range clients {
		if len(rowsOf[cfg.ID]) == 0 || cfg.Enabled == 0 {
			continue
		}
		guards[cfg.ID] = s.guardFor(ctx, cfg, held)
		saves.folders = append(saves.folders, guards[cfg.ID].folders...)
	}
	listed := map[string]bool{} // a folder two clients share is listed once
	for _, cfg := range clients {
		rows := rowsOf[cfg.ID]
		if len(rows) == 0 {
			continue
		}
		if cfg.Enabled == 0 {
			out.Skipped = append(out.Skipped, cfg.Name+" is turned off, so its folders weren't looked at.")
			continue
		}
		if guards[cfg.ID].failed {
			// Without every folder it saves into, a category's folder could
			// be taken for a leftover and deleted whole.
			out.Skipped = append(out.Skipped, cfg.Name+" couldn't say which folders it saves into, so its folders weren't looked at.")
			continue
		}
		// Every download the client has, in any category: their files are
		// never anyone's leftovers.
		items, err := s.client(ctx, cfg).Items(ctx, "")
		if err != nil {
			out.Skipped = append(out.Skipped, cfg.Name+" couldn't be asked what it has, so its folders weren't looked at.")
			continue
		}
		type rowAt struct {
			key string
			d   dbgen.Download
		}
		var at []rowAt // each download's own entry, newest first
		folders := []string{}
		seen := map[string]bool{}
		guard := guards[cfg.ID]
		for _, d := range rows {
			local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, cfg.ID, d.OutputPath)))
			own := ownEntry(guard, d, local)
			at = append(at, rowAt{pathKey(own), d})
			parent := filepath.Dir(own)
			if !namedAfter(filepath.Base(own), d.Title) || filepath.Dir(parent) == parent || seen[pathKey(parent)] {
				continue
			}
			seen[pathKey(parent)] = true
			if s.insideLibrary(ctx, parent) != "" {
				continue
			}
			folders = append(folders, parent)
		}
		for _, folder := range folders {
			entries, err := os.ReadDir(folder)
			if err != nil {
				continue // gone, or not visible from here
			}
			for _, e := range entries {
				name := e.Name()
				if systemEntry(name) {
					continue // the system's own (.DS_Store, @eaDir, #recycle)
				}
				if strings.HasPrefix(name, "_UNPACK_") {
					continue // SABnzbd is unpacking into it
				}
				p := filepath.Join(folder, name)
				if listed[pathKey(p)] || saves.clientFolder(p) {
					continue // listed already, or a folder a client saves into (a category's) or one holding one
				}
				// The client's own when an item's files are at it, inside it
				// (a one-file torrent in a folder: qBittorrent's content_path
				// is the file) or around it (item 157 D-4): it was listed as
				// no one's, and Remove deleted a seeding torrent's data.
				if _, used := s.itemAt(ctx, cfg, items, p, ""); used || s.insideLibrary(ctx, p) != "" {
					continue
				}
				// The download whose own entry it is: that entry, and nothing
				// around it. A folder that merely holds a download's files was
				// handed whole to that download, with whatever else was in it.
				var d dbgen.Download
				known := false
				for _, r := range at {
					if r.key == pathKey(p) {
						d, known = r.d, true
						break
					}
				}
				if _, holds := held[pathKey(p)]; !known && holds {
					continue // a folder holding downloads' files, not one download's own
				}
				if known && isActive(d.Status) {
					continue // the queue still has it
				}
				if s.sharedWith(ctx, d, p) != "" {
					// The same release grabbed again: the new copy writes
					// here, before its first poll says so (v0.4.3).
					continue
				}
				l := Leftover{Path: filepath.ToSlash(p), Name: name, Client: cfg.Name}
				size, changed := sizeOf(p)
				l.Size, l.ModifiedAt = size, changed.UnixMilli()
				s.classify(ctx, &l, d, known)
				if l.Kind == LeftImported {
					l.Wait, l.WaitUntil = s.waitFor(changed)
				}
				out.Items = append(out.Items, l)
				listed[pathKey(p)] = true
				out.Total += l.Size
				if l.Kind == LeftImported {
					out.Imported += l.Size
				}
			}
		}
	}
	order := map[string]int{LeftImported: 0, LeftPartial: 1, LeftUnknown: 2}
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.Kind != b.Kind {
			return order[a.Kind] < order[b.Kind]
		}
		return a.Size > b.Size
	})
	return out, nil
}

// classify says what a leftover is.
func (s *Service) classify(ctx context.Context, l *Leftover, d dbgen.Download, known bool) {
	l.Kind = LeftUnknown
	if !known {
		l.Note = "No download StayArrwhile knows of was here."
		return
	}
	l.DownloadID, l.Title = d.ID, d.Title
	imported, missing := s.importedIntact(ctx, d)
	switch {
	case imported && missing == "":
		l.Kind = LeftImported
		l.Note = "Imported; the library has its own copy."
	case imported:
		l.Note = "Imported, but " + missing + " isn't in the library any more, so this may be the only copy."
	case d.Progress < 1 && d.Status != "imported":
		l.Kind = LeftPartial
		l.Note = fmt.Sprintf("A download that never finished (%d%%).", int(d.Progress*100))
	default:
		l.Note = "Finished, but never imported."
	}
}

// importedIntact reports whether a download was imported, and the first
// file its import placed that the library no longer has ("" when none).
func (s *Service) importedIntact(ctx context.Context, d dbgen.Download) (bool, string) {
	rows, err := s.DB.Q.HistoryForDownload(ctx, &d.ID)
	if err != nil {
		return false, ""
	}
	imported := false
	for _, h := range rows {
		imported = imported || h.Event == "imported" || h.Event == "upgraded"
	}
	if !imported {
		return false, ""
	}
	return true, s.missingImports(ctx, d)
}

// ErrNotLeftover is a path that isn't (or is no longer) a leftover.
var ErrNotLeftover = errors.New("that isn't in the download folders' leftovers any more; look again")

// RemoveLeftover deletes one leftover a person chose. It looks again first,
// so only what is a leftover now goes.
func (s *Service) RemoveLeftover(ctx context.Context, path string) (Leftover, error) {
	found, err := s.FindLeftovers(ctx, true)
	if err != nil {
		return Leftover{}, err
	}
	for _, l := range found.Items {
		if pathKey(filepath.FromSlash(l.Path)) == pathKey(filepath.FromSlash(path)) {
			return l, s.removeLeftover(ctx, l, "a person")
		}
	}
	return Leftover{}, ErrNotLeftover
}

// RemoveImportedLeftovers deletes every imported leftover (Remove all
// imported, and the autopilot's Automatic). Partial and unknown ones stay.
func (s *Service) RemoveImportedLeftovers(ctx context.Context, by string) (removed, kept []Leftover, err error) {
	found, err := s.FindLeftovers(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	removed, kept = []Leftover{}, []Leftover{}
	var errs []error
	for _, l := range found.Items {
		if l.Kind != LeftImported {
			continue
		}
		if l.Wait != "" {
			// A recent change waits until it has been quiet a while, and
			// says so (item 154: it was skipped without a word, "Freed 0 B").
			kept = append(kept, l)
			continue
		}
		if err := s.removeLeftover(ctx, l, by); err != nil {
			errs = append(errs, err)
			continue
		}
		removed = append(removed, l)
	}
	return removed, kept, errors.Join(errs...)
}

// FarAhead is how far ahead of this computer's clock a leftover's date
// must be for System health to say so (item 154): a share whose clock
// runs that far ahead would keep its leftovers for good.
const FarAhead = 24 * time.Hour

// waitFor says why an imported leftover changed at changed isn't removed
// on its own yet, and until when ("" when it may go now; item 154).
func (s *Service) waitFor(changed time.Time) (why string, until int64) {
	now := s.Clock.Now()
	if !s.recent(changed) {
		return "", 0
	}
	if changed.After(now.Add(time.Minute)) {
		ahead := changed.Sub(now).Round(time.Minute)
		why = "its date is " + plainDuration(ahead) + " ahead of this computer's clock, so it waits until that time has passed"
		if ahead > FarAhead {
			why = "its date is " + plainDuration(ahead) + " ahead of this computer's clock: check the clock of the share it's on (System health says so too)"
		}
		return why, changed.Add(leftoverQuiet).UnixMilli()
	}
	ago := now.Sub(changed).Round(time.Minute)
	return "changed " + plainDuration(ago) + " ago; it goes once it has been quiet for 30 minutes", changed.Add(leftoverQuiet).UnixMilli()
}

// plainDuration is a duration in words: "4 minutes", "2 hours", "3 days".
func plainDuration(d time.Duration) string {
	unit := func(n int64, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return strconv.FormatInt(n, 10) + " " + one + "s"
	}
	switch {
	case d < time.Minute:
		return "less than a minute"
	case d < time.Hour:
		return unit(int64(d/time.Minute), "minute")
	case d < 48*time.Hour:
		return unit(int64(d/time.Hour), "hour")
	}
	return unit(int64(d/(24*time.Hour)), "day")
}

// LeftoversAhead names the leftovers, from the last look (no new one),
// whose date is far ahead of this computer's clock (item 154).
func (s *Service) LeftoversAhead() []Leftover {
	s.leftMu.Lock()
	defer s.leftMu.Unlock()
	var out []Leftover
	for _, l := range s.left.Items {
		if l.ModifiedAt > s.Clock.Now().Add(FarAhead).UnixMilli() {
			out = append(out, l)
		}
	}
	return out
}

func (s *Service) removeLeftover(ctx context.Context, l Leftover, by string) error {
	p := filepath.FromSlash(l.Path)
	if root := s.insideLibrary(ctx, p); root != "" {
		return fmt.Errorf("%s is inside the library folder %s, so it was kept", l.Name, root)
	}
	if why := s.stillOwn(ctx, l, p); why != "" {
		return fmt.Errorf("%s was kept: %s; look again", l.Name, why)
	}
	if err := os.RemoveAll(p); err != nil {
		return fmt.Errorf("delete %s: %w", l.Name, err)
	}
	s.leftMu.Lock()
	s.leftAt = 0
	s.leftMu.Unlock()
	s.Log.Info("deleted a leftover in the download folder", "path", l.Path, "kind", l.Kind, "size", l.Size, "by", by, "download_id", l.DownloadID)
	if l.DownloadID != 0 {
		if d, err := s.DB.Q.GetDownload(ctx, l.DownloadID); err == nil {
			note := "Its files, left in the download folder, were deleted"
			if d.CleanupNote != "" {
				note = d.CleanupNote + "; its files, left in the download folder, were deleted later"
			}
			s.setCleanup(ctx, d, "removed", note)
		}
	}
	return nil
}

// stillOwn checks a download's leftover again just before it is deleted
// ("" when it may go): no download on its way uses it now, and when it is
// the folder around the download's files (ownEntry), everything in it is
// still named after the download. The look may be minutes old.
func (s *Service) stillOwn(ctx context.Context, l Leftover, p string) string {
	if l.DownloadID == 0 {
		return "" // no one's: a person chose it, one at a time
	}
	d, err := s.DB.Q.GetDownload(ctx, l.DownloadID)
	if err != nil {
		return "its download couldn't be read"
	}
	if other := s.sharedWith(ctx, d, p); other != "" {
		return "the download " + other + " uses it now"
	}
	local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, d.ClientID, d.OutputPath)))
	if d.OutputPath != "" && pathKey(p) == pathKey(filepath.Dir(local)) {
		return onlyItsOwn(p, d.Title)
	}
	return ""
}

func isActive(status string) bool {
	switch status {
	case "queued", "downloading", "paused", "completed", "importing", "blocked":
		return true
	}
	return false
}

// pathKey compares paths the way the filesystem does.
func pathKey(p string) string {
	p = filepath.Clean(filepath.FromSlash(p))
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(p)
	}
	return p
}

// sizeOf is a file's size, or a folder's files' sizes added up, and the
// last change anywhere in it (a folder's own time moves when something is
// added to it or removed from it, a file's when it is written).
func sizeOf(p string) (int64, time.Time) {
	var n int64
	var changed time.Time
	_ = filepath.WalkDir(p, func(_ string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // best effort
		}
		info, err := de.Info()
		if err != nil {
			return nil //nolint:nilerr // best effort
		}
		if !de.IsDir() {
			n += info.Size()
		}
		if info.ModTime().After(changed) {
			changed = info.ModTime()
		}
		return nil
	})
	return n, changed
}

// recent reports whether a change is within leftoverQuiet of now (or
// ahead of this machine's clock, as a share's clock may be).
func (s *Service) recent(changed time.Time) bool {
	return s.Clock.Now().Sub(changed) < leftoverQuiet
}
