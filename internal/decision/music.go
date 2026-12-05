package decision

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Music (phase 8): albums are evaluated with the same specs as films and
// episodes. Identity reads the artist and album from the release name;
// discographies are rejected unless the item allows them; music custom
// formats look at bit depth, sample rate and the source (WEB, CD, vinyl…).

// CodeDiscography rejects multi-album packs.
const CodeDiscography = "discography_pack"

// Music custom-format conditions.
const (
	SpecBitDepth    = "BitDepthSpecification"    // min/max bits (16, 24)
	SpecSampleRate  = "SampleRateSpecification"  // min/max kHz (44.1 … 192)
	SpecAudioSource = "AudioSourceSpecification" // web | cd | vinyl | sacd | cassette | dvd | bluray
)

// AudioSources are the values AudioSourceSpecification accepts.
var AudioSources = []string{"web", "cd", "vinyl", "sacd", "cassette", "dvd", "bluray"}

// IsAlbum reports whether the item is an album.
func (it Item) IsAlbum() bool { return it.Kind == "album" }

// ArtistMatches reports whether a parsed artist names the item's artist
// (or one of its other names). "VA" and "Various Artists" match
// compilations credited to Various Artists only.
func ArtistMatches(parsed, artist string, alts []string) bool {
	got := parser.CleanTitle(parsed)
	if got == "" {
		return false
	}
	for _, n := range append([]string{artist}, alts...) {
		if want := parser.CleanTitle(n); want != "" && got == want {
			return true
		}
	}
	return false
}

// AlbumMatches reports whether a parsed album title names the album: its
// title or another name (a release's title), ignoring "(Deluxe Edition)"-
// style suffixes the release adds.
func AlbumMatches(parsed, title string, alts []string) bool {
	got := parser.CleanTitle(parsed)
	if got == "" {
		return false
	}
	bare := parser.CleanTitle(editionSuffix(parsed))
	for _, n := range append([]string{title}, alts...) {
		want := parser.CleanTitle(n)
		if want == "" {
			continue
		}
		if got == want || (bare != "" && bare == want) || parser.CleanTitle(editionSuffix(n)) == got {
			return true
		}
		if genreSuffixed(got, want) {
			return true
		}
	}
	return false
}

// editionSuffix drops a trailing "(Deluxe Edition)", "[Remastered]" or
// " - Expanded Edition" from an album title. A possessive "(Taylor's
// Version)" is a different album, not an edition, so it stays (audit R1-6).
func editionSuffix(t string) string {
	t = strings.TrimSpace(t)
	low := strings.ToLower(t)
	edition := func(suffix, w string) bool {
		if !strings.Contains(suffix, w) {
			return false
		}
		return w != "version" || (!strings.Contains(suffix, "'s version") && !strings.Contains(suffix, "’s version"))
	}
	for _, w := range []string{"deluxe", "expanded", "edition", "remaster", "anniversary", "bonus", "special", "limited", "reissue", "version"} {
		if i := strings.LastIndexAny(t, "(["); i > 0 && edition(low[i:], w) {
			return strings.TrimSpace(t[:i])
		}
		if i := strings.LastIndex(low, " - "); i > 0 && edition(low[i:], w) {
			return strings.TrimSpace(t[:i])
		}
	}
	return t
}

// YearPlace is whose a release's year says it is, among an album and the
// artist's same-titled albums.
type YearPlace int

const (
	// YearMine: this album's, or nothing says otherwise.
	YearMine YearPlace = iota
	// YearTheirs: another same-titled album's.
	YearTheirs
	// YearUnsure: a year that could be this album's or another's.
	YearUnsure
)

