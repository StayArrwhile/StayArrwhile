//go:build !linux && !windows

package fsx

import (
	"errors"
	"syscall"
)

// noReplace: no atomic no-replace rename here; the name is claimed first.
func noReplace(_, _ string) error { return errUnsupported }

func crossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }
