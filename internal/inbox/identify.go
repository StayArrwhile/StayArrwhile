package inbox

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/musicscan"
)

// Identifying a unit only reads: its files' tags and lengths, then
// MusicBrainz (through the shared client, one request a second). First
// the MusicBrainz ids a tagger (Picard) left in the tags; else the artist
// and album the tags name, else the folder's name; then the artist's
// albums of that title, each matched against the files with the import's
// own matcher over every edition, so ten files aren't filed as the
// twelve-track deluxe edition.

// States a unit can be in.
const (
	StateNew     = "new"
	StateWaiting = "waiting" // still being written, or a download client has it
	StateSure    = "sure"
	StateUnsure  = "unsure"
	StateUnknown = "unknown"
	StateHad     = "had" // the library has the album's files already
	StateFiling  = "filing"
	StateFiled   = "filed"
	StateUndoing = "undoing" // an Undo is putting its files back
	StateFailed  = "failed"
	StateIgnored = "ignored"
)

// Margin is how far ahead of the next guess the best one must be to be
// sure (points of the import's confidence, 0–100).
const Margin = 5

// MaxGuesses is how many guesses an unsure unit keeps.
const MaxGuesses = 3

// Guess is one album the files may be.
type Guess struct {
	ArtistMBID string `json:"artistMbid"`
	Artist     string `json:"artist"`
	// Who the artist is, as MusicBrainz says (a group, a person; where
	// from; its note): what tells two artists of one name apart.
	ArtistType           string `json:"artistType,omitempty"`
	ArtistCountry        string `json:"artistCountry,omitempty"`
	ArtistDisambiguation string `json:"artistDisambiguation,omitempty"`
	GroupMBID            string `json:"groupMbid"`
	Album                string `json:"album"`
	Year                 int    `json:"year"`
	// The edition the files fit best, and how well.
	ReleaseMBID string `json:"releaseMbid"`
	Release     string `json:"release"`
	Confidence  int    `json:"confidence"`
	Matched     int    `json:"matched"` // tracks with a file that clears the import's track threshold
	Tracks      int    `json:"tracks"`
	Clears      bool   `json:"clears"` // the import would go ahead on its own
	Compilation bool   `json:"compilation"`
	Why         string `json:"why"` // "10 of 12 tracks match the 2001 remaster"
	match       importer.DryRun
	yearFits    bool
}

// Verdict is what identifying a unit found.
type Verdict struct {
	State   string
	Note    string
	From    string // tags | folder name | MusicBrainz ids in the tags
	Artist  string
	Album   string
	Year    int
	Guesses []Guess
}

// Identifier identifies units, keeping MusicBrainz's answers for the look.
type Identifier struct {
	MB     *musicbrainz.Client
	Reader audio.Reader
	// Owned answers whether the library has an album's files already
	// (its release group): it is never filed over.
	Owned   func(ctx context.Context, groupMBID string) (bool, string)
	artists map[string][]musicbrainz.Artist
	groups  map[string][]musicbrainz.ReleaseGroup
}

func (id *Identifier) read(ctx context.Context, u Unit) *importer.AlbumFolder {
	return importer.ReadAlbumFiles(ctx, id.Reader, u.Path, u.Files)
}

