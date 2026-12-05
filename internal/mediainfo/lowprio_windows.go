//go:build windows

package mediainfo

import (
	"os/exec"
	"syscall"
)

// StartLow starts cmd in the idle priority class (field notes item 58).
func StartLow(cmd *exec.Cmd) error {
	const idlePriorityClass = 0x00000040
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= idlePriorityClass
	return cmd.Start()
}