// AlbumYearPlace says whose a release dated releaseYear is, when the artist
// has other albums of it.Title's name (audit R1-6). An album's own year is
// that album's. Any other year is a reissue or a remaster, placed by the
// MusicBrainz releases of each album that year: one album's alone, it's
// that one's; several, or none, can't say (item 158 Q-4: a 2010 remaster
// went to the newest same-titled album, though all four had one). With no
// year in the name, or no same-titled album, it's this one's.
func AlbumYearPlace(releaseYear int, it Item) YearPlace {
	if releaseYear == 0 || it.Year == 0 || len(it.SameTitleYears) == 0 {
		return YearMine
	}
	if releaseYear == it.Year {
		return YearMine
	}
	if slices.Contains(it.SameTitleYears, releaseYear) {
		return YearTheirs
	}
	mine := slices.Contains(it.EditionYears, releaseYear)
	theirs := false
	for _, y := range it.SameTitleYears {
		theirs = theirs || slices.Contains(it.SameTitleEditions[y], releaseYear)
	}
	switch {
	case mine && !theirs:
		return YearMine
	case theirs && !mine:
		return YearTheirs
	}
	return YearUnsure
}

func checkAlbumIdentity(s *evalState) string {
	it, p := s.item, s.parsed
	if p.IsDiscography {
		if p.Artist != "" && !ArtistMatches(p.Artist, it.Artist, it.ArtistAltNames) {
			return fmt.Sprintf("Couldn't match %q to %s", p.Artist, it.Artist)
		}
		return "" // the discography rule explains it
	}
	if p.Kind != "album" || p.Album == "" {
		return "Couldn't read an artist and album from this release name"
	}
	if !ArtistMatches(p.Artist, it.Artist, it.ArtistAltNames) {
		return fmt.Sprintf("Couldn't match artist %q to %s", p.Artist, it.Artist)
	}
	if !AlbumMatches(p.Album, it.Title, it.AltTitles) {
		return fmt.Sprintf("Couldn't match %q to the album %s", p.Album, it.Title)
	}
	if AlbumYearPlace(p.Year, it) == YearTheirs {
		return fmt.Sprintf("This is %s's %d %s, not the %d one", it.Artist, p.Year, it.Title, it.Year)
	}
	return ""
}

// checkAlbumAmbiguity refuses, for now, a release whose year could be this
// album's or a same-titled one's: never grabbed by itself, but the owner
// can Override, as they know which it is (item 158 Q-4).
func checkAlbumAmbiguity(s *evalState) string {
	it, p := s.item, s.parsed
	if !it.IsAlbum() || p.IsDiscography || checkAlbumIdentity(s) != "" || AlbumYearPlace(p.Year, it) != YearUnsure {
		return ""
	}
	years := append([]int{it.Year}, it.SameTitleYears...)
	slices.Sort(years)
	ys := make([]string, len(years))
	for i, y := range years {
		ys[i] = strconv.Itoa(y)
	}
	return fmt.Sprintf("Released %d, and %s has %d albums called %s (%s): can't tell which this is. Override takes it for this one",
		p.Year, it.Artist, len(years), it.Title, strings.Join(ys, ", "))
}

func checkDiscography(s *evalState) string {
	if !s.item.IsAlbum() || !s.parsed.IsDiscography || s.item.AllowDiscography {
		return ""
	}
	return "A discography pack, not this album; discography packs are turned off"
}

// musicSpecMatch evaluates the music custom-format conditions.
func musicSpecMatch(s *FormatSpec, in FormatInput) (match, handled bool) {
	switch s.Implementation {
	case SpecBitDepth:
		d := float64(in.Parsed.BitDepth)
		if d == 0 {
			d = float64(quality.MusicInfoOf(in.Quality.ID).BitDepth)
		}
		if d == 0 && quality.MusicInfoOf(in.Quality.ID).Lossless {
			d = 16
		}
		return d > 0 && d >= s.Min && (s.Max == 0 || d <= s.Max), true
	case SpecSampleRate:
		khz := float64(in.Parsed.SampleRate) / 1000
		return khz > 0 && khz >= s.Min && (s.Max == 0 || khz <= s.Max), true
	case SpecAudioSource:
		return in.Parsed.AudioSource != "" && strings.EqualFold(in.Parsed.AudioSource, strings.TrimSpace(s.Value)), true
	}
	return false, false
}

