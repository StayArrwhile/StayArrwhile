package decision

import (
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// SpecReleaseFlag is StayArrwhile's own condition (v0.4.5): a fact the
// parser reads from the release name, by its name in Value. The built-in
// Upscaled and Interpolated formats use it rather than a copy of the
// parser's patterns, so a better reading reaches every install with the
// code, and the title page, the engine and the file scores agree. A
// format imported from Radarr or the TRaSH guides keeps its own conditions.
const SpecReleaseFlag = "ReleaseFlagSpecification"

// The flags a release-flag condition can name.
const (
	// FlagUpscaled: upscaled from a lower resolution (parser.Altered).
	FlagUpscaled = "upscaled"
	// FlagInterpolated: frames made up to raise the frame rate; for a film
	// only, as live TV is broadcast at 50 or 60 fps (parser.Altered).
	FlagInterpolated = "interpolated"
)

// ReleaseFlags are the flags a release-flag condition can name.
var ReleaseFlags = []string{FlagUpscaled, FlagInterpolated}

// releaseFlag reports whether the release has the named flag, as the
// parser read it for the item's kind. A caller that didn't parse the name
// gets it read as a film's.
func releaseFlag(name string, in FormatInput) bool {
	flags := in.Parsed.Flags
	if in.Parsed.Raw == "" && in.Title != "" {
		up, interp := parser.Altered(in.Title, false)
		flags = parser.Flags{Upscaled: up, Interpolated: interp}
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case FlagUpscaled:
		return flags.Upscaled
	case FlagInterpolated:
		return flags.Interpolated
	}
	return false
}

// knownReleaseFlag reports whether name is a flag a condition can name.
func knownReleaseFlag(name string) bool {
	for _, f := range ReleaseFlags {
		if strings.EqualFold(strings.TrimSpace(name), f) {
			return true
		}
	}
	return false
}

// formatHints is a next step for a refusal a built-in format caused,
// where the release may be what the owner wants after all.
var formatHints = map[string]string{
	FormatInterpolated: "If this is a film shot at a high frame rate, set Interpolated to 0 in Profiles",
	FormatUpscaled:     "To take upscaled releases, set Upscaled to 0 in Profiles",
}
