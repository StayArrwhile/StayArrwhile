//go:build !windows

package bulk

import (
	"errors"
	"os"
	"syscall"
)

// sameDisk reports whether two folders are on one filesystem, for the
// confirm's estimate. Two mounts of one filesystem still can't rename
// across: the move then copies, whatever this said.
func sameDisk(a, b string) bool {
	sa, err := os.Stat(a)
	if err != nil {
		return false
	}
	sb, err := os.Stat(b)
	if err != nil {
		return false
	}
	da, ok1 := sa.Sys().(*syscall.Stat_t)
	db, ok2 := sb.Sys().(*syscall.Stat_t)
	return ok1 && ok2 && da.Dev == db.Dev
}

// crossDevice is a rename refused because the two places are different
// disks (or mounts).
func crossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }

// diskFull is a write refused for want of space.
func diskFull(err error) bool { return errors.Is(err, syscall.ENOSPC) }
