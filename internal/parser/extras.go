package parser

import "strings"

// Format details and flags that custom formats and the UI use.
var (
	videoCodecRe = mustRe(`\b(?:(?<av1>AV1)|(?<x265>x265|h\.?265|HEVC)|(?<x264>x264|h\.?264|AVC)|(?<vc1>VC-?1)|(?<mpeg2>MPEG-?2)|(?<xvid>X-?vid(?:HD)?)|(?<divx>DivX)|(?<vp9>VP9))\b`)

	audioRe = mustRe(`\b(?:(?<atmos>Atmos)|(?<truehd>TrueHD)|(?<dtsx>DTS[-. ]?X)|(?<dtshdma>DTS[-. ]?HD[-. ]?MA|DTS[-. ]?MA)|(?<dtshd>DTS[-. ]?HD(?:[-. ]?HRA)?)|(?<dtses>DTS[-. ]?ES)|(?<dts>DTS)|(?<ddp>DDP|DD\+|E-?AC-?3|EAC3)|(?<dd>DD|AC-?3|Dolby[-. ]?Digital)|(?<aac>AAC)|(?<flac>FLAC)|(?<opus>Opus)|(?<pcm>L?PCM)|(?<mp3>MP3))(?:[-. ]?(?<channels>[1-9][. ]?[0-2]))?`)

	hdrRe = mustRe(`\b(?:(?<dv>DV|DoVi|Dolby[-. ]?Vision)|(?<hdr10plus>HDR10(?:\+|P(?:lus)?))|(?<hdr10>HDR10)|(?<hlg>HLG)|(?<hdr>HDR))\b`)

	editionRe = mustRe(`\(?\b(?<edition>(((Recut.|Extended.|Ultimate.)?(Director.?s|Collector.?s|Theatrical|Ultimate|Extended|Despecialized|(Special|Rouge|Final|Assembly|Imperial|Diamond|Signature|Hunter|Rekall)(?=(.(Cut|Edition|Version)))|\d{2,3}(th)?.Anniversary)(?:.(Cut|Edition|Version))?(.(Extended|Uncensored|Remastered|Unrated|Uncut|Open.?Matte|IMAX|Fan.?Edit))?|((Uncensored|Remastered|Unrated|Uncut|Open?.Matte|IMAX|Fan.?Edit|Restored|((2|3|4)in1))))))\b\)?`)

	sampleRe      = mustRe(`(?:^|[-._ \[(])sample(?:$|[-._ \])])`)
	passwordRe    = mustRe(`\b(?:passworded|password[-._ ]?protected)\b`)
	internalRe    = mustRe(`\b(?:iNTERNAL|INT)\b`)
	hardSubsRe    = mustRe(`\b(?:(?<hc>HC|HARDSUB(?:BED|S)?|HARD[-_. ]SUB(?:BED|S)?)|(?:(?<!SOFT|MULTI)(?:KOR|CHI|CHS|CHT|NL|SWE|DAN|FIN|SPA|ITA|FRE|GER|RUS|POR|ARA|HEB)[-_. ]?SUBBED))\b`)
	threeDRe      = mustRe(`\b(?:3D|SBS|H[-_. ]?SBS|H[-_. ]?OU|Half[-_. ]?(?:SBS|OU))\b`)
	streamingRe   = mustRe(`\b(?<service>AMZN|NF|DSNP|ATVP|HMAX|MAX|PCOK|PMTP|HULU|iT|STAN|CRAV|BCORE|CRiT|MUBI|ROKU|RED|VDL|iP|MA)\b`, true)
	tenBitRe      = mustRe(`\b(?:10[-. ]?bit|Hi10P?)\b`)
	requestInfoRe = mustRe(`^(?:\[.+?\])+`)
)

// Flags are yes/no facts about a release.
type Flags struct {
	Sample     bool `json:"sample,omitempty"`
	Passworded bool `json:"passworded,omitempty"`
	Internal   bool `json:"internal,omitempty"`
	HardSubs   bool `json:"hardSubs,omitempty"`
	ThreeD     bool `json:"threeD,omitempty"`
	TenBit     bool `json:"tenBit,omitempty"`
	// Upscaled: the name says the picture was blown up from a lower
	// resolution ("AI Upscaled", "Upscale", "AI-Enhanced"), so it isn't a
	// true copy of the resolution it is labelled with (Altered).
	Upscaled bool `json:"upscaled,omitempty"`
	// Interpolated: frames were made up to raise the frame rate (a film at
	// "60FPS", "Interpolated"), which changes how the film moves (Altered).
	Interpolated bool `json:"interpolated,omitempty"`
}

func parseVideoCodec(t string) string {
	m := videoCodecRe.last(t)
	for _, g := range []string{"av1", "x265", "x264", "vc1", "mpeg2", "xvid", "divx", "vp9"} {
		if m.has(g) {
			return g
		}
	}
	return ""
}

var audioNames = []struct{ group, name string }{
	{"truehd", "TrueHD"}, {"dtsx", "DTS-X"}, {"dtshdma", "DTS-HD MA"}, {"dtshd", "DTS-HD"}, {"dtses", "DTS-ES"},
	{"dts", "DTS"}, {"ddp", "DD+"}, {"dd", "DD"}, {"aac", "AAC"}, {"flac", "FLAC"}, {"opus", "Opus"},
	{"pcm", "PCM"}, {"mp3", "MP3"},
}

func parseAudio(t string) (codec string, channels string, atmos bool) {
	for _, m := range audioRe.findAll(t) {
		if m.has("atmos") {
			atmos = true
			continue
		}
		if codec != "" {
			continue
		}
		for _, a := range audioNames {
			if m.has(a.group) {
				codec = a.name
				break
			}
		}
		if c := m.group("channels"); c != "" {
			channels = strings.NewReplacer(" ", ".").Replace(c)
			if len(channels) == 2 {
				channels = channels[:1] + "." + channels[1:]
			}
		}
	}
	return codec, channels, atmos
}

func parseHDR(t string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range hdrRe.findAll(t) {
		for _, g := range []string{"dv", "hdr10plus", "hdr10", "hlg", "hdr"} {
			if m.has(g) && !seen[g] {
				seen[g] = true
				out = append(out, map[string]string{"dv": "DV", "hdr10plus": "HDR10+", "hdr10": "HDR10", "hlg": "HLG", "hdr": "HDR"}[g])
			}
		}
	}
	return out
}

// ParseEdition returns a film edition such as "Director's Cut" or "IMAX".
func ParseEdition(t string) string {
	m := editionRe.last(t)
	if !m.ok() {
		return ""
	}
	return strings.TrimSpace(strings.NewReplacer(".", " ", "_", " ").Replace(m.group("edition")))
}

func parseFlags(t string) Flags {
	return Flags{
		Sample:     sampleRe.is(t),
		Passworded: passwordRe.is(t),
		Internal:   internalRe.is(t),
		HardSubs:   hardSubsRe.is(t),
		ThreeD:     threeDRe.is(t),
		TenBit:     tenBitRe.is(t),
		// Upscaled and Interpolated are set in parse, once the kind is known.
	}
}

func parseStreaming(t string) string {
	m := streamingRe.find(t)
	return m.group("service")
}

// SampleRe matches a "sample" token in a file name (exported for the importer).
func SampleRe() interface{ MatchString(string) bool } { return sampleMatcher{} }

type sampleMatcher struct{}

func (sampleMatcher) MatchString(s string) bool { return sampleRe.is(s) }
