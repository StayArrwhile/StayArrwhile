package indexers

import (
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
