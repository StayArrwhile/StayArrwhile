package parser

import (
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Music release names (phase 8). The shapes follow Lidarr's
// ReportAlbumTitleRegex family (GPL-3.0, © Lidarr contributors), read in
// two passes: spaced names ("Artist - Album (2022) [FLAC 24-96]") split on
// " - "; scene names ("Artist_Name-Album_Name-WEB-2022-GRP") split on "-"
// with "_" and "." as spaces. Tags (codec, bitrate, bit depth, sample
// rate, source, year, catalogue number) are read from the whole name.

var (
	// Discographies and multi-album packs, rejected by default.
	discographyRe = mustRe(`\b(?:discograph(?:y|ie|ies)|discografia|diskografie|complete[-_. ](?:albums|works|studio[-_. ]albums|collection|discography)|(?:albums|anthology|collection|studio[-_. ]albums)[-_. ]*[(\[]?(?:19|20)\d{2}[-_. ]*[-–][-_. ]*(?:19|20)\d{2})\b`)
	yearRangeRe   = mustRe(`(?:19|20)\d{2}\s*[-–]\s*(?:19|20)\d{2}`)

	musicCodecRe = mustRe(`(?:^|[-_. \[(])(?:(?<flac>(?:web)?flac|tr24|lossless)|(?<alac>alac)|(?<ape>ape|monkey'?s[-_. ]audio)|(?<wavpack>wavpack|wv)|(?<wav>wav|pcm)|(?<aac>aac|m4a)|(?<vorbis>ogg|vorbis)|(?<wma>wma)|(?<mp3>mp3))(?=$|[-_. \])])`)
	mp3RateRe    = mustRe(`(?:^|[-_. \[(/])(?:(?<v0>v0|vbr[-_. ]?v0)|(?<v2>v2|vbr[-_. ]?v2)|(?<b320>320(?:[-_. ]?kbps|k)?)|(?<b256>256(?:[-_. ]?kbps|k)?)|(?<b192>192(?:[-_. ]?kbps|k)?)|(?<b160>160(?:[-_. ]?kbps|k)?)|(?<b128>128(?:[-_. ]?kbps|k)?)|(?<b96>96(?:[-_. ]?kbps|k))|(?<vbr>vbr))(?=$|[-_. \])/])`)
	vorbisQRe    = mustRe(`(?:^|[-_. \[(])q(?<q>[5-9]|10)(?=$|[-_. \])])`)
	// "24bit", "24-bit", "24 Bit", "24B", "24-96", "24/96", "24bit-96khz",
	// "16-44", "16/44.1", "Hi-Res".
	bitDepthRe   = mustRe(`(?:^|[-_. \[(])(?<depth>16|24|32)[-_ ]?(?:bits?|b)(?=$|[-_. \])/])`)
	depthRateRe  = mustRe(`(?:^|[-_. \[(])(?<depth>16|24|32)[-_ ]?(?:bits?)?[-_ /]?(?<rate>44[.,]1|44|48|88[.,]2|88|96|176[.,]4|176|192|352[.,]8|384)(?:[-_ ]?khz)?(?=$|[-_. \])])`)
	sampleRateRe = mustRe(`(?:^|[-_. \[(/])(?<rate>44[.,]1|48|88[.,]2|96|176[.,]4|192|352[.,]8|384)[-_ ]?khz(?=$|[-_. \])])`)
	hiResRe      = mustRe(`(?:^|[-_. \[(])hi[-_. ]?res(?=$|[-_. \])])`)
	// Sources (music custom formats): WEB, CD, Vinyl, SACD, cassette, DVD-Audio.
	audioSourceRe = mustRe(`(?:^|[-_. \[(])(?:(?<sacd>sacd)|(?<vinyl>vinyl|lp[-_. ]?rip|vinylrip|web[-_. ]?vinyl)|(?<cassette>cassette|tape)|(?<dvd>dvd[-_. ]?a(?:udio)?)|(?<bluray>blu[-_. ]?ray[-_. ]?audio)|(?<cd>cd(?:da|rip|m|s|r)?|\d+cd)|(?<web>web(?:[-_. ]?(?:dl|rip|flac))?|itunes|bandcamp|qobuz|tidal|deezer|amazon))(?=$|[-_. \])])`)
	bracketYearRe = mustRe(`\s*[\[(](?<year>(?:19|20)\d{2})[\])]`)
	musicYearRe   = mustRe(`(?:^|[-_. \[(])(?<year>(?:19|20)\d{2})(?=$|[-_. \])])`)
	// Scene tags that end the album part of a scene name.
	sceneTagRe = mustRe(`^(?:web|cd|cdda|cdm|cds|cdr|vinyl|vls|lp|ep|sacd|dvd|flac|mp3|aac|alac|ogg|v0|v2|320|256|192|24bit|16bit|24b|hi-?res|bonus|retail|promo|ltd|limited|remastered|reissue|deluxe|proper|repack|internal|int|web-?dl|webrip|tape|single|live|bootleg|(?:\(|\[)?[a-z]{2,6}\d{2,}(?:\)|\])?|\d+cd|(?:19|20)\d{2})$`)
	bracketRe  = mustRe(`\s*[\[({][^\])}]*[\])}]\s*`)
	catalogRe  = mustRe(`^\(?[A-Z]{2,6}[-_ ]?\d{2,}[A-Z]?\)?$`, true)
)

// ParseMusic parses a music release name (an album, or a discography).
// Title holds the album, Artist the artist.
func ParseMusic(title string) (r Release) {
	defer func() {
		if v := recover(); v != nil {
			r = Release{Raw: title, Kind: "unknown", Languages: []string{LangUnknown}}
		}
	}()
	r = Release{Raw: title, Kind: "unknown", Languages: []string{LangUnknown}}
	if len(title) > 1024 {
		title = title[:1024]
	}
	title = NormalizeText(title)
	clean := preClean(title)
	r.Quality = ParseMusicQuality(title)
	r.BitDepth, r.SampleRate = parseHiRes(title)
	if r.BitDepth == 0 {
		r.BitDepth = quality.MusicInfoOf(r.Quality.Quality.ID).BitDepth
	}
	r.AudioSource = parseAudioSource(title)
	r.Flags = parseFlags(title)
	r.Flags.Sample = false // music has no samples
	r.ReleaseGroup = musicGroup(clean)
	if !ValidateBeforeParsing(clean) {
		return r
	}
	r.IsDiscography = discographyRe.is(clean)
	artist, album, year := splitMusic(trackerShape(clean))
	r.Year = year
	if r.Year == 0 {
		if m := musicYearRe.find(clean); m.ok() && !r.IsDiscography {
			r.Year, _ = strconv.Atoi(m.group("year"))
		}
	}
	if r.IsDiscography {
		r.Kind = "discography"
		if artist == "" {
			artist = album
		}
		if i := strings.Index(strings.ToLower(artist), "discogra"); i > 0 {
			artist = strings.TrimSpace(strings.Trim(artist[:i], " -_."))
		}
		r.Artist = tidyMusicName(artist)
		return r
	}
	if artist == "" || album == "" {
		return r
	}
	r.Kind = "album"
	r.Artist = tidyMusicName(artist)
	r.Album = tidyMusicName(album)
	r.Title = r.Album
	return r
}

func tidyMusicName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "-_. ")
	return NormalizeSpaces(s)
}

