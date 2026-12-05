// Package mediainfo is what StayArrwhile knows about a film or episode
// file from the file itself (v0.3.2, "the file facts"): one stored shape
// for media_files.mediainfo_json, the ffprobe runner that fills it, and
// readers for the shapes stored before it (Radarr's and Sonarr's own
// mediaInfo, and the subtitle service's probe).
//
// What ffprobe doesn't say stays empty: "unknown" rather than a guess.
package mediainfo

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Version marks a stored Facts that has the video and audio facts (rows the
// subtitle service wrote before v0.3.2 have none and no version).
const Version = 2

// Where a Facts came from.
const (
	FromFile   = "file"   // ffprobe read the file
	FromImport = "import" // Radarr's or Sonarr's own reading, brought over
)

// Facts is what a library file is (media_files.mediainfo_json). The
// subtitle service's field names from before v0.3.2 are kept (subtitles,
// audio, durationS, size, probedAt, probeError), so rows it stored still
// decode.
type Facts struct {
	// V is Version when ffprobe's video and audio facts are in here.
	V int `json:"v,omitempty"`
	// From is "import" when the video and audio facts are Radarr's or
	// Sonarr's reading rather than the file's own ("" otherwise).
	From string `json:"from,omitempty"`

	Container string  `json:"container,omitempty"` // MKV, MP4, AVI… ("" unknown)
	Duration  float64 `json:"durationS"`
	Video     *Video  `json:"video,omitempty"`
	// AudioTracks are the audio streams in file order.
	AudioTracks []AudioTrack `json:"audioTracks,omitempty"`
	// Audio is how many audio streams the file has.
	Audio     int     `json:"audio"`
	Subtitles []Track `json:"subtitles"`

	// Size and Mtime (Unix ms) are the file's when it was last read;
	// ProbedAt is when that was (Unix ms, 0 = never).
	Size     int64 `json:"size"`
	Mtime    int64 `json:"mtime,omitempty"`
	ProbedAt int64 `json:"probedAt"`
	// ProbeError says, in plain words, why the last read failed.
	ProbeError string `json:"probeError,omitempty"`
}

// Video is the main video stream.
type Video struct {
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Codec    string `json:"codec,omitempty"`    // in words: HEVC, H.264, AV1, MPEG-2, VC-1…
	BitDepth int    `json:"bitDepth,omitempty"` // 8, 10, 12 (0 unknown)
	// HDR lists the kinds, best first: Dolby Vision, HDR10+, HDR10, HLG
	// (and plain HDR when an imported reading says no more). Empty for
	// SDR or unknown.
	HDR []string `json:"hdr,omitempty"`
	// DVProfile is the Dolby Vision profile: "5", "7.6", "8.1" (profile,
	// then the base layer's compatibility id when it has one).
	DVProfile string  `json:"dvProfile,omitempty"`
	FrameRate float64 `json:"frameRate,omitempty"`
}

// AudioTrack is one audio stream.
type AudioTrack struct {
	Index    int    `json:"index"`
	Codec    string `json:"codec,omitempty"`    // in words: TrueHD, DD+, DD, DTS-HD MA, DTS:X, AAC…
	Channels int    `json:"channels,omitempty"` // 8, 6, 2…
	Layout   string `json:"layout,omitempty"`   // 7.1, 5.1, 2.0…
	Atmos    bool   `json:"atmos,omitempty"`
	DTSX     bool   `json:"dtsx,omitempty"`
	// Lang is ISO 639-1, "" when the track isn't tagged.
	Lang       string `json:"lang,omitempty"`
	Title      string `json:"title,omitempty"`
	Default    bool   `json:"default,omitempty"`
	Commentary bool   `json:"commentary,omitempty"`
}

// Track is an embedded subtitle track.
type Track struct {
	Index   int    `json:"index"`
	Lang    string `json:"lang"` // ISO 639-1, "und" when untagged
	Codec   string `json:"codec"`
	Title   string `json:"title,omitempty"`
	Forced  bool   `json:"forced,omitempty"`
	HI      bool   `json:"hi,omitempty"`
	Default bool   `json:"default,omitempty"`
}

// Source says whose reading the video and audio facts are: FromFile,
// FromImport, or "" when there are none (nothing stored yet, a read that
// failed, or a row from before v0.3.2 with only its subtitle tracks).
func (f Facts) Source() string {
	switch {
	case f.From == FromImport:
		return FromImport
	case f.V >= Version && f.ProbedAt > 0 && f.ProbeError == "":
		return FromFile
	}
	return ""
}

// Read reports whether ffprobe read the file itself (so its subtitle
// tracks are the file's own).
func (f Facts) Read() bool {
	return f.From != FromImport && f.ProbedAt > 0 && f.ProbeError == ""
}

// Decode reads a stored mediainfo_json of any shape StayArrwhile has
// written: this one, the subtitle service's from before v0.3.2, Radarr's
// or Sonarr's mediaInfo (kept by the *arr import), or "{}". It never
// fails: what can't be read is left empty.
func Decode(raw string) Facts {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || raw[0] != '{' {
		return Facts{}
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &keys); err != nil {
		return Facts{}
	}
	if isArr(keys) {
		return fromArr(keys)
	}
	var f Facts
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		return Facts{}
	}
	// Before v0.3.2 a failed read could also be under "error".
	if f.ProbeError == "" {
		if e, ok := keys["error"]; ok {
			_ = json.Unmarshal(e, &f.ProbeError)
		}
	}
	return f
}

