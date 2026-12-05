package quality

import "strings"

// SourceAudio marks the music qualities (phase 8). They share the catalogue
// with the video qualities so history, files and profiles name them with
// one lookup, but their IDs are Lidarr's plus MusicOffset, so they never
// collide with Radarr's.
const SourceAudio Source = "audio"

// MusicOffset is added to Lidarr's quality IDs.
const MusicOffset = 300

// MusicInfo describes a music quality.
type MusicInfo struct {
	Codec    string `json:"codec"` // mp3 | aac | vorbis | wma | flac | alac | ape | wavpack | wav
	Lossless bool   `json:"lossless"`
	BitDepth int    `json:"bitDepth,omitempty"` // 24 for the hi-res qualities
	Kbps     int    `json:"kbps,omitempty"`     // nominal bitrate of lossy qualities (VBR: typical)
}

func aq(lidarrID int, name string) Quality {
	return Quality{ID: MusicOffset + lidarrID, Name: name, Source: SourceAudio}
}

// The music catalogue (Lidarr's names; IDs are Lidarr's + 300).
var (
	MP3_96     = aq(23, "MP3-96")
	MP3_128    = aq(22, "MP3-128")
	MP3_160    = aq(5, "MP3-160")
	MP3_192    = aq(1, "MP3-192")
	AAC_192    = aq(9, "AAC-192")
	WMA        = aq(20, "WMA")
	VorbisQ5   = aq(19, "OGG Vorbis Q5")
	VorbisQ6   = aq(18, "OGG Vorbis Q6")
	MP3_VBR_V2 = aq(8, "MP3-VBR-V2")
	VorbisQ7   = aq(17, "OGG Vorbis Q7")
	MP3_256    = aq(3, "MP3-256")
	AAC_256    = aq(10, "AAC-256")
	AAC_VBR    = aq(12, "AAC-VBR")
	VorbisQ8   = aq(16, "OGG Vorbis Q8")
	MP3_VBR_V0 = aq(2, "MP3-VBR-V0")
	VorbisQ9   = aq(15, "OGG Vorbis Q9")
	MP3_320    = aq(4, "MP3-320")
	AAC_320    = aq(11, "AAC-320")
	VorbisQ10  = aq(14, "OGG Vorbis Q10")
	WAV        = aq(13, "WAV")
	APE        = aq(33, "APE")
	WavPack    = aq(34, "WavPack")
	ALAC       = aq(7, "ALAC")
	FLAC       = aq(6, "FLAC")
	ALAC24     = aq(36, "ALAC 24bit")
	FLAC24     = aq(21, "FLAC 24bit")
)

// Music lists the music qualities in the default ranking order (worst
// first). Unknown (id 0) is shared with video.
var Music = []Quality{
	MP3_96, MP3_128, MP3_160, MP3_192, AAC_192, WMA, VorbisQ5, VorbisQ6, MP3_VBR_V2, VorbisQ7,
	MP3_256, AAC_256, AAC_VBR, VorbisQ8, MP3_VBR_V0, VorbisQ9, MP3_320, AAC_320, VorbisQ10,
	WAV, APE, WavPack, ALAC, FLAC, ALAC24, FLAC24,
}

var musicInfo = map[int]MusicInfo{
	MP3_96.ID: {Codec: "mp3", Kbps: 96}, MP3_128.ID: {Codec: "mp3", Kbps: 128}, MP3_160.ID: {Codec: "mp3", Kbps: 160},
	MP3_192.ID: {Codec: "mp3", Kbps: 192}, MP3_256.ID: {Codec: "mp3", Kbps: 256}, MP3_320.ID: {Codec: "mp3", Kbps: 320},
	MP3_VBR_V2.ID: {Codec: "mp3", Kbps: 190}, MP3_VBR_V0.ID: {Codec: "mp3", Kbps: 245},
	AAC_192.ID: {Codec: "aac", Kbps: 192}, AAC_256.ID: {Codec: "aac", Kbps: 256}, AAC_320.ID: {Codec: "aac", Kbps: 320},
	AAC_VBR.ID: {Codec: "aac", Kbps: 250}, WMA.ID: {Codec: "wma", Kbps: 192},
	VorbisQ5.ID: {Codec: "vorbis", Kbps: 160}, VorbisQ6.ID: {Codec: "vorbis", Kbps: 192}, VorbisQ7.ID: {Codec: "vorbis", Kbps: 224},
	VorbisQ8.ID: {Codec: "vorbis", Kbps: 256}, VorbisQ9.ID: {Codec: "vorbis", Kbps: 320}, VorbisQ10.ID: {Codec: "vorbis", Kbps: 500},
	WAV.ID: {Codec: "wav", Lossless: true}, APE.ID: {Codec: "ape", Lossless: true}, WavPack.ID: {Codec: "wavpack", Lossless: true},
	ALAC.ID: {Codec: "alac", Lossless: true}, FLAC.ID: {Codec: "flac", Lossless: true},
	ALAC24.ID: {Codec: "alac", Lossless: true, BitDepth: 24}, FLAC24.ID: {Codec: "flac", Lossless: true, BitDepth: 24},
}

