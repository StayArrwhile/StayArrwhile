// Package fsx moves files and folders without ever replacing what is at
// the destination.
//
// os.Rename replaces an existing file: on Linux always, and on Windows Go
// passes MOVEFILE_REPLACE_EXISTING. A check before it ("is anything at the
// destination?") leaves a gap in which a file can arrive and then be
// overwritten, and StayArrwhile often works on network shares (CIFS/SMB
// mounts) where other programs write too. So every rename or move of a
// library file goes through RenameNoReplace, which refuses atomically.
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

// ops are the steps RenameNoReplace tries; tests replace them to stand in
// for filesystems that refuse links or RENAME_NOREPLACE.
type ops struct {
	link   func(from, to string) error
	remove func(path string) error
	// noReplace is the platform's atomic no-replace rename: renameat2 with
	// RENAME_NOREPLACE on Linux, MoveFileEx without
	// MOVEFILE_REPLACE_EXISTING on Windows; errUnsupported elsewhere.
	noReplace func(from, to string) error
	// rename moves onto the claimed placeholder, replacing it: rename(2) on
	// Linux and macOS (os.Rename refuses to replace even an empty folder
	// there), os.Rename on Windows (where folders never take this path).
	rename func(from, to string) error
	// afterClaim runs once the destination's name is claimed (tests only).
	afterClaim func(to string)
}

// errUnsupported: this step can't be used here; try the next.
var errUnsupported = errors.New("not supported here")

var std = ops{link: os.Link, remove: os.Remove, noReplace: noReplace, rename: renameOver}

// RenameNoReplace moves from to to on the same filesystem, and refuses
// with ErrExist when anything is at to. It tries, in order:
//
//  1. for a file, a hard link at to (which refuses an existing name
//     atomically), then removing from;
//  2. the platform's no-replace rename (renameat2 RENAME_NOREPLACE on
//     Linux, MoveFileEx on Windows), unless the filesystem doesn't offer it;
//  3. claiming the name first: an exclusive, empty placeholder at to (a
//     file created with O_CREAT|O_EXCL, or an empty folder), then a rename
//     onto it, so the only thing ever replaced is that placeholder, made a
//     moment before. A failure removes it.
//
// Across filesystems it moves nothing and returns the system's error
// (errors.Is(err, syscall.EXDEV), or ERROR_NOT_SAME_DEVICE on Windows):
// copying is the caller's decision. A rename that only changes the name's
// case, on a filesystem that ignores case, goes through a temporary name.
func RenameNoReplace(from, to string) error { return std.renameNoReplace(from, to) }

func (o ops) renameNoReplace(from, to string) error {
	src, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if dst, err := os.Lstat(to); err == nil {
		if os.SameFile(src, dst) && filepath.Clean(from) != filepath.Clean(to) && strings.EqualFold(from, to) {
			return o.caseOnly(from, to) // the same file under another case
		}
		return linkErr(from, to, ErrExist)
	}
	if !src.IsDir() {
		switch err := o.link(from, to); {
		case err == nil:
			if err := o.remove(from); err != nil {
				// Two names for one file: take the new one back off.
				_ = o.remove(to)
				return linkErr(from, to, err)
			}
			return nil
		case errors.Is(err, fs.ErrExist):
			return linkErr(from, to, ErrExist)
		case crossDevice(err):
			return err
		}
		// Links refused (a share without them, too many links): next.
	}
	switch err := o.noReplace(from, to); {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrExist):
		return linkErr(from, to, ErrExist)
	case !errors.Is(err, errUnsupported):
		return err
	}
	return o.claimThenRename(from, to, src.IsDir())
}

// claimThenRename takes the destination's name with an exclusive, empty
// placeholder, then renames onto it.
func (o ops) claimThenRename(from, to string, dir bool) error {
	var claim error
	if dir {
		claim = os.Mkdir(to, 0o700)
	} else {
		var f *os.File
		if f, claim = os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); claim == nil { //nolint:gosec // the destination's placeholder
			claim = f.Close()
		}
	}
	if claim != nil {
		if errors.Is(claim, fs.ErrExist) {
			return linkErr(from, to, ErrExist)
		}
		return linkErr(from, to, claim)
	}
	held, err := os.Lstat(to)
	if err != nil {
		return linkErr(from, to, err)
	}
	if o.afterClaim != nil {
		o.afterClaim(to)
	}
	if err := o.rename(from, to); err != nil {
		// Only the placeholder goes, and only while it is still ours and
		// empty.
		if now, lerr := os.Lstat(to); lerr == nil && os.SameFile(held, now) && (dir || now.Size() == 0) {
			_ = os.Remove(to)
		}
		if errors.Is(err, fs.ErrExist) || errors.Is(err, syscall.ENOTEMPTY) {
			return linkErr(from, to, ErrExist)
		}
		return err
	}
	return nil
}

// caseOnly renames a file to another case of its own name, through a
// temporary name, each step without replacing.
func (o ops) caseOnly(from, to string) error {
	tmp := filepath.Join(filepath.Dir(to), ".stayarr-rename-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	if err := o.renameNoReplace(from, tmp); err != nil {
		return err
	}
	if err := o.renameNoReplace(tmp, to); err != nil {
		_ = o.renameNoReplace(tmp, from)
		return err
	}
	return nil
}

func linkErr(from, to string, err error) error {
	return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
}
