// Command corpusgen writes testdata/parser/generated_{film,tv}.jsonl: release
// names assembled from parts whose meaning is known, so every expectation
// comes from how the name was built, never from the parser. Run it from
// the repository root:
//
//	go run ./internal/parser/corpusgen
//
// It is deterministic (fixed seed). The corpus only grows: new parts are
// appended to the lists below, and cases are never edited to match the
// parser.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

type expected struct {
	Title            *string   `json:"title,omitempty"`
	Year             *int      `json:"year,omitempty"`
	Edition          *string   `json:"edition,omitempty"`
	Season           *int      `json:"season,omitempty"`
	Seasons          *[]int    `json:"seasons,omitempty"`
	Episodes         *[]int    `json:"episodes,omitempty"`
	AbsoluteEpisodes *[]int    `json:"absoluteEpisodes,omitempty"`
	AirDate          *string   `json:"airDate,omitempty"`
	FullSeason       *bool     `json:"fullSeason,omitempty"`
	MultiSeason      *bool     `json:"multiSeason,omitempty"`
	Quality          *string   `json:"quality,omitempty"`
	Version          *int      `json:"version,omitempty"`
	Real             *int      `json:"real,omitempty"`
	Repack           *bool     `json:"repack,omitempty"`
	Languages        *[]string `json:"languages,omitempty"`
	ReleaseGroup     *string   `json:"releaseGroup,omitempty"`
	Hash             *string   `json:"hash,omitempty"`
}

type kase struct {
	Title    string   `json:"title"`
	Kind     string   `json:"kind"`
	Expected expected `json:"expected"`
	Src      string   `json:"src"`
}

func ptr[T any](v T) *T { return &v }

// Invented film titles (no real films), covering numbers, articles,
// punctuation, accents and acronyms.
var filmTitles = []string{
	"Northlight", "Glass Harbour", "Kestrel", "The Quiet Year", "Copper Moon", "Halcyon Road", "Wren", "Fathom",
	"Low Water", "Kite Season", "Little Thunder", "Ferryman", "Saltmarsh", "The Long Static", "Paper Planets",
	"Brightwater", "Signal Fires", "Eleven Bells", "Undertow", "Moth and Lantern", "The Northern Arc", "Tidewater",
	"Lowland Static", "Glass Weather", "Nightswimmer", "Pier Hall", "Dead Reckoning", "Slack Water", "Fog Bell",
	"Harbour Lights", "Spring Tide", "The Breakwater", "Salt in the Wiring", "Lighthouse Keeper", "Gull Island",
	"A Winter Crossing", "An Island Apart", "The Last Signal Box", "Night Train to Ardmore", "Seven Lamps",
	"Three Days of Gale", "Ninety Fathoms", "The 13th Buoy", "2047 Coastline", "Station 9", "Route 66 Revisited",
	"Mr Pemberton's Weather", "Dr Holloway", "St Agnes Light", "Mrs Fairweather", "O'Rourke's Landing",
	"Anchors & Ashes", "Iron & Brine", "Rook and Raven", "Cliffs of Mourne", "The Shepherd's Hut",
	"Amélie of the Docks", "Søren's Fjord", "Café Marée", "Niño del Mar", "Über the Strait", "Åland Summer",
	"Ghost Pier", "Silent Running Tide", "Weatherglass", "Isobar", "Barometer Falling", "Cumulus", "Nimbostratus",
	"High Pressure", "Low Pressure System", "The Doldrums", "Trade Winds", "Horse Latitudes", "Roaring Forties",
	"Furious Fifties", "Shrieking Sixties", "The Dogger Bank", "German Bight", "Fisher", "Viking North",
	"Forties Rising", "Cromarty", "Forth", "Tyne", "Humber", "Thames Barrier", "Dover Strait", "Wight",
	"Portland Bill", "Plymouth Sound", "Lundy", "Fastnet Rock", "Irish Sea", "Shannon", "Rockall", "Malin Head",
	"Hebrides", "Bailey", "Fair Isle", "Faeroes", "Southeast Iceland", "The Shipping Forecast", "Coastguard",
	"Lifeboat", "Breeches Buoy", "Flares at Dawn", "Mayday Mayday", "Pan Pan", "Securite", "Channel Sixteen",
	"Radio Silence", "Morse Code Lovers", "The Telegraphist", "Lamp Room", "Fresnel", "The Optic", "Clockwork Beam",
	"Paraffin", "Acetylene", "Foghorn Requiem", "Diaphone", "Bell Rock", "Skerryvore", "Muckle Flugga",
	"Bishop Rock", "Eddystone", "Wolf Rock", "Longships", "Smalls", "Tuskar", "Hook Head", "Baily", "Kish Bank",
	"Black Ball", "Cormorant", "Puffin Burrow", "Gannet Colony", "Kittiwake", "Fulmar", "Shearwater", "Storm Petrel",
	"Sanderling", "Turnstone", "Oystercatcher", "Curlew", "Whimbrel", "Godwit", "Redshank", "Greenshank",
	"Dunlin", "Knot", "Plover", "Lapwing", "Avocet", "Spoonbill", "Little Egret", "Grey Heron", "Bittern",
}

