package backup

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
)

// offsiteWorld is a world whose scheduled backups are copied to a second
// folder (F21), standing in for the NAS share.
func offsiteWorld(t *testing.T, keep int) (*world, string) {
	t.Helper()
	w := newWorld(t)
	dir := filepath.Join(t.TempDir(), "share", "_backups", "stayarrwhile")
	w.svc.Offsite = func(context.Context) OffsiteConfig { return OffsiteConfig{On: true, Dir: dir, Keep: keep} }
	return w, dir
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func noDotNames(t *testing.T, dir string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), ".") {
			t.Errorf("%s starts with a dot; the owner's NAS hides and refuses those", p)
		}
		return nil
	})
}

// TestOffsiteCopiesAndKeepsN: each scheduled backup is copied to the
// off-site folder, the newest N copies are kept, and nothing else in that
// folder is ever touched: not other files, not other apps' zips, not
// manual backups put there by hand, not sub-folders.
func TestOffsiteCopiesAndKeepsN(t *testing.T) {
	w, dir := offsiteWorld(t, 2)
	ctx := context.Background()
	fake := w.svc.Clock.(*clock.Fake)
	// The owner's own things in the folder.
	if err := os.MkdirAll(filepath.Join(dir, "old"), 0o750); err != nil {
		t.Fatal(err)
	}
	theirs := map[string]string{
		"notes.txt": "mine", "radarr_backup_v5.zip": "zip", "stayarrwhile-20200101-000000-manual.zip": "by hand",
		"stayarrwhile-readme.zip": "not a backup name", "old/stayarrwhile-20200101-000000-scheduled.zip": "in a sub-folder",
	}
	for n, body := range theirs {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(n)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var copied []string
	for i := 0; i < 4; i++ {
		info, _, err := w.svc.Take(ctx, KindScheduled, "")
		if err != nil {
			t.Fatal(err)
		}
		st, err := w.svc.CopyOffsite(ctx, info.Name)
		if err != nil || !st.OK || st.Name != info.Name {
			t.Fatalf("copy %d: %+v %v", i, st, err)
		}
		copied = append(copied, info.Name)
		got, err := os.ReadFile(filepath.Join(dir, info.Name))
		if err != nil {
			t.Fatal(err)
		}
		want, _ := os.ReadFile(filepath.Join(w.svc.Dir, info.Name))
		if string(got) != string(want) {
			t.Fatalf("the copy of %s differs from the backup", info.Name)
		}
		noDotNames(t, dir)
		fake.Advance(24 * time.Hour)
	}
	// A manual backup ("Back up now") is copied too, kept apart.
	man, _, err := w.svc.Take(ctx, KindManual, "")
	if err != nil {
		t.Fatal(err)
	}
	if st, err := w.svc.CopyOffsite(ctx, man.Name); err != nil || !st.OK {
		t.Fatalf("manual copy: %+v %v", st, err)
	}
	// The newest two scheduled copies are kept; everything of the owner's is untouched.
	for n, body := range theirs {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(n)))
		if err != nil || string(b) != body {
			t.Errorf("%s was changed or removed: %q %v", n, b, err)
		}
	}
	var ours []string
	for _, n := range names(t, dir) {
		if ValidName(n) && kindOf(n) == KindScheduled {
			ours = append(ours, n)
		}
	}
	if strings.Join(ours, ",") != strings.Join(copied[2:], ",") {
		t.Errorf("kept %v, want the newest two %v", ours, copied[2:])
	}
	// The status is kept for Health and System.
	st, ok := w.svc.OffsiteStatus(ctx)
	if !ok || !st.OK || st.Name != man.Name || st.Dir != dir {
		t.Errorf("status = %+v %v", st, ok)
	}
	// The listing shows only StayArrwhile's backups there.
	list, err := w.svc.ListOffsite(ctx)
	if err != nil || len(list) != 3 { // two scheduled and the manual copy (the hand-placed "manual" one is no real zip, so it is skipped)
		t.Fatalf("list = %+v %v", list, err)
	}
	if list[0].Name != man.Name {
		t.Errorf("newest first: %v", list[0].Name)
	}
}

