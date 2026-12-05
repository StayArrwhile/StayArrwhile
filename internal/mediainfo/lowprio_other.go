//go:build !linux && !windows

package mediainfo

import "os/exec"

// StartLow starts cmd; this platform has no priority hook here.
func StartLow(cmd *exec.Cmd) error { return cmd.Start() }
