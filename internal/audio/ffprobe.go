package audio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

// ErrToolMissing means ffprobe isn't installed.
var ErrToolMissing = errors.New("ffprobe isn't installed")

// FFprobe reads a music file with ffprobe, through the runner films and
// episodes use (mediainfo.FFprobe.Run).
type FFprobe struct {
	Path    string        // "" = ffprobe on PATH
	Timeout time.Duration // 0 = 30 s
}

type probeJSON struct {
	Streams []struct {
		CodecType        string            `json:"codec_type"`
		CodecName        string            `json:"codec_name"`
		SampleRate       string            `json:"sample_rate"`
		Channels         int               `json:"channels"`
		BitsPerRawSample string            `json:"bits_per_raw_sample"`
		BitsPerSample    int               `json:"bits_per_sample"`
		SampleFmt        string            `json:"sample_fmt"`
		BitRate          string            `json:"bit_rate"`
		Duration         string            `json:"duration"`
		Tags             map[string]string `json:"tags"`
		Disposition      map[string]int    `json:"disposition"`
	} `json:"streams"`
	Format struct {
		FormatName string            `json:"format_name"`
		Duration   string            `json:"duration"`
		BitRate    string            `json:"bit_rate"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
}

// Read implements Reader.
func (p *FFprobe) Read(ctx context.Context, path string) (Info, error) {
	to := p.Timeout
	if to <= 0 {
		to = 30 * time.Second
	}
	// The one ffprobe runner, shared with films and episodes (v0.3.2).
	out, stderr, err := mediainfo.FFprobe{Path: p.Path, Timeout: to}.Run(ctx, path)
	if errors.Is(err, mediainfo.ErrToolMissing) {
		return Info{}, ErrToolMissing
	}
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = err.Error()
		}
		return Info{}, fmt.Errorf("ffprobe: %s", firstLine(msg))
	}
	return ParseProbe(out)
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

// ParseProbe reads ffprobe's JSON.
func ParseProbe(b []byte) (Info, error) {
	var pj probeJSON
	if err := json.Unmarshal(b, &pj); err != nil {
		return Info{}, fmt.Errorf("read ffprobe output: %w", err)
	}
	info := Info{Reader: "ffprobe"}
	found := false
	for _, s := range pj.Streams {
		if s.CodecType != "audio" {
			continue
		}
		found = true
		info.Codec = codecName(s.CodecName)
		info.SampleRate, _ = strconv.Atoi(s.SampleRate)
		info.Channels = s.Channels
		info.BitDepth, _ = strconv.Atoi(s.BitsPerRawSample)
		if info.BitDepth == 0 {
			info.BitDepth = s.BitsPerSample
		}
		if info.BitDepth == 0 && lossless(info.Codec) {
			switch s.SampleFmt {
			case "s16", "s16p":
				info.BitDepth = 16
			case "s32", "s32p":
				info.BitDepth = 24
			}
		}
		if br, err := strconv.ParseInt(s.BitRate, 10, 64); err == nil {
			info.BitRate = br
		}
		if d := seconds(s.Duration); d > 0 {
			info.DurationMs = d
		}
		for k, v := range s.Tags {
			info.Tags.setTag(k, v)
		}
		break
	}
	if !found {
		return Info{}, fmt.Errorf("no audio stream in the file")
	}
	if d := seconds(pj.Format.Duration); d > 0 {
		info.DurationMs = d
	}
	if info.BitRate == 0 {
		info.BitRate, _ = strconv.ParseInt(pj.Format.BitRate, 10, 64)
	}
	for k, v := range pj.Format.Tags {
		info.Tags.setTag(k, v)
	}
	if !lossless(info.Codec) {
		info.BitDepth = 0
	}
	return info, nil
}

func seconds(s string) int64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 {
		return 0
	}
	return int64(f*1000 + 0.5)
}

func codecName(c string) string {
	switch c {
	case "flac", "mp3", "aac", "alac", "vorbis", "opus", "ape":
		return c
	case "wavpack":
		return "wavpack"
	case "wmav1", "wmav2", "wmapro", "wmalossless":
		return "wma"
	}
	if strings.HasPrefix(c, "pcm_") {
		return "wav"
	}
	return c
}

func lossless(codec string) bool {
	switch codec {
	case "flac", "alac", "ape", "wavpack", "wav":
		return true
	}
	return false
}
