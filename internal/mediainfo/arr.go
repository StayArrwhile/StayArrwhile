package mediainfo

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Radarr's and Sonarr's mediaInfo (API v3), as the *arr import stored it:
//
//	{"audioChannels":7.1,"audioCodec":"TrueHD Atmos","audioLanguages":"eng/fre",
//	 "audioStreamCount":2,"videoBitDepth":10,"videoCodec":"x265","videoFps":23.976,
//	 "videoDynamicRange":"HDR","videoDynamicRangeType":"DV HDR10",
//	 "resolution":"3840x2160","runTime":"2:28:01","scanType":"Progressive","subtitles":"eng/ger"}
//
// It is their reading of the file, not StayArrwhile's: Facts.From says so.
type arrMediaInfo struct {
	AudioChannels         float64 `json:"audioChannels"`
	AudioCodec            string  `json:"audioCodec"`
	AudioLanguages        string  `json:"audioLanguages"`
	AudioStreamCount      int     `json:"audioStreamCount"`
	VideoBitDepth         int     `json:"videoBitDepth"`
	VideoCodec            string  `json:"videoCodec"`
	VideoFps              float64 `json:"videoFps"`
	VideoDynamicRange     string  `json:"videoDynamicRange"`
	VideoDynamicRangeType string  `json:"videoDynamicRangeType"`
	Resolution            string  `json:"resolution"`
	RunTime               string  `json:"runTime"`
	Subtitles             string  `json:"subtitles"`
}

var arrKeys = []string{"videoCodec", "audioCodec", "resolution", "runTime", "audioChannels", "audioLanguages",
	"videoDynamicRangeType", "videoDynamicRange", "videoBitDepth", "audioStreamCount", "videoFps", "scanType"}

// isArr reports whether a stored object is Radarr's or Sonarr's shape.
func isArr(keys map[string]json.RawMessage) bool {
	if _, ours := keys["probedAt"]; ours {
		return false
	}
	for _, k := range arrKeys {
		if _, ok := keys[k]; ok {
			return true
		}
	}
	return false
}

func fromArr(keys map[string]json.RawMessage) Facts {
	var m arrMediaInfo
	get := func(k string, dst any) {
		if v, ok := keys[k]; ok {
			_ = json.Unmarshal(v, dst) // a field of another type is left empty
		}
	}
	get("audioChannels", &m.AudioChannels)
	get("audioCodec", &m.AudioCodec)
	get("audioLanguages", &m.AudioLanguages)
	get("audioStreamCount", &m.AudioStreamCount)
	get("videoBitDepth", &m.VideoBitDepth)
	get("videoCodec", &m.VideoCodec)
	get("videoFps", &m.VideoFps)
	get("videoDynamicRange", &m.VideoDynamicRange)
	get("videoDynamicRangeType", &m.VideoDynamicRangeType)
	get("resolution", &m.Resolution)
	get("runTime", &m.RunTime)
	get("subtitles", &m.Subtitles)
	return convertArr(m)
}

// convertArr turns Radarr's or Sonarr's reading into Facts.
func convertArr(m arrMediaInfo) Facts {
	f := Facts{From: FromImport, Duration: arrRunTime(m.RunTime), Audio: m.AudioStreamCount}
	v := Video{Codec: arrVideoCodec(m.VideoCodec), BitDepth: m.VideoBitDepth, FrameRate: m.VideoFps, HDR: arrHDR(m.VideoDynamicRange, m.VideoDynamicRangeType)}
	if w, h, ok := strings.Cut(strings.ToLower(m.Resolution), "x"); ok {
		v.Width, _ = strconv.Atoi(strings.TrimSpace(w))
		v.Height, _ = strconv.Atoi(strings.TrimSpace(h))
	}
	if v.Width > 0 || v.Codec != "" || v.BitDepth > 0 || len(v.HDR) > 0 {
		f.Video = &v
	}
	// One codec and layout (the main track's), and every track's language.
	langs := arrLangs(m.AudioLanguages)
	codec, atmos, dtsx := arrAudioCodec(m.AudioCodec)
	main := AudioTrack{Index: -1, Codec: codec, Atmos: atmos, DTSX: dtsx, Layout: arrChannels(m.AudioChannels), Default: true}
	if len(langs) > 0 {
		main.Lang = langs[0]
	}
	if main.Codec != "" || main.Layout != "" || main.Lang != "" {
		f.AudioTracks = append(f.AudioTracks, main)
		for _, l := range langs[min(1, len(langs)):] {
			f.AudioTracks = append(f.AudioTracks, AudioTrack{Index: -1, Lang: l})
		}
	}
	if f.Audio < len(f.AudioTracks) {
		f.Audio = len(f.AudioTracks)
	}
	for _, l := range arrLangs(m.Subtitles) {
		f.Subtitles = append(f.Subtitles, Track{Index: -1, Lang: l})
	}
	return f
}

