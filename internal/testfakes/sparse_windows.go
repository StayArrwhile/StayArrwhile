//go:build windows

package testfakes

import (
	"os"

	"golang.org/x/sys/windows"
)

// markSparse asks NTFS to leave a file's unwritten ranges unallocated. Without
// it, setting a big file's length reserves every byte on disk (a 40 GB fake
// release really takes 40 GB), even though nothing is written there.
func markSparse(fh *os.File) {
	var n uint32
	_ = windows.DeviceIoControl(windows.Handle(fh.Fd()), windows.FSCTL_SET_SPARSE, nil, 0, nil, 0, &n, nil)
}
