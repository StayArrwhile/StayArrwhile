package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo/fakeprobe"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
)

// Fake ffprobe and alass for development and the e2e suite on machines
// without them (the Docker image has the real ones). "stayarrwhile fakes
// --tools DIR" copies this binary to DIR/ffprobe and DIR/alass; run under
// those names with STAYARR_FAKE_TOOLS=1 it behaves like the tool:
//
//   - ffprobe answers for a video with a recorded ffprobe output chosen by
//     what the file's name says (internal/mediainfo/fakeprobe: a 2160p
//     remux is HEVC with Dolby Vision and TrueHD Atmos, a 1080p WEB-DL is
//     H.264 with DD+ 5.1, a name containing "Unreadable" can't be read…),
//     with no subtitle tracks except an embedded English one for files
//     whose name contains "Kestrel" or "Ferryman";
//   - alass moves every cue 0.42 s earlier, and fails ("no audio stream
//     found") for files whose name contains "Harbour Lights" or "S01E04".
//
// Without STAYARR_FAKE_TOOLS=1 the names mean nothing.

// fakeTool runs the fake named by argv[0], if any, and exits.
func fakeTool() {
	if os.Getenv("STAYARR_FAKE_TOOLS") != "1" {
		return
	}
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	args := os.Args[1:]
	switch name {
	case "ffprobe":
		os.Exit(fakeFFprobe(args))
	case "alass":
		os.Exit(fakeAlass(args))
	case "ffmpeg":
		os.Exit(fakeFFmpeg(args))
	}
}

func fakeFFprobe(args []string) int {
	if len(args) > 0 && args[0] == "-version" {
		fmt.Println(fakeprobe.VersionLine)
		return 0
	}
	if len(args) == 0 {
		return 1
	}
	path := args[len(args)-1]
	st, err := os.Stat(path) //nolint:gosec // dev fake: the path comes from StayArrwhile
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: No such file or directory\n", path)
		return 1
	}
	if parser.IsAudioExtension(filepath.Ext(path)) {
		return fakeProbeAudio(path)
	}
	// A recorded ffprobe answer picked by what the file's name says
	// (v0.3.2; testdata/ffprobe). The file itself is never opened.
	stdout, stderr, exit := fakeprobe.Run(path, st.Size())
	fmt.Print(stdout)
	fmt.Fprint(os.Stderr, stderr)
	return exit
}

// fakeProbeAudio answers for a music file the way ffprobe does, from what
// the native reader finds (phase 8): the stream, the length and the tags.
func fakeProbeAudio(path string) int {
	info, err := audio.Native{}.Read(context.Background(), path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: Invalid data found when processing input\n", path)
		return 1
	}
	t := info.Tags
	tags := map[string]string{"TITLE": t.Title, "ARTIST": t.Artist, "album_artist": t.AlbumArtist, "ALBUM": t.Album, "DATE": t.Date}
	if t.Track > 0 {
		tags["track"] = strconv.Itoa(t.Track)
	}
	if t.TrackTotal > 0 {
		tags["TRACKTOTAL"] = strconv.Itoa(t.TrackTotal)
	}
	if t.Disc > 0 {
		tags["disc"] = strconv.Itoa(t.Disc)
	}
	out := map[string]any{
		"streams": []map[string]any{{"index": 0, "codec_type": "audio", "codec_name": info.Codec, "sample_rate": strconv.Itoa(info.SampleRate),
			"channels": info.Channels, "bits_per_raw_sample": strconv.Itoa(info.BitDepth)}},
		"format": map[string]any{"duration": fmt.Sprintf("%.6f", float64(info.DurationMs)/1000), "bit_rate": strconv.FormatInt(info.BitRate, 10), "tags": tags},
	}
	b, _ := json.Marshal(out)
	fmt.Println(string(b))
	return 0
}

func fakeAlass(args []string) int {
	if len(args) > 0 && args[0] == "--version" {
		fmt.Println("alass-cli 2.0.0-fake")
		return 0
	}
	if len(args) < 3 {
		fmt.Fprintln(os.Stderr, "error: expected <reference> <input> <output>")
		return 2
	}
	video, in, out := args[len(args)-3], args[len(args)-2], args[len(args)-1]
	// The fake ffmpeg's "audio" names the video it came from (v0.3.1).
	if src, ok := fakeAudioSource(video); ok {
		video = src
	}
	time.Sleep(1500 * time.Millisecond) // long enough to see the Subtitles stage
	if base := filepath.Base(video); strings.Contains(base, "Harbour Lights") || strings.Contains(base, "S01E04") {
		fmt.Fprintln(os.Stderr, "error: no audio stream found in reference file")
		return 1
	}
	b, err := os.ReadFile(in) //nolint:gosec // dev fake
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	cues, err := subtitles.ParseSRT(b)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: incorrect subtitle file:", err)
		return 1
	}
	if err := os.WriteFile(out, subtitles.FormatSRT(subtitles.Shift(cues, -420*time.Millisecond)), 0o644); err != nil { //nolint:gosec // dev fake
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// installFakeTools copies this binary into dir as ffprobe, ffmpeg and alass.
func installFakeTools(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	for _, name := range []string{"ffprobe", "ffmpeg", "alass"} {
		if err := copyFile(self, filepath.Join(dir, name+ext)); err != nil {
			return fmt.Errorf("install fake %s: %w", name, err)
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // our own executable
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755) //nolint:gosec // an executable
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// fakeAudioMark starts the fake ffmpeg's "audio" file, followed by the
// video's path, so the fake alass can fail for the same films as before
// v0.3.1, when it read the video itself.
const fakeAudioMark = "STAYARR-FAKE-AUDIO:"

// fakeFFmpeg stands in for "ffmpeg … -i VIDEO … OUT.wav": it writes the
// mark and the video's path to OUT, or fails as ffmpeg does when the video
// isn't there.
func fakeFFmpeg(args []string) int {
	if len(args) > 0 && args[0] == "-version" {
		fmt.Println("ffmpeg version 6.1.2-fake Copyright (c) 2000-2024 the FFmpeg developers")
		return 0
	}
	in := ""
	for i, a := range args {
		if a == "-i" && i+1 < len(args) {
			in = args[i+1]
		}
	}
	if _, err := os.Stat(in); in == "" || err != nil { //nolint:gosec // dev fake: the path comes from StayArrwhile
		fmt.Fprintf(os.Stderr, "%s: No such file or directory\n", in)
		return 1
	}
	if err := os.WriteFile(args[len(args)-1], []byte(fakeAudioMark+in), 0o600); err != nil { //nolint:gosec // dev fake
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// fakeAudioSource reads the video path from a fake ffmpeg's output.
func fakeAudioSource(p string) (string, bool) {
	f, err := os.Open(p) //nolint:gosec // dev fake
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	b := make([]byte, 4096)
	n, _ := io.ReadFull(f, b)
	s := string(b[:n])
	if !strings.HasPrefix(s, fakeAudioMark) {
		return "", false
	}
	return strings.TrimPrefix(s, fakeAudioMark), true
}
