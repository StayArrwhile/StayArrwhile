package qbittorrent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// folderServer is a qBittorrent that answers sign-in, its preferences and
// its categories (cats is the JSON; "" answers 500).
func folderServer(t *testing.T, prefs, cats string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "s"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/preferences":
			_, _ = w.Write([]byte(prefs))
		case "/api/v2/torrents/categories":
			if cats == "" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte(cats))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, Username: "admin", Password: "pass", HTTP: &http.Client{Timeout: 5 * time.Second}}
}

// Left in the download folder never deletes a folder qBittorrent saves
// into, so it asks for every one: SaveFolders, for Settings, leaves out a
// category whose folder is empty, relative or under the save folder, and
// carries on without the categories when they can't be read. Those are
// folders all the same: a category "stayarr-films" saving into
// /downloads/movies left /downloads/movies unguarded.
func TestDownloadFoldersListsEveryCategorysFolder(t *testing.T) {
	ctx := context.Background()
	prefs := `{"save_path": "/downloads", "temp_path_enabled": true, "temp_path": "/downloads/incomplete"}`
	cats := `{"stayarr-films": {"name": "stayarr-films", "savePath": "/downloads/movies"},
		"stayarr-tv": {"name": "stayarr-tv", "savePath": ""},
		"music": {"name": "music", "savePath": "audio/flac"},
		"elsewhere": {"name": "elsewhere", "savePath": "/srv/other"}}`
	got, err := folderServer(t, prefs, cats).DownloadFolders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []client.Folder{
		{Path: "/downloads", Role: "save"},
		{Path: "/downloads/incomplete", Role: "incomplete"},
		{Path: "/srv/other", Role: "category", Category: "elsewhere"},
		{Path: "/downloads/incomplete/elsewhere", Role: "incomplete", Category: "elsewhere"},
		{Path: "/downloads/audio/flac", Role: "category", Category: "music"},
		{Path: "/downloads/incomplete/music", Role: "incomplete", Category: "music"},
		{Path: "/downloads/movies", Role: "category", Category: "stayarr-films"},
		{Path: "/downloads/incomplete/stayarr-films", Role: "incomplete", Category: "stayarr-films"},
		{Path: "/downloads/stayarr-tv", Role: "category", Category: "stayarr-tv"},
		{Path: "/downloads/incomplete/stayarr-tv", Role: "incomplete", Category: "stayarr-tv"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("folders\n%+v\nwant\n%+v", got, want)
	}
	// Settings' list stays as it was: the save folder, the incomplete one,
	// and the one category folder outside the save folder.
	settings, err := folderServer(t, prefs, cats).SaveFolders(ctx)
	if err != nil || len(settings) != 3 || settings[2].Path != "/srv/other" {
		t.Fatalf("SaveFolders = %+v, %v", settings, err)
	}

	// Without the categories, or without a save folder, the list isn't
	// every folder: an error, so no folder is taken for a download's own.
	if f, err := folderServer(t, prefs, "").DownloadFolders(ctx); err == nil {
		t.Fatalf("categories unreadable: %+v, want an error", f)
	}
	if f, err := folderServer(t, `{"save_path": ""}`, `{}`).DownloadFolders(ctx); err == nil {
		t.Fatalf("no save folder: %+v, want an error", f)
	}
	// SaveFolders still carries on without the categories (Settings).
	if f, err := folderServer(t, prefs, "").SaveFolders(ctx); err != nil || len(f) != 2 {
		t.Fatalf("SaveFolders without categories = %+v, %v", f, err)
	}
}
