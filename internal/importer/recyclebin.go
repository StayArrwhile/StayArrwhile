package importer

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// EmptyRecycleBin deletes recycled files older than the retention, then
// the folders that leaves empty (item 177: the title folders stayed, empty,
// for good). A folder goes only from inside the bin, never the bin itself,
// deepest first, and only if it hadn't changed in the hour before the walk
// (read before its files go, since deleting them changes it), so a recycle
// in progress isn't raced; os.Remove refuses a folder that isn't empty, so
// a file landing meanwhile is never lost. It returns how many files and
// folders went.
func EmptyRecycleBin(bin string, now, olderThan time.Time, roots []string) (files, folders int, err error) {
	if msg := RecycleBinProblem(bin, roots); msg != "" {
		return 0, 0, &BinError{Msg: msg}
	}
	type dir struct {
		path  string
		quiet bool // unchanged in the hour before the walk
	}
	var dirs []dir
	err = filepath.WalkDir(bin, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		info, ierr := de.Info()
		if ierr != nil {
			return nil //nolint:nilerr // vanished
		}
		if de.IsDir() {
			if p != bin {
				dirs = append(dirs, dir{p, info.ModTime().Before(now.Add(-time.Hour))})
			}
			return nil
		}
		if info.ModTime().Before(olderThan) {
			if os.Remove(p) == nil { //nolint:gosec // the recycle bin is ours; files there are only ever deleted
				files++
			}
		}
		return nil
	})
	if err != nil {
		return files, 0, err
	}
	// The walk lists a folder before what's in it: backwards, each folder
	// comes after the folders inside it.
	for i := len(dirs) - 1; i >= 0; i-- {
		if dirs[i].quiet && os.Remove(dirs[i].path) == nil { //nolint:gosec // inside the recycle bin, and only if empty
			folders++
		}
	}
	return files, folders, nil
}

// BinError means the recycle bin can't be emptied: it is, or holds, a
// library folder (field notes item 137, W1-1).
type BinError struct{ Msg string }

func (e *BinError) Error() string { return e.Msg }

// RecycleBinProblem says, in plain words, why bin can't be the recycle
// bin: it's the top of a disk, or it is or holds one of the root folders,
// so emptying it (housekeeping, or Empty now) would delete the library.
// Nothing checked: a bin set to /media, or to a root folder, was accepted
// and emptied (field notes item 137, W1-1). "" means it's fine.
func RecycleBinProblem(bin string, roots []string) string {
	if strings.TrimSpace(bin) == "" {
		return ""
	}
	b := cleanPath(bin)
	if filepath.Dir(filepath.FromSlash(b)) == filepath.FromSlash(b) {
		return "That's the top of a disk: emptying the bin would delete everything on it. Use a folder of its own, such as /media/_recycle."
	}
	for _, r := range roots {
		rp := cleanPath(r)
		if samePath(rp, b) {
			return "That's the root folder " + r + ": emptying the bin would delete the library in it. Use a folder of its own, such as /media/_recycle."
		}
		if under(rp, b) {
			return "That folder holds the root folder " + r + ": emptying the bin would delete the library in it. Use a folder of its own beside it, such as " + path.Join(b, "_recycle") + "."
		}
	}
	return ""
}

func cleanPath(p string) string {
	return filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.TrimSpace(p))))
}

// samePath compares two cleaned slash paths; Windows paths ignore case.
func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// under reports whether p is inside dir (both cleaned slash paths).
func under(p, dir string) bool {
	prefix := strings.TrimSuffix(dir, "/") + "/"
	if len(p) <= len(prefix) {
		return false
	}
	return samePath(p[:len(prefix)], prefix)
}

// recycle moves p into the recycle bin, keeping the film folder name, and
// returns where it went. Names never collide: a timestamp is added.
func (im *Importer) recycle(mm settings.MediaManagement, folder, p string) (string, error) {
	bin := filepath.FromSlash(mm.RecycleBin)
	if bin == "" {
		return "", errors.New("no recycle bin is set in Media management")
	}
	dir := filepath.Join(bin, filepath.Base(folder))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	to := filepath.Join(dir, filepath.Base(p))
	if _, err := os.Lstat(to); err == nil {
		ext := filepath.Ext(to)
		to = strings.TrimSuffix(to, ext) + "." + im.Clock.Now().Format("20060102-150405") + ext
	}
	err := im.Rename(p, to)
	for i := 2; errors.Is(err, fs.ErrExist) && i <= 9; i++ {
		// Taken since the look (two recycled in one second): another name,
		// never over the one already in the bin.
		ext := filepath.Ext(to)
		to = strings.TrimSuffix(strings.TrimSuffix(to, ext), "."+strconv.Itoa(i-1)) + "." + strconv.Itoa(i) + ext
		err = im.Rename(p, to)
	}
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", err
		}
		// Recycle bin on another filesystem: copy, verify, then delete.
		if cerr := copyVerified(p, to, nil); cerr != nil {
			return "", cerr
		}
		if err := os.Remove(p); err != nil {
			return "", err
		}
	}
	now := im.Clock.Now()
	_ = os.Chtimes(to, now, now) // retention counts from recycling
	return filepath.ToSlash(to), nil
}
