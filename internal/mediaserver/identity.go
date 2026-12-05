package mediaserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"

	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver/plex"
)

type plexIdentity struct {
	ClientID string `json:"clientId"`
}

// identity is the install's stable Plex/Jellyfin client identifier.
func (s *Service) identity(ctx context.Context) plex.Identity {
	var id plexIdentity
	_ = s.Settings.LoadJSON(ctx, "media_client", &id)
	if id.ClientID == "" {
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		id.ClientID = "stayarrwhile-" + hex.EncodeToString(b)
		if err := s.Settings.SaveJSON(ctx, "media_client", id); err != nil {
			// Item 172: unsaved, the next connection is a new device to Plex.
			s.Log.Warn("the client identifier wasn't saved; Plex may list StayArrwhile again", "err", err)
		}
	}
	return plex.Identity{ClientID: id.ClientID, Product: "StayArrwhile", Version: s.Version}
}
