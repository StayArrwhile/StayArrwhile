//go:build windows

package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// noReplace is MoveFileEx without MOVEFILE_REPLACE_EXISTING (os.Rename
// passes it, and replaces): atomic, for files and folders on one volume.
func noReplace(from, to string) error {
	f, err := windows.UTF16PtrFromString(longPath(from))
	if err != nil {
		return linkErr(from, to, err)
	}
	t, err := windows.UTF16PtrFromString(longPath(to))
	if err != nil {
		return linkErr(from, to, err)
	}
	switch err := windows.MoveFileEx(f, t, 0); {
	case err == nil:
		return nil
	case errors.Is(err, windows.ERROR_INVALID_FUNCTION), errors.Is(err, windows.ERROR_NOT_SUPPORTED):
		return errUnsupported
	default:
		return linkErr(from, to, err)
	}
}

// The prefixes that lift Windows' old 260-character path limit.
const (
	extendedPrefix = `\\?\`
	uncPrefix      = `\\`
	extendedUNC    = `\\?\UNC\`
)

// longPath gives a path past Windows' old 260-character limit the
// extended-length form (extendedPrefix, or extendedUNC for a share), as
// os.Rename does for itself.
func longPath(p string) string {
	if len(p) < 248 || strings.HasPrefix(p, extendedPrefix) {
		return p
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if strings.HasPrefix(abs, uncPrefix) {
		return extendedUNC + abs[len(uncPrefix):]
	}
	return extendedPrefix + abs
}

// atomicNoReplace: MoveFileEx refuses a taken name atomically, on local
// disks and on shares (the server checks).
func atomicNoReplace(string) bool { return true }

// Links is how many names a file has: Lstat doesn't say on Windows, so
// Same leans on the system's own "same file" (the volume's file ID).
func Links(fs.FileInfo) uint64 { return 0 }

func crossDevice(err error) bool {
	return errors.Is(err, syscall.EXDEV) || errors.Is(err, windows.ERROR_NOT_SAME_DEVICE)
}

// renameOver moves a file onto the empty placeholder a claim made. Folders
// never take the claim path here: MoveFileEx moves them without replacing.
func renameOver(from, to string) error { return os.Rename(from, to) }