// Encode is the stored form of f.
func Encode(f Facts) string {
	if f.Subtitles == nil {
		f.Subtitles = []Track{}
	}
	b, err := json.Marshal(f)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// Failed is what to store after a read of the file failed: the earlier
// facts when they were an import's (they are still the best there is),
// with when the read was tried and why it failed.
func Failed(prev Facts, size, mtime, at int64, why string) Facts {
	out := Facts{}
	if prev.From == FromImport {
		out = prev
	}
	out.Size, out.Mtime, out.ProbedAt, out.ProbeError = size, mtime, at, why
	return out
}

// --- in words ---

// Resolution is "2160p", "1080p", "720p"… from the picture's size; "" when
// unknown. Width counts too, so a 3840×1600 scope film is 2160p.
func (v *Video) Resolution() string {
	if v == nil || v.Width <= 0 || v.Height <= 0 {
		return ""
	}
	w, h := v.Width, v.Height
	switch {
	case w >= 3800 || h >= 2000:
		return "2160p"
	case w >= 2500 || h >= 1300:
		return "1440p"
	case w >= 1900 || h >= 1000:
		return "1080p"
	case w >= 1260 || h >= 700:
		return "720p"
	case h >= 560:
		return "576p"
	case h >= 460:
		return "480p"
	}
	return fmt.Sprintf("%dp", h)
}

// Words is the track as people say it: "TrueHD 7.1 Atmos", "DD+ 5.1",
// "AAC 2.0", "DTS-HD MA 5.1", "DTS:X 7.1". "" when the codec isn't known.
func (a AudioTrack) Words() string {
	if a.Codec == "" {
		return ""
	}
	parts := []string{a.Codec}
	if a.DTSX {
		parts[0] = "DTS:X"
	}
	if a.Layout != "" {
		parts = append(parts, a.Layout)
	}
	if a.Atmos {
		parts = append(parts, "Atmos")
	}
	return strings.Join(parts, " ")
}

// MainAudio is the track a player starts with: the default one, else the
// first that isn't a commentary, else the first. ok is false without any.
func (f Facts) MainAudio() (AudioTrack, bool) {
	if len(f.AudioTracks) == 0 {
		return AudioTrack{}, false
	}
	for _, a := range f.AudioTracks {
		if a.Default && !a.Commentary {
			return a, true
		}
	}
	for _, a := range f.AudioTracks {
		if !a.Commentary {
			return a, true
		}
	}
	return f.AudioTracks[0], true
}

// AudioLanguages lists the audio languages in words, in file order,
// without repeats; commentaries and untagged tracks don't count.
func (f Facts) AudioLanguages() []string {
	out := []string{}
	seen := map[string]bool{}
	for _, a := range f.AudioTracks {
		if a.Commentary || a.Lang == "" || seen[a.Lang] {
			continue
		}
		seen[a.Lang] = true
		out = append(out, LanguageName(a.Lang))
	}
	return out
}

// SubtitleFormat is a subtitle codec in words: SRT, PGS, ASS… ("" unknown).
func SubtitleFormat(codec string) string {
	switch strings.ToLower(strings.TrimPrefix(codec, ".")) {
	case "subrip", "srt":
		return "SRT"
	case "hdmv_pgs_subtitle", "pgs", "sup":
		return "PGS"
	case "ass", "ssa":
		return "ASS"
	case "dvd_subtitle", "dvdsub", "vobsub", "sub", "idx":
		return "VobSub"
	case "mov_text":
		return "Timed text"
	case "webvtt", "vtt":
		return "WebVTT"
	case "dvb_subtitle":
		return "DVB"
	case "eia_608", "eia_708":
		return "Closed captions"
	case "hdmv_text_subtitle":
		return "Blu-ray text"
	}
	return ""
}

// LanguageWords is a language code in words; "" for an untagged track.
func LanguageWords(code string) string {
	if code == "" || code == "und" {
		return ""
	}
	return LanguageName(code)
}
