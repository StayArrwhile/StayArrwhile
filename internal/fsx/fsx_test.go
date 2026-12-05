package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// Each way RenameNoReplace can move a file: the platform as it is (its
// atomic no-replace rename where it has one), a share where that isn't
// atomic (a hard link first), and one that refuses links too (the name
// claimed first, then a rename onto the claim).
func strategies() map[string]ops {
	noLinks := func(_, _ string) error { return errors.New("links aren't supported on this share") }
	return map[string]ops{
		"platform": std,
		"link":     {lstat: os.Lstat, link: os.Link, remove: os.Remove, noReplace: noReplace, atomic: never, rename: renameOver, mark: markClaim},
		"claimed":  {lstat: os.Lstat, link: noLinks, remove: os.Remove, noReplace: noReplace, atomic: never, rename: renameOver, mark: markClaim},
	}
}

func never(string) bool { return false }

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return string(b)
}

func gone(t *testing.T, p string) {
	t.Helper()
	if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s is still there (%v)", p, err)
	}
}

// claimsFolders: a folder that isn't moved by the platform's atomic rename
// is moved onto an empty folder claimed for it, which POSIX allows; on
// Windows the platform's own no-replace move always handles folders, so
// that path isn't used there.
func claimsFolders(name string) bool { return name == "platform" || runtime.GOOS != "windows" }

func TestRenameNoReplaceMoves(t *testing.T) {
	for name, o := range strategies() {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			from, to := filepath.Join(dir, "inbox", "01 Shore Road.flac"), filepath.Join(dir, "Music", "Harbour", "01 - Shore Road.flac")
			write(t, from, "shore road")
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := o.renameNoReplace(from, to); err != nil {
				t.Fatal(err)
			}
			if read(t, to) != "shore road" {
				t.Error("the file's contents changed")
			}
			gone(t, from)
			if !claimsFolders(name) {
				return
			}
			src, dst := filepath.Join(dir, "Films", "Northlight (2024)"), filepath.Join(dir, "Films 4K", "Northlight (2024)")
			write(t, filepath.Join(src, "Northlight.mkv"), "film")
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := o.renameNoReplace(src, dst); err != nil {
				t.Fatal(err)
			}
			if read(t, filepath.Join(dst, "Northlight.mkv")) != "film" {
				t.Error("the folder's file didn't move with it")
			}
			gone(t, src)
		})
	}
}

// Nothing at the destination is ever replaced: a file, an empty folder or
// a folder with files, whichever way the move goes.
func TestRenameNoReplaceNeverReplaces(t *testing.T) {
	for name, o := range strategies() {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			from := filepath.Join(dir, "new.flac")
			write(t, from, "new")
			file := filepath.Join(dir, "kept.flac")
			write(t, file, "kept")
			empty := filepath.Join(dir, "empty")
			if err := os.Mkdir(empty, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, to := range []string{file, empty} {
				err := o.renameNoReplace(from, to)
				if !errors.Is(err, ErrExist) || !errors.Is(err, fs.ErrExist) {
					t.Errorf("onto %s: %v, want ErrExist", filepath.Base(to), err)
				}
			}
			if read(t, file) != "kept" || read(t, from) != "new" {
				t.Error("a file changed")
			}
			if entries, _ := os.ReadDir(empty); len(entries) != 0 {
				t.Errorf("the empty folder got %d entries", len(entries))
			}
			if !claimsFolders(name) {
				return
			}
			folder := filepath.Join(dir, "album")
			write(t, filepath.Join(folder, "01.flac"), "one")
			other := filepath.Join(dir, "other")
			write(t, filepath.Join(other, "02.flac"), "two")
			for _, to := range []string{empty, other, file} {
				if err := o.renameNoReplace(folder, to); !errors.Is(err, ErrExist) {
					t.Errorf("the folder onto %s: %v, want ErrExist", filepath.Base(to), err)
				}
			}
			if read(t, filepath.Join(folder, "01.flac")) != "one" || read(t, filepath.Join(other, "02.flac")) != "two" {
				t.Error("a folder's file changed")
			}
		})
	}
}

// The race a check before a rename leaves open: the destination is free
// when the move is planned, and a file arrives before it happens. It is
// never overwritten, whichever way the move goes.
func TestAFileThatArrivesBeforeTheMoveIsKept(t *testing.T) {
	for name, o := range strategies() {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
			write(t, from, "ours")
			if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("the plan: the destination should be free")
			}
			write(t, to, "theirs") // arrives between the plan and the move
			if err := o.renameNoReplace(from, to); !errors.Is(err, ErrExist) {
				t.Errorf("%v, want ErrExist", err)
			}
			if read(t, to) != "theirs" || read(t, from) != "ours" {
				t.Error("a file was overwritten or lost")
			}
		})
	}
}

