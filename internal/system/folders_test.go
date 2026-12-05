package system

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// countFiles counts the files under dir (test files that were left behind).
func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// TestFoldersWriteOnlyWhenDue is field notes item 61: routine checks read;
// the write and hard-link test runs once at start-up, on save, after a
// failure and when the device changes.
func TestFoldersWriteOnlyWhenDue(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(t.TempDir(), "_recycle")
	dev := "dev-1"
	f := &Folders{Device: func(string) (string, bool) { return dev, true }}

	// Start-up: the first check tests writing (1 file) and hard links (1 file).
	if c := f.Check(root); c.Problem != "" || !c.Writable {
		t.Fatalf("first check = %+v", c)
	}
	if ok, msg := f.Hardlink(root); !ok {
		t.Fatalf("hardlink = false (%s)", msg)
	}
	if p := f.Recycle(filepath.ToSlash(bin)); p != "" {
		t.Fatalf("recycle = %q", p)
	}
	start := f.Created()
	if start != 3 {
		t.Fatalf("start-up created %d test files, want 3 (write, link, bin)", start)
	}

	// A day of routine checks writes nothing.
	for i := 0; i < 288; i++ {
		if c := f.Check(root); c.Problem != "" || !c.Writable || c.TotalBytes == 0 {
			t.Fatalf("routine check %d = %+v", i, c)
		}
		if ok, _ := f.Hardlink(root); !ok {
			t.Fatal("hardlink result lost")
		}
		if p := f.Recycle(filepath.ToSlash(bin)); p != "" {
			t.Fatalf("recycle = %q", p)
		}
		_ = f.Peek(root)
	}
	if got := f.Created(); got != start {
		t.Fatalf("a day of routine checks created %d test files, want 0", got-start)
	}

	// Saving tests again, links included.
	f.Verify(root)
	if got := f.Created() - start; got != 2 {
		t.Fatalf("save created %d test files, want 2", got)
	}
	if f.VerifyRecycle(filepath.ToSlash(bin)) != "" || f.Created()-start != 3 {
		t.Fatalf("saving the bin should test it once (%d)", f.Created()-start)
	}

	// The mount changes: the next routine check tests writing, and links once for the new device.
	before := f.Created()
	dev = "dev-2"
	f.Check(root)
	f.Hardlink(root)
	if got := f.Created() - before; got != 2 {
		t.Fatalf("a new device created %d test files, want 2 (write, link)", got)
	}
	f.Check(root)
	if f.Created()-before != 2 {
		t.Fatal("the new device should be tested once")
	}

	// After a failure, the next good check tests writing again.
	gone := filepath.Join(t.TempDir(), "gone")
	if c := f.Check(gone); c.Problem == "" {
		t.Fatal("a missing folder should fail")
	}
	if err := os.Mkdir(gone, 0o750); err != nil {
		t.Fatal(err)
	}
	before = f.Created()
	if c := f.Check(gone); !c.Writable {
		t.Fatalf("recovered check = %+v", c)
	}
	if f.Created()-before != 1 {
		t.Fatalf("recovery created %d test files, want 1 (links are known for the device)", f.Created()-before)
	}

	// Nothing is left behind.
	if n := countFiles(t, root) + countFiles(t, bin) + countFiles(t, gone); n != 0 {
		t.Fatalf("%d test files left behind", n)
	}
}

// TestFoldersPeekNeverWrites: page loads and compat answers read only, and
// still say "can't write" after a write test failed on the same device.
func TestFoldersPeekNeverWrites(t *testing.T) {
	root := t.TempDir()
	f := &Folders{Device: func(string) (string, bool) { return "d", true }}
	for i := 0; i < 10; i++ {
		if c := f.Peek(root); !c.Exists || !c.Writable || c.Problem != "" {
			t.Fatalf("peek = %+v", c)
		}
	}
	if f.Created() != 0 {
		t.Fatalf("peek created %d files", f.Created())
	}
	if c := f.Peek(filepath.Join(root, "nope")); c.Problem == "" {
		t.Fatal("a missing folder should have a problem")
	}
	// A failed write test on this device is remembered.
	f.remember("root:"+root, "d", false, true)
	if c := f.Peek(root); c.Writable || c.Problem == "" {
		t.Fatalf("peek after a failed write test = %+v", c)
	}
	// A nil Folders only reads too.
	var none *Folders
	if c := none.Peek(root); !c.Writable {
		t.Fatalf("nil peek = %+v", c)
	}
}

// TestRecycleMissingIsCreated: a missing bin is created by the routine check
// (a folder, not a test file left in the NAS bin) and tested once.
func TestRecycleMissingIsCreated(t *testing.T) {
	bin := filepath.ToSlash(filepath.Join(t.TempDir(), "_recycle"))
	f := NewFolders()
	if p := f.Recycle(bin); p != "" {
		t.Fatal(p)
	}
	if st, err := os.Stat(filepath.FromSlash(bin)); err != nil || !st.IsDir() {
		t.Fatalf("bin not created: %v", err)
	}
	n := f.Created()
	for i := 0; i < 5; i++ {
		f.Recycle(bin)
	}
	if f.Created() != n {
		t.Fatal("routine bin checks wrote test files")
	}
	if p := f.Recycle("relative/bin"); p == "" {
		t.Fatal("a relative bin should be refused")
	}
}

// TestPacerRestsAsLongAsItWorks: Gentle background work (item 58) rests a
// loop of reads for as long as the reads took; Normal never rests.
func TestPacerRestsAsLongAsItWorks(t *testing.T) {
	ctx := context.Background()
	p := &Pacer{On: true, Every: 2}
	start := time.Now()
	for i := 0; i < 6; i++ {
		time.Sleep(5 * time.Millisecond) // a read
		p.Step(ctx)
	}
	if p.Rested < 25*time.Millisecond {
		t.Fatalf("rested %s after 30 ms of reads, want about as long", p.Rested)
	}
	if took := time.Since(start); took < 55*time.Millisecond {
		t.Fatalf("the loop took %s: it didn't rest", took)
	}
	off := NewPacer(false)
	for i := 0; i < 100; i++ {
		off.Step(ctx)
	}
	if off.Rested != 0 {
		t.Fatal("a Normal pacer rested")
	}
	// A cancelled context doesn't wait.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	q := &Pacer{On: true, Every: 1}
	time.Sleep(20 * time.Millisecond)
	q.since = time.Now().Add(-time.Hour)
	before := time.Now()
	q.Step(cctx)
	if time.Since(before) > time.Second {
		t.Fatal("waited despite a cancelled context")
	}
}
