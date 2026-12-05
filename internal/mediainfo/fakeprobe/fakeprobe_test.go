package fakeprobe_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo/fakeprobe"
)

// TestFakeAnswersByName: the fake ffprobe picks a recording by what the
// file's name says, keeps the file's real size, and answers for subtitles
// as it always has.
func TestFakeAnswersByName(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name       string
		recording  string
		resolution string
		codec      string
		hdr        []string
		audio      string
		subs       int
		durationS  float64
	}{
		{"The Long Fetch (2022) [Remux-2160p].mkv", fakeprobe.DV8, "2160p", "HEVC", []string{"Dolby Vision", "HDR10"}, "TrueHD 7.1 Atmos", 0, 8881.056},
		{"Glasswater.2025.2160p.WEB-DL.DV.DDP5.1.Atmos.H.265-FLUX.mkv", fakeprobe.DV5, "2160p", "HEVC", []string{"Dolby Vision"}, "DD+ 5.1 Atmos", 0, 3161.216},
		{"Meridian Line (2023) [Bluray-2160p].mkv", fakeprobe.HDR10, "2160p", "HEVC", []string{"HDR10"}, "DTS-HD MA 5.1", 0, 7476.438},
		{"Harbour Lights (2019) [Remux-1080p].mkv", fakeprobe.Atmos1080, "1080p", "H.264", nil, "TrueHD 7.1 Atmos", 0, 6087.585},
		{"Tidewrack (2018) [Bluray-1080p].mkv", fakeprobe.MultiAudio, "1080p", "H.264", nil, "DTS-HD MA 5.1", 0, 7124.384},
		{"Northlight (2024) [WEBDL-1080p].mkv", fakeprobe.SDR1080, "1080p", "H.264", nil, "DD+ 5.1", 0, 6730.24},
		{"Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv", fakeprobe.SDR1080, "1080p", "H.264", nil, "DD+ 5.1", 0, 2612.48},
		{"Old Quay (1998) [HDTV-720p].mkv", fakeprobe.SDR1080, "720p", "H.264", nil, "DD+ 5.1", 0, 6730.24},
		{"Old Quay (1998) [DVD].mkv", fakeprobe.SDR1080, "480p", "H.264", nil, "DD+ 5.1", 0, 6730.24},
		{"A film with nothing in its name.mkv", fakeprobe.SDR1080, "1080p", "H.264", nil, "DD+ 5.1", 0, 6730.24},
		// The embedded English track the subtitle tests and the e2e suite rely on.
		{"Kestrel (2023) [Bluray-1080p].mkv", fakeprobe.MultiAudio, "1080p", "H.264", nil, "DTS-HD MA 5.1", 1, 7124.384},
		{"Ferryman (2024) [WEBDL-1080p].mkv", fakeprobe.SDR1080, "1080p", "H.264", nil, "DD+ 5.1", 1, 6730.24},
	}
	p := &fakeprobe.Prober{}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, _ := fakeprobe.Pick(c.name); got != c.recording {
				t.Fatalf("recording = %s, want %s", got, c.recording)
			}
			path := filepath.Join(dir, c.name)
			body := []byte(strings.Repeat("x", 100+i))
			if err := os.WriteFile(path, body, 0o600); err != nil {
				t.Fatal(err)
			}
			f, err := p.Probe(context.Background(), path)
			if err != nil {
				t.Fatal(err)
			}
			if f.Video.Resolution() != c.resolution || f.Video.Codec != c.codec || !reflect.DeepEqual(f.Video.HDR, c.hdr) {
				t.Errorf("video = %+v (%s)", *f.Video, f.Video.Resolution())
			}
			if m, _ := f.MainAudio(); m.Words() != c.audio {
				t.Errorf("audio = %q, want %q", m.Words(), c.audio)
			}
			if len(f.Subtitles) != c.subs || f.Duration != c.durationS || f.Size != int64(len(body)) {
				t.Errorf("subtitles %d, duration %v, size %d", len(f.Subtitles), f.Duration, f.Size)
			}
			if c.subs == 1 && (f.Subtitles[0].Lang != "en" || f.Subtitles[0].Codec != "subrip" || f.Subtitles[0].Title != "English") {
				t.Errorf("subtitle = %+v", f.Subtitles[0])
			}
			// The file wasn't touched.
			if b, _ := os.ReadFile(path); string(b) != string(body) {
				t.Error("the fake changed the file")
			}
		})
	}
}

func TestFakeBrokenAndMissing(t *testing.T) {
	dir := t.TempDir()
	p := &fakeprobe.Prober{}
	path := filepath.Join(dir, "Unreadable Tide (2020) [WEBDL-1080p].mkv")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := p.Probe(context.Background(), path)
	if err == nil || err.Error() != "ffprobe couldn't read the file: Invalid data found when processing input" {
		t.Fatalf("broken file: %v", err)
	}
	if _, err := p.Probe(context.Background(), filepath.Join(dir, "gone.mkv")); err == nil || errors.Is(err, mediainfo.ErrToolMissing) {
		t.Fatalf("missing file: %v", err)
	}
	p.SetMissing(true)
	if _, err := p.Probe(context.Background(), path); !errors.Is(err, mediainfo.ErrToolMissing) {
		t.Fatalf("missing tool: %v", err)
	}
	if _, err := p.Version(context.Background()); !errors.Is(err, mediainfo.ErrToolMissing) {
		t.Fatalf("missing tool's version: %v", err)
	}
	if got := len(p.Calls()); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
}
