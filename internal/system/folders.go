package system

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// Folders checks root folders and the recycle bin without filling a NAS's
// own bin with test files (field notes item 61). Over SMB every delete goes
// to the NAS's bin, so a write test every five minutes left about 2,900
// empty files a day there.
//
//   - Peek only reads: exists, stat, free space and the permission bits,
//     plus the last write test's result. Page loads and the compat
//     rootfolder answers use it.
//   - Check is the routine health probe: it reads, and runs the write and
//     hard-link test only the first time a folder is seen since start-up,
//     after a check failed, or when the folder's device (mount) changed.
//   - Verify always runs the write and hard-link test: saving a root folder
//     or the recycle bin.
//
// The hard-link result is kept per device, since it doesn't change. A nil
// *Folders works: Peek and Check only read, and Verify tests afresh.
type Folders struct {
	// Device names the filesystem holding a path; nil means DeviceID.
	Device func(path string) (string, bool)

	mu      sync.Mutex
	tested  map[string]tested // by "root:"+path or "bin:"+path
	links   map[string]link   // by device
	created atomic.Int64
}

type tested struct {
	device string
	ok     bool
	// writeFailed: the folder was there but the write test failed.
	writeFailed bool
}

type link struct {
	ok  bool
	err string
}

// NewFolders returns an empty Folders.
func NewFolders() *Folders { return &Folders{} }

// Created is how many test files Folders has created since start-up.
func (f *Folders) Created() int64 {
	if f == nil {
		return 0
	}
	return f.created.Load()
}

func (f *Folders) device(path string) (string, bool) {
	if f != nil && f.Device != nil {
		return f.Device(path)
	}
	return DeviceID(path)
}

// createTemp makes a write-test file, counting it.
func (f *Folders) createTemp(dir, pattern string) (*os.File, error) {
	if f != nil {
		f.created.Add(1)
	}
	return os.CreateTemp(dir, pattern)
}

// StatFolder is CheckFolder without the write test: Writable comes from
// the permission bits.
func StatFolder(path string) FolderCheck {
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
	if !mayWrite(path) {
		c.Problem = "StayArrwhile can't write here. Give the container's user write access to this folder."
		return c
	}
	c.Writable = true
	return c
}

func (f *Folders) entry(key string) (tested, bool) {
	if f == nil {
		return tested{}, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.tested[key]
	return t, ok
}

func (f *Folders) remember(key, device string, ok, writeFailed bool) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tested == nil {
		f.tested = map[string]tested{}
	}
	f.tested[key] = tested{device: device, ok: ok, writeFailed: writeFailed}
}

// due says whether the folder at key needs the write test: never tested
// since start-up, failed last time, or on another device now.
func (f *Folders) due(key, path string) bool {
	t, ok := f.entry(key)
	if !ok || !t.ok {
		return true
	}
	dev, _ := f.device(path)
	return dev != t.device
}

// Peek reads the folder and never writes to it. A write test that failed
// on this device, though the permission bits allow writing (a share that
// refuses writes), still counts.
func (f *Folders) Peek(path string) FolderCheck {
	c := StatFolder(path)
	if c.Problem != "" {
		return c
	}
	if t, ok := f.entry("root:" + path); ok && t.writeFailed {
		if dev, _ := f.device(path); dev == t.device {
			c.Writable = false
			c.Problem = "StayArrwhile can't write here. Give the container's user write access to this folder."
		}
	}
	return c
}

// Check is the routine check: a read, plus the write test when it is due.
func (f *Folders) Check(path string) FolderCheck {
	c := StatFolder(path)
	if c.Problem != "" {
		dev, _ := f.device(path)
		f.remember("root:"+path, dev, false, false)
		return c
	}
	if f.due("root:"+path, path) {
		return f.verify(path, false)
	}
	return c
}

// Verify runs the write and hard-link test now (a root folder was saved).
func (f *Folders) Verify(path string) FolderCheck { return f.verify(path, true) }

func (f *Folders) verify(path string, relink bool) FolderCheck {
	c := checkFolder(path, f.createTemp)
	dev, _ := f.device(path)
	f.remember("root:"+path, dev, c.Problem == "", c.Exists && !c.Writable)
	if c.Writable && dev != "" {
		if _, known := f.link(dev); relink || !known {
			ok, msg := canHardlink(path, f.createTemp)
			f.setLink(dev, link{ok: ok, err: msg})
		}
	}
	return c
}

func (f *Folders) link(dev string) (link, bool) {
	if f == nil {
		return link{}, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.links[dev]
	return l, ok
}

func (f *Folders) setLink(dev string, l link) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.links == nil {
		f.links = map[string]link{}
	}
	f.links[dev] = l
}

// Hardlink is the hard-link result for path's device, tested once per
// device (and again when a folder on it is saved).
func (f *Folders) Hardlink(path string) (bool, string) {
	dev, ok := f.device(path)
	if !ok {
		return false, "the folder can't be read"
	}
	if l, known := f.link(dev); known {
		return l.ok, l.err
	}
	okLink, msg := canHardlink(path, f.createTemp)
	f.setLink(dev, link{ok: okLink, err: msg})
	return okLink, msg
}

// Recycle is the routine recycle bin check: it reads, creates the folder
// if it is missing, and runs the write test only when it is due. It
// returns "" or the problem in plain words.
func (f *Folders) Recycle(p string) string {
	if msg := recyclePathProblem(p); msg != "" {
		return msg
	}
	dir := filepath.FromSlash(p)
	key := "bin:" + p
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() || f.due(key, dir) {
		return f.verifyRecycle(p)
	}
	if !mayWrite(dir) {
		f.remember(key, "", false, false)
		return recycleProblem(p, os.ErrPermission)
	}
	return ""
}

// VerifyRecycle runs the recycle bin's write test now (it was saved).
func (f *Folders) VerifyRecycle(p string) string {
	if msg := recyclePathProblem(p); msg != "" {
		return msg
	}
	return f.verifyRecycle(p)
}

func (f *Folders) verifyRecycle(p string) string {
	msg := checkRecycleBin(p, f.createTemp)
	dev, _ := f.device(filepath.FromSlash(p))
	f.remember("bin:"+p, dev, msg == "", false)
	return msg
}
