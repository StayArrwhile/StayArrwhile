//go:build windows

package inbox

import (
	"errors"
	"syscall"

	"golang.org/x/sys/windows"
)

// crossDevice is a link or move refused because the two places are on
// different volumes.
func crossDevice(err error) bool {
	return errors.Is(err, syscall.EXDEV) || errors.Is(err, windows.ERROR_NOT_SAME_DEVICE)
}