// Identify looks a unit up. It returns the files as read too, for the plan.
func (id *Identifier) Identify(ctx context.Context, u Unit) (Verdict, *importer.AlbumFolder, error) {
	af := id.read(ctx, u)
	infos := af.Infos()
	if len(infos) == 0 {
		return Verdict{State: StateUnknown, Note: "None of its audio files could be read."}, af, nil
	}
	v := Verdict{}
	folder := u.Name
	if !u.Loose {
		folder = filepath.Base(u.Path)
	}
	v.Artist, v.Album, v.Year, v.From = musicscan.Identify(infos, folder)
	var guesses []Guess
	var err error
	switch rg := vote(infos, func(t audio.Tags) string { return t.MBReleaseGroupID }); {
	case rg != "":
		v.From = "MusicBrainz ids in the tags"
		guesses, err = id.byGroup(ctx, af, rg, strings.ToLower(vote(infos, func(t audio.Tags) string { return t.MBArtistID })), v)
	case v.Album == "" || v.Artist == "":
		v.State, v.Note = StateUnknown, "Neither its tags nor its folder's name say the artist and the album."
		return v, af, nil
	case musicbrainz.IsVariousArtists("", v.Artist):
		guesses, err = id.compilation(ctx, af, v)
	default:
		var why string
		guesses, why, err = id.byName(ctx, af, v)
		if err == nil && len(guesses) == 0 {
			v.State, v.Note = StateUnknown, why
			return v, af, nil
		}
	}
	if err != nil {
		return v, af, fmt.Errorf("MusicBrainz: %w", err)
	}
	if len(guesses) == 0 {
		v.State, v.Note = StateUnknown, "MusicBrainz has no track list for it."
		return v, af, nil
	}
	sort.SliceStable(guesses, func(i, j int) bool {
		if guesses[i].Confidence != guesses[j].Confidence {
			return guesses[i].Confidence > guesses[j].Confidence
		}
		return guesses[i].yearFits && !guesses[j].yearFits
	})
	v.Guesses = guesses[:min(len(guesses), MaxGuesses)]
	best := v.Guesses[0]
	if id.Owned != nil {
		if had, what := id.Owned(ctx, best.GroupMBID); had && best.Clears {
			v.State = StateHad
			v.Note = fmt.Sprintf("The library has %s's %s already (%s), so it isn't filed over. Ignore it, or delete it yourself.", best.Artist, best.Album, what)
			return v, af, nil
		}
	}
	v.State, v.Note = decide(v, guesses, v.From == "MusicBrainz ids in the tags")
	return v, af, nil
}

// decide says whether the best guess is sure: the import would go ahead on
// its own, and no other album comes within Margin (or the year in the tags
// or the folder's name picks it out of those that do).
func decide(v Verdict, guesses []Guess, ids bool) (string, string) {
	best := guesses[0]
	if !best.Clears {
		return StateUnsure, best.Why + ", below what's needed to file it without asking."
	}
	if ids {
		return StateSure, best.Why + "; the tags carry its MusicBrainz ids."
	}
	var close []Guess
	for _, g := range guesses[1:] {
		if best.Confidence-g.Confidence <= Margin {
			close = append(close, g)
		}
	}
	if len(close) == 0 {
		return StateSure, best.Why + "."
	}
	if best.yearFits {
		rivals := 0
		for _, g := range close {
			if g.yearFits {
				rivals++
			}
		}
		if rivals == 0 {
			return StateSure, best.Why + fmt.Sprintf("; the year %d picks it.", v.Year)
		}
	}
	return StateUnsure, fmt.Sprintf("%d albums fit about as well: %s", len(close)+1, whys(append([]Guess{best}, close...)))
}

func whys(gs []Guess) string {
	parts := make([]string, len(gs))
	for i, g := range gs {
		parts[i] = g.Why
	}
	return strings.Join(parts, "; ") + "."
}

// byGroup: the release group the tags name.
func (id *Identifier) byGroup(ctx context.Context, af *importer.AlbumFolder, rg, artistMBID string, v Verdict) ([]Guess, error) {
	rels, err := id.MB.ReleasesOfGroup(ctx, rg)
	if err != nil {
		return nil, err
	}
	g := musicbrainz.ReleaseGroup{ID: rg, Title: v.Album}
	if len(rels) > 0 && rels[0].ReleaseGroup != nil {
		g = *rels[0].ReleaseGroup
	}
	artist := musicbrainz.Artist{ID: artistMBID, Name: v.Artist}
	if gu, ok := guessOf(af, artist, g, rels, v.Year); ok {
		return []Guess{gu}, nil
	}
	return nil, nil
}

