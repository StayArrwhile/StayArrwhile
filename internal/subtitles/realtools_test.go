package subtitles

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestRealTools runs the real ffprobe, ffmpeg and alass on synthetic media
// made here (never a library file). It is skipped where they aren't
// installed, unless STAYARR_REQUIRE_TOOLS=1 (the CI image sets it).
func TestRealTools(t *testing.T) {
	for _, tool := range []string{"ffprobe", "ffmpeg", "alass"} {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("STAYARR_REQUIRE_TOOLS") == "1" {
				t.Fatalf("%s isn't installed but STAYARR_REQUIRE_TOOLS=1", tool)
			}
			t.Skipf("%s isn't installed", tool)
		}
	}
	t.Setenv("STAYARR_FAKE_TOOL", "")
	ctx := context.Background()

	// alass lines a subtitle 2 s early up with the speech in the audio.
	res := SelfCheck(ctx, FFprobe{}, Alass{})
	if !res.OK {
		t.Fatalf("self-check: %+v", res)
	}
	t.Logf("self-check: %s, %s, moved by %d ms in %d ms", res.FFprobe, res.Sync, res.OffsetMs, res.ElapsedMs)

	// An MKV with an embedded English track, muxed by ffmpeg: ffprobe sees it.
	dir := t.TempDir()
	cues := speechCues()
	wav, srt, mkv := filepath.Join(dir, "a.wav"), filepath.Join(dir, "s.srt"), filepath.Join(dir, "Salt in the Wiring.mkv")
	if err := WriteSpeechWAV(wav, cues, speechLength(cues)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srt, FormatSRT(cues), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-y", "-i", wav, "-i", srt, "-map", "0:a", "-map", "1:s",
		"-c:a", "aac", "-c:s", "srt", "-metadata:s:s:0", "language=eng", "-disposition:s:0", "default", mkv).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	p, err := FFprobe{}.Probe(ctx, mkv)
	if err != nil || p.Audio != 1 || len(p.Subtitles) != 1 || p.Subtitles[0].Lang != "en" || p.Subtitles[0].Codec != "subrip" {
		t.Fatalf("probe = %+v, %v", p, err)
	}

	// The MKV works as alass's reference too, its audio taken gently by
	// ffmpeg first (item 58: one stream, mono, 8 kHz, at -readrate 15).
	early := filepath.Join(dir, "early.srt")
	_ = os.WriteFile(early, FormatSRT(Shift(cues, -SelfCheckShift)), 0o600)
	synced := filepath.Join(dir, "synced.srt")
	gentle := Alass{Gentle: func(context.Context) bool { return true }}
	if err := gentle.Sync(ctx, mkv, early, synced); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(synced)
	after, _ := ParseSRT(b)
	if off := MedianOffset(Shift(cues, -SelfCheckShift), after); off < 1600*time.Millisecond || off > 2400*time.Millisecond {
		t.Fatalf("offset against the MKV = %v", off)
	}

	// A file with no audio: alass fails, in words.
	junk := filepath.Join(dir, "noaudio.mkv")
	_ = os.WriteFile(junk, make([]byte, 200_000), 0o600)
	if err := (Alass{}).Sync(ctx, junk, early, filepath.Join(dir, "x.srt")); err == nil {
		t.Fatal("alass synced against a file with no audio")
	} else {
		t.Logf("no audio: %v", err)
	}
	if _, err := (FFprobe{}).Probe(ctx, junk); err == nil {
		t.Fatal("ffprobe read a junk file")
	}
}