type qual struct {
	tokens  string // dot-separated
	quality string
}

// Quality token sets and the quality each one means.
var filmQualities = []qual{
	{"2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1", "Remux-2160p"},
	{"2160p.BluRay.REMUX.HEVC.DTS-HD.MA.5.1", "Remux-2160p"},
	{"2160p.UHD.BluRay.x265.10bit.HDR.DTS-HD.MA.5.1", "Bluray-2160p"},
	{"2160p.BluRay.x265.HDR", "Bluray-2160p"},
	{"2160p.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265", "WEBDL-2160p"},
	{"2160p.AMZN.WEB-DL.DDP5.1.H.265", "WEBDL-2160p"},
	{"2160p.NF.WEB-DL.DDP5.1.HDR.HEVC", "WEBDL-2160p"},
	{"2160p.WEBRip.x265.10bit", "WEBRip-2160p"},
	{"1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1", "Remux-1080p"},
	{"1080p.BluRay.x264.DTS", "Bluray-1080p"},
	{"1080p.BluRay.x265.10bit.AAC5.1", "Bluray-1080p"},
	{"1080p.BluRay.H264.AAC", "Bluray-1080p"},
	{"1080p.WEB-DL.DD5.1.H.264", "WEBDL-1080p"},
	{"1080p.AMZN.WEB-DL.DDP5.1.H.264", "WEBDL-1080p"},
	{"1080p.WEBRip.x264.AAC5.1", "WEBRip-1080p"},
	{"1080p.WEB.H264", "WEBDL-1080p"},
	{"1080p.HDTV.x264", "HDTV-1080p"},
	{"720p.BluRay.x264", "Bluray-720p"},
	{"720p.WEB-DL.DD5.1.H.264", "WEBDL-720p"},
	{"720p.WEBRip.x264.AAC", "WEBRip-720p"},
	{"720p.HDTV.x264", "HDTV-720p"},
	{"576p.BluRay.x264", "Bluray-576p"},
	{"480p.BluRay.x264", "Bluray-480p"},
	{"BDRip.x264", "Bluray-480p"},
	{"1080p.BDRip.x264", "Bluray-1080p"},
	{"720p.BRRip.x264", "Bluray-720p"},
	{"DVDRip.XviD", "DVD"},
	{"DVD9", "DVD"},
	{"HDTV.x264", "SDTV"},
	{"PDTV.XviD", "SDTV"},
	{"WEB-DL.x264", "WEBDL-480p"},
	{"WEBRip.x264", "WEBRip-480p"},
	{"HDCAM.x264", "CAM"},
	{"CAMRip", "CAM"},
	{"HDTS.x264", "TELESYNC"},
	{"TELESYNC.XviD", "TELESYNC"},
	{"TC.XviD", "TELECINE"},
	{"DVDSCR.XviD", "DVDSCR"},
	{"R5.LINE.XviD", "REGIONAL"},
	{"WORKPRINT.XviD", "WORKPRINT"},
	{"1080p.BluRay.AVC.DTS-HD.MA.5.1", "BR-DISK"},
	{"COMPLETE.UHD.BLURAY", "Bluray-2160p"},
}

var groups = []string{
	"FLUX", "NTb", "SPARKS", "FGT", "FraMeSToR", "SWTYBLZ", "AMIABLE", "GECKOS", "DRONES", "ROVERS", "KILLERS",
	"YTS", "VETO", "NOGRP", "TOMMY", "SMURF", "EVO", "playWEB", "CMRG", "TEPES", "NAISU", "HiFi", "DON", "EbP",
	"BLUTONiUM", "W4NK3R", "TAoE", "QxR", "SiGMA", "KOGi", "PSA", "GalaxyRG", "MZABI", "PTer", "ZQ",
}

