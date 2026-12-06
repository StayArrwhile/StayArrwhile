package api

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	apigen "github.com/stayarrwhile/stayarrwhile/internal/api/gen"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

func recordedFacts(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ffprobe", name))
	if err != nil {
		t.Fatal(err)
	}
	f, err := mediainfo.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	f.ProbedAt = 1790000000000
	return mediainfo.Encode(f)
}

type subW struct {
	lang, format, where string
	forced, hi          bool
}

// TestCopyOf: "your copy" in words from every shape media_files has held:
// the file's own facts, Radarr's and Sonarr's reading, the subtitle
// service's rows from before v0.3.2, and nothing at all (the release name).
func TestCopyOf(t *testing.T) {
	const radarr = `{"audioBitrate":0,"audioChannels":7.1,"audioCodec":"TrueHD Atmos","audioLanguages":"eng/fre","audioStreamCount":2,
		"videoBitDepth":10,"videoCodec":"x265","videoFps":23.976,"videoDynamicRange":"HDR","videoDynamicRangeType":"DV HDR10",
		"resolution":"3840x2160","runTime":"2:28:01","scanType":"Progressive","subtitles":"eng/ger"}`
	const oldSubtitleRow = `{"subtitles":[{"index":2,"lang":"en","codec":"subrip","title":"English"},{"index":3,"lang":"cy","codec":"hdmv_pgs_subtitle","forced":true}],
		"audio":2,"durationS":2612.48,"size":2362232012,"probedAt":1780000000000}`
	sidecars := []dbgen.SubtitleFile{
		{MediaFileID: 7, Lang: "en", Source: "embedded", StreamIndex: 2, Codec: "subrip"}, // already among the file's own tracks
		{MediaFileID: 7, Lang: "cy", Source: "sidecar", Path: "/media/x.cy.srt", Codec: "srt", StreamIndex: -1},
		{MediaFileID: 7, Lang: "en", Hi: 1, Source: "download", Path: "/media/x.en.hi.srt", Codec: "srt", StreamIndex: -1},
	}
	cases := []struct {
		name                             string
		mf                               dbgen.MediaFile
		extras                           copyExtras
		from                             apigen.FileCopyFactsFrom
		source, resolution, codec, audio string
		hdr, languages, tracks           []string
		subs                             []subW
		runtime                          int64
		importedFrom                     string
	}{
		{name: "read from the file: a Dolby Vision remux",
			mf: dbgen.MediaFile{ID: 7, Kind: "film", ItemID: 3, Path: "/media/films/The Long Fetch (2022)/The Long Fetch (2022) [Remux-2160p].mkv",
				QualityID: int64(quality.Remux2160p.ID), MediainfoJson: recordedFacts(t, "dv-profile8-2160p.json"), ProbedAt: 1790000000000,
				SceneName: "The.Long.Fetch.2022.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR", DateAdded: 1789000000000},
			extras: copyExtras{subs: map[int64][]dbgen.SubtitleFile{7: sidecars},
				grabs: map[string]string{"The.Long.Fetch.2022.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR": "Lighthouse"}, arr: "Radarr", arrAt: 1789500000000},
			from: "file", source: "Blu-ray remux", resolution: "2160p", codec: "HEVC", audio: "TrueHD 7.1 Atmos",
			hdr: []string{"Dolby Vision", "HDR10"}, languages: []string{"English"}, tracks: []string{"TrueHD 7.1 Atmos|English|true", "DD 5.1|English|false"},
			subs: []subW{{lang: "English", format: "PGS", where: "embedded"}, {lang: "English", format: "PGS", where: "embedded", forced: true},
				{lang: "Welsh", format: "SRT", where: "sidecar"}, {lang: "English", format: "SRT", where: "sidecar", hi: true}},
			runtime: 8881, importedFrom: "Lighthouse"},
		{name: "read from the file: many tracks",
			mf: dbgen.MediaFile{ID: 8, Kind: "film", ItemID: 4, Path: "/media/films/Tidewrack (2018)/Tidewrack (2018) [Bluray-1080p].mkv",
				QualityID: int64(quality.Bluray1080p.ID), MediainfoJson: recordedFacts(t, "multi-audio.json"), ProbedAt: 1790000000000},
			from: "file", source: "Blu-ray", resolution: "1080p", codec: "H.264", audio: "DTS-HD MA 5.1",
			hdr: []string{}, languages: []string{"English", "French", "German"},
			tracks: []string{"DTS-HD MA 5.1|English|true", "DD 5.1|French|false", "DD 5.1|German|false", "AAC 2.0|English|false"},
			subs: []subW{{lang: "English", format: "SRT", where: "embedded", forced: true}, {lang: "English", format: "SRT", where: "embedded"},
				{lang: "English", format: "SRT", where: "embedded", hi: true}, {lang: "French", format: "PGS", where: "embedded"},
				{lang: "German", format: "PGS", where: "embedded", forced: true}, {lang: "", format: "ASS", where: "embedded"}},
			runtime: 7124},
		{name: "brought over from Radarr, not read yet",
			mf: dbgen.MediaFile{ID: 9, Kind: "film", ItemID: 5, Path: "/media/films/Northlight (2024)/Northlight (2024) [Remux-2160p].mkv",
				QualityID: int64(quality.Remux2160p.ID), MediainfoJson: radarr, SceneName: "Northlight.2024.2160p.UHD.BluRay.REMUX.HEVC-GRP", DateAdded: 1700000000000},
			extras: copyExtras{arr: "Radarr", arrAt: 1789500000000},
			from:   "import", source: "Blu-ray remux", resolution: "2160p", codec: "HEVC", audio: "TrueHD 7.1 Atmos",
			hdr: []string{"Dolby Vision", "HDR10"}, languages: []string{"English", "French"}, tracks: []string{"TrueHD 7.1 Atmos|English|true", "|French|false"},
			subs:    []subW{{lang: "English", where: "embedded"}, {lang: "German", where: "embedded"}},
			runtime: 8881, importedFrom: "Radarr"},
		{name: "brought over from Sonarr with its mediaInfo",
			mf: dbgen.MediaFile{ID: 10, Kind: "episode", ItemID: 2, Path: "/media/tv/Undertow (2025)/Season 01/Undertow - S01E01 - Episode 1 [WEBDL-1080p].mkv",
				QualityID: int64(quality.WEBDL1080p.ID), DateAdded: 1741042800000,
				MediainfoJson: `{"audioChannels":5.1,"audioCodec":"EAC3","audioLanguages":"eng","videoCodec":"h264","videoBitDepth":8,"resolution":"1920x1080","runTime":"43:32","subtitles":""}`},
			extras: copyExtras{arr: "Sonarr", arrAt: 1789500000000},
			from:   "import", source: "WEB-DL", resolution: "1080p", codec: "H.264", audio: "DD+ 5.1",
			hdr: []string{}, languages: []string{"English"}, tracks: []string{"DD+ 5.1|English|true"}, subs: []subW{}, runtime: 2612, importedFrom: "Sonarr"},
		{name: "a file added after the import isn't Radarr's",
			mf: dbgen.MediaFile{ID: 11, Kind: "film", ItemID: 5, Path: "/media/films/Northlight (2024)/Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-NTb.mkv",
				QualityID: int64(quality.WEBDL1080p.ID), MediainfoJson: "{}", DateAdded: 1789900000000, LanguagesJson: `["english","welsh","unknown"]`},
			extras: copyExtras{arr: "Radarr", arrAt: 1789500000000},
			from:   "name", source: "WEB-DL", resolution: "1080p", codec: "H.264", audio: "DD+ 5.1",
			hdr: []string{}, languages: []string{"English", "Welsh"}, tracks: []string{}, subs: []subW{}},
		{name: "the subtitle service's row from before v0.3.2: its tracks, and the name for the rest",
			mf: dbgen.MediaFile{ID: 7, Kind: "episode", ItemID: 2, Path: "/media/tv/Undertow (2025)/Season 02/Undertow - S02E03 - Salt in the Wiring [WEBDL-2160p].mkv",
				QualityID: int64(quality.WEBDL2160p.ID), MediainfoJson: oldSubtitleRow,
				SceneName: "Undertow.S02E03.Salt.in.the.Wiring.2160p.WEB-DL.DV.HDR10.DDP5.1.Atmos.H.265-HARBOUR"},
			extras: copyExtras{subs: map[int64][]dbgen.SubtitleFile{7: sidecars}, grabs: map[string]string{"Some.Other.Release-GRP": "Lighthouse"}},
			from:   "name", source: "WEB-DL", resolution: "2160p", codec: "HEVC", audio: "DD+ 5.1 Atmos",
			hdr: []string{"Dolby Vision", "HDR10"}, languages: []string{}, tracks: []string{},
			subs: []subW{{lang: "English", format: "SRT", where: "embedded"}, {lang: "Welsh", format: "PGS", where: "embedded", forced: true},
				{lang: "Welsh", format: "SRT", where: "sidecar"}, {lang: "English", format: "SRT", where: "sidecar", hi: true}}},
		{name: "a name that says nothing: nothing is made up",
			mf: dbgen.MediaFile{ID: 12, Kind: "film", ItemID: 6, Path: "/media/films/Old Quay (1998)/Old Quay.mkv", QualityID: int64(quality.Bluray720p.ID),
				MediainfoJson: "{}", ProbeError: "ffprobe couldn't read the file: Invalid data found when processing input", ProbedAt: 5},
			from: "name", source: "Blu-ray", hdr: []string{}, languages: []string{}, tracks: []string{}, subs: []subW{}},
		{name: "a read that failed keeps Radarr's facts",
			mf: dbgen.MediaFile{ID: 13, Kind: "film", ItemID: 7, Path: "/media/films/Driftwood (2020)/Driftwood (2020) [Bluray-1080p].mkv", QualityID: int64(quality.Bluray1080p.ID),
				MediainfoJson: mediainfo.Encode(mediainfo.Failed(mediainfo.Decode(`{"audioChannels":5.1,"audioCodec":"DTS-HD MA","videoCodec":"x264","resolution":"1920x800","runTime":"1:40:00"}`),
					10, 20, 30, "ffprobe couldn't read the file: Invalid data found when processing input")),
				ProbedAt: 30, ProbeError: "ffprobe couldn't read the file: Invalid data found when processing input"},
			from: "import", source: "Blu-ray", resolution: "1080p", codec: "H.264", audio: "DTS-HD MA 5.1",
			hdr: []string{}, languages: []string{}, tracks: []string{"DTS-HD MA 5.1||true"}, subs: []subW{}, runtime: 6000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := copyOf(c.mf, true, c.extras)
			if got.FactsFrom != c.from || got.Source != c.source || got.Resolution != c.resolution || got.VideoCodec != c.codec || got.Audio != c.audio ||
				got.RuntimeS != c.runtime || got.ImportedFrom != c.importedFrom {
				t.Errorf("copy = from %q, source %q, %q %q, audio %q, runtime %d, imported from %q", got.FactsFrom, got.Source, got.Resolution,
					got.VideoCodec, got.Audio, got.RuntimeS, got.ImportedFrom)
			}
			if !reflect.DeepEqual(got.Hdr, c.hdr) || !reflect.DeepEqual(got.Languages, c.languages) {
				t.Errorf("hdr %v, languages %v; want %v, %v", got.Hdr, got.Languages, c.hdr, c.languages)
			}
			tracks := []string{}
			for _, a := range got.AudioTracks {
				tracks = append(tracks, a.Format+"|"+a.Language+"|"+map[bool]string{true: "true", false: "false"}[a.Default])
			}
			if !reflect.DeepEqual(tracks, c.tracks) {
				t.Errorf("audio tracks = %v, want %v", tracks, c.tracks)
			}
			subs := []subW{}
			for _, s := range got.Subtitles {
				subs = append(subs, subW{lang: s.Language, format: s.Format, where: string(s.Where), forced: s.Forced, hi: s.Hi})
			}
			if !reflect.DeepEqual(subs, c.subs) {
				t.Errorf("subtitles = %+v, want %+v", subs, c.subs)
			}
			q, _ := quality.ByID(int(c.mf.QualityID))
			if got.FileId != c.mf.ID || got.Quality != q.Name || !got.CutoffMet || got.FileName != filepath.Base(c.mf.Path) ||
				got.Folder != filepath.ToSlash(filepath.Dir(c.mf.Path)) || got.ImportedAt != c.mf.DateAdded ||
				got.ProbedAt != c.mf.ProbedAt || got.ProbeError != c.mf.ProbeError {
				t.Errorf("copy's own fields = %+v", got)
			}
		})
	}
}

