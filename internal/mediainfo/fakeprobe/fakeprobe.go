// Package fakeprobe is the fake ffprobe's brain: for a video file it picks
// a recorded ffprobe answer (testdata/ffprobe) by what the file's name
// says, so development, the integration tests and the e2e suite see
// varied, believable file facts without ffprobe and without real media.
//
// It never opens the file: the answer comes from the name and the size.
//
//	a name containing "Unreadable"      → the broken file (ffprobe fails)
//	2160p remux                         → HEVC, Dolby Vision 8.1 + HDR10, TrueHD 7.1 Atmos
//	2160p with DV / DoVi in the name    → HEVC, Dolby Vision 5, DD+ 5.1 Atmos
//	any other 2160p                     → HEVC, HDR10, DTS-HD MA 5.1
//	1080p remux                         → H.264, TrueHD 7.1 Atmos and a commentary
//	1080p Blu-ray                       → H.264, DTS-HD MA 5.1 English, DD 5.1 French and German
//	anything else (1080p WEB, HDTV, …)  → H.264, SDR, DD+ 5.1 (at 720p, 576p or 480p if the name says so)
//
// Subtitle tracks stay as the fake has always answered (the subtitle tests
// and the e2e suite rely on it): none, except one embedded English SRT
// track for names containing "Kestrel" or "Ferryman". An episode
// (S01E02 in the name) runs 43 minutes 32 seconds.
package fakeprobe

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	ffprobedata "github.com/stayarrwhile/stayarrwhile/testdata/ffprobe"
)

// BrokenMarker in a file's name makes the fake ffprobe fail on it.
const BrokenMarker = "Unreadable"

// VersionLine is what the fake prints for "ffprobe -version".
const VersionLine = "ffprobe version 6.1.2-fake Copyright (c) 2007-2024 the FFmpeg developers"

// Recordings.
const (
	SDR1080     = "sdr-1080p-h264.json"
	HDR10       = "hdr10-2160p-hevc.json"
	DV5         = "dv-profile5-2160p.json"
	DV8         = "dv-profile8-2160p.json"
	Atmos1080   = "truehd-atmos-1080p.json"
	MultiAudio  = "multi-audio.json"
	Broken      = "broken.json"
	episodeSecs = "2612.480000"
)

var episodeRe = regexp.MustCompile(`(?i)\bS\d{1,3}E\d{1,3}\b`)

// Pick names the recording for a file, and the picture height its name
// asks for when that differs from the recording's (0 = as recorded).
func Pick(path string) (recording string, height int) {
	base := filepath.Base(path)
	if strings.Contains(strings.ToLower(base), strings.ToLower(BrokenMarker)) {
		return Broken, 0
	}
	r := parser.Parse(base)
	q := r.Quality.Quality
	if r.Quality.FromExtension {
		q = quality.Unknown // ".mkv" alone says nothing about the picture
	}
	dv := false
	for _, h := range r.HDR {
		dv = dv || h == "DV"
	}
	remux := q.Modifier == quality.ModRemux
	switch {
	case q.Resolution >= 2160 && remux:
		return DV8, 0
	case q.Resolution >= 2160 && dv:
		return DV5, 0
	case q.Resolution >= 2160:
		return HDR10, 0
	case q.Resolution == 1080 && remux:
		return Atmos1080, 0
	case q.Resolution == 1080 && q.Source == quality.SourceBluray:
		return MultiAudio, 0
	case q.Resolution == 720 || q.Resolution == 576 || q.Resolution == 480:
		return SDR1080, q.Resolution
	}
	return SDR1080, 0
}

