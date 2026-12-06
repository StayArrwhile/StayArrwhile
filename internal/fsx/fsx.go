// Package fsx moves files and folders without replacing what is at the
// destination.
//
// os.Rename replaces an existing file: on Linux always, and on Windows Go
// passes MOVEFILE_REPLACE_EXISTING. A check before it ("is anything at the
// destination?") leaves a gap in which a file can arrive and then be
// overwritten, and StayArrwhile often works on network shares (CIFS/SMB
// mounts) where other programs write too. So every rename or move of a
// library file goes through RenameNoReplace.
package fsx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ErrExist means something (a file, a folder or a link) is already at the
// destination, so nothing was moved. errors.Is(err, fs.ErrExist) holds too.
var ErrExist = fmt.Errorf("something is already there: %w", fs.ErrExist)

// ops are the steps RenameNoReplace takes; tests replace them to stand in
// for filesystems that refuse links or a no-replace rename, or that ignore
// the case of names.
type ops struct {
	lstat  func(name string) (fs.FileInfo, error)
	link   func(from, to string) error
	remove func(path string) error
	// noReplace is the platform's no-replace rename: renameat2 with
	// RENAME_NOREPLACE on Linux, MoveFileEx without
	// MOVEFILE_REPLACE_EXISTING on Windows; errUnsupported elsewhere.
	noReplace func(from, to string) error
	// atomic says whether noReplace truly refuses atomically for a
	// destination folder: always on Windows; on Linux only on local
	// filesystems (on CIFS/SMB the kernel accepts RENAME_NOREPLACE but only
	// checks the name first, and FUSE filesystems may ignore it).
	atomic func(dir string) bool
	// rename moves onto the claimed placeholder, replacing it: rename(2) on
	// Linux and macOS (os.Rename refuses to replace even an empty folder
	// there), os.Rename on Windows (where folders never take this path).
	rename func(from, to string) error
	// mark sets a claimed placeholder's mark (markClaim).
	mark func(name string) error
	// afterClaim runs once the destination's name is claimed (tests only).
	afterClaim func(to string)
}

// errUnsupported: this step can't be used here; try the next.
var errUnsupported = errors.New("not supported here")

var std = ops{lstat: os.Lstat, link: os.Link, remove: os.Remove, noReplace: noReplace, atomic: atomicNoReplace, rename: renameOver, mark: markClaim}

// RenameNoReplace moves from to to on the same filesystem, and refuses
// with ErrExist when anything is at to. In order:
//
//  1. where the platform's no-replace rename is truly atomic (Windows'
//     MoveFileEx; Linux's renameat2 RENAME_NOREPLACE on a local
//     filesystem), that;
//  2. for a file, a hard link at to, which the filesystem refuses for a
//     taken name (on a share, the server does), then removing from;
//  3. claiming the name first: an exclusive, empty, marked placeholder at
//     to (a file created with O_CREAT|O_EXCL, or an empty folder), checked
//     again just before a rename onto it. This narrows the gap to the
//     moment between that check and the rename; it is not atomic. Anything
//     that wrote into the placeholder or replaced it is kept, and the move
//     is refused. A failure removes the placeholder, while it is still
//     ours; a crash can leave it, an empty file LeftClaim recognises.
//
// Across filesystems it moves nothing and returns the system's error
// (errors.Is(err, syscall.EXDEV), or ERROR_NOT_SAME_DEVICE on Windows):
// copying is the caller's decision. A rename that only changes the name's
// case, on a filesystem that ignores case, goes through a temporary name
// beside it (RenamingMark), put back on a failure.
func RenameNoReplace(from, to string) error { return std.renameNoReplace(from, to) }

func (o ops) renameNoReplace(from, to string) error {
	src, err := o.lstat(from)
	if err != nil {
		return err
	}
	if dst, err := o.lstat(to); err == nil {
		if filepath.Clean(from) != filepath.Clean(to) && strings.EqualFold(from, to) && Same(src, dst) {
			return o.caseOnly(from, to) // the same file under another case
		}
		return linkErr(from, to, ErrExist)
	}
	if o.atomic(filepath.Dir(to)) {
		switch err := o.noReplace(from, to); {
		case err == nil:
			return nil
		case errors.Is(err, fs.ErrExist):
			return linkErr(from, to, ErrExist)
		case !errors.Is(err, errUnsupported):
			return err // across disks, or a refusal: nothing moved
		}
	}
	if !src.IsDir() {
		switch err := o.link(from, to); {
		case err == nil:
			return o.unlinkSource(from, to)
		case errors.Is(err, fs.ErrExist):
			return linkErr(from, to, ErrExist)
		case crossDevice(err):
			return err
		}
		// Links refused (a share without them, too many links): next.
	}
	return o.claimThenRename(from, to, src.IsDir())
}

// unlinkSource removes the source's name once a link has given the file
// its new one. If that fails, the file must never lose both names: a
// source already gone (another program's delete, or a share's retried
// unlink answering "not found" after the first one worked) means the move
// happened; otherwise the new name is taken back off, but only while the
// source is still there and the same file.
func (o ops) unlinkSource(from, to string) error {
	err := o.remove(from)
	if err == nil {
		return nil
	}
	a, errA := o.lstat(from)
	if errors.Is(errA, fs.ErrNotExist) {
		return nil // the file is at to alone, as a move leaves it
	}
	b, errB := o.lstat(to)
	if errA != nil || errB != nil || !Same(a, b) {
		return linkErr(from, to, fmt.Errorf("couldn't remove the old name (%w), and the two names can't be told to be one file: both are kept", err))
	}
	if rerr := o.remove(to); rerr != nil {
		return linkErr(from, to, fmt.Errorf("couldn't remove the old name (%w), nor take the new one back off (%w): the file is under both", err, rerr))
	}
	return linkErr(from, to, err)
}