var languages = []struct{ token, lang string }{
	{"GERMAN", "german"}, {"FRENCH", "french"}, {"TRUEFRENCH", "french"}, {"ITALIAN", "italian"},
	{"SPANISH", "spanish"}, {"DUTCH", "dutch"}, {"SWEDISH", "swedish"}, {"DANISH", "danish"},
	{"NORWEGIAN", "norwegian"}, {"FINNISH", "finnish"}, {"RUSSIAN", "russian"}, {"POLISH", "polish"},
	{"JAPANESE", "japanese"}, {"KOREAN", "korean"}, {"HINDI", "hindi"}, {"PORTUGUESE", "portuguese"},
	{"HUNGARIAN", "hungarian"}, {"CZECH", "czech"}, {"TURKISH", "turkish"}, {"THAI", "thai"},
}

var editions = []struct{ token, edition string }{
	{"Directors.Cut", "Directors Cut"}, {"Extended", "Extended"}, {"IMAX", "IMAX"}, {"Remastered", "Remastered"},
	{"Theatrical", "Theatrical"}, {"Uncut", "Uncut"}, {"Unrated", "Unrated"}, {"Extended.Edition", "Extended Edition"},
	{"Special.Edition", "Special Edition"}, {"Collectors.Edition", "Collectors Edition"},
}

// sep renders a title for a separator style.
func render(title, sep string) string {
	switch sep {
	case " ":
		return title
	case "_":
		return strings.ReplaceAll(title, " ", "_")
	}
	return strings.ReplaceAll(title, " ", ".")
}