func init() {
	for _, q := range Music {
		byID[q.ID] = q
		byName[strings.ToLower(q.Name)] = q
	}
	for alias, q := range map[string]Quality{
		"flac 24-bit": FLAC24, "flac24": FLAC24, "flac 24": FLAC24, "alac 24-bit": ALAC24,
		"mp3-v0": MP3_VBR_V0, "mp3 v0": MP3_VBR_V0, "mp3-vbr": MP3_VBR_V0, "mp3-v2": MP3_VBR_V2, "mp3 v2": MP3_VBR_V2,
		"mp3 320": MP3_320, "mp3-8": MP3_96, "ogg vorbis q10": VorbisQ10,
	} {
		byName[alias] = q
	}
}

// IsMusic reports whether id is a music quality.
func IsMusic(id int) bool {
	q, ok := byID[id]
	return ok && q.Source == SourceAudio
}

// MusicInfoOf describes a music quality (zero for others).
func MusicInfoOf(id int) MusicInfo { return musicInfo[id] }

// FromLidarr maps a Lidarr quality (name first, then id) to the catalogue.
func FromLidarr(id int, name string) (Quality, bool) {
	if q, ok := ByName(name); ok && (q.Source == SourceAudio || q.ID == Unknown.ID) {
		return q, true
	}
	if id == 0 {
		return Unknown, true
	}
	q, ok := byID[MusicOffset+id]
	return q, ok
}

// MusicFromStream picks the quality of an audio file from what a tag
// reader or ffprobe reports: codec, bit rate (bits/s), bit depth.
func MusicFromStream(codec string, bitRate int64, bitDepth int) Quality {
	kbps := int((bitRate + 500) / 1000)
	switch strings.ToLower(codec) {
	case "flac":
		if bitDepth > 16 {
			return FLAC24
		}
		return FLAC
	case "alac":
		if bitDepth > 16 {
			return ALAC24
		}
		return ALAC
	case "ape":
		return APE
	case "wavpack", "wv":
		return WavPack
	case "wav", "pcm_s16le", "pcm_s24le", "pcm_s32le":
		return WAV
	case "wma", "wmav2", "wmav1", "wmapro":
		return WMA
	case "mp3":
		return mp3ByRate(kbps)
	case "aac":
		switch {
		case near(kbps, 320) || kbps > 300:
			return AAC_320
		case near(kbps, 256):
			return AAC_256
		case near(kbps, 192):
			return AAC_192
		case kbps > 200:
			return AAC_VBR
		case kbps > 0:
			return AAC_192
		}
	case "vorbis":
		switch {
		case kbps >= 400:
			return VorbisQ10
		case kbps >= 300:
			return VorbisQ9
		case kbps >= 240:
			return VorbisQ8
		case kbps >= 210:
			return VorbisQ7
		case kbps >= 180:
			return VorbisQ6
		case kbps > 0:
			return VorbisQ5
		}
	}
	return Unknown
}

func near(kbps, nominal int) bool { return kbps >= nominal-2 && kbps <= nominal+2 }

// mp3ByRate tells CBR rates (exact) from VBR averages (V0 ≈ 220–275 kbps,
// V2 ≈ 170–219 kbps), as an encoder writes them.
func mp3ByRate(kbps int) Quality {
	for _, c := range []struct {
		rate int
		q    Quality
	}{{320, MP3_320}, {256, MP3_256}, {192, MP3_192}, {160, MP3_160}, {128, MP3_128}, {96, MP3_96}} {
		if near(kbps, c.rate) {
			return c.q
		}
	}
	switch {
	case kbps > 300:
		return MP3_320
	case kbps >= 220:
		return MP3_VBR_V0
	case kbps >= 170:
		return MP3_VBR_V2
	case kbps >= 140:
		return MP3_160
	case kbps >= 110:
		return MP3_128
	case kbps > 0:
		return MP3_96
	}
	return Unknown
}
