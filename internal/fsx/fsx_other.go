//go:build !linux && !windows

package fsx

import (
	"errors"
	"syscall"
)

// noReplace: no atomic no-replace rename here; the name is claimed first.
func noReplace(_, _ string) error { return errUnsupported }

func crossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }

// renameOver is rename(2), which replaces the empty placeholder a claim
// made (os.Rename refuses an existing folder, even an empty one).
func renameOver(from, to string) error {
	if err := syscall.Rename(from, to); err != nil {
		return linkErr(from, to, err)
	}
	return nil
}
