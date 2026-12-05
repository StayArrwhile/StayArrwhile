//go:build windows

package fsx

import (
	"errors"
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

// longPath gives a path past Windows' old 260-character limit the \?\
// form, as os.Rename does for itself.
func longPath(p string) string {
	if len(p) < 248 || strings.HasPrefix(p, `\?\`) {
		return p
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if strings.HasPrefix(abs, `\`) {
		return `\?\UNC\` + abs[2:]
	}
	return `\?\` + abs
}

func crossDevice(err error) bool {
	return errors.Is(err, syscall.EXDEV) || errors.Is(err, windows.ERROR_NOT_SAME_DEVICE)
}