func TestSourceWords(t *testing.T) {
	for q, want := range map[quality.Quality]string{
		quality.Remux2160p: "Blu-ray remux", quality.Remux1080p: "Blu-ray remux", quality.Bluray1080p: "Blu-ray", quality.BRDisk: "Blu-ray disc",
		quality.WEBDL2160p: "WEB-DL", quality.WEBRip720p: "WEBRip", quality.HDTV1080p: "HDTV", quality.SDTV: "SDTV", quality.DVD: "DVD",
		quality.DVDR: "DVD remux", quality.RawHD: "Raw HD", quality.Cam: "Cam", quality.Unknown: "",
	} {
		if got := sourceWords(q); got != want {
			t.Errorf("sourceWords(%s) = %q, want %q", q.Name, got, want)
		}
	}
}

// TestCopyAltered: "your copy" says when the release name says the picture
// was upscaled or its frames made up (v0.4.5), from the scene name or, with
// none, the file's name, whatever the file's facts come from.
func TestCopyAltered(t *testing.T) {
	const upscale = "The.Matrix.Reloaded.2003.Open.Matte.2160P.Ai Upscaled.WEB-DL.60FPS.AV1.SDR.EngSubs.DTS5.1.Marjenbo"
	for _, c := range []struct {
		name               string
		mf                 dbgen.MediaFile
		upscaled, interpol bool
	}{
		{"the scene name", dbgen.MediaFile{Kind: "film", Path: "/media/films/The Matrix Reloaded (2003)/The Matrix Reloaded (2003) [WEBDL-2160p].mkv",
			SceneName: upscale, MediainfoJson: "{}"}, true, true},
		{"the file's name", dbgen.MediaFile{Kind: "film", Path: "/media/films/The Matrix Reloaded (2003)/" + upscale + ".mkv", MediainfoJson: "{}"}, true, true},
		{"read from the file", dbgen.MediaFile{Kind: "film", Path: "/media/films/Cars (2006)/Cars (2006) [2160p AI Upscale].mkv",
			MediainfoJson: recordedFacts(t, "hdr10-2160p-hevc.json")}, true, false},
		{"a true copy", dbgen.MediaFile{Kind: "film", Path: "/media/films/Northlight (2024)/Northlight (2024) [WEBDL-2160p].mkv",
			SceneName: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", MediainfoJson: "{}"}, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := copyOf(c.mf, false, copyExtras{})
			if (got.Upscaled != nil && *got.Upscaled) != c.upscaled || (got.Interpolated != nil && *got.Interpolated) != c.interpol {
				t.Errorf("upscaled %v, interpolated %v; want %v, %v", got.Upscaled, got.Interpolated, c.upscaled, c.interpol)
			}
		})
	}
}

