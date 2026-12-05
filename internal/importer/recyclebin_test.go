package importer

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Field notes item 137, W1-1: a recycle bin set to a library folder, or a
// folder holding one (such as /media), was accepted and emptied, deleting
// the library.
func TestRecycleBinProblem(t *testing.T) {
	roots := []string{"/media/films", "/media/tv/"}
	for _, c := range []struct {
		bin  string
		want bool
	}{
		{"/media/_recycle", false},
		{"/media/films/_recycle", false}, // inside a root: emptying it removes only what's in it
		{"/media/filmsx", false},
		{"/media/films", true},
		{"/media/films/", true},
		{"/media/tv", true},
		{"/media", true},
		{"/media/../media", true},
		{"/", true},
		{"", false},
	} {
		if got := RecycleBinProblem(c.bin, roots) != ""; got != c.want {
			t.Errorf("RecycleBinProblem(%q) refused = %v, want %v", c.bin, got, c.want)
		}
	}
}

func TestEmptyRecycleBinNeverEmptiesTheLibrary(t *testing.T) {
	media := t.TempDir()
	films := filepath.Join(media, "films")
	keep := filepath.Join(films, "Northlight (2024)", "Northlight (2024).mkv")
	if err := os.MkdirAll(filepath.Dir(keep), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keep, []byte("film"), 0o600); err != nil {
		t.Fatal(err)
	}
	// And an old empty folder in the library: emptying a bin that holds
	// the library takes neither files nor folders (item 177's folders come
	// after the same guard).
	empty := filepath.Join(films, "Tidewater (2019)")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(empty, now.Add(-48*time.Hour), now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	future := now.AddDate(100, 0, 0)
	for _, bin := range []string{films, media} {
		n, folders, err := EmptyRecycleBin(bin, now, future, []string{filepath.ToSlash(films)})
		var be *BinError
		if !errors.As(err, &be) || n != 0 || folders != 0 {
			t.Errorf("emptying %s: %d files and %d folders removed, err %v", bin, n, folders, err)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("the library file went: %v", err)
	}
	if _, err := os.Stat(empty); err != nil {
		t.Fatalf("the library's empty folder went: %v", err)
	}
	// A bin of its own still empties.
	bin := filepath.Join(media, "_recycle")
	_ = os.MkdirAll(bin, 0o755)
	_ = os.WriteFile(filepath.Join(bin, "old.mkv"), []byte("x"), 0o600)
	if n, _, err := EmptyRecycleBin(bin, now, future, []string{filepath.ToSlash(films)}); err != nil || n != 1 {
		t.Fatalf("a bin of its own: %d removed, err %v", n, err)
	}
}

// TestEmptyRecycleBinTakesTheFoldersItLeavesEmpty is item 177 (the owner:
// "why are there empty folders in _recycle?"): emptying deleted the files
// and left every title folder they sat in, for good. Now the folders it
// leaves empty go too, deepest first and only inside the bin: one that
// still holds a file stays, one changed in the hour before (a recycle may
// be filling it) stays, and the bin itself stays.
func TestEmptyRecycleBinTakesTheFoldersItLeavesEmpty(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "_recycle")
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	at := func(rel string, when time.Time) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(bin, rel), when, when); err != nil {
			t.Fatal(err)
		}
	}
	dir := func(rel string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(bin, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := func(rel string, when time.Time) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, rel), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		at(rel, when)
	}
	dir("Northlight (2024)") // its one file is past retention: both go
	file("Northlight (2024)/Northlight (2024).mkv", old)
	dir("Undertow (2025)/Season 01/extras") // nested empties: all go
	dir("Glass Harbour (2025)")             // a file still kept: it stays
	file("Glass Harbour (2025)/Glass Harbour (2025).mkv", now)
	dir("Saltmarsh (2026)") // empty, but changed just now: it stays
	// The folders' times last: making what's in them changed them.
	for _, rel := range []string{"Northlight (2024)", "Undertow (2025)/Season 01/extras", "Undertow (2025)/Season 01", "Undertow (2025)", "Glass Harbour (2025)"} {
		at(rel, old)
	}
	files, folders, err := EmptyRecycleBin(bin, now, now.Add(-24*time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	if files != 1 || folders != 4 {
		t.Errorf("removed %d files and %d folders, want 1 and 4 (Northlight's, and Undertow's three)", files, folders)
	}
	for _, rel := range []string{"Northlight (2024)", "Undertow (2025)"} {
		if _, err := os.Stat(filepath.Join(bin, rel)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still in the bin (%v)", rel, err)
		}
	}
	for _, rel := range []string{"", "Glass Harbour (2025)/Glass Harbour (2025).mkv", "Saltmarsh (2026)"} {
		if _, err := os.Stat(filepath.Join(bin, rel)); err != nil {
			t.Errorf("%q went: %v", rel, err)
		}
	}
}