// claimMark is a placeholder's modification time, which tells a claim a
// crash left behind from a real empty file.
var claimMark = time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)

// LeftClaim says whether a file is a placeholder a move claimed and a crash
// left: an empty regular file with the claim's mark.
func LeftClaim(fi fs.FileInfo) bool {
	d := fi.ModTime().Sub(claimMark)
	return fi.Mode().IsRegular() && fi.Size() == 0 && d < 2*time.Second && d > -2*time.Second
}

func markClaim(name string) error { return os.Chtimes(name, claimMark, claimMark) }

// claimThenRename takes the destination's name with an exclusive, empty
// placeholder, checks just before the rename that it is still exactly
// that, then renames onto it.
func (o ops) claimThenRename(from, to string, dir bool) error {
	if dir {
		if err := os.Mkdir(to, 0o755); err != nil { //nolint:gosec // a library folder's mode
			return claimErr(from, to, err)
		}
	} else {
		f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644) //nolint:gosec // media files must be readable by Jellyfin and Plex
		if err != nil {
			return claimErr(from, to, err)
		}
		made, _ := pinned(o.lstat(to)) // the exclusive create made it: ours
		if err = f.Close(); err == nil {
			err = o.mark(to)
		}
		if err != nil {
			// Unmarked, it would block the name as an empty file nothing
			// recognises: it goes, while it is still the empty file made.
			if now, lerr := o.lstat(to); made != nil && lerr == nil && os.SameFile(made, now) && now.Mode().IsRegular() && now.Size() == 0 {
				_ = os.Remove(to)
			}
			return linkErr(from, to, err)
		}
	}
	held, err := pinned(o.lstat(to))
	if err != nil {
		return linkErr(from, to, err)
	}
	if o.afterClaim != nil {
		o.afterClaim(to)
	}
	// Still our empty placeholder? A writer that opened the name without
	// O_EXCL, or a program that replaced it, keeps what it put there.
	if !o.stillClaim(to, held, dir) {
		return linkErr(from, to, ErrExist)
	}
	if err := o.rename(from, to); err != nil {
		_ = o.removeClaim(to, held, dir)
		if errors.Is(err, fs.ErrExist) || errors.Is(err, syscall.ENOTEMPTY) {
			return linkErr(from, to, ErrExist)
		}
		return err
	}
	return nil
}

// stillClaim says whether the name still holds the placeholder made: the
// same file (or folder), empty, unchanged.
func (o ops) stillClaim(to string, held fs.FileInfo, dir bool) bool {
	now, err := o.lstat(to)
	if err != nil || !Same(held, now) {
		return false
	}
	if dir {
		entries, err := os.ReadDir(to)
		return err == nil && now.IsDir() && len(entries) == 0
	}
	return now.Mode().IsRegular() && now.Size() == 0
}

// removeClaim takes the placeholder away, only while it is still ours.
func (o ops) removeClaim(to string, held fs.FileInfo, dir bool) error {
	if !o.stillClaim(to, held, dir) {
		return nil
	}
	return os.Remove(to)
}

// claimErr is a claim that couldn't be made: a taken name is ErrExist.
func claimErr(from, to string, err error) error {
	if errors.Is(err, fs.ErrExist) {
		return linkErr(from, to, ErrExist)
	}
	return linkErr(from, to, err)
}

// RenamingMark is in the temporary name a case-only rename passes through:
// "<new name>.stayarr-renaming-<token>". A crash between its two steps
// leaves the file under that name, beside where it was going, never under
// a hidden or partial name that a clean-up could take.
const RenamingMark = ".stayarr-renaming-"

// caseOnly renames a file to another case of its own name, through a
// temporary name, each step without replacing; a failed second step puts
// it back.
func (o ops) caseOnly(from, to string) error {
	tmp := to + RenamingMark + strconv.FormatInt(time.Now().UnixNano(), 36)
	if err := o.renameNoReplace(from, tmp); err != nil {
		return err
	}
	if err := o.renameNoReplace(tmp, to); err != nil {
		if back := o.renameNoReplace(tmp, from); back != nil {
			return linkErr(from, to, fmt.Errorf("%w; and it couldn't go back (%w), so it is at %s", err, back, tmp))
		}
		return err
	}
	return nil
}

// Same says whether two names are one file, as far as can be told: the
// same size and modification time, and either the system says they are
// the same file, or both have more than one name (where it can't tell, as
// on CIFS mounts without server inode numbers). A bare "same file" alone
// isn't trusted there either, as those mounts can make inode numbers up.
func Same(a, b fs.FileInfo) bool {
	if a.Size() != b.Size() || !a.ModTime().Equal(b.ModTime()) || a.IsDir() != b.IsDir() {
		return false
	}
	return os.SameFile(a, b) || (Links(a) >= 2 && Links(b) >= 2)
}

// pinned reads a file's identity now: on Windows, os.SameFile reads a
// file's ID by its path only when first asked, by which time another file
// may be at that path.
func pinned(fi fs.FileInfo, err error) (fs.FileInfo, error) {
	if err == nil {
		_ = os.SameFile(fi, fi)
	}
	return fi, err
}

func linkErr(from, to string, err error) error {
	return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
}