// splitMusic finds artist, album and year in a cleaned name.
func splitMusic(clean string) (artist, album string, year int) {
	s := strings.TrimSpace(clean)
	if strings.Contains(s, " - ") || strings.Contains(s, " – ") {
		s = strings.ReplaceAll(s, " – ", " - ")
		parts := strings.Split(s, " - ")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		artist = parts[0]
		rest := parts[1:]
		// "Artist - 2022 - Album"
		if len(rest) > 1 && isYear(rest[0]) {
			year, _ = strconv.Atoi(rest[0])
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return "", artist, year
		}
		album = rest[0]
		// "Artist - Album - 2022 - FLAC"
		for _, p := range rest[1:] {
			if y := leadingYear(p); y > 0 && year == 0 {
				year = y
			}
		}
		// "Album (2022) [FLAC 24-96]": the year in brackets, the tags after.
		if m := bracketYearRe.find(album); m.ok() {
			if year == 0 {
				year, _ = strconv.Atoi(m.group("year"))
			}
			album = album[:m.index()]
		}
		album = stripTags(album)
		return artist, album, year
	}
	// Scene: fields separated by "-", words by "_" or ".".
	s = strings.NewReplacer("_", " ", ".", " ").Replace(s)
	fields := strings.Split(s, "-")
	var keep []string
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" {
			keep = append(keep, f)
		}
	}
	if len(keep) < 2 {
		return "", stripTags(s), 0
	}
	artist = keep[0]
	i := 1
	if isYear(keep[1]) && len(keep) > 2 {
		year, _ = strconv.Atoi(keep[1])
		i = 2
	}
	// The album runs until the first scene tag, catalogue number or year.
	var albumParts []string
	for ; i < len(keep); i++ {
		f := keep[i]
		if len(albumParts) > 0 && (sceneTagRe.is(f) || catalogRe.is(f) || isYear(f)) {
			break
		}
		albumParts = append(albumParts, f)
	}
	for ; i < len(keep); i++ {
		if isYear(keep[i]) && year == 0 {
			year, _ = strconv.Atoi(keep[i])
		}
	}
	album = stripTags(strings.Join(albumParts, "-"))
	return artist, album, year
}

