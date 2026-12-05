package mediainfo_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

func recorded(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ffprobe", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type subWant struct {
	lang, format string
	forced, hi   bool
}

// TestParseRecorded reads every recording in testdata/ffprobe (written by
// hand in ffprobe's output shape; no real media) and checks its facts.
func TestParseRecorded(t *testing.T) {
	cases := []struct {
		file              string
		container         string
		w, h              int
		resolution, codec string
		depth             int
		hdr               []string
		dv                string
		fps               float64
		audio             []string // each track in words
		main              string
		languages         []string
		commentary        []bool
		subs              []subWant
		durationS         float64
		size              int64
	}{
		{file: "sdr-1080p-h264.json", container: "MKV", w: 1920, h: 1080, resolution: "1080p", codec: "H.264", depth: 8, fps: 23.976,
			audio: []string{"DD+ 5.1"}, main: "DD+ 5.1", languages: []string{"English"}, commentary: []bool{false},
			durationS: 6730.24, size: 6775412480},
		{file: "hdr10-2160p-hevc.json", container: "MKV", w: 3840, h: 1608, resolution: "2160p", codec: "HEVC", depth: 10,
			hdr: []string{"HDR10"}, fps: 23.976,
			audio: []string{"DTS-HD MA 5.1"}, main: "DTS-HD MA 5.1", languages: []string{"English"}, commentary: []bool{false},
			subs:      []subWant{{lang: "en", format: "PGS"}},
			durationS: 7476.438, size: 21155432960},
		{file: "dv-profile5-2160p.json", container: "MKV", w: 3840, h: 2160, resolution: "2160p", codec: "HEVC", depth: 10,
			hdr: []string{"Dolby Vision"}, dv: "5", fps: 23.976,
			audio: []string{"DD+ 5.1 Atmos"}, main: "DD+ 5.1 Atmos", languages: []string{"English"}, commentary: []bool{false},
			subs:      []subWant{{lang: "en", format: "SRT"}, {lang: "en", format: "SRT", hi: true}},
			durationS: 3161.216, size: 6478102528},
		{file: "dv-profile8-2160p.json", container: "MKV", w: 3840, h: 2160, resolution: "2160p", codec: "HEVC", depth: 10,
			hdr: []string{"Dolby Vision", "HDR10"}, dv: "8.1", fps: 23.976,
			audio: []string{"TrueHD 7.1 Atmos", "DD 5.1"}, main: "TrueHD 7.1 Atmos", languages: []string{"English"}, commentary: []bool{false, false},
			subs:      []subWant{{lang: "en", format: "PGS"}, {lang: "en", format: "PGS", forced: true}},
			durationS: 8881.056, size: 74027331584},
		{file: "truehd-atmos-1080p.json", container: "MKV", w: 1920, h: 1080, resolution: "1080p", codec: "H.264", depth: 8, fps: 23.976,
			audio: []string{"TrueHD 7.1 Atmos", "DD 2.0"}, main: "TrueHD 7.1 Atmos", languages: []string{"English"}, commentary: []bool{false, true},
			durationS: 6087.585, size: 26004832256},
		{file: "multi-audio.json", container: "MKV", w: 1920, h: 800, resolution: "1080p", codec: "H.264", depth: 8, fps: 25,
			audio: []string{"DTS-HD MA 5.1", "DD 5.1", "DD 5.1", "AAC 2.0"}, main: "DTS-HD MA 5.1",
			languages: []string{"English", "French", "German"}, commentary: []bool{false, false, false, true},
			subs: []subWant{{lang: "en", format: "SRT", forced: true}, {lang: "en", format: "SRT"}, {lang: "en", format: "SRT", hi: true},
				{lang: "fr", format: "PGS"}, {lang: "de", format: "PGS", forced: true}, {lang: "und", format: "ASS"}},
			durationS: 7124.384, size: 14892113920},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			f, err := mediainfo.Parse(recorded(t, c.file))
			if err != nil {
				t.Fatal(err)
			}
			if f.V != mediainfo.Version || f.Container != c.container || f.Duration != c.durationS || f.Size != c.size {
				t.Errorf("v %d, container %q, duration %v, size %d", f.V, f.Container, f.Duration, f.Size)
			}
			v := f.Video
			if v == nil {
				t.Fatal("no video facts")
			}
			if v.Width != c.w || v.Height != c.h || v.Resolution() != c.resolution || v.Codec != c.codec || v.BitDepth != c.depth ||
				v.FrameRate != c.fps || v.DVProfile != c.dv {
				t.Errorf("video = %+v (%s)", *v, v.Resolution())
			}
			if !reflect.DeepEqual(v.HDR, c.hdr) {
				t.Errorf("hdr = %v, want %v", v.HDR, c.hdr)
			}
			var words []string
			var comm []bool
			for _, a := range f.AudioTracks {
				words = append(words, a.Words())
				comm = append(comm, a.Commentary)
			}
			if !reflect.DeepEqual(words, c.audio) || !reflect.DeepEqual(comm, c.commentary) || f.Audio != len(c.audio) {
				t.Errorf("audio = %v (commentary %v, count %d), want %v", words, comm, f.Audio, c.audio)
			}
			if m, ok := f.MainAudio(); !ok || m.Words() != c.main || !m.Default {
				t.Errorf("main audio = %q (default %v)", m.Words(), m.Default)
			}
			if got := f.AudioLanguages(); !reflect.DeepEqual(got, c.languages) {
				t.Errorf("languages = %v, want %v", got, c.languages)
			}
			var subs []subWant
			for _, s := range f.Subtitles {
				subs = append(subs, subWant{lang: s.Lang, format: mediainfo.SubtitleFormat(s.Codec), forced: s.Forced, hi: s.HI})
			}
			if !reflect.DeepEqual(subs, c.subs) {
				t.Errorf("subtitles = %+v, want %+v", subs, c.subs)
			}
			// What is stored reads back the same.
			f.ProbedAt = 1
			if back := mediainfo.Decode(mediainfo.Encode(f)); mediainfo.Encode(back) != mediainfo.Encode(f) || back.Source() != mediainfo.FromFile {
				t.Errorf("stored facts read back as %+v (source %q)", back, back.Source())
			}
		})
	}
}

