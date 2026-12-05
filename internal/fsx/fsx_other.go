//go:build !linux && !windows

package fsx

import (
	"errors"
	"io/fs"
	"syscall"
)

// noReplace: no atomic no-replace rename here; a link, or the name claimed
// first.
func noReplace(_, _ string) error { return errUnsupported }

func atomicNoReplace(string) bool { return false }

// Links is how many names a file has: not told here, so Same leans on the
// system's own "same file" alone.
func Links(fs.FileInfo) uint64 { return 0 }

func crossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }

// renameOver is rename(2), which replaces the empty placeholder a claim
// made (os.Rename refuses an existing folder, even an empty one).
func renameOver(from, to string) error {
	if err := syscall.Rename(from, to); err != nil {
		return linkErr(from, to, err)
	}
	return nil
}