type brokenRecord struct {
	ExitCode int    `json:"exitCode"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
}

// Run is the fake ffprobe's answer for the video file at path, which is
// size bytes long: what it prints and its exit code.
func Run(path string, size int64) (stdout, stderr string, exit int) {
	name, height := Pick(path)
	raw, err := ffprobedata.FS.ReadFile(name)
	if err != nil {
		return "", fmt.Sprintf("fake ffprobe: %v\n", err), 2
	}
	if name == Broken {
		var b brokenRecord
		if err := json.Unmarshal(raw, &b); err != nil {
			return "", fmt.Sprintf("fake ffprobe: %v\n", err), 2
		}
		return b.Stdout, strings.ReplaceAll(b.Stderr, "{path}", path), b.ExitCode
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Sprintf("fake ffprobe: %v\n", err), 2
	}
	base := filepath.Base(path)
	streams, _ := doc["streams"].([]any)
	kept := make([]any, 0, len(streams)+1)
	for _, s := range streams {
		m, _ := s.(map[string]any)
		if m["codec_type"] == "subtitle" {
			continue // as the fake has always answered: see the package comment
		}
		if d, _ := m["disposition"].(map[string]any); d != nil && d["attached_pic"] == float64(1) {
			continue
		}
		if m["codec_type"] == "video" && height > 0 {
			w := map[int]int{720: 1280, 576: 720, 480: 720}[height]
			m["width"], m["height"], m["coded_width"], m["coded_height"] = w, height, w, height
		}
		m["index"] = len(kept)
		kept = append(kept, m)
	}
	if strings.Contains(base, "Kestrel") || strings.Contains(base, "Ferryman") {
		kept = append(kept, map[string]any{"index": len(kept), "codec_name": "subrip", "codec_long_name": "SubRip subtitle",
			"codec_type": "subtitle", "disposition": map[string]any{"default": 0, "forced": 0, "hearing_impaired": 0},
			"tags": map[string]any{"language": "eng", "title": "English"}})
	}
	doc["streams"] = kept
	format, _ := doc["format"].(map[string]any)
	if format == nil {
		format = map[string]any{}
		doc["format"] = format
	}
	format["filename"] = path
	format["nb_streams"] = len(kept)
	format["size"] = strconv.FormatInt(size, 10)
	if episodeRe.MatchString(base) {
		format["duration"] = episodeSecs
	}
	out, err := json.MarshalIndent(doc, "", "    ")
	if err != nil {
		return "", fmt.Sprintf("fake ffprobe: %v\n", err), 2
	}
	return string(out) + "\n", "", 0
}

// Prober is the fake ffprobe as a mediainfo.Prober, for tests: the same
// answers as the fake binary, without a process. It stats the file and
// never opens it.
type Prober struct {
	mu      sync.Mutex
	missing bool
	calls   []string
	// Before, when set, runs before each read (tests hold a read with it).
	Before func(path string)
}

// SetMissing makes the prober behave as if ffprobe isn't installed.
func (p *Prober) SetMissing(missing bool) {
	p.mu.Lock()
	p.missing = missing
	p.mu.Unlock()
}

// Calls lists the files read so far, in order.
func (p *Prober) Calls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string{}, p.calls...)
}

// Version implements mediainfo.Prober.
func (p *Prober) Version(context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.missing {
		return "", fmt.Errorf("ffprobe: %w", mediainfo.ErrToolMissing)
	}
	return "ffprobe 6.1.2-fake", nil
}

// Probe implements mediainfo.Prober.
func (p *Prober) Probe(ctx context.Context, path string) (mediainfo.Facts, error) {
	p.mu.Lock()
	missing, before := p.missing, p.Before
	p.mu.Unlock()
	if missing {
		return mediainfo.Facts{}, fmt.Errorf("ffprobe: %w", mediainfo.ErrToolMissing)
	}
	if before != nil {
		before(path)
	}
	if err := ctx.Err(); err != nil {
		return mediainfo.Facts{}, err
	}
	p.mu.Lock()
	p.calls = append(p.calls, path)
	p.mu.Unlock()
	st, err := os.Stat(path)
	if err != nil {
		return mediainfo.Facts{}, fmt.Errorf("ffprobe couldn't read the file: No such file or directory")
	}
	stdout, stderr, exit := Run(path, st.Size())
	if exit != 0 {
		return mediainfo.Facts{}, fmt.Errorf("ffprobe couldn't read the file: %s", mediainfo.ErrorWords(stderr, path, nil))
	}
	return mediainfo.Parse([]byte(stdout))
}