// TestOffsiteFailureIsRecorded: a folder that can't be written (here a
// file in the way) leaves the backup itself alone, records the failure
// in plain words, and leaves no partial file behind.
func TestOffsiteFailureIsRecorded(t *testing.T) {
	w, dir := offsiteWorld(t, 3)
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("a file, not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, _, err := w.svc.Take(ctx, KindScheduled, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := w.svc.CopyOffsite(ctx, info.Name)
	if err == nil || st.OK || st.Error == "" {
		t.Fatalf("copy into a file: %+v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(w.svc.Dir, info.Name)); err != nil {
		t.Errorf("the backup itself is gone: %v", err)
	}
	got, ok := w.svc.OffsiteStatus(ctx)
	if !ok || got.OK || !strings.Contains(got.Error, "couldn't") {
		t.Errorf("status = %+v", got)
	}
	// Fixed: the next copy succeeds and clears the failure.
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if st, err := w.svc.CopyOffsite(ctx, info.Name); err != nil || !st.OK {
		t.Fatalf("after the fix: %+v %v", st, err)
	}
	for _, n := range names(t, dir) {
		if !ValidName(n) {
			t.Errorf("left behind: %s", n)
		}
	}
}

// TestOffsiteLeftoversAreCleaned: a partial copy left by a crash (our own
// name pattern) is removed by the next copy; look-alikes are not.
func TestOffsiteLeftoversAreCleaned(t *testing.T) {
	w, dir := offsiteWorld(t, 3)
	ctx := context.Background()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"stayarrwhile-partial-0123456789ab.part", "stayarrwhile-partial-notours.part", "film.part"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	info, _, err := w.svc.Take(ctx, KindScheduled, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.CopyOffsite(ctx, info.Name); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(names(t, dir), ",")
	if strings.Contains(got, "0123456789ab") || !strings.Contains(got, "stayarrwhile-partial-notours.part") || !strings.Contains(got, "film.part") {
		t.Errorf("folder = %s", got)
	}
}

// TestOffsiteOffDoesNothing: with the copy off, nothing is written.
func TestOffsiteOffDoesNothing(t *testing.T) {
	w, dir := offsiteWorld(t, 3)
	w.svc.Offsite = func(context.Context) OffsiteConfig { return OffsiteConfig{On: false, Dir: dir, Keep: 3} }
	ctx := context.Background()
	info, _, err := w.svc.Take(ctx, KindScheduled, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := w.svc.CopyOffsite(ctx, info.Name)
	if err != nil || st.Name != "" {
		t.Fatalf("copy while off: %+v %v", st, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the off-site folder was created while off: %v", err)
	}
}

// TestFetchOffsite: restore can read from the off-site folder. A copy is
// checked and brought into the backup folder, where it restores like any
// other; names that aren't StayArrwhile backups are refused.
func TestFetchOffsite(t *testing.T) {
	w, dir := offsiteWorld(t, 3)
	ctx := context.Background()
	info, _, err := w.svc.Take(ctx, KindScheduled, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.CopyOffsite(ctx, info.Name); err != nil {
		t.Fatal(err)
	}
	// As after losing the config folder: the local copy is gone.
	if err := os.Remove(filepath.Join(w.svc.Dir, info.Name)); err != nil {
		t.Fatal(err)
	}
	got, err := w.svc.FetchOffsite(ctx, info.Name)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindUploaded || !strings.Contains(got.Note, "off-site") || got.TakenAt != info.TakenAt {
		t.Errorf("fetched = %+v", got)
	}
	if _, err := w.svc.Path(got.Name); err != nil {
		t.Errorf("not in the backup folder: %v", err)
	}
	for _, bad := range []string{"../secret.key", "notes.txt", "stayarrwhile-20990101-000000-scheduled.zip"} {
		if _, err := w.svc.FetchOffsite(ctx, bad); err == nil {
			t.Errorf("fetched %q", bad)
		}
	}
	noDotNames(t, dir)
}