// TestBrokenRecording: the broken file's record is ffprobe's stderr and a
// non-zero exit, and the words kept from it say what was wrong.
func TestBrokenRecording(t *testing.T) {
	var rec struct {
		ExitCode       int
		Stdout, Stderr string
	}
	if err := json.Unmarshal(recorded(t, "broken.json"), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.ExitCode == 0 {
		t.Fatal("the broken file should exit non-zero")
	}
	path := "/media/films/Driftwood (2020)/Driftwood (2020).mkv"
	got := mediainfo.ErrorWords(strings.ReplaceAll(rec.Stderr, "{path}", path), path, nil)
	if got != "Invalid data found when processing input" {
		t.Fatalf("words = %q", got)
	}
	// And what ffprobe printed on stdout has no streams.
	f, err := mediainfo.Parse([]byte(rec.Stdout))
	if err != nil || f.Video != nil || f.Audio != 0 {
		t.Fatalf("stdout parsed to %+v, %v", f, err)
	}
}

// TestParseUnknownStaysUnknown: what ffprobe doesn't say isn't guessed.
func TestParseUnknownStaysUnknown(t *testing.T) {
	cases := []struct {
		name, stream string
		check        func(t *testing.T, f mediainfo.Facts)
	}{
		{"no picture size, pixel format or colour", `{"index":0,"codec_type":"video","codec_name":"hevc"}`, func(t *testing.T, f mediainfo.Facts) {
			v := f.Video
			if v.Resolution() != "" || v.BitDepth != 0 || len(v.HDR) != 0 || v.FrameRate != 0 || v.Codec != "HEVC" {
				t.Errorf("video = %+v", *v)
			}
		}},
		{"PQ in BT.709 isn't called HDR10", `{"index":0,"codec_type":"video","codec_name":"hevc","color_transfer":"smpte2084","color_primaries":"bt709"}`,
			func(t *testing.T, f mediainfo.Facts) {
				if len(f.Video.HDR) != 0 {
					t.Errorf("hdr = %v", f.Video.HDR)
				}
			}},
		{"HLG", `{"index":0,"codec_type":"video","codec_name":"hevc","pix_fmt":"yuv420p10le","color_transfer":"arib-std-b67","color_primaries":"bt2020"}`,
			func(t *testing.T, f mediainfo.Facts) {
				if !reflect.DeepEqual(f.Video.HDR, []string{"HLG"}) || f.Video.BitDepth != 10 {
					t.Errorf("video = %+v", *f.Video)
				}
			}},
		{"Dolby Vision 5 tagged PQ still has no HDR10 layer",
			`{"index":0,"codec_type":"video","codec_name":"hevc","color_transfer":"smpte2084","color_primaries":"bt2020",
			  "side_data_list":[{"side_data_type":"DOVI configuration record","dv_profile":5,"dv_bl_signal_compatibility_id":0}]}`,
			func(t *testing.T, f mediainfo.Facts) {
				if !reflect.DeepEqual(f.Video.HDR, []string{"Dolby Vision"}) || f.Video.DVProfile != "5" {
					t.Errorf("video = %+v", *f.Video)
				}
			}},
		{"Dolby Vision 7 on a disc has an HDR10 layer",
			`{"index":0,"codec_type":"video","codec_name":"hevc","color_transfer":"smpte2084","color_primaries":"bt2020",
			  "side_data_list":[{"side_data_type":"DOVI configuration record","dv_profile":7,"dv_bl_signal_compatibility_id":6}]}`,
			func(t *testing.T, f mediainfo.Facts) {
				if !reflect.DeepEqual(f.Video.HDR, []string{"Dolby Vision", "HDR10"}) || f.Video.DVProfile != "7.6" {
					t.Errorf("video = %+v", *f.Video)
				}
			}},
		{"Dolby Vision 8.4 sits on HLG",
			`{"index":0,"codec_type":"video","codec_name":"hevc","color_transfer":"arib-std-b67","color_primaries":"bt2020",
			  "side_data_list":[{"side_data_type":"DOVI configuration record","dv_profile":8,"dv_bl_signal_compatibility_id":4}]}`,
			func(t *testing.T, f mediainfo.Facts) {
				if !reflect.DeepEqual(f.Video.HDR, []string{"Dolby Vision", "HLG"}) || f.Video.DVProfile != "8.4" {
					t.Errorf("video = %+v", *f.Video)
				}
			}},
		{"HDR10+ only when ffprobe says so",
			`{"index":0,"codec_type":"video","codec_name":"hevc","color_transfer":"smpte2084","color_primaries":"bt2020",
			  "side_data_list":[{"side_data_type":"HDR Dynamic Metadata SMPTE2094-40 (HDR10+)"}]}`,
			func(t *testing.T, f mediainfo.Facts) {
				if !reflect.DeepEqual(f.Video.HDR, []string{"HDR10+", "HDR10"}) {
					t.Errorf("hdr = %v", f.Video.HDR)
				}
			}},
		{"DTS:X", `{"index":1,"codec_type":"audio","codec_name":"dts","profile":"DTS-HD MA + DTS:X","channels":8,"channel_layout":"7.1"}`,
			func(t *testing.T, f mediainfo.Facts) {
				if a := f.AudioTracks[0]; a.Words() != "DTS:X 7.1" || a.Lang != "" {
					t.Errorf("audio = %+v (%s)", a, a.Words())
				}
			}},
		{"an audio codec with no layout or count", `{"index":1,"codec_type":"audio","codec_name":"aac"}`, func(t *testing.T, f mediainfo.Facts) {
			if a := f.AudioTracks[0]; a.Words() != "AAC" {
				t.Errorf("audio = %q", a.Words())
			}
		}},
		{"a codec ffprobe names that StayArrwhile doesn't", `{"index":0,"codec_type":"video","codec_name":"prores","width":1280,"height":528}`,
			func(t *testing.T, f mediainfo.Facts) {
				if f.Video.Codec != "PRORES" || f.Video.Resolution() != "720p" {
					t.Errorf("video = %+v", *f.Video)
				}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, err := mediainfo.Parse([]byte(`{"streams":[` + c.stream + `],"format":{}}`))
			if err != nil {
				t.Fatal(err)
			}
			c.check(t, f)
		})
	}
	if _, err := mediainfo.Parse([]byte("not json")); err == nil {
		t.Fatal("garbage should not parse")
	}
}

// TestDecodeOldShapes: rows stored before v0.3.2 still read.
func TestDecodeOldShapes(t *testing.T) {
	// The subtitle service's own shape (v0.1 to v0.3.1).
	old := `{"subtitles":[{"index":2,"lang":"en","codec":"subrip","title":"English"},{"index":3,"lang":"fr","codec":"hdmv_pgs_subtitle","forced":true}],
		"audio":2,"durationS":2612.48,"size":2362232012,"probedAt":1790000000000}`
	f := mediainfo.Decode(old)
	if len(f.Subtitles) != 2 || f.Subtitles[1].Lang != "fr" || !f.Subtitles[1].Forced || f.Audio != 2 || f.Duration != 2612.48 ||
		f.Size != 2362232012 || f.ProbedAt != 1790000000000 {
		t.Fatalf("old subtitle shape = %+v", f)
	}
	if f.Source() != "" || !f.Read() {
		t.Fatalf("an old row has subtitle tracks but no video facts: source %q, read %v", f.Source(), f.Read())
	}
	// Its failed read.
	f = mediainfo.Decode(`{"subtitles":null,"audio":0,"durationS":0,"size":10,"probedAt":5,"probeError":"ffprobe couldn't read the file: Invalid data"}`)
	if f.ProbeError == "" || f.Read() || f.Source() != "" {
		t.Fatalf("old failed read = %+v", f)
	}
	f = mediainfo.Decode(`{"subtitles":[],"audio":0,"durationS":0,"size":10,"probedAt":5,"error":"older wording"}`)
	if f.ProbeError != "older wording" {
		t.Fatalf("the older error field = %+v", f)
	}
	for _, empty := range []string{"", "{}", "null", "[]", `{"reader":"lidarr"}`, "{broken"} {
		if f := mediainfo.Decode(empty); f.Source() != "" || f.Read() || f.Video != nil {
			t.Errorf("Decode(%q) = %+v", empty, f)
		}
	}
}

// TestDecodeArr: Radarr's and Sonarr's mediaInfo, as the *arr import
// stored it, reads as an import's facts.
func TestDecodeArr(t *testing.T) {
	cases := []struct {
		name, raw         string
		resolution, codec string
		depth             int
		hdr               []string
		audio             []string
		languages         []string
		subs              []string
		durationS         float64
	}{
		{name: "a Dolby Vision remux",
			raw: `{"audioBitrate":0,"audioChannels":7.1,"audioCodec":"TrueHD Atmos","audioLanguages":"eng/fre","audioStreamCount":2,
				"videoBitDepth":10,"videoBitrate":0,"videoCodec":"x265","videoFps":23.976,"videoDynamicRange":"HDR","videoDynamicRangeType":"DV HDR10",
				"resolution":"3840x2160","runTime":"2:28:01","scanType":"Progressive","subtitles":"eng/ger"}`,
			resolution: "2160p", codec: "HEVC", depth: 10, hdr: []string{"Dolby Vision", "HDR10"},
			audio: []string{"TrueHD 7.1 Atmos", ""}, languages: []string{"English", "French"}, subs: []string{"en", "de"}, durationS: 8881},
		{name: "the fixture's film", raw: `{"audioChannels":5.1,"audioCodec":"EAC3","videoCodec":"x264","resolution":"1920x1080","runTime":"1:52:10"}`,
			resolution: "1080p", codec: "H.264", audio: []string{"DD+ 5.1"}, languages: []string{}, durationS: 6730},
		{name: "HDR10+ and DTS-X", raw: `{"audioChannels":7.1,"audioCodec":"DTS-X","audioLanguages":"eng","videoCodec":"h265","videoBitDepth":10,
			"videoDynamicRangeType":"HDR10Plus","resolution":"3840x1600","runTime":"1:41:27.5850000","subtitles":""}`,
			resolution: "2160p", codec: "HEVC", depth: 10, hdr: []string{"HDR10+"}, audio: []string{"DTS:X 7.1"}, languages: []string{"English"}, durationS: 6087.585},
		{name: "stereo, plain HDR, nothing else", raw: `{"audioChannels":2,"audioCodec":"AAC","videoDynamicRange":"HDR","videoDynamicRangeType":""}`,
			hdr: []string{"HDR"}, audio: []string{"AAC 2.0"}, languages: []string{}},
		{name: "fields of the wrong type are left out", raw: `{"audioChannels":"lots","audioCodec":7,"videoCodec":"AV1","resolution":"big","runTime":"soon"}`,
			codec: "AV1", languages: []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := mediainfo.Decode(c.raw)
			if f.Source() != mediainfo.FromImport || f.Read() || f.ProbedAt != 0 {
				t.Fatalf("source %q, read %v, probedAt %d", f.Source(), f.Read(), f.ProbedAt)
			}
			v := f.Video
			if v == nil {
				v = &mediainfo.Video{}
			}
			if v.Resolution() != c.resolution || v.Codec != c.codec || v.BitDepth != c.depth || !reflect.DeepEqual(v.HDR, c.hdr) {
				t.Errorf("video = %+v (%s)", *v, v.Resolution())
			}
			var words []string
			for _, a := range f.AudioTracks {
				words = append(words, a.Words())
			}
			if !reflect.DeepEqual(words, c.audio) {
				t.Errorf("audio = %q, want %q", words, c.audio)
			}
			if got := f.AudioLanguages(); !reflect.DeepEqual(got, c.languages) {
				t.Errorf("languages = %v, want %v", got, c.languages)
			}
			var subs []string
			for _, s := range f.Subtitles {
				subs = append(subs, s.Lang)
			}
			if !reflect.DeepEqual(subs, c.subs) {
				t.Errorf("subtitles = %v, want %v", subs, c.subs)
			}
			if f.Duration != c.durationS {
				t.Errorf("duration = %v, want %v", f.Duration, c.durationS)
			}
		})
	}
}

