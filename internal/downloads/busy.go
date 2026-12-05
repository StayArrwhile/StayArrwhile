package downloads

import (
	"context"
	"fmt"
)

// InUse names a download client's item whose files are at local, inside it
// or around it ("" when none), asking every enabled client. An error means
// a client didn't say, and the caller leaves the files alone for now: the
// music inbox never takes files a download is still writing or seeding.
func (s *Service) InUse(ctx context.Context, local string) (string, error) {
	clients, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return "", fmt.Errorf("list download clients: %w", err)
	}
	for _, cfg := range clients {
		if cfg.Enabled == 0 {
			continue
		}
		who, err := s.clientUses(ctx, cfg, local, "")
		if err != nil {
			return "", err
		}
		if who != "" {
			return cfg.Name + ": " + who, nil
		}
	}
	return "", nil
}
