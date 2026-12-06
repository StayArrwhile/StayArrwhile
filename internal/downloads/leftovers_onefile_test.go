package downloads

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// A torrent of one file in a folder of its own is one leftover, its folder,
// once the client has let go of it. qBittorrent names that file as the
// torrent's content path, and the look took the torrent's own folder for a
// download folder: it listed the file inside as a leftover of its own,
// beside the folder, so its size counted twice, and removing the file left
// the empty folder listed. With or without another download beside it (the
// category folder looked at, or not), the folder is listed, once, and
// Remove takes it whole.
func TestAOneFileTorrentIsOneLeftover(t *testing.T) {
	for _, beside := range []bool{true, false} {
		ctx := context.Background()
		w := newLeftWorld(t)
		if beside {
			// Seeding, many files in a folder: the category folder is looked at.
			x := filepath.Join(w.cat, "Lanternfall.2023.1080p.WEB-DL.H264-GRP")
			file(t, filepath.Join(x, "Lanternfall.2023.1080p.WEB-DL.H264-GRP.mkv"), 1000)
			libX := filepath.Join(w.lib, "Lanternfall (2023)", "Lanternfall (2023).mkv")
			file(t, libX, 1000)
			w.download(t, 1, "Lanternfall.2023.1080p.WEB-DL.H264-GRP", "imported", 1, x, libX)
			w.fc.items = []client.Item{{ID: "hashX", OutputPath: filepath.ToSlash(x), State: client.Completed}}
		}
		title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
		dir := filepath.Join(w.cat, title)
		one := filepath.Join(dir, title+".mkv")
		file(t, one, 2000)
		lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
		file(t, lib, 2000)
		w.download(t, 2, title, "imported", 1, one, lib)

		found, err := w.s.FindLeftovers(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(found.Items) != 1 || pathKey(filepath.FromSlash(found.Items[0].Path)) != pathKey(dir) ||
			found.Items[0].Name != title || found.Items[0].Kind != LeftImported || found.Items[0].DownloadID != 2 {
			t.Fatalf("beside another download %v: leftovers %+v, want only the folder %s", beside, found.Items, dir)
		}
		if found.Total != 2000 || found.Imported != 2000 {
			t.Fatalf("beside another download %v: total %d, imported %d, want 2000 once", beside, found.Total, found.Imported)
		}
		if _, err := w.s.RemoveLeftover(ctx, found.Items[0].Path); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("beside another download %v: the folder is still there after its Remove: %v", beside, err)
		}
		if again, err := w.s.FindLeftovers(ctx, true); err != nil || len(again.Items) != 0 {
			t.Fatalf("beside another download %v: after its Remove, leftovers %+v, %v", beside, again.Items, err)
		}
	}
}
