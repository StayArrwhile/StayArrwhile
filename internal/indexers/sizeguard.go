package indexers

import (
	"sync"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// MinVideoSize is a size no film or episode release can be under: 1 MB. A
// smaller one was misread: a site's cell that runs on past the unit
// (1337x's, "21.4 GB29", read as 21 bytes), a unit or a space the parser
// doesn't know. Every misreading seen was tens of bytes; a real 7-minute
// cartoon episode is 60 MB, a 2-minute short a few MB, so the line sits
// far below them. A size of a few bytes slipped past every size rule: a
// format such as "Size: over 10 GB" never matched it, a maximum never
// caught it, and with no minimum it was grabbed at any size.
const MinVideoSize = 1 << 20

// sizeNotes remembers the indexers whose sizes couldn't be read, so the
// log says so once for each.
type sizeNotes struct {
	mu   sync.Mutex
	seen map[int64]bool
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
// few bytes, and logs it once per indexer with the site's own words. video
// says the search was for a film or episodes, whatever the categories; else
// the release's categories decide. An unknown size is shown as such, and the
// decision engine doesn't take it by itself when the profile limits size.
func (s *Service) guardSize(r dbgen.Indexer, rel *newznab.Release, video bool) {
	if rel.Size <= 0 || rel.Size >= MinVideoSize || (!video && !videoCategories(rel.Categories)) {
		return
	}
	read := rel.Size
	rel.Size = 0
	s.sizes.mu.Lock()
	first := !s.sizes.seen[r.ID]
	if s.sizes.seen == nil {
		s.sizes.seen = map[int64]bool{}
	}
	s.sizes.seen[r.ID] = true
	s.sizes.mu.Unlock()
	if first && s.Log != nil {
		s.Log.Warn("an indexer's release size couldn't be read; it is treated as unknown",
			"indexer", r.Name, "indexer_id", r.ID, "release", rel.Title, "size_text", rel.SizeText,
			"read_as", decision.FormatBytes(read), "why", "a film or episode can't weigh under 1 MB")
	}
}