// arrLangs reads "eng/fre/ger" into ISO 639-1 codes, skipping what it
// doesn't know and repeats.
func arrLangs(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == ',' || r == ' ' }) {
		if c := Normalize(p); c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// arrRunTime reads "2:28:01" (or "1:52:10.1230000") into seconds.
func arrRunTime(s string) float64 {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	total := 0.0
	for _, p := range parts {
		n, err := strconv.ParseFloat(p, 64)
		if err != nil || n < 0 {
			return 0
		}
		total = total*60 + n
	}
	return total
}

func arrVideoCodec(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "":
		return ""
	case "x265", "h265", "hevc":
		return "HEVC"
	case "x264", "h264", "avc":
		return "H.264"
	case "av1":
		return "AV1"
	case "mpeg2":
		return "MPEG-2"
	case "mpeg4", "xvid", "divx":
		return "MPEG-4"
	case "vc1":
		return "VC-1"
	case "vp9":
		return "VP9"
	}
	return c
}

// arrAudioCodec reads "TrueHD Atmos", "EAC3 Atmos", "DTS-X", "DTS-HD MA"…
func arrAudioCodec(c string) (codec string, atmos, dtsx bool) {
	c = strings.TrimSpace(c)
	low := strings.ToLower(c)
	if strings.Contains(low, "atmos") {
		atmos = true
		c = strings.TrimSpace(c[:strings.Index(low, "atmos")])
		low = strings.ToLower(c)
	}
	switch low {
	case "":
		return "", atmos, false
	case "truehd":
		return "TrueHD", atmos, false
	case "eac3", "e-ac-3", "dd+", "ddp":
		return "DD+", atmos, false
	case "ac3", "ac-3", "dd":
		return "DD", atmos, false
	case "dts-x", "dts:x", "dtsx":
		return "DTS-HD MA", atmos, true
	case "dts-hd ma":
		return "DTS-HD MA", atmos, false
	case "dts-hd hra":
		return "DTS-HD HRA", atmos, false
	case "dts-es":
		return "DTS-ES", atmos, false
	case "dts":
		return "DTS", atmos, false
	case "aac":
		return "AAC", atmos, false
	case "flac":
		return "FLAC", atmos, false
	case "opus":
		return "Opus", atmos, false
	case "vorbis":
		return "Vorbis", atmos, false
	case "pcm":
		return "PCM", atmos, false
	case "mp3":
		return "MP3", atmos, false
	}
	return c, atmos, false
}

func arrChannels(n float64) string {
	if n <= 0 {
		return ""
	}
	return strconv.FormatFloat(n, 'f', 1, 64)
}

// arrHDR reads videoDynamicRangeType ("DV HDR10", "HDR10Plus", "HLG", "PQ")
// and, when that is empty, videoDynamicRange ("HDR").
func arrHDR(rng, typ string) []string {
	var out []string
	for _, t := range strings.Fields(typ) {
		switch strings.ToLower(t) {
		case "dv":
			out = append(out, "Dolby Vision")
		case "hdr10plus", "hdr10+":
			out = append(out, "HDR10+")
		case "hdr10":
			out = append(out, "HDR10")
		case "hlg", "hlg10":
			out = append(out, "HLG")
		case "pq", "pq10", "hdr":
			out = append(out, "HDR")
		}
	}
	if len(out) == 0 && strings.EqualFold(strings.TrimSpace(rng), "HDR") {
		out = append(out, "HDR")
	}
	return out
}
