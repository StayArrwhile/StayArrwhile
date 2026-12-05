// Package system holds process status, folder checks and the built-in jobs
// of phase 1 (self-test, backup, housekeeping, disk scan). Health checks,
// restore and the logs viewer arrive in phase 9.
package system

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// Usage is the process's resource use.
type Usage struct {
	MemoryBytes      int64
	MemoryLimitBytes int64 // 0 when unknown/unlimited
	CPUUsageUsec     int64 // 0 when unknown
	Goroutines       int
	// AnonBytes is the container's anonymous memory (heap, stacks), without
	// the page cache that memory.current also counts (0 outside Docker).
	AnonBytes int64
	// GoSysBytes is what the Go runtime holds from the OS, less what it
	// has given back.
	GoSysBytes int64
	// OOMKills is how many times the container ran out of memory and the
	// kernel stopped a process in it, since the container started (cgroup
	// memory.events oom_kill; item 123).
	OOMKills int64
}

// cgroupDir is where cgroup v2 shows the container's numbers.
const cgroupDir = "/sys/fs/cgroup"

// ReadUsage prefers cgroup v2 numbers (accurate inside Docker) and falls
// back to the Go runtime.
func ReadUsage() Usage { return ReadUsageFrom(cgroupDir) }

// ReadUsageFrom is ReadUsage with the cgroup files in dir (tests).
func ReadUsageFrom(dir string) Usage {
	u := Usage{Goroutines: runtime.NumGoroutine()}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	u.GoSysBytes = int64(ms.Sys - ms.HeapReleased) //nolint:gosec // fits
	if v, ok := readCgroupInt(filepath.Join(dir, "memory.current")); ok {
		u.MemoryBytes = v
		if lim, ok := readCgroupInt(filepath.Join(dir, "memory.max")); ok {
			u.MemoryLimitBytes = lim
		}
		u.AnonBytes = cgroupField(filepath.Join(dir, "memory.stat"), "anon")
		u.OOMKills = cgroupField(filepath.Join(dir, "memory.events"), "oom_kill")
	} else {
		u.MemoryBytes = u.GoSysBytes
	}
	u.CPUUsageUsec = cgroupField(filepath.Join(dir, "cpu.stat"), "usage_usec")
	return u
}

// cgroupField reads "name value" from a cgroup file of such lines (0 when
// the file or the line isn't there).
func cgroupField(path, name string) int64 {
	b, err := os.ReadFile(path) //nolint:gosec // cgroup paths
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, name+" "); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			return n
		}
	}
	return 0
}

func readCgroupInt(path string) (int64, bool) {
	b, err := os.ReadFile(path) //nolint:gosec // fixed /sys/fs/cgroup paths
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	return v, err == nil
}

// FolderCheck is the result of checking a root folder.
type FolderCheck struct {
	Path       string
	Exists     bool
	Writable   bool
	TotalBytes int64
	FreeBytes  int64
	Problem    string // plain words, empty when fine
}

// CheckFolder reports whether path exists, is a directory and is writable
// (by creating and removing a small temporary file). Routine checks use
// Folders, which writes only when it must (field notes item 61).
func CheckFolder(path string) FolderCheck { return checkFolder(path, os.CreateTemp) }

type createFunc func(dir, pattern string) (*os.File, error)

func checkFolder(path string, create createFunc) FolderCheck {
	c := FolderCheck{Path: path}
	if !filepath.IsAbs(path) && !strings.HasPrefix(path, "/") {
		c.Problem = "Use an absolute path, such as /media/tv."
		return c
	}
	st, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		c.Problem = "This folder doesn't exist. Create it, or mount it into the container."
		return c
	case err != nil:
		c.Problem = fmt.Sprintf("StayArrwhile can't read this folder (%v). Check its permissions.", err)
		return c
	case !st.IsDir():
		c.Problem = "This is a file, not a folder."
		return c
	}
	c.Exists = true
	if total, free, err := DiskUsage(path); err == nil {
		c.TotalBytes, c.FreeBytes = int64(total), int64(free) //nolint:gosec // disk sizes fit in int64
	}
	f, err := create(path, "stayarrwhile-write-test-*") // no leading dot: some NAS shares refuse those
	if err != nil {
		c.Problem = "StayArrwhile can't write here. Give the container's user write access to this folder."
		return c
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	c.Writable = true
	return c
}

// CanHardlink reports whether path's filesystem supports hard links, by
// linking a small temporary file inside it (both are removed at once).
func CanHardlink(path string) (bool, string) { return canHardlink(path, os.CreateTemp) }

func canHardlink(path string, create createFunc) (bool, string) {
	f, err := create(path, "stayarrwhile-link-test-*")
	if err != nil {
		return false, err.Error()
	}
	src := f.Name()
	_ = f.Close()
	defer func() { _ = os.Remove(src) }()
	dst := src + ".link"
	if err := os.Link(src, dst); err != nil {
		return false, err.Error()
	}
	_ = os.Remove(dst)
	return true, ""
}

// InContainer reports whether the process seems to run in a container.
func InContainer() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	if b, err := os.ReadFile("/proc/1/cgroup"); err == nil {
		s := string(b)
		return strings.Contains(s, "docker") || strings.Contains(s, "containerd") || strings.Contains(s, "kubepods")
	}
	return false
}

// CheckRecycleBin makes sure files can be moved into the recycle bin at p:
// it creates the folder if needed and writes and removes a small file
// there. It returns "" or the problem in plain words (field notes item 11:
// a NAS share refused "/media/.recycle", and that only showed at the
// first upgrade).
func CheckRecycleBin(p string) string {
	if msg := recyclePathProblem(p); msg != "" {
		return msg
	}
	return checkRecycleBin(p, os.CreateTemp)
}

func recyclePathProblem(p string) string {
	if strings.TrimSpace(p) == "" {
		return "Set a recycle bin: files being replaced go there instead of being overwritten."
	}
	if !filepath.IsAbs(p) && !strings.HasPrefix(p, "/") {
		return "Use an absolute path, such as /media/_recycle."
	}
	return ""
}

func checkRecycleBin(p string, create createFunc) string {
	dir := filepath.FromSlash(p)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return recycleProblem(p, err)
	}
	f, err := create(dir, "stayarrwhile-write-test-*")
	if err != nil {
		return recycleProblem(p, err)
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return ""
}

func recycleProblem(p string, err error) string {
	reason := err.Error()
	var pe *os.PathError
	if errors.As(err, &pe) {
		reason = pe.Err.Error()
	}
	dotted, plain := false, []string{}
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if strings.HasPrefix(part, ".") && part != "." && part != ".." {
			dotted = true
			part = "_" + strings.TrimLeft(part, ".")
		}
		plain = append(plain, part)
	}
	switch {
	case dotted && (errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission)):
		return fmt.Sprintf("StayArrwhile couldn't create %s: the share refused it (%s). Network shares often hide or refuse folder names that start with a dot; use one without, such as %s.",
			p, reason, strings.Join(plain, "/"))
	case errors.Is(err, os.ErrPermission):
		return fmt.Sprintf("StayArrwhile isn't allowed to write to %s (%s). Give the user it runs as write access, or pick another folder on the same share as your library.", p, reason)
	case isReadOnly(err):
		return fmt.Sprintf("%s is on a read-only disk or share. Pick a folder StayArrwhile can write to, on the same share as your library.", p)
	default:
		return fmt.Sprintf("StayArrwhile couldn't create %s (%s). Pick a folder on the same share as your library, such as /media/_recycle.", p, reason)
	}
}

func isReadOnly(err error) bool { return errors.Is(err, syscall.EROFS) }
