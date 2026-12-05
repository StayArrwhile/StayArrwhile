package mediaserver_test

import (
	"context"
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 134, R10-7: a Plex library with two folders was mapped
// to one root folder only, so an import into the other root never
// refreshed Plex.
func TestALibraryWithTwoFoldersRefreshesBoth(t *testing.T) {
	ctx := context.Background()
	p := testfakes.NewPlex()
	defer p.Close()
	p.Sections = []testfakes.PlexSection{{Key: "1", Type: "movie", Title: "Films", Paths: []string{"/data/films", "/data/films-4k"}},
		{Key: "2", Type: "show", Title: "TV", Paths: []string{"/data/tv"}}}
	e := setup(t, p)
	if _, err := e.db.Q.CreateRootFolder(ctx, dbgen.CreateRootFolderParams{Path: "/media/films-4k", Kind: "film", Now: 1}); err != nil {
		t.Fatal(err)
	}
	connectPlex(t, e, p)
	hd := e.svc.RefreshFiles(ctx, "Saltmarsh", []string{"/media/films/Saltmarsh (2026)/Saltmarsh.mkv"})
	uhd := e.svc.RefreshFiles(ctx, "Halcyon Road", []string{"/media/films-4k/Halcyon Road (2026)/Halcyon Road.mkv"})
	if len(hd) != 1 || hd[0].Path != "/data/films/Saltmarsh (2026)" {
		t.Errorf("the first folder: %+v", hd)
	}
	if len(uhd) != 1 || uhd[0].Path != "/data/films-4k/Halcyon Road (2026)" {
		t.Errorf("an import into the library's second folder: %+v", uhd)
	}
}

// Field notes item 134, R10-8: a library's folder, once mapped, was never
// updated, so after it moved on the server every refresh went to the old
// folder.
func TestALibraryWhoseFolderMovedRefreshesTheNewOne(t *testing.T) {
	ctx := context.Background()
	p := testfakes.NewPlex()
	defer p.Close()
	e := setup(t, p)
	srv := connectPlex(t, e, p)
	secs := p.SectionsNow()
	secs[0].Paths = []string{"/mnt/nas/films"}
	p.SetSections(secs)
	if _, err := e.svc.Test(ctx, srv.ID); err != nil {
		t.Fatal(err)
	}
	out := e.svc.RefreshFiles(ctx, "Saltmarsh", []string{"/media/films/Saltmarsh (2026)/Saltmarsh.mkv"})
	if len(out) != 1 || out[0].Path != "/mnt/nas/films/Saltmarsh (2026)" {
		t.Errorf("after the library's folder moved: %+v", out)
	}
}

// Item 158 Q-6: with R10-7's extra folders, a library holding another
// library's folder took that folder's refresh: "Films" (/data/films and
// /data/films-4k) comes before "Films 4K" (mapped to /media/films-4k), so
// a 4K import refreshed "Films" only and the 4K library never saw it.
// Every Plex library holding the folder is refreshed, its own one first.
func TestAnExtraFolderLeavesTheMappedLibraryItsRefresh(t *testing.T) {
	ctx := context.Background()
	p := testfakes.NewPlex()
	defer p.Close()
	p.Sections = []testfakes.PlexSection{{Key: "1", Type: "movie", Title: "Films", Paths: []string{"/data/films", "/data/films-4k"}},
		{Key: "2", Type: "movie", Title: "Films 4K", Paths: []string{"/data/films-4k"}},
		{Key: "3", Type: "show", Title: "TV", Paths: []string{"/data/tv"}}}
	e := setup(t, p)
	if _, err := e.db.Q.CreateRootFolder(ctx, dbgen.CreateRootFolderParams{Path: "/media/films-4k", Kind: "film", Now: 1}); err != nil {
		t.Fatal(err)
	}
	connectPlex(t, e, p)
	uhd := e.svc.RefreshFiles(ctx, "Halcyon Road", []string{"/media/films-4k/Halcyon Road (2026)/Halcyon Road.mkv"})
	var libs []string
	for _, r := range uhd {
		if r.Path != "/data/films-4k/Halcyon Road (2026)" || r.Error != "" {
			t.Errorf("a refresh: %+v", r)
		}
		libs = append(libs, r.Library)
	}
	if len(libs) != 2 || libs[0] != "Films 4K" || libs[1] != "Films" {
		t.Fatalf("refreshed %v, want Films 4K (mapped to that root), then Films (holds the folder)", libs)
	}
	// The first library's own folder is still its alone.
	hd := e.svc.RefreshFiles(ctx, "Saltmarsh", []string{"/media/films/Saltmarsh (2026)/Saltmarsh.mkv"})
	if len(hd) != 1 || hd[0].Library != "Films" {
		t.Fatalf("an HD import: %+v", hd)
	}
}
