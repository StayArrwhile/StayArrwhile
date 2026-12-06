package parser

import (
	"path"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// QualityResult is the parsed quality of a title.
type QualityResult struct {
	Quality  quality.Quality  `json:"quality"`
	Revision quality.Revision `json:"revision"`
	// FromExtension is true when only the file extension gave a hint.
	FromExtension bool `json:"fromExtension,omitempty"`
	// SourceGuessed is true when the name gave a resolution but no source,
	// so the source was guessed: from the file extension (WEB-DL for a
	// film's .mkv) or the default (HDTV for an episode), as for a scene file
	// name like "sparks-northlight-1080p.mkv". An import keeps the grabbed
	// release's quality then (Radarr's SourceDetectionSource = Extension):
	// taking the guess turned a Bluray-1080p grab into WEBDL-1080p, below
	// the cutoff, and it was grabbed again (audit R1-4).
	SourceGuessed bool `json:"sourceGuessed,omitempty"`
}

// Named says whether the parse names the quality outright: a source, not
// one guessed from a resolution alone, nor read from the extension.
func (q QualityResult) Named() bool {
	return q.Quality.ID != quality.Unknown.ID && !q.FromExtension && !q.SourceGuessed
}

// FileQuality is what a file is recorded as (audit R1-4, v0.4.4 Q-2):
// own, its name's parse, unless that only guesses, and then the first of
// known (the grabbed release's quality, the folder's name) that does
// better. A guessed source gives way to a named one of the same
// resolution: "Northlight.2024.1080p.mkv" from a Bluray-1080p grab is
// Bluray-1080p, not the HDTV-1080p its name guesses, which sat below the
// cutoff and was grabbed again. A name that says nothing, or only its
// extension, takes the first that says anything.
func FileQuality(own QualityResult, known ...QualityResult) QualityResult {
	if own.Named() {
		return own
	}
	vague := own.Quality.ID == quality.Unknown.ID || own.FromExtension
	for _, k := range known {
		if k.Quality.ID == quality.Unknown.ID {
			continue
		}
		if vague || (k.Named() && (own.Quality.Resolution == 0 || k.Quality.Resolution == own.Quality.Resolution)) {
			return k
		}
	}
	return own
}

// Ported from Radarr's and Sonarr's QualityParser.cs (GPL-3.0). The two
// share their shape but differ in detail, so films use Radarr's rules and
// episodes Sonarr's.
type qualityRules struct {
	film                                      bool
	source, version, resolution, codec, remux re
	ext                                       map[string]quality.Quality
}

// Both apps' WEB-DL words, and StayArrwhile's own WBDL, a misspelt WEB-DL
// that read as HDTV from the resolution alone.
var (
	filmQuality = qualityRules{
		film: true,
		source: mustRe(`\b(?:` +
			`(?<bluray>M?Blu[-_. ]?Ray|HD[-_. ]?DVD|BD(?!$)|UHD2?BD|BDISO|BDMux|BD25|BD50|BR[-_. ]?DISK)|` +
			`(?<webdl>WEB[-_. ]?DL(?:mux)?|WBDL|AmazonHD|AmazonSD|iTunesHD|MaxdomeHD|NetflixU?HD|WebHD|HBOMaxHD|DisneyHD|[. ]WEB[. ](?:[xh][ .]?26[45]|AVC|HEVC|DDP?5[. ]1)|[. ](?-i:WEB)$|(?:\d{3,4}0p)[-. ](?:Hybrid[-_. ]?)?WEB[-. ]|[-. ]WEB[-. ]\d{3,4}0p|\b\s\/\sWEB\s\/\s\b|(?:AMZN|NF|DP)[. -]WEB[. -](?!Rip))|` +
			`(?<webrip>WebRip|Web-Rip|WEBMux)|` +
			`(?<hdtv>HDTV)|` +
			`(?<bdrip>BDRip|BDLight|HD[-_. ]?DVDRip|UHDBDRip)|` +
			`(?<brrip>BRRip)|` +
			`(?<dvdr>\d?x?M?DVD-?[R59])|` +
			`(?<dvd>DVD(?!-R)|DVDRip|xvidvd)|` +
			`(?<dsr>WS[-_. ]DSR|DSR)|` +
			`(?<regional>R[0-9]{1}|REGIONAL)|` +
			`(?<scr>SCR|SCREENER|DVDSCR|DVDSCREENER)|` +
			`(?<ts>TS[-_. ]|TELESYNCH?|HD-TS|HDTS|PDVD|TSRip|HDTSRip)|` +
			`(?<tc>TC|TELECINE|HD-TC|HDTC)|` +
			`(?<cam>CAMRIP|(?:NEW)?CAM|HD-?CAM(?:Rip)?|HQCAM)|` +
			`(?<wp>WORKPRINT|WP)|` +
			`(?<pdtv>PDTV)|` +
			`(?<sdtv>SDTV)|` +
			`(?<tvrip>TVRip)` +
			`)(?:\b|$|[ .])`),
		version:    mustRe(`\d[-._ ]?v(?<version>\d)[-._ ]|\[v(?<version>\d)\]|repack(?<version>\d)|rerip(?<version>\d)`),
		resolution: mustRe(`\b(?:(?<R360p>360p)|(?<R480p>480p|480i|640x480|848x480)|(?<R540p>540p)|(?<R576p>576p)|(?<R720p>720p|1280x720|960p)|(?<R1080p>1080p|1920x1080|1440p|FHD|1080i|4kto1080p)|(?<R2160p>2160p|3840x2160|4k[-_. ](?:UHD|HEVC|BD|H\.?265)|(?:UHD|HEVC|BD|H\.?265)[-_. ]4k))(?:(?<=\d[pi])(?:50|60))?\b`), // StayArrwhile's own: "1080p60"
		codec:      mustRe(`\b(?:(?<x264>x264)|(?<h264>h264)|(?<xvidhd>XvidHD)|(?<xvid>X-?vid)|(?<divx>divx))\b`),
		remux:      mustRe(`(?:[_. \[]|\d{4}p-|\bHybrid-)(?<remux>(?:(BD|UHD)[-_. ]?)?Remux)\b|(?<remux>(?:(BD|UHD)[-_. ]?)?Remux[_. ]\d{4}p)`),
		ext:        extensionQualities(".mkv", quality.WEBDL720p, ".mk3d", quality.WEBDL720p, ".ts", quality.SDTV, ".wtv", quality.SDTV),
	}

	episodeQuality = qualityRules{
		source: mustRe(`\b(?:` +
			`(?<bluray>BluRay|Blu-Ray|HD-?DVD|BDMux|BD(?!$))|` +
			`(?<webdl>WEB[-_. ]DL(?:mux)?|WEBDL|WBDL|AmazonHD|AmazonSD|iTunesHD|MaxdomeHD|NetflixU?HD|WebHD|HBOMaxHD|DisneyHD|[. ]WEB[. ](?:[xh][ .]?26[456]|AVC|HEVC|EAC3|DDP?[ .]?5[. ]1)|[. ](?-i:WEB)$|(?:720|1080|2160)p[-. ]WEB[-. ]|[-. ]WEB[-. ](?:720|1080|2160)p|\b\s\/\sWEB\s\/\s\b|(?:AMZN|ATVP|DP|NF)[. -]WEB[. -](?!Rip))|` +
			`(?<webrip>WebRip|Web-Rip|WEBMux)|` +
			`(?<hdtv>HDTV)|` +
			`(?<bdrip>BDRip|BDLight)|` +
			`(?<brrip>BRRip)|` +
			`(?<dvd>DVD|DVDRip|NTSC|PAL|xvidvd)|` +
			`(?<dsr>WS[-_. ]DSR|DSR)|` +
			`(?<pdtv>PDTV)|` +
			`(?<sdtv>SDTV)|` +
			`(?<tvrip>TVRip)` +
			`)(?:\b|$|[ .])`),
		version:    mustRe(`\d[-._ ]?v(?<version>\d)[-._ ]|\[v(?<version>\d)\]|repack(?<version>\d)|rerip(?<version>\d)|(?:480|576|720|1080|2160)p[._ ]v(?<version>\d)`),
		resolution: mustRe(`\b(?:(?<R360p>360p)|(?<R480p>480p|480i|640x480|848x480)|(?<R540p>540p)|(?<R576p>576p)|(?<R720p>720p|1280x720|960p)|(?<R1080p>1080p|1920x1080|1440p|FHD|1080i|4kto1080p)|(?<R2160p>2160p|3840x2160|4k[-_. ](?:UHD|HEVC|BD|H26[56])|(?:UHD|HEVC|BD|H26[56])[-_. ]4k))(?:(?<=\d[pi])(?:50|60))?\b`), // StayArrwhile's own: "1080p50"
		codec:      mustRe(`\b(?:(?<x264>x264)|(?<h264>h264)|(?<xvidhd>XvidHD)|(?<xvid>Xvid)|(?<divx>divx))\b`),
		remux:      mustRe(`(?:[_. ]|\d{4}p-|\bHybrid-)(?<remux>(?:(BD|UHD)[-_. ]?)?Remux)\b|(?<remux>(?:(BD|UHD)[-_. ]?)?Remux[_. ]\d{4}p)`),
		ext:        extensionQualities(".mkv", quality.HDTV720p, ".ts", quality.HDTV720p, ".wtv", quality.HDTV720p),
	}

	rawHDRe        = mustRe(`\b(?<rawhd>RawHD|Raw[-_. ]HD)\b`)
	mpeg2Re        = mustRe(`\b(?<mpeg2>MPEG[-_. ]?2)\b`, true)
	germanRemuxRe  = mustRe(`((?<=\d{4}).*German.*([DM]L)?)(?=.*\b(AVC|HEVC|VC[_. -]?1|MVC|MPEG[_. -]?2))(?=.*Blu-?ray)`)
	brDiskRe       = mustRe(`^(?!.*\b((?<!HD[._ -]|HD)DVD|BDRip|720p|MKV|XviD|WMV|d3g|(BD)?REMUX|^(?=.*1080p)(?=.*HEVC)|[xh][-_. ]?26[45]|German.*[DM]L|((?<=\d{4}).*German.*([DM]L)?)(?=.*\b(AVC|HEVC|VC[-_. ]?1|MVC|MPEG[-_. ]?2)\b))\b)(((?=.*\b(Blu[-_. ]?ray|BD|HD[-_. ]?DVD)\b)(?=.*\b(AVC|HEVC|VC[-_. ]?1|MVC|MPEG[-_. ]?2|BDMV|ISO)\b))|^((?=.*\b(((?=.*\b((.*_)?COMPLETE.*|Dis[ck])\b)(?=.*(Blu[-_. ]?ray|HD[-_. ]?DVD)))|3D[-_. ]?BD|BR[-_. ]?DISK|Full[-_. ]?Blu[-_. ]?ray|^((?=.*((BD|UHD)[-_. ]?(25|50|66|100|ISO)))))))).*`)
	properRe       = mustRe(`\b(?<proper>proper)\b`)
	repackRe       = mustRe(`\b(?<repack>repack\d?|rerip\d?)\b`)
	realRe         = mustRe(`\b(?<real>REAL)\b`, true)
	altResolutinRe = mustRe(`(?<!-)\b(?<R2160p>UHD)\b|\b(?<R2160p>UHD)\b(?!(?:\.\w{2,4})?$)|(?<R2160p>\[4K\])`) // StayArrwhile's: not a group called UHD
	otherSourceRe  = mustRe(`(?<hdtv>HD[-_. ]TV)|(?<sdtv>SD[-_. ]TV)`)
	animeBlurayRe  = mustRe(`bd(?:720|1080|2160)|(?<=[-_. (\[])bd(?=[-_. )\]])`)
	animeWebDLRe   = mustRe(`\[WEB\]|[\[\(]WEB[ .]`)
	highDefPdtvRe  = mustRe(`hr[-_. ]ws`)
)

// extensionQualities is MediaFileExtensions: the quality a bare extension
// suggests. The two apps differ only in the overrides passed in.
func extensionQualities(overrides ...any) map[string]quality.Quality {
	m := map[string]quality.Quality{".webm": quality.Unknown,
		".img": quality.DVD, ".iso": quality.DVD, ".vob": quality.DVD, ".m2ts": quality.Bluray720p}
	for _, e := range strings.Fields(".m4v .3gp .nsv .ty .strm .rm .rmvb .m3u .ifo .mov .qt .divx .xvid .bivx .nrg .pva .wmv .asf .asx .ogm .ogv .m2v .avi .bin .dat .dvr-ms .mpg .mpeg .mp4 .avc .vp3 .svq3 .nuv .viv .dv .fli .flv .wpl") {
		m[e] = quality.SDTV
	}
	for i := 0; i+1 < len(overrides); i += 2 {
		m[overrides[i].(string)] = overrides[i+1].(quality.Quality)
	}
	return m
}

// IsVideoExtension reports whether ext (with dot) is a known video file.
func IsVideoExtension(ext string) bool {
	e := strings.ToLower(ext)
	_, film := filmQuality.ext[e]
	_, tv := episodeQuality.ext[e]
	return film || tv
}

// ParseQuality parses the quality of a film release or file name (Radarr's rules).
func ParseQuality(name string) QualityResult { return parseQualityWith(name, filmQuality) }

// ParseEpisodeQuality parses an episode release or file name (Sonarr's rules).
func ParseEpisodeQuality(name string) QualityResult { return parseQualityWith(name, episodeQuality) }

func parseQualityWith(name string, rules qualityRules) QualityResult {
	name = strings.TrimSpace(name)
	if name == "" {
		return QualityResult{Quality: quality.Unknown, Revision: quality.Revision{Version: 1}}
	}
	result := QualityResult{Revision: parseRevision(name, strings.TrimSpace(strings.ReplaceAll(name, "_", " ")), rules)}
	result.Quality, result.SourceGuessed = rules.qualityNameGuessed(name)
	if result.Quality.ID == quality.Unknown.ID {
		result.SourceGuessed = false
		if q, ok := rules.ext[strings.ToLower(path.Ext(name))]; ok {
			result.Quality = q
			result.FromExtension = true
		}
	}
	return result
}

func (rules qualityRules) qualityName(name string) quality.Quality {
	q, _ := rules.qualityNameGuessed(name)
	return q
}

// qualityNameGuessed is qualityName, and whether the source was guessed: a
// resolution with no source word (or remux) in the name.
func (rules qualityRules) qualityNameGuessed(name string) (quality.Quality, bool) {
	guessed := false
	q := func() quality.Quality {
		norm := strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
		lower := strings.ToLower(norm)

		var src match
		if all := rules.source.findAll(norm); len(all) > 0 {
			src = all[len(all)-1]
		}
		res := rules.parseResolution(norm)
		codec := rules.codec.find(norm)
		remux := rules.remux.is(norm) || (rules.film && germanRemuxRe.is(norm))
		brDisk := rules.film && brDiskRe.is(norm)

		if rawHDRe.is(norm) && !brDisk {
			return quality.RawHD
		}

		if src.ok() {
			switch {
			case src.has("bluray"):
				switch {
				case brDisk:
					return quality.BRDisk
				case codec.has("xvid") || codec.has("divx"):
					return quality.Bluray480p
				case res == 2160:
					return pick(remux, quality.Remux2160p, quality.Bluray2160p)
				case res == 1080:
					return pick(remux, quality.Remux1080p, quality.Bluray1080p)
				case res == 720:
					return quality.Bluray720p
				case res == 576:
					return quality.Bluray576p
				case res == 360 || res == 480 || res == 540:
					return quality.Bluray480p
				case remux: // a remux without a resolution is 1080p
					return quality.Remux1080p
				}
				return quality.Bluray720p
			case src.has("webdl"):
				switch {
				case res == 2160:
					return quality.WEBDL2160p
				case res == 1080:
					return quality.WEBDL1080p
				case res == 720, strings.Contains(name, "[WEBDL]"):
					return quality.WEBDL720p
				}
				return quality.WEBDL480p
			case src.has("webrip"):
				switch res {
				case 2160:
					return quality.WEBRip2160p
				case 1080:
					return quality.WEBRip1080p
				case 720:
					return quality.WEBRip720p
				}
				return quality.WEBRip480p
			case src.has("scr"):
				return quality.DVDSCR
			case src.has("cam"):
				return quality.Cam
			case src.has("ts"):
				return quality.Telesync
			case src.has("tc"):
				return quality.Telecine
			case src.has("wp"):
				return quality.Workprint
			case src.has("regional"):
				return quality.Regional
			case src.has("hdtv"):
				switch {
				case mpeg2Re.is(norm):
					return quality.RawHD
				case res == 2160:
					return quality.HDTV2160p
				case res == 1080:
					return quality.HDTV1080p
				case res == 720, strings.Contains(name, "[HDTV]"):
					return quality.HDTV720p
				}
				return quality.SDTV
			case src.has("bdrip") || src.has("brrip"):
				switch {
				case res == 720:
					return quality.Bluray720p
				case res == 1080:
					return quality.Bluray1080p
				case res == 2160:
					return quality.Bluray2160p
				case res == 576 && rules.film:
					return quality.Bluray576p
				}
				return quality.Bluray480p
			case src.has("dvdr"):
				return quality.DVDR
			case src.has("dvd"):
				return quality.DVD
			case src.has("pdtv") || src.has("sdtv") || src.has("dsr") || src.has("tvrip"):
				switch {
				case res == 1080 || strings.Contains(lower, "1080p"):
					return quality.HDTV1080p
				case res == 720 || strings.Contains(lower, "720p"), highDefPdtvRe.is(norm):
					return quality.HDTV720p
				}
				return quality.SDTV
			}
		}

		if !src.ok() && remux && res != 0 {
			switch res {
			case 480:
				return quality.Bluray480p
			case 720:
				return quality.Bluray720p
			case 2160:
				return quality.Remux2160p
			case 1080:
				return quality.Remux1080p
			}
		}

		if animeBlurayRe.is(norm) {
			switch {
			case res == 360 || res == 480 || res == 540 || res == 576 || strings.Contains(lower, "480p"):
				return quality.DVD
			case res == 1080 || strings.Contains(lower, "1080p"):
				return pick(remux, quality.Remux1080p, quality.Bluray1080p)
			case res == 2160 || strings.Contains(lower, "2160p"):
				return pick(remux, quality.Remux2160p, quality.Bluray2160p)
			case remux && res != 720:
				return quality.Remux1080p
			}
			return quality.Bluray720p
		}
		if animeWebDLRe.is(norm) {
			switch {
			case res == 360 || res == 480 || res == 540 || res == 576 || strings.Contains(lower, "480p"):
				return quality.WEBDL480p
			case res == 1080 || strings.Contains(lower, "1080p"):
				return quality.WEBDL1080p
			case res == 2160 || strings.Contains(lower, "2160p"):
				return quality.WEBDL2160p
			}
			return quality.WEBDL720p
		}

		if res != 0 {
			guessed = !remux
			srcKind, mod := quality.SourceUnknown, quality.ModNone
			if remux {
				srcKind, mod = quality.SourceBluray, quality.ModRemux
			} else if q, ok := rules.ext[strings.ToLower(path.Ext(name))]; ok && q.ID != quality.Unknown.ID {
				srcKind = q.Source
			}
			fallback := map[int]quality.Quality{2160: quality.HDTV2160p, 1080: quality.HDTV1080p, 720: quality.HDTV720p}
			target := res
			if res == 360 || res == 480 || res == 540 || res == 576 {
				target = 480
			}
			if srcKind == quality.SourceUnknown {
				if q, ok := fallback[target]; ok {
					return q
				}
				return quality.SDTV
			}
			return rules.find(srcKind, target, mod)
		}

		switch {
		case codec.has("x264"):
			return quality.SDTV
		case strings.Contains(lower, "848x480"):
			switch {
			case strings.Contains(norm, "dvd"):
				return quality.DVD
			case strings.Contains(lower, "bluray"):
				return quality.Bluray480p
			}
			return quality.SDTV
		case strings.Contains(lower, "1280x720"):
			return pick(strings.Contains(lower, "bluray"), quality.Bluray720p, quality.HDTV720p)
		case strings.Contains(lower, "1920x1080"):
			return pick(strings.Contains(lower, "bluray"), quality.Bluray1080p, quality.HDTV1080p)
		case strings.Contains(lower, "bluray720p"):
			return quality.Bluray720p
		case strings.Contains(lower, "bluray1080p"):
			return quality.Bluray1080p
		case strings.Contains(lower, "bluray2160p"):
			return quality.Bluray2160p
		}
		if m := otherSourceRe.find(norm); m.ok() {
			if m.has("sdtv") {
				return quality.SDTV
			}
			return quality.HDTV720p
		}
		return quality.Unknown
	}()
	return q, guessed
}

// find is QualityFinder.FindBySourceAndResolution for each app.
func (rules qualityRules) find(src quality.Source, res int, mod quality.Modifier) quality.Quality {
	if q := quality.Find(src, res, mod); q.ID != quality.Unknown.ID {
		return q
	}
	if rules.film {
		// Radarr: a quality of that source with no resolution (DVD, CAM…).
		for _, q := range quality.All {
			if q.Source == src && q.Resolution == 0 && q.Modifier == mod && q.ID != quality.Unknown.ID {
				return q
			}
		}
		return quality.Unknown
	}
	// Sonarr: keep TV and web sources below 720p from rolling up to Blu-ray.
	if res < 720 {
		switch src {
		case quality.SourceTV:
			return quality.SDTV
		case quality.SourceWebDL:
			return quality.WEBDL480p
		case quality.SourceWebRip:
			return quality.WEBRip480p
		}
	}
	return quality.Unknown
}

func pick(cond bool, yes, no quality.Quality) quality.Quality {
	if cond {
		return yes
	}
	return no
}

func (rules qualityRules) parseResolution(name string) int {
	m := rules.resolution.find(name)
	for _, r := range []struct {
		group string
		res   int
	}{{"R360p", 360}, {"R480p", 480}, {"R540p", 540}, {"R576p", 576}, {"R720p", 720}, {"R1080p", 1080}, {"R2160p", 2160}} {
		if m.has(r.group) {
			return r.res
		}
	}
	if altResolutinRe.is(name) {
		return 2160
	}
	return 0
}

// ParseResolution returns the resolution a name states (0 if none).
func ParseResolution(name string) int { return filmQuality.parseResolution(name) }

func parseRevision(name, norm string, rules qualityRules) quality.Revision {
	rev := quality.Revision{Version: 1}
	v := rules.version.find(norm)
	if v.ok() {
		rev.Version, _ = strconv.Atoi(v.group("version"))
	}
	bump := func() {
		if v.ok() {
			n, _ := strconv.Atoi(v.group("version"))
			rev.Version = n + 1
		} else {
			rev.Version = 2
		}
	}
	if properRe.is(norm) {
		bump()
	}
	if repackRe.is(norm) {
		bump()
		rev.IsRepack = true
	}
	rev.Real = len(realRe.findAll(name))
	return rev
}
