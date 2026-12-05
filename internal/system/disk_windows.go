//go:build windows

package system

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// DiskUsage returns total and free bytes for the volume holding path.
func DiskUsage(path string) (total, free uint64, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var avail, tot, totFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &tot, &totFree); err != nil {
		return 0, 0, err
	}
	return tot, avail, nil
}

// DeviceID identifies the volume holding path (hardlinks only work within one).
func DeviceID(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	if _, err := os.Stat(abs); err != nil {
		return "", false
	}
	return strings.ToUpper(filepath.VolumeName(abs)), true
}

// mayWrite reads whether path may be written from its attributes, without
// writing anything.
func mayWrite(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().Perm()&0o200 != 0
}
