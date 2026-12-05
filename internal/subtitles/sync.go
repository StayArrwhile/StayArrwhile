package subtitles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

// Syncer lines a subtitle up with a video's audio.
type Syncer interface {
	// Sync reads the subtitle at in, aligns it to video and writes the
	// result to out. A non-nil error means out must not be used.
	Sync(ctx context.Context, video, in, out string) error
	// Version reports the tool and version ("" and an error if missing).
	Version(ctx context.Context) (string, error)
}

// Alass runs alass (https://github.com/kaegi/alass): it finds where speech
// is in the audio and moves the subtitle's cues to match, allowing for
// splits such as ad breaks.
//
// Field notes item 58: a sync used to read the whole film at full speed
// through alass's own ffmpeg, two at a time beside Plex. Now ffmpeg first
// takes only the first audio stream, in mono at 8 kHz (all alass listens
// to), into a small local file, reading at GentleReadRate times real time
// when Gentle says so; then alass works on that file. Both run at the
// lowest CPU and I/O priority. The Service runs one sync at a time.
type Alass struct {
	Path    string        // "" = "alass" on PATH
	FFmpeg  string        // ffmpeg ("" = on PATH; missing: alass reads the video itself)
	FFprobe string        // ffprobe for alass to use ("" = on PATH)
	Timeout time.Duration // per sync; 0 = 10 min (30 min when gentle)
	// NoSplit makes alass shift the whole file by one offset.
	NoSplit bool
	// TempDir holds the extracted audio while alass reads it ("" = the
	// system's temp folder).
	TempDir string
	// Gentle paces the audio read (nil = full speed).
	Gentle func(ctx context.Context) bool
}

// GentleReadRate is how many times real time a gentle sync reads a film's
// audio: a two-hour film in about eight minutes.
const GentleReadRate = 15

func (a Alass) bin() string {
	if a.Path != "" {
		return a.Path
	}
	return "alass"
}

func (a Alass) ffmpeg() string {
	if a.FFmpeg != "" {
		return a.FFmpeg
	}
	return "ffmpeg"
}

// Version runs "alass --version".
func (a Alass) Version(ctx context.Context) (string, error) {
	bin, err := exec.LookPath(a.bin())
	if err != nil {
		return "", fmt.Errorf("alass: %w", ErrToolMissing)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").CombinedOutput() //nolint:gosec // fixed tool and arguments
	if err != nil {
		return "", fmt.Errorf("alass --version: %w", err)
	}
	v := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if f := strings.Fields(v); len(f) >= 2 {
		return "alass " + f[len(f)-1], nil
	}
	return v, nil
}

// AudioArgs are ffmpeg's arguments to take video's first audio stream, in
// mono at 8 kHz, into wav: nothing else is decoded. Gentle reads at
// GentleReadRate times real time.
func AudioArgs(video, wav string, gentle bool) []string {
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-threads", "1"}
	if gentle {
		args = append(args, "-readrate", strconv.Itoa(GentleReadRate))
	}
	return append(args, "-i", video, "-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", "1", "-ar", "8000",
		"-c:a", "pcm_s16le", "-f", "wav", "-y", wav)
}

// Sync extracts the audio, then runs "alass <audio> <in> <out>".
func (a Alass) Sync(ctx context.Context, video, in, out string) error {
	bin, err := exec.LookPath(a.bin())
	if err != nil {
		return fmt.Errorf("alass: %w", ErrToolMissing)
	}
	gentle := a.Gentle != nil && a.Gentle(ctx)
	t := a.Timeout
	switch {
	case t != 0:
	case gentle:
		t = 30 * time.Minute
	default:
		t = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()
	ref := video
	if ff, err := exec.LookPath(a.ffmpeg()); err == nil {
		dir, err := os.MkdirTemp(a.TempDir, "stayarr-sync-*")
		if err != nil {
			return fmt.Errorf("make a temp folder for the audio: %w", err)
		}
		defer func() { _ = os.RemoveAll(dir) }()
		wav := filepath.Join(dir, "audio.wav")
		cmd := exec.CommandContext(ctx, ff, AudioArgs(video, wav, gentle)...) //nolint:gosec // library paths, no shell
		if output, err := runLow(cmd); err != nil {
			switch {
			case ctx.Err() == context.DeadlineExceeded:
				return fmt.Errorf("reading the audio took longer than %s and was stopped", t)
			case ctx.Err() != nil:
				return ctx.Err()
			case strings.Contains(output, "matches no streams"):
				return errors.New("the video has no audio stream to sync to")
			}
			return fmt.Errorf("ffmpeg couldn't read the audio: %s", lastLines(output, 2, err))
		}
		ref = wav
	}
	args := []string{}
	if a.NoSplit {
		args = append(args, "--no-split")
	}
	args = append(args, ref, in, out)
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // library paths, no shell
	cmd.Env = os.Environ()
	if a.FFmpeg != "" {
		cmd.Env = append(cmd.Env, "ALASS_FFMPEG_PATH="+a.FFmpeg)
	}
	if a.FFprobe != "" {
		cmd.Env = append(cmd.Env, "ALASS_FFPROBE_PATH="+a.FFprobe)
	}
	if output, err := runLow(cmd); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("alass took longer than %s and was stopped", t)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("alass couldn't sync it: %s", lastLines(output, 2, err))
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		return fmt.Errorf("alass finished but wrote no subtitle")
	}
	return nil
}

// runLow runs cmd at low priority and returns what it printed.
func runLow(cmd *exec.Cmd) (string, error) {
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := mediainfo.StartLow(cmd); err != nil {
		return "", err
	}
	err := cmd.Wait()
	return output.String(), err
}

// lastLines returns the tool's last meaningful lines (its error message),
// without progress bars or Rust's "run with RUST_BACKTRACE=1" hint.
func lastLines(s string, n int, err error) string {
	var keep []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", "\n"), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.ContainsAny(l, "█▏▎▍▌▋▊▉") || strings.HasPrefix(l, "[") && strings.HasSuffix(l, "%") ||
			strings.Contains(l, "RUST_BACKTRACE") {
			continue
		}
		keep = append(keep, l)
	}
	if len(keep) == 0 {
		return err.Error()
	}
	if len(keep) > n {
		keep = keep[len(keep)-n:]
	}
	msg := strings.Join(keep, " · ")
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	return msg
}