func films(r *rand.Rand) []kase {
	var out []kase
	add := func(name string, e expected) {
		out = append(out, kase{Title: name, Kind: "film", Expected: e, Src: "stayarr-generated"})
	}
	n := 0
	for _, t := range filmTitles {
		// Every title, with three qualities and rotating separators and groups.
		for k := 0; k < 3; k++ {
			q := filmQualities[(n*7+k*11)%len(filmQualities)]
			g := groups[(n+k*5)%len(groups)]
			year := 1960 + (n*13+k*7)%66
			sep := []string{".", ".", " ", "_"}[(n+k)%4]
			parts := []string{render(t, sep), fmt.Sprint(year), strings.ReplaceAll(q.tokens, ".", sep)}
			name := strings.Join(parts, sep) + "-" + g
			e := expected{Title: ptr(t), Year: ptr(year), Quality: ptr(q.quality), ReleaseGroup: ptr(g)}
			if sep == "_" {
				// Underscored names keep the group but may lose punctuation in the title.
				e.Title = ptr(t)
			}
			add(name, e)
			n++
		}
	}
	// Revisions.
	for i, t := range filmTitles[:60] {
		q := filmQualities[i%20]
		year := 1990 + i%36
		g := groups[i%len(groups)]
		switch i % 3 {
		case 0:
			add(fmt.Sprintf("%s.%d.PROPER.%s-%s", render(t, "."), year, q.tokens, g),
				expected{Title: ptr(t), Year: ptr(year), Quality: ptr(q.quality), Version: ptr(2), Repack: ptr(false)})
		case 1:
			add(fmt.Sprintf("%s.%d.REPACK.%s-%s", render(t, "."), year, q.tokens, g),
				expected{Title: ptr(t), Year: ptr(year), Quality: ptr(q.quality), Version: ptr(2), Repack: ptr(true)})
		default:
			add(fmt.Sprintf("%s.%d.REAL.PROPER.%s-%s", render(t, "."), year, q.tokens, g),
				expected{Title: ptr(t), Year: ptr(year), Quality: ptr(q.quality), Version: ptr(2), Real: ptr(1)})
		}
	}
	// Languages.
	for i, t := range filmTitles[20:120] {
		l := languages[i%len(languages)]
		q := filmQualities[(i*3)%20]
		year := 1980 + i%46
		add(fmt.Sprintf("%s.%d.%s.%s-%s", render(t, "."), year, l.token, q.tokens, groups[i%len(groups)]),
			expected{Title: ptr(t), Year: ptr(year), Languages: ptr([]string{l.lang})})
	}
	// Plain names say nothing about language.
	for i, t := range filmTitles[:40] {
		year := 2000 + i%26
		add(fmt.Sprintf("%s.%d.1080p.BluRay.x264-%s", render(t, "."), year, groups[i%len(groups)]),
			expected{Title: ptr(t), Year: ptr(year), Languages: ptr([]string{"unknown"})})
	}
	// Editions after the year.
	for i, t := range filmTitles[40:120] {
		ed := editions[i%len(editions)]
		year := 1970 + i%56
		q := filmQualities[i%16]
		add(fmt.Sprintf("%s.%d.%s.%s-%s", render(t, "."), year, ed.token, q.tokens, groups[i%len(groups)]),
			expected{Title: ptr(t), Year: ptr(year), Edition: ptr(ed.edition), Quality: ptr(q.quality)})
	}
	// Bracketed and parenthesised styles.
	for i, t := range filmTitles[:80] {
		year := 1995 + i%31
		res := []string{"1080p", "720p", "2160p"}[i%3]
		qn := map[string]string{"1080p": "Bluray-1080p", "720p": "Bluray-720p", "2160p": "Bluray-2160p"}[res]
		add(fmt.Sprintf("%s (%d) [%s] [BluRay] [5.1] [YTS.MX]", t, year, res),
			expected{Title: ptr(t), Year: ptr(year), Quality: ptr(qn)})
		add(fmt.Sprintf("%s (%d) %s BluRay x264", t, year, res),
			expected{Title: ptr(t), Year: ptr(year), Quality: ptr(qn)})
	}
	// File names with extensions (what the importer re-parses).
	for i, t := range filmTitles[60:159] {
		year := 1975 + i%51
		q := filmQualities[(i*5)%22]
		g := groups[(i+3)%len(groups)]
		ext := []string{"mkv", "mp4", "avi", "m2ts"}[i%4]
		add(fmt.Sprintf("%s.%d.%s-%s.%s", render(t, "."), year, q.tokens, g, ext),
			expected{Title: ptr(t), Year: ptr(year), Quality: ptr(q.quality), ReleaseGroup: ptr(g)})
	}
	// MULTi releases carry English as well as the named language.
	for i, t := range filmTitles[:50] {
		l := languages[(i*3)%len(languages)]
		year := 1999 + i%27
		add(fmt.Sprintf("%s.%d.MULTi.%s.1080p.BluRay.x264-%s", render(t, "."), year, l.token, groups[(i+7)%len(groups)]),
			expected{Title: ptr(t), Year: ptr(year), Languages: ptr(sorted([]string{"english", l.lang}))})
	}
	// Website prefixes and torrent-site suffixes are not part of the title.
	for i, t := range filmTitles[100:150] {
		year := 2001 + i%25
		g := groups[(i+11)%len(groups)]
		add(fmt.Sprintf("www.Example.org - %s.%d.1080p.WEB-DL.DD5.1.H.264-%s", render(t, "."), year, g),
			expected{Title: ptr(t), Year: ptr(year), Quality: ptr("WEBDL-1080p"), ReleaseGroup: ptr(g)})
		add(fmt.Sprintf("%s.%d.720p.BluRay.x264-%s[rarbg]", render(t, "."), year, g),
			expected{Title: ptr(t), Year: ptr(year), Quality: ptr("Bluray-720p"), ReleaseGroup: ptr(g)})
	}
	// Titles that contain a number or a year of their own.
	numbered := []struct {
		title string
		year  int
	}{
		{"2047 Coastline", 2019}, {"Station 9", 2011}, {"Route 66 Revisited", 1998}, {"Ninety Fathoms", 2004},
		{"The 13th Buoy", 2016}, {"Seven Lamps", 1987}, {"Blackout 1977", 2021}, {"Summer of 1984", 2014},
		{"Pier 39", 2007}, {"Gate 12", 2023}, {"1917 Lighthouse", 2018}, {"Apollo 18 Tides", 2011},
	}
	for i, n := range numbered {
		for k, q := range filmQualities[:8] {
			g := groups[(i+k)%len(groups)]
			add(fmt.Sprintf("%s.%d.%s-%s", render(n.title, "."), n.year, q.tokens, g),
				expected{Title: ptr(n.title), Year: ptr(n.year), Quality: ptr(q.quality), ReleaseGroup: ptr(g)})
		}
	}
	// Lower-case names.
	for i, t := range filmTitles[:60] {
		year := 1985 + i%40
		q := filmQualities[(i*2)%20]
		add(strings.ToLower(fmt.Sprintf("%s.%d.%s-%s", render(t, "."), year, q.tokens, groups[i%len(groups)])),
			expected{Title: ptr(t), Year: ptr(year), Quality: ptr(q.quality)})
	}
	// Parenthesised years in dotted names, explicit pixel sizes, anime films.
	for i, t := range filmTitles[:100] {
		year := 1972 + i%54
		g := groups[(i+2)%len(groups)]
		add(fmt.Sprintf("%s.(%d).1080p.BluRay.x264-%s", render(t, "."), year, g),
			expected{Title: ptr(t), Year: ptr(year), Quality: ptr("Bluray-1080p"), ReleaseGroup: ptr(g)})
		px := []struct{ tok, q string }{{"1920x1080.BluRay", "Bluray-1080p"}, {"1280x720.HDTV", "HDTV-720p"}, {"3840x2160.WEB-DL", "WEBDL-2160p"}}[i%3]
		add(fmt.Sprintf("%s.%d.%s.x264-%s", render(t, "."), year, px.tok, g),
			expected{Title: ptr(t), Year: ptr(year), Quality: ptr(px.q)})
		if i%2 == 0 {
			add(fmt.Sprintf("[Judas] %s (%d) [BD 1080p HEVC x265 10bit][Dual-Audio]", t, year),
				expected{Title: ptr(t), Year: ptr(year)})
		}
	}
	// Source before resolution, as many groups write it.
	reversed := []qual{
		{"BluRay.1080p.DTS.x264", "Bluray-1080p"}, {"BluRay.720p.x264", "Bluray-720p"}, {"WEB-DL.1080p.DD5.1.H264", "WEBDL-1080p"},
		{"WEBRip.720p.x264", "WEBRip-720p"}, {"UHD.BluRay.2160p.x265", "Bluray-2160p"}, {"HDTV.1080p.x264", "HDTV-1080p"},
		{"BluRay.REMUX.1080p.AVC", "Remux-1080p"}, {"WEB-DL.2160p.HDR.HEVC", "WEBDL-2160p"},
		// Blu-ray with a bare disc codec and no encoder is a disc image (Radarr's BRDISK rule).
		{"UHD.BluRay.2160p.HEVC.TrueHD", "BR-DISK"},
	}
	for i, t := range filmTitles {
		q := reversed[i%len(reversed)]
		year := 1966 + (i*3)%60
		g := groups[(i+9)%len(groups)]
		add(fmt.Sprintf("%s.%d.%s-%s", render(t, "."), year, q.tokens, g),
			expected{Title: ptr(t), Year: ptr(year), Quality: ptr(q.quality), ReleaseGroup: ptr(g)})
	}
	_ = r
	return out
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

var seriesTitles = []string{
	"Undertow", "Paper Planets", "Eleven Bells", "Saltwater Kings", "Signal Fires", "Low Orbit", "Norwood Lights",
	"The Harbourmasters", "Keepers of the Light", "Tidal Office", "Station Road", "Gale Warning", "Coastwatch",
	"The Ferry Men", "Pilot Boats", "Night Shift Signals", "Branch Line", "Dock Street", "The Wharf", "Quayside",
	"Sea Fret", "Haar", "Spindrift", "Salt Spray", "Rip Current", "Longshore Drift", "Shingle Beach", "Groyne",
	"Sea Wall", "Promenade", "Pier Pressure", "Seaside Spectacle", "Out of Season", "Last Orders at the Anchor",
	"Bilge Pump", "Stowaway", "Deckhands", "Trawler Life", "Crab Pots", "Lobster Crew",
}

var tvQualities = []qual{
	{"1080p.WEB-DL.DDP5.1.H.264", "WEBDL-1080p"},
	{"1080p.WEB.h264", "WEBDL-1080p"},
	{"720p.HDTV.x264", "HDTV-720p"},
	{"1080p.HDTV.x264", "HDTV-1080p"},
	{"2160p.WEB-DL.DDP5.1.HDR.H.265", "WEBDL-2160p"},
	{"1080p.BluRay.x264", "Bluray-1080p"},
	{"720p.WEBRip.x264", "WEBRip-720p"},
	{"HDTV.x264", "SDTV"},
	{"480p.WEB-DL.x264", "WEBDL-480p"},
	{"1080p.AMZN.WEBRip.DDP5.1.x264", "WEBRip-1080p"},
}

func tv(r *rand.Rand) []kase {
	var out []kase
	add := func(name string, e expected) {
		out = append(out, kase{Title: name, Kind: "tv", Expected: e, Src: "stayarr-generated"})
	}
	n := 0
	for _, t := range seriesTitles {
		for k := 0; k < 8; k++ {
			s := 1 + (n+k)%9
			ep := 1 + (n*3+k*5)%24
			q := tvQualities[(n+k)%len(tvQualities)]
			g := groups[(n*2+k)%len(groups)]
			var name string
			switch k % 4 {
			case 0:
				name = fmt.Sprintf("%s.S%02dE%02d.%s-%s", render(t, "."), s, ep, q.tokens, g)
			case 1:
				name = fmt.Sprintf("%s S%02dE%02d %s-%s", t, s, ep, strings.ReplaceAll(q.tokens, ".", " "), g)
			case 2:
				name = fmt.Sprintf("%s - %dx%02d - Episode Title", t, s, ep)
			default:
				name = fmt.Sprintf("%s.S%02dE%02d.Episode.Name.%s-%s", render(t, "."), s, ep, q.tokens, g)
			}
			e := expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{ep})}
			if k%4 != 2 {
				e.Quality = ptr(q.quality)
				e.ReleaseGroup = ptr(g)
			}
			add(name, e)
			n++
		}
		// Multi-episode.
		s := 1 + n%7
		e1 := 1 + n%20
		add(fmt.Sprintf("%s.S%02dE%02dE%02d.1080p.WEB.h264-%s", render(t, "."), s, e1, e1+1, groups[n%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1, e1 + 1})})
		add(fmt.Sprintf("%s.S%02dE%02d-E%02d.720p.HDTV.x264-%s", render(t, "."), s, e1, e1+2, groups[(n+3)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1, e1 + 1, e1 + 2})})
		// Season packs.
		add(fmt.Sprintf("%s.S%02d.1080p.BluRay.x264-%s", render(t, "."), s, groups[(n+5)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), FullSeason: ptr(true), Quality: ptr("Bluray-1080p")})
		add(fmt.Sprintf("%s Season %d 1080p WEB-DL", t, s),
			expected{Title: ptr(t), Season: ptr(s), FullSeason: ptr(true)})
		// Multi-season packs.
		add(fmt.Sprintf("%s.S01-S%02d.1080p.WEB-DL.DDP5.1.H.264-%s", render(t, "."), s+1, groups[(n+7)%len(groups)]),
			expected{Title: ptr(t), MultiSeason: ptr(true), Seasons: ptr(seq(1, s+1))})
		// Daily episodes (dates before the fixture "today").
		y, m, d := 2015+n%11, 1+n%12, 1+n%28
		add(fmt.Sprintf("%s.%d.%02d.%02d.720p.HDTV.x264-%s", render(t, "."), y, m, d, groups[(n+9)%len(groups)]),
			expected{Title: ptr(t), AirDate: ptr(fmt.Sprintf("%d-%02d-%02d", y, m, d))})
		// Anime-style absolute numbering with a sub group and CRC.
		abs := 1 + n%150
		hash := fmt.Sprintf("%08X", r.Uint32())
		add(fmt.Sprintf("[SubsPlease] %s - %02d (1080p) [%s].mkv", t, abs, hash),
			expected{Title: ptr(t), AbsoluteEpisodes: ptr([]int{abs}), ReleaseGroup: ptr("SubsPlease"), Hash: ptr(hash)})
		add(fmt.Sprintf("[Erai-raws] %s - %03d [1080p][%s].mkv", t, abs+100, hash),
			expected{Title: ptr(t), AbsoluteEpisodes: ptr([]int{abs + 100}), ReleaseGroup: ptr("Erai-raws")})
		// Versioned anime release.
		add(fmt.Sprintf("[SubsPlease] %s - %02dv2 (720p) [%s].mkv", t, abs, hash),
			expected{Title: ptr(t), AbsoluteEpisodes: ptr([]int{abs}), Version: ptr(2)})
		// Lower case, file extension, three-episode file and NxNN forms.
		add(strings.ToLower(fmt.Sprintf("%s.s%02de%02d.720p.hdtv.x264-%s.mkv", render(t, "."), s, e1, groups[(n+4)%len(groups)])),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1}), Quality: ptr("HDTV-720p")})
		add(fmt.Sprintf("%s.S%02dE%02dE%02dE%02d.1080p.WEB-DL.DDP5.1.H.264-%s", render(t, "."), s, e1, e1+1, e1+2, groups[(n+6)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1, e1 + 1, e1 + 2}), Quality: ptr("WEBDL-1080p")})
		add(fmt.Sprintf("%s - %dx%02dx%02d - Double Bill", t, s, e1, e1+1),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1, e1 + 1})})
		add(fmt.Sprintf("%s Season %d Episode %d", t, s, e1),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1})})
		add(fmt.Sprintf("%s.S%02dE%02d.PROPER.720p.HDTV.x264-%s", render(t, "."), s, e1, groups[(n+8)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1}), Version: ptr(2)})
		add(fmt.Sprintf("%s.S%02dE%02d.REPACK.1080p.WEB.h264-%s", render(t, "."), s, e1, groups[(n+10)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1}), Repack: ptr(true)})
		add(fmt.Sprintf("%s.S%02dE%02d.GERMAN.1080p.WEB.h264-%s", render(t, "."), s, e1, groups[(n+12)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1}), Languages: ptr([]string{"german"})})
		add(fmt.Sprintf("%s.S%02dE%02d.720p.WEB-DL.DD5.1.H.264-%s", render(t, "."), s, e1+100%99, groups[(n+13)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1 + 100%99})})
		// Specials, three-digit episodes, ISO-dated dailies, complete seasons.
		add(fmt.Sprintf("%s.S00E%02d.Christmas.Special.720p.HDTV.x264-%s", render(t, "."), 1+n%9, groups[(n+15)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(0), Episodes: ptr([]int{1 + n%9})})
		add(fmt.Sprintf("%s.S%02dE%03d.1080p.WEB-DL.H.264-%s", render(t, "."), s, 100+e1, groups[(n+16)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{100 + e1})})
		add(fmt.Sprintf("%s %d-%02d-%02d 720p WEB h264-%s", t, y, m, d, groups[(n+17)%len(groups)]),
			expected{Title: ptr(t), AirDate: ptr(fmt.Sprintf("%d-%02d-%02d", y, m, d))})
		add(fmt.Sprintf("%s.S%02d.COMPLETE.1080p.WEB-DL.DDP5.1.H.264-%s", render(t, "."), s, groups[(n+18)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), FullSeason: ptr(true), Quality: ptr("WEBDL-1080p")})
		add(fmt.Sprintf("%s - S%02dE%02d - Harbour Lights [WEBDL-1080p][EAC3 5.1][h264]-%s", t, s, e1, groups[(n+19)%len(groups)]),
			expected{Title: ptr(t), Season: ptr(s), Episodes: ptr([]int{e1})})
		y2 := 2010 + n%15
		add(fmt.Sprintf("%s.%d.S%02dE%02d.1080p.WEB.h264-%s", render(t, "."), y2, s, e1, groups[(n+14)%len(groups)]),
			expected{Title: ptr(fmt.Sprintf("%s %d", t, y2)), Season: ptr(s), Episodes: ptr([]int{e1})})
		n++
	}
	return out
}

func seq(a, b int) []int {
	var out []int
	for i := a; i <= b; i++ {
		out = append(out, i)
	}
	return out
}

func write(path string, cases []kase) error {
	f, err := os.Create(path) //nolint:gosec // repository path
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	_, _ = fmt.Fprintln(w, "// Generated by internal/parser/corpusgen: expectations come from how each name was built.")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, c := range cases {
		if err := enc.Encode(c); err != nil {
			return err
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return f.Close()
}

func main() {
	r := rand.New(rand.NewPCG(20, 2026)) //nolint:gosec // deterministic test data, not security
	f := films(r)
	t := tv(r)
	dir := filepath.Join("testdata", "parser")
	if err := write(filepath.Join(dir, "generated_film.jsonl"), f); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := write(filepath.Join(dir, "generated_tv.jsonl"), t); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %d film and %d tv cases\n", len(f), len(t))
}
