package audio_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

var brightTags = []testfakes.AudioTag{
	{Key: "TITLE", Value: "Saltglass"}, {Key: "ARTIST", Value: "Brightwater"}, {Key: "ALBUMARTIST", Value: "Brightwater"},
	{Key: "ALBUM", Value: "Brightwater"}, {Key: "TRACKNUMBER", Value: "3"}, {Key: "TRACKTOTAL", Value: "11"},
	{Key: "DISCNUMBER", Value: "1/1"}, {Key: "DATE", Value: "2026-11-20"},
	{Key: "MUSICBRAINZ_RELEASEGROUPID", Value: "00000000-0000-4000-8000-000000000203"},
}

func TestNativeFLAC(t *testing.T) {
	p := write(t, "03 - Saltglass.flac", testfakes.FLAC(testfakes.FLACSpec{SampleRate: 96000, BitsPerSample: 24, DurationMs: 251_500, Tags: brightTags}))
	info, err := audio.Native{}.Read(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Codec != "flac" || info.SampleRate != 96000 || info.BitDepth != 24 || info.Channels != 2 || info.DurationMs != 251_500 {
		t.Errorf("stream: %+v", info)
	}
	tg := info.Tags
	if tg.Title != "Saltglass" || tg.Artist != "Brightwater" || tg.Album != "Brightwater" || tg.Track != 3 || tg.TrackTotal != 11 ||
		tg.Disc != 1 || tg.DiscTotal != 1 || tg.Date != "2026-11-20" || tg.MBReleaseGroupID != "00000000-0000-4000-8000-000000000203" {
		t.Errorf("tags: %+v", tg)
	}
}

func TestNativeMP3(t *testing.T) {
	p := write(t, "01 - Tideline.mp3", testfakes.MP3(testfakes.MP3Spec{Kbps: 320, DurationMs: 12_000, Tags: []testfakes.AudioTag{
		{Key: "TIT2", Value: "Tideline"}, {Key: "TPE1", Value: "The Northern Arc"}, {Key: "TALB", Value: "Tidewater"}, {Key: "TRCK", Value: "1/8"},
	}}))
	info, err := audio.Native{}.Read(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Codec != "mp3" || info.SampleRate != 44100 || info.BitRate != 320_000 {
		t.Errorf("stream: %+v", info)
	}
	if info.DurationMs < 11_900 || info.DurationMs > 12_100 {
		t.Errorf("duration %d", info.DurationMs)
	}
	if info.Tags.Title != "Tideline" || info.Tags.Track != 1 || info.Tags.TrackTotal != 8 || info.Tags.Album != "Tidewater" {
		t.Errorf("tags: %+v", info.Tags)
	}
}

func TestParseProbe(t *testing.T) {
	// The shape ffprobe 6 prints for a 24-bit FLAC (format tags as stored,
	// with TRACKNUMBER/DISCNUMBER renamed track/disc).
	js := `{"streams":[{"index":0,"codec_name":"flac","codec_type":"audio","sample_fmt":"s32","sample_rate":"96000","channels":2,
	"bits_per_raw_sample":"24","duration":"251.500000"}],"format":{"format_name":"flac","duration":"251.500000","bit_rate":"2116",
	"tags":{"TITLE":"Saltglass","ARTIST":"Brightwater","album_artist":"Brightwater","ALBUM":"Brightwater","track":"3","TRACKTOTAL":"11",
	"disc":"1/1","DATE":"2026-11-20","MUSICBRAINZ_RELEASEGROUPID":"00000000-0000-4000-8000-000000000203"}}}`
	info, err := audio.ParseProbe([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	if info.Codec != "flac" || info.BitDepth != 24 || info.SampleRate != 96000 || info.DurationMs != 251_500 || info.Tags.Track != 3 ||
		info.Tags.TrackTotal != 11 || info.Tags.Title != "Saltglass" || info.Tags.AlbumArtist != "Brightwater" {
		t.Errorf("%+v", info)
	}
	if _, err := audio.ParseProbe([]byte(`{"streams":[{"codec_type":"video"}],"format":{}}`)); err == nil {
		t.Error("a file without audio must fail")
	}
}

// TestRealTools runs the real ffprobe on a synthetic FLAC (in CI and the
// runtime image; set STAYARR_REQUIRE_TOOLS=1 to make a missing tool fail).
func TestRealTools(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		if os.Getenv("STAYARR_REQUIRE_TOOLS") == "1" {
			t.Fatal("ffprobe is required here but isn't installed")
		}
		t.Skip("ffprobe isn't installed")
	}
	p := write(t, "03 - Saltglass.flac", testfakes.FLAC(testfakes.FLACSpec{SampleRate: 96000, BitsPerSample: 24, DurationMs: 251_500, Tags: brightTags}))
	before, _ := os.ReadFile(p)
	ff := &audio.FFprobe{}
	got, err := ff.Read(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := audio.Native{}.Read(context.Background(), p)
	if got.Codec != want.Codec || got.SampleRate != want.SampleRate || got.BitDepth != want.BitDepth ||
		got.DurationMs/100 != want.DurationMs/100 || got.Tags.Title != want.Tags.Title || got.Tags.Track != want.Tags.Track ||
		got.Tags.TrackTotal != want.Tags.TrackTotal || got.Tags.Album != want.Tags.Album || got.Tags.MBReleaseGroupID != want.Tags.MBReleaseGroupID {
		t.Errorf("ffprobe %+v\nnative  %+v", got, want)
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Error("reading changed the file")
	}
}
