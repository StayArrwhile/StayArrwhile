package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Where the platform's no-replace rename is atomic, it comes first: no
// link, no claim.
func TestTheAtomicRenameComesFirst(t *testing.T) {
	dir := t.TempDir()
	if !atomicNoReplace(dir) {
		t.Skip("no atomic no-replace rename on this filesystem")
	}
	from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
	write(t, from, "ours")
	o := std
	o.link = func(_, _ string) error { t.Error("it linked"); return errUnsupported }
	o.rename = func(_, _ string) error { t.Error("it claimed"); return errUnsupported }
	if err := o.renameNoReplace(from, to); err != nil {
		t.Fatal(err)
	}
	if read(t, to) != "ours" {
		t.Error("the move didn't land")
	}
	gone(t, from)
}

// After the link, the source's removal answers "not found": another
// program deleted it, or a share's retried unlink answers so after the
// first one worked. The file is under its new name alone, as a move leaves
// it: never taken off there too.
func TestASourceGoneBeforeItsRemovalKeepsTheFile(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
	write(t, from, "ours")
	o := strategies()["link"]
	o.remove = func(p string) error {
		if p == from {
			_ = os.Remove(p)
			return os.Remove(p) // the answer the caller sees: not found
		}
		return os.Remove(p)
	}
	if err := o.renameNoReplace(from, to); err != nil {
		t.Errorf("the move happened, but it said %v", err)
	}
	if read(t, to) != "ours" {
		t.Error("the file is gone")
	}
	gone(t, from)
}

// The source's name can't be removed. While it is still the same file the
// new name is taken back off (the move didn't happen); once it is another
// file, both are kept.
func TestASourceThatWontGoIsKeptWhole(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		dir := t.TempDir()
		from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
		write(t, from, "ours")
		o := strategies()["link"]
		o.remove = func(p string) error {
			if p != from {
				return os.Remove(p)
			}
			if replaced { // another program put a new file there meanwhile
				_ = os.Remove(p)
				write(t, p, "another")
			}
			return &fs.PathError{Op: "remove", Path: p, Err: fs.ErrPermission}
		}
		if err := o.renameNoReplace(from, to); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%v, want the removal's error", err)
		}
		if replaced {
			if read(t, to) != "ours" || read(t, from) != "another" {
				t.Error("a file was lost")
			}
			continue
		}
		if read(t, from) != "ours" {
			t.Error("the source was lost")
		}
		gone(t, to)
	}
}

// The claim path: a writer that opens the claimed name without O_EXCL (a
// copy, a downloader writing to its final name) and writes into it keeps
// what it wrote, and the move is refused.
func TestAWriteIntoTheClaimIsKept(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
	write(t, from, "ours")
	o := strategies()["claimed"]
	o.afterClaim = func(p string) {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString("theirs")
		_ = f.Close()
	}
	if err := o.renameNoReplace(from, to); !errors.Is(err, ErrExist) {
		t.Errorf("%v, want ErrExist", err)
	}
	if read(t, to) != "theirs" || read(t, from) != "ours" {
		t.Error("a file was replaced or lost")
	}
}

// The claim path: something takes the name from under the claim (its own
// rename over it, or a delete then a create) before the rename. Theirs is
// kept, and the move refused.
func TestAFileThatReplacesTheClaimIsKept(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
	write(t, from, "ours")
	o := strategies()["claimed"]
	o.afterClaim = func(p string) {
		_ = os.Remove(p)
		write(t, p, "theirs")
	}
	if err := o.renameNoReplace(from, to); !errors.Is(err, ErrExist) {
		t.Errorf("%v, want ErrExist", err)
	}
	if read(t, to) != "theirs" || read(t, from) != "ours" {
		t.Error("a file was replaced or lost")
	}
}

