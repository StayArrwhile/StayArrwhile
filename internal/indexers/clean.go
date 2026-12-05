package indexers

import (
	"context"
	"html"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// decoding wraps every indexer's searcher so release text is HTML-decoded
// once, here, whatever the response type (field-notes item 15). JSON APIs
// such as apibay, which The Pirate Bay's definition reads, send names like
// "Artist &ndash; Album"; Torznab feeds sometimes double-escape them. HTML
// pages are decoded by the Cardigann engine already, and decoding again
// only touches names that still hold an entity.
type decoding struct{ searcher }

func (d decoding) Search(ctx context.Context, q newznab.Query) ([]newznab.Release, error) {
	rels, err := d.searcher.Search(ctx, q)
	for i := range rels {
		rels[i] = CleanRelease(rels[i])
	}
	return rels, err
}

// CleanRelease decodes HTML entities in a release's text fields.
func CleanRelease(r newznab.Release) newznab.Release {
	r.Title = decodeText(r.Title)
	for i, l := range r.Languages {
		r.Languages[i] = decodeText(l)
	}
	return r
}

func decodeText(s string) string {
	if strings.IndexByte(s, '&') < 0 {
		return s
	}
	return strings.TrimSpace(html.UnescapeString(s))
}
