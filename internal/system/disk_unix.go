//go:build !windows

package system

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// DiskUsage returns total and free bytes for the filesystem holding path.
func DiskUsage(path string) (total, free uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bs := uint64(st.Bsize) //nolint:gosec,unconvert // block size is positive; type differs per OS
	return st.Blocks * bs, st.Bavail * bs, nil
}

// DeviceID identifies the filesystem holding path (hardlinks only work
// within one).
func DeviceID(path string) (string, bool) {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return "", false
	}
	return fmt.Sprint(st.Dev), true //nolint:unconvert // Dev differs per OS
}

// mayWrite reads whether the process may write to path from its
// permission bits (access(2)), without writing anything.
func mayWrite(path string) bool { return unix.Access(path, unix.W_OK) == nil }