// Once the claim path holds the name, a writer can't take it; and when the
// rename onto the claim fails, only the empty placeholder goes.
func TestTheClaimHoldsTheNameAndIsTakenBackOnFailure(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
	write(t, from, "ours")
	o := strategies()["claimed"]
	var writer error
	o.afterClaim = func(p string) {
		_, writer = os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	}
	if err := o.renameNoReplace(from, to); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(writer, fs.ErrExist) {
		t.Errorf("a writer took the claimed name: %v", writer)
	}
	if read(t, to) != "ours" {
		t.Error("the move didn't land")
	}

	write(t, from, "again")
	failing := o
	failing.afterClaim = nil
	failing.rename = func(_, _ string) error { return errors.New("the share went away") }
	to2 := filepath.Join(dir, "c.flac")
	if err := failing.renameNoReplace(from, to2); err == nil {
		t.Fatal("a failed rename said it worked")
	}
	gone(t, to2)
	if read(t, from) != "again" {
		t.Error("the source was lost")
	}
}

// Across disks nothing moves, and the caller hears the system's own error
// to decide on a copy: no fall-through to another way.
func TestAcrossDisksNothingMoves(t *testing.T) {
	exdev := func(a, b string) error { return &os.LinkError{Op: "rename", Old: a, New: b, Err: syscall.EXDEV} }
	for name, o := range map[string]ops{
		"atomic": {lstat: os.Lstat, atomic: func(string) bool { return true }, noReplace: exdev},
		"link":   {lstat: os.Lstat, atomic: never, link: exdev},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
			write(t, from, "ours")
			called := false
			other := func(_, _ string) error { called = true; return nil }
			o.rename, o.remove = other, func(string) error { called = true; return nil }
			if o.link == nil {
				o.link = other
			}
			if err := o.renameNoReplace(from, to); !errors.Is(err, syscall.EXDEV) {
				t.Errorf("%v, want the cross-device error", err)
			}
			if called {
				t.Error("it went on to another way after a cross-device refusal")
			}
			gone(t, to)
			if read(t, from) != "ours" {
				t.Error("the source changed")
			}
		})
	}
}

// caseBlind stands in for a filesystem that ignores the case of names
// (Windows, macOS, most shares): a name is found whatever its case.
func caseBlind(p string) (fs.FileInfo, error) {
	entries, err := os.ReadDir(filepath.Dir(p))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if strings.EqualFold(e.Name(), filepath.Base(p)) {
			return os.Lstat(filepath.Join(filepath.Dir(p), e.Name()))
		}
	}
	return nil, &fs.PathError{Op: "lstat", Path: p, Err: fs.ErrNotExist}
}

// On a filesystem that ignores case, renaming a file to another case of
// its own name (a title's capitals corrected) works, and isn't "something
// is already there"; it passes through a recognisable name beside it.
func TestACaseOnlyRename(t *testing.T) {
	for _, native := range []bool{true, false} {
		dir := t.TempDir()
		from := filepath.Join(dir, "01 - the lamp room.flac")
		write(t, from, "lamp")
		to := filepath.Join(dir, "01 - The Lamp Room.flac")
		o := std
		if !native {
			o.lstat = caseBlind
		} else if _, err := os.Lstat(to); err != nil {
			continue // this filesystem tells case apart: the stand-in covers it
		}
		var through []string
		noRep := o.noReplace
		o.noReplace = func(a, b string) error { through = append(through, filepath.Base(b)); return noRep(a, b) }
		if err := o.renameNoReplace(from, to); err != nil {
			t.Fatal(err)
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) != 1 || entries[0].Name() != filepath.Base(to) || read(t, to) != "lamp" {
			t.Errorf("after the rename: %v", entries)
		}
		if atomicNoReplace(dir) && (len(through) != 2 || !strings.Contains(through[0], RenamingMark)) {
			t.Errorf("went through %q, want a name with %q first", through, RenamingMark)
		}
	}
}

// A case-only rename whose second step fails is put back under its old
// name; when that fails too, the error says where the file is, under a
// name with the mark, never a hidden one.
func TestACaseOnlyRenameThatFailsIsPutBack(t *testing.T) {
	for _, stranded := range []bool{false, true} {
		dir := t.TempDir()
		from, to := filepath.Join(dir, "01 - the lamp room.flac"), filepath.Join(dir, "01 - The Lamp Room.flac")
		write(t, from, "lamp")
		refuse := map[string]bool{to: true, from: stranded}
		o := strategies()["link"]
		o.lstat = caseBlind
		o.link = func(a, b string) error {
			if refuse[b] {
				return &os.LinkError{Op: "link", Old: a, New: b, Err: errors.New("the share said no")}
			}
			return os.Link(a, b)
		}
		o.rename = func(_, _ string) error { return errors.New("the share said no") }
		err := o.renameNoReplace(from, to)
		if err == nil {
			t.Fatal("a failed rename said it worked")
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) != 1 {
			t.Fatalf("after the failure: %v", entries)
		}
		name := entries[0].Name()
		switch {
		case !stranded && name != filepath.Base(from):
			t.Errorf("not put back: %s", name)
		case stranded && (!strings.Contains(name, RenamingMark) || !strings.Contains(err.Error(), name)):
			t.Errorf("stranded at %s, and the error says %v", name, err)
		}
		if read(t, filepath.Join(dir, name)) != "lamp" {
			t.Error("the file changed")
		}
	}
}
