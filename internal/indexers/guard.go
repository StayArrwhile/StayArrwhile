package indexers

import (
	"context"
	"fmt"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/cardigann"
)

// ownAddrs are an indexer's own addresses, where a link it hands out may
// reach this machine or the local network (fetchguard): the address the
// owner set up and, for a Cardigann indexer, its definition's sites, one of
// which it uses when no address is set up.
func ownAddrs(url string, def *cardigann.Definition) []string {
	own := []string{url}
	if def != nil {
		own = append(own, def.Links...)
	}
	return own
}

// CheckLink refuses a release's link that a download client would fetch
// itself, by the rule the indexer's own fetches keep: anywhere but this
// machine and the local network, or the indexer's own address.
func (s *Service) CheckLink(ctx context.Context, indexerID int64, link string) error {
	r, err := s.DB.Q.GetIndexer(ctx, indexerID)
	if err != nil {
		return fmt.Errorf("the indexer that listed it is gone: %w", err)
	}
	var def *cardigann.Definition
	if r.Kind == "cardigann" {
		def, _ = s.Definitions().Get(r.DefinitionID)
	}
	return s.guards.Check(ctx, link, ownAddrs(r.Url, def)...)
}
