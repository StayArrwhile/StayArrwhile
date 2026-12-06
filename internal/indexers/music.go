package indexers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// AlbumQuery describes an album to search for (phase 8).
type AlbumQuery struct {
	Artist string
	Album  string
	Year   int
	Tags   []int
}

// Describe names the query for logs and job messages.
func (q AlbumQuery) Describe() string { return q.Artist + " – " + q.Album }

func musicCats(r dbgen.Indexer) []int {
	var cats []int
	_ = json.Unmarshal([]byte(r.MusicCategoriesJson), &cats)
	if len(cats) == 0 {
		return []int{3000}
	}
	return cats
}

// MusicCategories returns an indexer's audio categories.
func MusicCategories(r dbgen.Indexer) []int { return musicCats(r) }

// IsMusicCategory reports Newznab audio categories (3000–3999).
func IsMusicCategory(c int) bool { return c >= 3000 && c < 4000 }

// albumQuery builds the first query for one indexer: a music search by
// artist and album where the indexer supports it, else a free-text search.
func albumQuery(caps newznab.Caps, cats []int, aq AlbumQuery) newznab.Query {
	if caps.MusicSearch {
		q := newznab.Query{Type: "music", Categories: cats}
		hasArtist, hasAlbum := caps.Supports("artist") || len(caps.MusicParams) == 0, caps.Supports("album") || len(caps.MusicParams) == 0
		for _, p := range caps.MusicParams {
			switch strings.ToLower(p) {
			case "artist":
				hasArtist = true
			case "album":
				hasAlbum = true
			}
		}
		switch {
		case hasArtist && hasAlbum:
			q.Artist, q.Album = aq.Artist, aq.Album
		case hasArtist:
			q.Artist, q.Q = aq.Artist, aq.Album
		default:
			q.Q = aq.Artist + " " + aq.Album
		}
		return q
	}
	return newznab.Query{Type: "search", Q: aq.Artist + " " + aq.Album, Categories: cats}
}

// simplify drops edition suffixes and punctuation for a last-resort query:
// "Glass Weather (Deluxe Edition)" → "Glass Weather".
func simplify(s string) string {
	if i := strings.IndexAny(s, "([{"); i > 0 {
		s = s[:i]
	}
	s = strings.Map(func(r rune) rune {
		switch r {
		case ':', ';', '!', '?', '"', '“', '”', ',', '/', '\\':
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// SearchAlbum searches every enabled search indexer for an album in its
// audio categories: t=music&artist=&album= first; when nothing comes back,
// a free-text "artist album" search; then the simplified titles.
func (s *Service) SearchAlbum(ctx context.Context, aq AlbumQuery) ([]decision.Candidate, []Result, error) {
	keep := func(r dbgen.Indexer) bool { return tagsMatch(r.TagsJson, aq.Tags) }
	found, results, err := s.fanOut(ctx, keep, func(r dbgen.Indexer, caps newznab.Caps) ([]newznab.Query, string) {
		// A site whose categories have no audio at all (YTS, say) isn't one
		// to ask for an album, and isn't a gap when it rests (item 119).
		if len(caps.Categories) > 0 && !hasAudio(caps.Categories) {
			return nil, "has no music"
		}
		return []newznab.Query{albumQuery(caps, musicCats(r), aq)}, ""
	})
	if err != nil {
		return nil, nil, err
	}
	fallbacks := []string{aq.Artist + " " + aq.Album}
	if sa, sb := simplify(aq.Artist), simplify(aq.Album); sa+" "+sb != fallbacks[0] {
		fallbacks = append(fallbacks, sa+" "+sb)
	}
	for _, term := range fallbacks {
		if len(found) > 0 {
			break
		}
		more, res, err := s.fanOut(ctx, keep, func(r dbgen.Indexer, caps newznab.Caps) ([]newznab.Query, string) {
			return []newznab.Query{{Type: "search", Q: term, Categories: musicCats(r)}}, ""
		})
		if err != nil {
			return nil, nil, err
		}
		found = more
		results = mergeResults(results, res)
	}
	return s.candidates(found, false), results, nil
}

// mergeResults adds a fallback round's counts and errors to the first's.
func mergeResults(a, b []Result) []Result {
	idx := map[int64]int{}
	for i, r := range a {
		idx[r.IndexerID] = i
	}
	for _, r := range b {
		i, ok := idx[r.IndexerID]
		if !ok {
			a = append(a, r)
			continue
		}
		a[i].Count += r.Count
		a[i].TookMs += r.TookMs
		if a[i].Error == "" && r.Error != "" {
			a[i].Error = r.Error
		}
		if a[i].Skipped != "" && r.Skipped == "" {
			a[i].Skipped = ""
		}
	}
	return a
}

// SetMusicCategories stores an indexer's audio categories.
func (s *Service) SetMusicCategories(ctx context.Context, id int64, cats []int) error {
	for _, c := range cats {
		if c < 1000 || c > 99999 {
			return fmt.Errorf("category %d isn't a Newznab category", c)
		}
	}
	if len(cats) == 0 {
		cats = []int{3000}
	}
	b, _ := json.Marshal(cats)
	return s.DB.Q.SetIndexerMusicCategories(ctx, dbgen.SetIndexerMusicCategoriesParams{ID: id, MusicCategoriesJson: string(b)})
}

// hasAudio reports whether a site's categories include audio (3000-3999).
func hasAudio(cats []newznab.Cat) bool {
	for _, c := range cats {
		if (c.ID >= 3000 && c.ID < 4000) || hasAudio(c.Subs) {
			return true
		}
	}
	return false
}