// TestFailedKeepsImportFacts: a read that fails doesn't throw away what
// Radarr knew, and says why it failed.
func TestFailedKeepsImportFacts(t *testing.T) {
	prev := mediainfo.Decode(`{"audioChannels":5.1,"audioCodec":"EAC3","videoCodec":"x264","resolution":"1920x1080","runTime":"1:52:10"}`)
	f := mediainfo.Decode(mediainfo.Encode(mediainfo.Failed(prev, 10, 20, 30, "ffprobe couldn't read the file: Invalid data found when processing input")))
	if f.Source() != mediainfo.FromImport || f.Video == nil || f.Video.Codec != "H.264" || f.ProbeError == "" || f.Size != 10 || f.Mtime != 20 || f.ProbedAt != 30 {
		t.Fatalf("after a failed read = %+v", f)
	}
	// A file's own facts from an earlier read are not kept: the file changed.
	own, _ := mediainfo.Parse(recorded(t, "sdr-1080p-h264.json"))
	own.ProbedAt = 1
	f = mediainfo.Failed(own, 10, 20, 30, "broken")
	if f.Video != nil || f.Source() != "" || f.ProbeError != "broken" {
		t.Fatalf("after a failed re-read = %+v", f)
	}
}

func TestWords(t *testing.T) {
	for in, want := range map[string]string{"subrip": "SRT", "hdmv_pgs_subtitle": "PGS", "ass": "ASS", "dvd_subtitle": "VobSub", ".srt": "SRT", "": "", "weird": ""} {
		if got := mediainfo.SubtitleFormat(in); got != want {
			t.Errorf("SubtitleFormat(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"en": "English", "cy": "Welsh", "und": "", "": ""} {
		if got := mediainfo.LanguageWords(in); got != want {
			t.Errorf("LanguageWords(%q) = %q, want %q", in, got, want)
		}
	}
}
