//go:build linux

package mediainfo

import (
	"os/exec"
	"runtime"

	"golang.org/x/sys/unix"
)

// StartLow starts cmd at the lowest CPU priority (nice 19) and in the idle
// I/O class, so Plex and the rest of the box come first (field notes item
// 58). On Linux both are per thread and a child inherits its parent
// thread's, so the command is started from a thread of its own that is set
// low first. That thread is never handed back: it ends with the goroutine.
func StartLow(cmd *exec.Cmd) error {
	errc := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // never unlocked: the thread goes when this goroutine does
		_ = unix.Setpriority(unix.PRIO_PROCESS, 0, 19)
		const ioprioWhoProcess, ioprioClassIdle, ioprioClassShift = 1, 3, 13
		_, _, _ = unix.Syscall(unix.SYS_IOPRIO_SET, ioprioWhoProcess, 0, ioprioClassIdle<<ioprioClassShift)
		errc <- cmd.Start()
	}()
	return <-errc
}
