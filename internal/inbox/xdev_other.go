//go:build !windows

package inbox

import (
	"errors"
	"syscall"
)

// crossDevice is a link or move refused because the two places are on
// different filesystems.
func crossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }
