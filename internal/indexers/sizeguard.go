package indexers

import (
	"sync"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// MinVideoSize is a size no film or episode release can be under (1 MB,
// decision.MinVideoSize): a smaller one was misread, a site's cell that
// runs on past the unit (1337x's "21.4 GB29", read as 21 bytes), or a unit
// or a space the parser doesn't know. A size of a few bytes slipped past
// every size rule: a format such as "Size: over 10 GB" never matched it, a
// maximum never caught it, and with no minimum it was grabbed at any size.
const MinVideoSize = decision.MinVideoSize

// sizeNotes remembers which indexers' sizes the log has spoken of, by
// indexer and kind, so it says so once for each.
type sizeNotes struct {
	mu   sync.Mutex
	seen map[sizeNote]bool
}

type sizeNote struct {
	indexer int64
	kind    string // misread | unknown
}

// first reports whether the log hasn't yet said this of the indexer.
func (n *sizeNotes) first(id int64, kind string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	k := sizeNote{id, kind}
	if n.seen[k] {
		return false
	}
	if n.seen == nil {
		n.seen = map[sizeNote]bool{}
	}
	n.seen[k] = true
	return true
}

// videoCategories reports whether a release's categories make it a film or
// a TV release (Newznab 2000s and 5000s) and nothing else: a single track,
// a book or a small program may well weigh less than 1 MB. A site's own
// categories (100000 and up) stand beside the standard ones and don't count.
func videoCategories(cats []int) bool {
	video := false
	for _, c := range cats {
		switch {
		case c >= 100000:
		case c/1000 == 2 || c/1000 == 5:
			video = true
		default:
			return false
		}
	}
	return video
}

// guardSize makes a video release's misread size unknown (0) rather than a
// few bytes, and tells the log, once per indexer, of a film or episode
// whose size couldn't be read: misread, the definition's stand-in, words
// the parser doesn't know, or none at all, with the site's own words. video
// says the search was for a film or episodes, whatever the categories; else
// the release's categories decide (the decision engine, which knows the
// title, takes a size under 1 MB as unknown whatever the path). An unknown
// size is shown as such, and isn't taken by itself where the profile
// limits size.
func (s *Service) guardSize(r dbgen.Indexer, rel *newznab.Release, video bool) {
	if rel.Size >= MinVideoSize || (!video && !videoCategories(rel.Categories)) {
		return
	}
	if rel.Size > 0 {
		read := rel.Size
		rel.Size = 0
		if s.Log != nil && s.sizes.first(r.ID, "misread") {
			s.Log.Warn("an indexer's release size couldn't be read; it is treated as unknown",
				"indexer", r.Name, "indexer_id", r.ID, "release", rel.Title, "size_text", rel.SizeText,
				"read_as", decision.FormatBytes(read), "why", "a film or episode can't weigh under 1 MB")
		}
		return
	}
	why := "the indexer gives no size"
	switch {
	case rel.SizeStandIn:
		why = "the definition fills it in (the same for every release), not the page"
	case rel.SizeText != "":
		why = "the site's words for it couldn't be read"
	}
	if s.Log != nil && s.sizes.first(r.ID, "unknown") {
		s.Log.Warn("an indexer's release has no size that can be read; it is treated as unknown",
			"indexer", r.Name, "indexer_id", r.ID, "release", rel.Title, "size_text", rel.SizeText, "why", why)
	}
}
