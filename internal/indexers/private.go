package indexers

import "context"

// Private says whether an indexer is a private (or semi-private) site, as
// its Cardigann definition says (v0.4.0, F8: the stalled rescue can leave
// private trackers' torrents alone). Torznab and Newznab feeds don't say;
// their torrents' own private flag is read at grab time instead.
func (s *Service) Private(ctx context.Context, id int64) bool {
	r, err := s.DB.Q.GetIndexer(ctx, id)
	if err != nil || r.Kind != "cardigann" || r.DefinitionID == "" {
		return false
	}
	def, ok := s.Definitions().Get(r.DefinitionID)
	return ok && (def.Type == "private" || def.Type == "semi-private")
}