// A failed rename onto the claim takes the placeholder away only while it
// is still the empty one made: what someone wrote there meanwhile stays.
func TestAClaimSomeoneWroteIntoIsNotTakenBack(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
	write(t, from, "ours")
	o := strategies()["claimed"]
	o.rename = func(_, b string) error {
		write(t, b, "theirs")
		return errors.New("the share went away")
	}
	if err := o.renameNoReplace(from, to); err == nil {
		t.Fatal("a failed rename said it worked")
	}
	if read(t, to) != "theirs" || read(t, from) != "ours" {
		t.Error("a file was lost")
	}
}

// The claim path for a folder: a file that lands in the claimed (empty)
// folder, or a folder that replaces it, is kept, and the source untouched.
func TestAFileInTheClaimedFolderIsKept(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("folders never take the claim path on Windows")
	}
	dir := t.TempDir()
	from := filepath.Join(dir, "Album")
	write(t, filepath.Join(from, "01.flac"), "ours")
	o := strategies()["claimed"]
	for name, arrive := range map[string]func(p string){
		"into":    func(p string) { write(t, filepath.Join(p, "arrived.flac"), "theirs") },
		"replace": func(p string) { _ = os.Remove(p); write(t, filepath.Join(p, "arrived.flac"), "theirs") },
	} {
		to := filepath.Join(dir, "Library", name)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		o.afterClaim = arrive
		if err := o.renameNoReplace(from, to); !errors.Is(err, ErrExist) {
			t.Errorf("%s: %v, want ErrExist", name, err)
		}
		if read(t, filepath.Join(to, "arrived.flac")) != "theirs" || read(t, filepath.Join(from, "01.flac")) != "ours" {
			t.Errorf("%s: a file was lost", name)
		}
	}
}

// A crash between the claim and the rename leaves an empty placeholder at
// the destination; LeftClaim tells it from a real empty file.
func TestAClaimLeftByACrashIsRecognised(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
	write(t, from, "ours")
	o := strategies()["claimed"]
	o.afterClaim = func(string) { panic("crash") }
	func() {
		defer func() { _ = recover() }()
		_ = o.renameNoReplace(from, to)
	}()
	left, err := os.Lstat(to)
	if err != nil {
		t.Fatal(err)
	}
	if !LeftClaim(left) {
		t.Errorf("the placeholder left (%d bytes, %s) isn't recognised", left.Size(), left.ModTime())
	}
	empty := filepath.Join(dir, "empty.nfo")
	write(t, empty, "")
	if fi, _ := os.Lstat(empty); LeftClaim(fi) {
		t.Error("a real empty file is taken for a placeholder")
	}
	if read(t, from) != "ours" {
		t.Error("the source was lost")
	}
}

// A placeholder whose mark can't be set (or whose close fails) is taken
// away again: the exclusive create made it, and an empty file nothing
// recognises would block the name for good. The move is refused, and the
// source stays.
func TestAClaimThatCantBeMarkedIsTakenAway(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a.flac"), filepath.Join(dir, "b.flac")
	write(t, from, "ours")
	o := strategies()["claimed"]
	o.mark = func(string) error { return errors.New("the share refused the time") }
	if err := o.renameNoReplace(from, to); err == nil {
		t.Fatal("a claim that couldn't be marked said it worked")
	}
	gone(t, to)
	if read(t, from) != "ours" {
		t.Error("the source was lost")
	}
	// What something wrote there meanwhile, or put in its place, is never
	// taken away. (An empty file put in its place in that instant can't be
	// told from the placeholder, as a new file may get the same inode
	// number; it is taken, and nothing of it is lost.)
	for name, arrive := range map[string]func(p string){
		"into": func(p string) {
			f, err := os.OpenFile(p, os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = f.WriteString("theirs")
			_ = f.Close()
		},
		"in place": func(p string) { _ = os.Remove(p); write(t, p, "theirs") },
	} {
		o.mark = func(p string) error {
			arrive(p)
			return errors.New("the share refused the time")
		}
		if err := o.renameNoReplace(from, to); err == nil {
			t.Fatal("it said it worked")
		}
		if read(t, to) != "theirs" || read(t, from) != "ours" {
			t.Errorf("%s: a file was lost", name)
		}
		if err := os.Remove(to); err != nil {
			t.Fatal(err)
		}
	}
}
