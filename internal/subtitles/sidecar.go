package subtitles

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SubtitleExts are the sidecar extensions StayArrwhile recognises.
var SubtitleExts = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".vtt": true, ".sub": true, ".idx": true, ".sup": true}

// Sidecar is a subtitle file next to a video.
type Sidecar struct {
	Path   string
	Lang   string // ISO 639-1, or "und" when the name doesn't say
	Forced bool
	HI     bool
	Ext    string
}

// SidecarPath names a subtitle for video the way Jellyfin and Plex read
// it: "Name.en.srt", "Name.en.forced.srt", "Name.en.hi.srt".
func SidecarPath(video, lang string, forced, hi bool, ext string) string {
	base := strings.TrimSuffix(video, filepath.Ext(video))
	name := base + "." + lang
	if forced {
		name += ".forced"
	}
	if hi {
		name += ".hi"
	}
	if ext == "" {
		ext = ".srt"
	}
	return name + ext
}

// ParseSidecarName reads the language and flags from the part of a
// subtitle's name after the video's base name: ".en.forced", ".eng.sdh",
// ".English". A lone ".hi" is Hindi; after a language it means
// hearing-impaired.
func ParseSidecarName(suffix string) (lang string, forced, hi bool) {
	sawHI := false
	for _, tok := range strings.FieldsFunc(strings.ToLower(suffix), func(r rune) bool { return r == '.' || r == '_' || r == ' ' }) {
		switch tok {
		case "forced", "foreign":
			forced = true
		case "sdh", "cc":
			hi = true
		case "hi":
			sawHI = true
		default:
			if lang == "" {
				if c := Normalize(tok); c != "" && len(tok) >= 2 {
					lang = c
				}
			}
		}
	}
	if sawHI {
		if lang == "" {
			lang = "hi"
		} else {
			hi = true
		}
	}
	if lang == "" {
		lang = "und"
	}
	return lang, forced, hi
}

// ScanSidecars lists the subtitle files belonging to video: same folder,
// name starting with the video's base name.
func ScanSidecars(video string) ([]Sidecar, error) {
	dir := filepath.Dir(video)
	base := strings.TrimSuffix(filepath.Base(video), filepath.Ext(video))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, de := range entries {
		have[strings.ToLower(de.Name())] = true
	}
	var out []Sidecar
	for _, de := range entries {
		name := de.Name()
		ext := strings.ToLower(filepath.Ext(name))
		// The pipeline's own work files: "stayarr-sub-…" (v0.1.3: no leading
		// dot, which some NAS shares hide or refuse) and ".stayarr-…" before.
		if de.IsDir() || !SubtitleExts[ext] || strings.HasPrefix(name, ".stayarr-") || strings.HasPrefix(name, "stayarr-sub-") {
			continue
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		if !strings.HasPrefix(stem, base) {
			continue
		}
		rest := stem[len(base):]
		if rest != "" && rest[0] != '.' {
			continue // "Film 2.en.srt" belongs to "Film 2.mkv", not "Film.mkv"
		}
		if ext == ".sub" && have[strings.ToLower(stem+".idx")] {
			continue // VobSub: the .idx stands for the pair
		}
		lang, forced, hi := ParseSidecarName(rest)
		out = append(out, Sidecar{Path: filepath.Join(dir, name), Lang: lang, Forced: forced, HI: hi, Ext: ext})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}