// TestCopyAlteredAgreesWithScore: the chips on "your copy" and the file's
// score read a name the same way, film or episode, so a file the page calls
// an upscale (or interpolated) is the one its profile scores down, and an
// episode at 50 fps is neither.
func TestCopyAlteredAgreesWithScore(t *testing.T) {
	formats := decision.DefaultVideoFormats()
	scores := map[int]int{}
	for i := range formats {
		formats[i].ID = i + 1
		if formats[i].Name == decision.FormatUpscaled || formats[i].Name == decision.FormatInterpolated {
			scores[formats[i].ID] = -10000
		}
	}
	dctx := &decision.Context{Profile: decision.Profile{FormatScores: scores}, Formats: formats}
	for _, mf := range []dbgen.MediaFile{
		{Kind: "film", Path: "/media/films/Northlight (2024)/Northlight.2024.1080p.BluRay.60fps.x264-GRP.mkv"},
		{Kind: "film", Path: "/media/films/Northlight (2024)/Northlight (2024).mkv", SceneName: "Northlight.AI.Upscaled.2024.2160p.WEB-DL.x265-GRP"},
		{Kind: "film", Path: "/media/films/Gemini Man (2019)/Gemini.Man.2019.HFR.60fps.2160p.UHD.BluRay.x265-GRP.mkv"},
		{Kind: "film", Path: "/media/films/Upscale Living (2019)/Upscale.Living.2019.1080p.BluRay.x264-GRP.mkv"},
		{Kind: "episode", Path: "/media/tv/Northlight/Season 01/Northlight.S01E01E02.1080p.50fps.WEB-DL.H.264-GRP.mkv"},
		{Kind: "episode", Path: "/media/tv/Northlight/Season 01/Northlight.1x01.1080p.50fps.HDTV.x264-GRP.mkv"},
		{Kind: "episode", Path: "/media/tv/Northlight/Season 02/Northlight.S02E05.The.Upscale.Hotel.720p.HDTV.x264-GRP.mkv"},
		{Kind: "episode", Path: "/media/tv/Northlight/Season 01/Northlight.S01E01.1080p.AI.Upscaled.WEB-DL.H.264-GRP.mkv"},
		{Kind: "episode", Path: "/media/tv/Northlight/Season 01/Northlight.S01E02.1080p.RIFE.WEB-DL.H.264-GRP.mkv"},
	} {
		mf.MediainfoJson = "{}"
		c := copyOf(mf, false, copyExtras{})
		chip := (c.Upscaled != nil && *c.Upscaled) || (c.Interpolated != nil && *c.Interpolated)
		_, score, _ := decision.FileScore(dctx, decision.Item{Kind: map[bool]string{true: "episode", false: "film"}[mf.Kind == "episode"]},
			decision.FileFacts{Title: library.FileTitle(mf.SceneName, mf.Path)})
		if chip != (score < 0) {
			t.Errorf("%s: the page says altered %v, the score is %d", mf.Path, chip, score)
		}
	}
}
