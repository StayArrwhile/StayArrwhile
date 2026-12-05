//go:build linux

package fsx

import (
	"errors"
	"syscall"

	"golang.org/x/sys/unix"
)

// noReplace is renameat2 with RENAME_NOREPLACE: atomic, for files and
// folders. A filesystem without it (some network shares) answers EINVAL.
func noReplace(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EOPNOTSUPP):
		return errUnsupported
	}
	return linkErr(from, to, err)
}

func crossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }

// renameOver is rename(2), which replaces the empty placeholder a claim
// made (os.Rename refuses an existing folder, even an empty one).
func renameOver(from, to string) error {
	if err := syscall.Rename(from, to); err != nil {
		return linkErr(from, to, err)
	}
	return nil
}
