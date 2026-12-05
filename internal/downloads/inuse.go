package downloads

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// A clean-up deletes files only after the client has said that nothing it
// still has uses them, and never on an error (item 157 D-2, D-3): a
// cross-seeded torrent (another tracker's hash, the same files) seeds from
// the folder the imported one used, and a client that didn't answer has
// said nothing.

// clientUses asks the client for everything it has, in every category, and
// names an item other than the download itself (by its id, self) whose
// files are at local, inside it, or around it ("" when none). An error
// means the client didn't say: the caller keeps the files and looks again.
func (s *Service) clientUses(ctx context.Context, cfg dbgen.DownloadClient, local, self string) (string, error) {
	items, err := s.client(ctx, cfg).Items(ctx, "")
	if err != nil {
		return "", fmt.Errorf("ask %s what it has: %w", cfg.Name, err)
	}
	if it, ok := s.itemAt(ctx, cfg, items, local, self); ok {
		if it.Title != "" {
			return it.Title, nil
		}
		return it.ID, nil
	}
	return "", nil
}

// itemAt finds, among a client's items, one other than self whose files
// are at local, inside it, or around it.
func (s *Service) itemAt(ctx context.Context, cfg dbgen.DownloadClient, items []client.Item, local, self string) (client.Item, bool) {
	key, sep := pathKey(local), string(filepath.Separator)
	for _, it := range items {
		if it.OutputPath == "" || (self != "" && strings.EqualFold(it.ID, self)) {
			continue
		}
		other := pathKey(s.LocalPath(ctx, cfg.ID, it.OutputPath))
		if other == key || strings.HasPrefix(other, key+sep) || strings.HasPrefix(key, other+sep) {
			return it, true
		}
	}
	return client.Item{}, false
}
