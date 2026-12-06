//go:build linux

package fsx

import (
	"errors"
	"io/fs"
	"syscall"

	"golang.org/x/sys/unix"
)

// noReplace is renameat2 with RENAME_NOREPLACE, for files and folders. A
// filesystem without it (NFS, some shares) answers EINVAL.
func noReplace(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EOPNOTSUPP):
		return errUnsupported
	}
	return linkErr(from, to, err)
}

// Filesystems where the kernel takes RENAME_NOREPLACE but can't make it
// atomic: on CIFS/SMB mounts it only checks the name before an ordinary
// rename on the server, and a FUSE filesystem may ignore the flag.
var notAtomic = map[uint32]bool{
	0xFF534D42: true, // CIFS
	0xFE534D42: true, // SMB2
	0x517B:     true, // SMB (the old smbfs)
	0x65735546: true, // FUSE
}

// atomicNoReplace says whether renameat2's no-replace is atomic for a
// destination folder: on a local filesystem, yes; on a share or FUSE, no,
// and a folder that can't be looked at is treated as a share.
func atomicNoReplace(dir string) bool {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return false
	}
	return !notAtomic[uint32(st.Type)] //nolint:gosec // the filesystem's magic number, compared as the kernel writes it
}

// Links is how many names a file has (0 when that can't be told).
func Links(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink) //nolint:unconvert // Nlink's type differs between architectures
	}
	return 0
}

func crossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }

// renameOver is rename(2), which replaces the empty placeholder a claim
// made (os.Rename refuses an existing folder, even an empty one).
func renameOver(from, to string) error {
	if err := syscall.Rename(from, to); err != nil {
		return linkErr(from, to, err)
	}
	return nil
}