// DefaultMusicDefinitions are size limits for albums in MB per minute of
// playing time (max 0 means no limit). Lossless audio is ~4–8 MB/min at
// 16/44.1 and up to ~50 at 24/192.
func DefaultMusicDefinitions() []QualityDefinition {
	lim := func(q quality.Quality, minS, pref, maxS float64) QualityDefinition {
		return QualityDefinition{QualityID: q.ID, Title: q.Name, MinSize: minS, PreferredSize: pref, MaxSize: maxS}
	}
	out := []QualityDefinition{lim(quality.Unknown, 0, 0, 0)}
	for _, q := range quality.Music {
		info := quality.MusicInfoOf(q.ID)
		switch {
		case info.BitDepth >= 24:
			out = append(out, lim(q, 4, 25, 0))
		case info.Lossless && q.ID == quality.WAV.ID:
			out = append(out, lim(q, 8, 10.1, 0))
		case info.Lossless:
			out = append(out, lim(q, 2, 6, 15))
		default:
			mbMin := float64(info.Kbps) * 60 / 8 / 1024 // kbps → MB per minute
			out = append(out, lim(q, round1(mbMin*0.5), round1(mbMin), round1(mbMin*1.6)))
		}
	}
	return out
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

// MusicLadder returns every music quality in rank order, none allowed.
func MusicLadder() []ProfileItem {
	out := []ProfileItem{{QualityID: quality.Unknown.ID}}
	for _, q := range quality.Music {
		out = append(out, ProfileItem{QualityID: q.ID})
	}
	return out
}

// Default music custom format names (seeded once; scores per profile).
const (
	FormatHiRes24   = "24-bit"
	FormatHiResRate = "96 kHz and up"
	FormatWEB       = "WEB"
	FormatCD        = "CD"
	FormatVinyl     = "Vinyl"
)

// DefaultMusicFormats are the music custom formats StayArrwhile starts with.
func DefaultMusicFormats() []CustomFormat {
	src := func(name, v string) CustomFormat {
		return CustomFormat{Name: name, Specs: []FormatSpec{{Name: name, Implementation: SpecAudioSource, Value: v}}}
	}
	return []CustomFormat{
		{Name: FormatHiRes24, Specs: []FormatSpec{{Name: "24-bit or more", Implementation: SpecBitDepth, Min: 24}}},
		{Name: FormatHiResRate, Specs: []FormatSpec{{Name: "88.2 kHz or more", Implementation: SpecSampleRate, Min: 88.2}}},
		src(FormatWEB, "web"), src(FormatCD, "cd"), src(FormatVinyl, "vinyl"),
	}
}

// MusicVinylFloor is the lossless default profiles' minimum format score:
// below the Vinyl format's -50, so vinyl rips rank lower but are taken.
const MusicVinylFloor = -100

// Default music profile names.
const (
	ProfileLossless   = "Lossless"
	ProfileLossless24 = "Lossless 24-bit"
	ProfileLossy      = "MP3 and AAC"
	ProfileAnyMusic   = "Any music"
)

// DefaultMusicProfiles are created on first run. Scores refer to the
// default formats by name (resolved to ids when seeded).
func DefaultMusicProfiles() (profiles []Profile, scores map[string]map[string]int) {
	l := MusicLadder()
	lossless := []int{quality.FLAC.ID, quality.ALAC.ID, quality.APE.ID, quality.WavPack.ID, quality.FLAC24.ID, quality.ALAC24.ID}
	profiles = []Profile{
		// Vinyl scores -50 in both: ranked below a CD or WEB rip, not banned,
		// so the minimum score is below it (audit R1-11: with the minimum at
		// 0, an album only out as a vinyl rip was never grabbed).
		{Name: ProfileLossless, Kind: "music", UpgradeAllowed: true, Cutoff: quality.FLAC.ID, Language: "any", Items: Allow(l, lossless...),
			MinFormatScore: MusicVinylFloor},
		{Name: ProfileLossless24, Kind: "music", UpgradeAllowed: true, Cutoff: quality.FLAC24.ID, Language: "any", Items: Allow(l, lossless...),
			MinFormatScore: MusicVinylFloor},
		{Name: ProfileLossy, Kind: "music", UpgradeAllowed: true, Cutoff: quality.MP3_320.ID, Language: "any",
			Items: Allow(l, quality.MP3_VBR_V2.ID, quality.MP3_256.ID, quality.AAC_256.ID, quality.AAC_VBR.ID, quality.MP3_VBR_V0.ID,
				quality.MP3_320.ID, quality.AAC_320.ID)},
		{Name: ProfileAnyMusic, Kind: "music", UpgradeAllowed: true, Cutoff: quality.FLAC.ID, Language: "any",
			Items: Allow(l, func() []int {
				ids := []int{}
				for _, q := range quality.Music {
					ids = append(ids, q.ID)
				}
				return ids
			}()...)},
	}
	scores = map[string]map[string]int{
		ProfileLossless:   {FormatWEB: 10, FormatCD: 10, FormatVinyl: -50},
		ProfileLossless24: {FormatHiRes24: 50, FormatHiResRate: 25, FormatWEB: 10, FormatCD: 5, FormatVinyl: -50},
		ProfileLossy:      {FormatWEB: 10, FormatCD: 5},
		ProfileAnyMusic:   {FormatHiRes24: 10, FormatWEB: 5, FormatCD: 5},
	}
	return profiles, scores
}

// MusicFormatLabel names a release's format the way the UI does:
// "FLAC 24/96", "FLAC 16/44", "MP3 320", "MP3 V0".
func MusicFormatLabel(q quality.Quality, bitDepth, sampleRate int) string {
	info := quality.MusicInfoOf(q.ID)
	switch info.Codec {
	case "":
		if q.ID == quality.Unknown.ID {
			return "Unknown"
		}
		return q.Name
	case "flac", "alac", "ape", "wavpack", "wav":
		name := map[string]string{"flac": "FLAC", "alac": "ALAC", "ape": "APE", "wavpack": "WavPack", "wav": "WAV"}[info.Codec]
		if bitDepth == 0 {
			bitDepth = max(info.BitDepth, 16)
		}
		if sampleRate == 0 {
			if info.BitDepth >= 24 {
				return name + " 24-bit"
			}
			return name + " 16/44"
		}
		return fmt.Sprintf("%s %d/%s", name, bitDepth, rateShort(sampleRate))
	}
	switch q.ID {
	case quality.MP3_VBR_V0.ID:
		return "MP3 V0"
	case quality.MP3_VBR_V2.ID:
		return "MP3 V2"
	case quality.AAC_VBR.ID:
		return "AAC VBR"
	}
	return strings.Replace(q.Name, "-", " ", 1)
}

func rateShort(hz int) string {
	switch hz {
	case 44100:
		return "44"
	case 88200:
		return "88"
	case 176400:
		return "176"
	}
	return strconv.Itoa(hz / 1000)
}

// IsMusicFormat reports whether a custom format looks at music only (any
// bit depth, sample rate or audio source condition).
func IsMusicFormat(cf CustomFormat) bool {
	for _, s := range cf.Specs {
		switch s.Implementation {
		case SpecBitDepth, SpecSampleRate, SpecAudioSource:
			return true
		}
	}
	return false
}

// genreWords are genres some uploaders put after the album, as in
// "Artist – Album Pop (2025) 320_kbps" (field-notes item 15).
var genreWords = func() []string {
	var out []string
	for _, g := range []string{"pop", "rock", "hip-hop", "hip hop", "rap", "r&b", "rnb", "soul", "country", "folk",
		"jazz", "blues", "metal", "punk", "indie", "alternative", "electronic", "dance", "edm", "house", "techno",
		"trance", "ambient", "classical", "soundtrack", "ost", "reggae", "latin", "k-pop", "kpop", "j-pop", "gospel",
		"christian", "world", "funk", "disco", "grunge", "emo", "lo-fi", "synthpop", "dubstep", "trap", "drill"} {
		out = append(out, parser.CleanTitle(g))
	}
	return out
}()

// genreSuffixed reports whether a parsed album is the wanted one with one
// genre word after it. Only that one trailing word is forgiven, and only
// when the rest is exactly the album.
func genreSuffixed(got, want string) bool {
	if want == "" || len(got) <= len(want) || got[:len(want)] != want {
		return false
	}
	for _, g := range genreWords {
		if g != "" && got[len(want):] == g {
			return true
		}
	}
	return false
}