func isYear(s string) bool {
	s = strings.Trim(strings.TrimSpace(s), "()[]")
	if len(s) != 4 {
		return false
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= 1900 && n <= 2099
}

func leadingYear(s string) int {
	s = strings.TrimSpace(s)
	if len(s) >= 4 && isYear(s[:4]) {
		n, _ := strconv.Atoi(s[:4])
		return n
	}
	return 0
}

// stripTags removes bracketed tags: "(2022)", "[FLAC]", "{WEB}".
func stripTags(s string) string {
	// Keep a bracket that is part of the title, e.g. "Album (Deluxe
	// Edition)"; drop the ones holding years, formats or sources.
	out := s
	for _, m := range bracketRe.findAll(s) {
		inner := strings.Trim(strings.TrimSpace(m.String()), "[](){}")
		low := strings.ToLower(inner)
		if musicYearRe.is(inner) || musicCodecRe.is(" "+low) || mp3RateRe.is(" "+low) || bitDepthRe.is(" "+low) ||
			depthRateRe.is(" "+low) || audioSourceRe.is(" "+low) || catalogRe.is(inner) || hiResRe.is(" "+low) ||
			strings.Contains(low, "kbps") || yearRangeRe.is(inner) {
			out = strings.Replace(out, m.String(), " ", 1)
		}
	}
	return NormalizeSpaces(out)
}

// musicGroup is the scene group: the last "-" field of a scene name.
func musicGroup(clean string) string {
	if strings.Contains(clean, " - ") {
		// Spaced names sometimes end "… [FLAC]-GRP" or "… -GRP".
		if i := strings.LastIndex(clean, "-"); i > 0 && i < len(clean)-1 && !strings.Contains(clean[i:], " ") {
			g := clean[i+1:]
			if !isYear(g) && !sceneTagRe.is(g) && len(g) <= 20 {
				return g
			}
		}
		return ""
	}
	fields := strings.Split(clean, "-")
	if len(fields) < 3 {
		return ""
	}
	g := strings.TrimSpace(fields[len(fields)-1])
	if g == "" || isYear(g) || sceneTagRe.is(g) || strings.ContainsAny(g, " _.") || len(g) > 20 {
		return ""
	}
	return g
}

// ParseMusicQuality reads a music release or file name's quality.
func ParseMusicQuality(name string) QualityResult {
	t := lowerTags(name)
	res := QualityResult{Revision: parseRevision(name, strings.TrimSpace(strings.ReplaceAll(name, "_", " ")), filmQuality)}
	depth, _ := parseHiRes(name)
	hi := depth >= 24 || hiResRe.is(t)
	c := musicCodecRe.find(t)
	ext := strings.ToLower(name)
	if i := strings.LastIndex(ext, "."); i >= 0 {
		ext = ext[i:]
	}
	set := func(q quality.Quality) QualityResult { res.Quality = q; return res }
	switch {
	case c.has("flac") && hi, !c.ok() && hi:
		return set(quality.FLAC24)
	case c.has("flac"):
		return set(quality.FLAC)
	case c.has("alac") && hi:
		return set(quality.ALAC24)
	case c.has("alac"):
		return set(quality.ALAC)
	case c.has("ape"):
		return set(quality.APE)
	case c.has("wavpack"):
		return set(quality.WavPack)
	case c.has("wav"):
		return set(quality.WAV)
	case c.has("wma"):
		return set(quality.WMA)
	case c.has("vorbis"):
		if m := vorbisQRe.find(t); m.ok() {
			n, _ := strconv.Atoi(m.group("q"))
			return set(map[int]quality.Quality{5: quality.VorbisQ5, 6: quality.VorbisQ6, 7: quality.VorbisQ7, 8: quality.VorbisQ8,
				9: quality.VorbisQ9, 10: quality.VorbisQ10}[n])
		}
		return set(quality.Unknown)
	case c.has("aac"):
		m := mp3RateRe.find(t)
		switch {
		case m.has("b320"):
			return set(quality.AAC_320)
		case m.has("b256"):
			return set(quality.AAC_256)
		case m.has("b192"):
			return set(quality.AAC_192)
		case m.has("vbr"), m.has("v0"):
			return set(quality.AAC_VBR)
		}
		return set(quality.Unknown)
	}
	// MP3, or a name with only a bitrate ("V0", "320") as scene MP3s have.
	m := mp3RateRe.find(t)
	switch {
	case m.has("v0"), m.has("vbr") && c.has("mp3"):
		return set(quality.MP3_VBR_V0)
	case m.has("v2"):
		return set(quality.MP3_VBR_V2)
	case m.has("b320"):
		return set(quality.MP3_320)
	case m.has("b256"):
		return set(quality.MP3_256)
	case m.has("b192"):
		return set(quality.MP3_192)
	case m.has("b160"):
		return set(quality.MP3_160)
	case m.has("b128") && c.has("mp3"):
		return set(quality.MP3_128)
	case m.has("b96") && c.has("mp3"):
		return set(quality.MP3_96)
	}
	// File extensions alone.
	switch ext {
	case ".flac":
		res.FromExtension = true
		if hi {
			return set(quality.FLAC24)
		}
		return set(quality.FLAC)
	case ".ape":
		res.FromExtension = true
		return set(quality.APE)
	case ".wv":
		res.FromExtension = true
		return set(quality.WavPack)
	case ".wav":
		res.FromExtension = true
		return set(quality.WAV)
	case ".wma":
		res.FromExtension = true
		return set(quality.WMA)
	}
	return set(quality.Unknown)
}

// parseHiRes reads bit depth and sample rate (Hz).
func parseHiRes(name string) (depth, rate int) {
	t := lowerTags(name)
	if m := depthRateRe.find(t); m.ok() {
		depth, _ = strconv.Atoi(m.group("depth"))
		rate = khz(m.group("rate"))
	}
	if depth == 0 {
		if m := bitDepthRe.find(t); m.ok() {
			depth, _ = strconv.Atoi(m.group("depth"))
		}
	}
	if rate == 0 {
		if m := sampleRateRe.find(t); m.ok() {
			rate = khz(m.group("rate"))
		}
	}
	return depth, rate
}

func khz(s string) int {
	s = strings.ReplaceAll(s, ",", ".")
	switch s {
	case "44", "44.1":
		return 44100
	case "88", "88.2":
		return 88200
	case "176", "176.4":
		return 176400
	case "352.8":
		return 352800
	}
	n, _ := strconv.Atoi(s)
	return n * 1000
}

// parseAudioSource names where a music release came from.
func parseAudioSource(name string) string {
	t := lowerTags(name)
	m := audioSourceRe.find(t)
	for _, g := range []string{"sacd", "vinyl", "cassette", "dvd", "bluray", "cd", "web"} {
		if m.has(g) {
			return g
		}
	}
	return ""
}

// IsAudioExtension reports music file extensions.
func IsAudioExtension(ext string) bool {
	switch strings.ToLower(ext) {
	case ".flac", ".mp3", ".m4a", ".m4b", ".aac", ".ogg", ".oga", ".opus", ".wav", ".ape", ".wv", ".wma", ".aiff", ".aif", ".alac":
		return true
	}
	return false
}

// lowerTags lower-cases a name for the tag patterns, with braces read as
// brackets ("{Bandcamp}").
func lowerTags(name string) string {
	return " " + strings.NewReplacer("{", "(", "}", ")").Replace(strings.ToLower(name)) + " "
}
