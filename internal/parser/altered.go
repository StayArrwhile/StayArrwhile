package parser

import "strings"

// What a release or file name says was done to its picture (v0.4.5,
// StayArrwhile's own): an upscale from a lower resolution, or frames made
// up to raise the frame rate. Release.Flags.Upscaled and Interpolated are
// Altered's reading, and the built-in Upscaled and Interpolated custom
// formats refer to those flags (decision.SpecReleaseFlag), so the title
// page, the engine and every install read a name the same way.
//
// The words that only ever mean an upscale ("AI Upscaled", "AI 4K", "Topaz
// AI", "ESRGAN") count anywhere in the name, even before the year. A word a
// title can hold too ("Upscale", "Up-scaled", "Topaz") counts only after a
// resolution or source token ("2160p", "BluRay", "x265"), which is where
// tags go, so "Upscale Living (2019)" or an episode called "The Upscale
// Hotel" isn't one. Neither counts after a denial ("Not an", "No",
// "Never", "Without"), nor as the release group ("x264-Upscale").
//
// Frames: "Interpolated" and the like count anywhere; RIFE and SVP (the
// tools) and a frame rate only interpolation gives a film (50, 59.94, 60,
// 90, 120, 144 fps; "1080p60"; "60p") count after the year, resolution or
// source. A frame rate counts only for a film, and not when the name says
// it was shot at a high frame rate (HFR, "High Frame Rate"): live TV is
// broadcast at 50 or 60 fps. HFR clears a bare frame rate only; a name
// that also says Interpolated, RIFE or SVP is interpolated whatever else
// it says.

const (
	// notBefore: the word isn't preceded by a denial ("Not an Upscale",
	// "No AI Upscaling", "Never Upscaled", "Without Upscaling").
	notBefore = `(?<!\b(?:no[nt]?|never|without|zero)[-_. ]+(?:(?:an?|any|fake|real|AI)[-_. ]+){0,2})`
	// tagsBefore: a resolution or source token comes earlier in the name
	// (at most 200 characters back, which keeps a hostile name quick).
	tagsBefore = `(?<=\b(?:\d{3,4}[pi]|4K|UHD|Blu-?Ray|BD(?:Rip|Remux)?|BRRip|WEB(?:[-_. ]?(?:DL|Rip))?|WBDL|HDTV|DVD(?:Rip)?|Remux|HDR(?:10\+?)?|SDR|[xh][-_. ]?26[45]|HEVC|AVC|AV1|10[-_. ]?bit)\b.{0,200})`
	// yearOrTagsBefore: the year, or a resolution or source token, comes
	// earlier.
	yearOrTagsBefore = `(?<=\b(?:(?:19|20)\d{2}|\d{3,4}[pi]|4K|UHD|Blu-?Ray|BD(?:Rip|Remux)?|BRRip|WEB(?:[-_. ]?(?:DL|Rip))?|WBDL|HDTV|DVD(?:Rip)?|Remux|HDR(?:10\+?)?|SDR|[xh][-_. ]?26[45]|HEVC|AVC|AV1|10[-_. ]?bit)\b.{0,200})`
)

var (
	upscaleTagRe = mustRe(notBefore + `(?:` +
		`\bA\.?I\.?[-_. ]?(?:Up[-_. ]?scal(?:e[ds]?|ing|er)|Enhance[ds]?|Enhancement|4K|Remaster(?:ed)?)\b|` +
		`\bTopaz[-_. ]?(?:Video[-_. ]?)?AI\b|\bESRGAN\b|\bEnhanced[-_. ]by[-_. ]AI\b|` +
		`\bUp[-_. ]?scal(?:e[ds]?|ing)[-_. ]?4K\b|\b4K[-_. ]?Up[-_. ]?scal(?:e[ds]?|ing)\b)`)
	upscaleWordRe = mustRe(`(?=\b(?:Up|Topaz|Reesc|Hochsk))` + tagsBefore + notBefore +
		`\b(?:Up[-_. ]?scal(?:e[ds]?|ing|er)|Upconvert(?:ed)?|UpRez|Topaz|Reescalad[oa]|Hochskaliert)\b`)

	interpolateWordRe = mustRe(notBefore + `\bInterpolat(?:e[ds]?|ion)\b`)
	interpolateToolRe = mustRe(`(?=\b(?:RIFE|SVP)\b)` + yearOrTagsBefore + `\b(?:RIFE|SVP)\b`)
	filmRateRe        = mustRe(`(?=\b\d)` + yearOrTagsBefore +
		`\b(?:(?:50|60|90|120|144)[-_. ]?FPS|59[.,]94[-_. ]?FPS|\d{3,4}p(?:50|60)|(?:50|60)p)\b`)
	hfrRe = mustRe(`\bHFR\d*\b|\bH\.F\.R\b|\bHigh[-_. ]Frame[-_. ]Rate\b`)
)

// Altered reports what a release or file name says was done to its
// picture: upscaled from a lower resolution, or interpolated to a higher
// frame rate. episode: the name is an episode's, whose frame rate isn't
// read. It reads the name alone, without parsing it.
func Altered(name string, episode bool) (upscaled, interpolated bool) {
	if len(name) > 1024 {
		name = name[:1024]
	}
	name = NormalizeText(name)
	// The release group isn't a tag: "x264-Upscale" names its group.
	if g := ParseReleaseGroup(name); g != "" {
		if i := strings.LastIndex(name, g); i > 0 && name[i-1] == '-' {
			name = name[:i] + "RlsGrp" + name[i+len(g):]
		}
	}
	upscaled = upscaleTagRe.is(name) || upscaleWordRe.is(name)
	interpolated = interpolateWordRe.is(name) || interpolateToolRe.is(name) ||
		(!episode && filmRateRe.is(name) && !hfrRe.is(name))
	return upscaled, interpolated
}