// byName: the artists of that exact name, and their albums of that title.
func (id *Identifier) byName(ctx context.Context, af *importer.AlbumFolder, v Verdict) ([]Guess, string, error) {
	artists, err := id.artistsNamed(ctx, v.Artist)
	if err != nil {
		return nil, "", err
	}
	if len(artists) == 0 {
		return nil, fmt.Sprintf("MusicBrainz has no artist called %q.", v.Artist), nil
	}
	var out []Guess
	for _, a := range artists[:min(len(artists), 2)] {
		groups, err := id.groupsOf(ctx, a.ID)
		if err != nil {
			return nil, "", err
		}
		for _, g := range titled(groups, v.Album) {
			rels, err := id.MB.ReleasesOfGroup(ctx, g.ID)
			if err != nil {
				return nil, "", err
			}
			if gu, ok := guessOf(af, a, g, rels, v.Year); ok {
				out = append(out, gu)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Sprintf("None of %s's albums on MusicBrainz is called %q.", artists[0].Name, v.Album), nil
	}
	if len(artists) > 1 {
		// Each says which artist it is; where two read alike (the same type
		// and country, no note), their MusicBrainz ids tell them apart: the
		// ids' first part when that differs, else the whole id.
		who, short := map[string]int{}, map[string]int{}
		for i := range out {
			who[out[i].who()]++
			short[out[i].who()+shortID(out[i].ArtistMBID)]++
		}
		for i := range out {
			w := out[i].who()
			switch id := out[i].ArtistMBID; {
			case who[w] > 1 && short[w+shortID(id)] == 1:
				w += ", MusicBrainz " + shortID(id)
			case who[w] > 1:
				w += ", MusicBrainz " + id
			}
			out[i].Why += fmt.Sprintf(" (one of %d artists called %s: this one %s)", len(artists), artists[0].Name, w)
		}
		for i := range out {
			out[i].Clears = false // two artists of one name: the owner picks
		}
	}
	return out, "", nil
}

// compilation: Various Artists' compilations of that title, never its
// whole catalogue.
func (id *Identifier) compilation(ctx context.Context, af *importer.AlbumFolder, v Verdict) ([]Guess, error) {
	found, err := id.MB.SearchReleaseGroups(ctx, v.Album, musicbrainz.VariousArtistsMBID, 10)
	if err != nil {
		return nil, err
	}
	va := musicbrainz.Artist{ID: musicbrainz.VariousArtistsMBID, Name: musicbrainz.VariousArtistsName}
	var out []Guess
	for _, g := range titled(found, v.Album) {
		rels, err := id.MB.ReleasesOfGroup(ctx, g.ID)
		if err != nil {
			return nil, err
		}
		if gu, ok := guessOf(af, va, g, rels, v.Year); ok {
			gu.Compilation = true
			out = append(out, gu)
		}
	}
	return out, nil
}

// artistsNamed: MusicBrainz's artists called exactly that (a top hit of
// 95 or more stands in when none is, as the dry run does).
func (id *Identifier) artistsNamed(ctx context.Context, name string) ([]musicbrainz.Artist, error) {
	key := musicscan.Norm(name)
	if a, ok := id.artists[key]; ok {
		return a, nil
	}
	hits, err := id.MB.SearchArtists(ctx, name, 10)
	if err != nil {
		return nil, err
	}
	var out []musicbrainz.Artist
	for _, h := range hits {
		if musicscan.Norm(h.Name) == key {
			out = append(out, h)
		}
	}
	if len(out) == 0 && len(hits) > 0 && hits[0].Score >= 95 {
		out = hits[:1]
	}
	if id.artists == nil {
		id.artists = map[string][]musicbrainz.Artist{}
	}
	id.artists[key] = out
	return out, nil
}

func (id *Identifier) groupsOf(ctx context.Context, artistMBID string) ([]musicbrainz.ReleaseGroup, error) {
	if g, ok := id.groups[artistMBID]; ok {
		return g, nil
	}
	g, err := id.MB.ReleaseGroups(ctx, artistMBID)
	if err != nil {
		return nil, err
	}
	if id.groups == nil {
		id.groups = map[string][]musicbrainz.ReleaseGroup{}
	}
	id.groups[artistMBID] = g
	return g, nil
}

// titled: the groups called that (the same name, or one the other starts
// with: "Glass Weather" and "Glass Weather (Deluxe Edition)"), at most four.
func titled(groups []musicbrainz.ReleaseGroup, album string) []musicbrainz.ReleaseGroup {
	want := musicscan.Norm(album)
	var exact, near []musicbrainz.ReleaseGroup
	for _, g := range groups {
		switch n := musicscan.Norm(g.Title); {
		case n == want:
			exact = append(exact, g)
		case want != "" && (strings.HasPrefix(n, want+" ") || strings.HasPrefix(want, n+" ")):
			near = append(near, g)
		}
	}
	out := append(exact, near...)
	return out[:min(len(out), 4)]
}

// guessOf matches the files against a group's editions.
func guessOf(af *importer.AlbumFolder, a musicbrainz.Artist, g musicbrainz.ReleaseGroup, rels []musicbrainz.Release, year int) (Guess, bool) {
	cands := musicscan.Candidates(rels)
	dr, ok := af.Match(cands)
	if !ok {
		return Guess{}, false
	}
	gu := Guess{ArtistMBID: a.ID, Artist: a.Name, ArtistType: a.Type, ArtistCountry: a.Country, ArtistDisambiguation: a.Disambiguation, GroupMBID: g.ID, Album: g.Title, Release: dr.Match.Release,
		Confidence: dr.Match.Confidence, Matched: dr.Match.Matched, Tracks: dr.Match.Tracks, Clears: dr.WouldImport || filesFit(dr.Match), match: dr}
	if len(g.FirstReleaseDate) >= 4 {
		gu.Year, _ = strconv.Atoi(g.FirstReleaseDate[:4])
	}
	gu.yearFits = year > 0 && gu.Year == year
	gu.ReleaseMBID = dr.ReleaseMBID
	what := fmt.Sprintf("%s by %s", g.Title, a.Name)
	if gu.Year > 0 {
		what = fmt.Sprintf("%s (%d) by %s", g.Title, gu.Year, a.Name)
	}
	gu.Why = fmt.Sprintf("%d of %d tracks match %s, %s edition, %d%% sure", gu.Matched, gu.Tracks, what, dr.Match.Release, gu.Confidence)
	return gu, true
}

// filesFit says whether every file is one of the edition's tracks, as
// surely as an import needs: each pairs with a track at the import's track
// threshold, none is left over, and on average they clear its album
// threshold. An import also counts the tracks with no file, so a partial
// album never clears it; the inbox files one when its files all fit, and
// leaves it unmonitored, so nothing downloads the rest.
func filesFit(m importer.AlbumMatch) bool {
	if len(m.Extra) > 0 {
		return false
	}
	n, sum := 0, 0
	for _, r := range m.Rows {
		if r.File == "" {
			continue
		}
		if r.Score < importer.TrackThreshold {
			return false
		}
		n++
		sum += r.Score
	}
	return n > 0 && sum/n >= importer.MatchThreshold
}

// vote is the most common non-empty value among the files' tags.
func vote(infos []audio.Info, pick func(audio.Tags) string) string {
	counts := map[string]int{}
	best, n := "", 0
	for _, in := range infos {
		v := strings.TrimSpace(pick(in.Tags))
		if v == "" {
			continue
		}
		counts[v]++
		if counts[v] > n {
			best, n = v, counts[v]
		}
	}
	return best
}

// who says which artist a guess is, for telling two of one name apart:
// "a group from GB", "a person from NZ, the folk singer".
func (g Guess) who() string {
	out := "an artist"
	if t := strings.ToLower(strings.TrimSpace(g.ArtistType)); t != "" {
		out = "a " + t
	}
	if g.ArtistCountry != "" {
		out += " from " + g.ArtistCountry
	}
	if d := strings.TrimSpace(g.ArtistDisambiguation); d != "" {
		out += ", " + d
	}
	if out == "an artist" {
		out += " MusicBrainz says nothing more of (" + g.ArtistMBID + ")"
	}
	return out
}

// shortID is a MusicBrainz id's first part, enough to tell two apart.
func shortID(mbid string) string {
	if i := strings.IndexByte(mbid, '-'); i > 0 {
		return mbid[:i]
	}
	return mbid
}
