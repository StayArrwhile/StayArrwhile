//go:build windows

package bulk

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// sameDisk reports whether two folders are on one volume, for the
// confirm's estimate.
func sameDisk(a, b string) bool {
	va, err := filepath.Abs(a)
	if err != nil {
		return false
	}
	vb, err := filepath.Abs(b)
	if err != nil {
		return false
	}
	return strings.EqualFold(filepath.VolumeName(va), filepath.VolumeName(vb))
}

// crossDevice is a rename refused because the two places are different
// volumes.
func crossDevice(err error) bool {
	return errors.Is(err, syscall.EXDEV) || errors.Is(err, windows.ERROR_NOT_SAME_DEVICE)
}

// diskFull is a write refused for want of space.
func diskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL)
}
