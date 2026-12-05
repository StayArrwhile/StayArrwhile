package mediainfo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Prober reads a video file's streams. It only reads: nothing is written
// beside the file or anywhere else.
type Prober interface {
	Probe(ctx context.Context, path string) (Facts, error)
	// Version reports the tool and version ("" and an error if missing).
	Version(ctx context.Context) (string, error)
}

// ErrToolMissing means the tool (ffprobe, or the subtitle sync tool) isn't
// installed.
var ErrToolMissing = errors.New("not installed")

// FFprobe runs the ffprobe binary: "ffprobe -v error -print_format json
// -show_format -show_streams -- FILE". ffprobe opens the file read-only.
type FFprobe struct {
	Path    string        // "" = "ffprobe" on PATH (STAYARR_FFPROBE names another)
	Timeout time.Duration // per file; 0 = 60 s
}

func (p FFprobe) bin() string {
	if p.Path != "" {
		return p.Path
	}
	return "ffprobe"
}

func (p FFprobe) timeout() time.Duration {
	if p.Timeout > 0 {
		return p.Timeout
	}
	return 60 * time.Second
}

// Version runs "ffprobe -version".
func (p FFprobe) Version(ctx context.Context) (string, error) {
	bin, err := exec.LookPath(p.bin())
	if err != nil {
		return "", fmt.Errorf("ffprobe: %w", ErrToolMissing)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-version").Output() //nolint:gosec // fixed tool and arguments
	if err != nil {
		return "", fmt.Errorf("ffprobe -version: %w", err)
	}
	line, _, _ := strings.Cut(string(out), "\n")
	// "ffprobe version 6.1.2 Copyright (c) 2007-2024 the FFmpeg developers"
	f := strings.Fields(line)
	if len(f) >= 3 && f[1] == "version" {
		return "ffprobe " + f[2], nil
	}
	return strings.TrimSpace(line), nil
}

// Probe runs ffprobe on path and reads its video, audio and subtitle
// streams. The error is in plain words; errors.Is(err, ErrToolMissing)
// when ffprobe isn't installed.
func (p FFprobe) Probe(ctx context.Context, path string) (Facts, error) {
	out, stderr, err := p.Run(ctx, path)
	switch {
	case errors.Is(err, ErrToolMissing):
		return Facts{}, err
	case errors.Is(err, context.DeadlineExceeded):
		return Facts{}, fmt.Errorf("ffprobe couldn't read the file: it took longer than %d seconds", int(p.timeout().Seconds()))
	case err != nil:
		return Facts{}, fmt.Errorf("ffprobe couldn't read the file: %s", ErrorWords(stderr, path, err))
	}
	return Parse(out)
}

// Run is the one place ffprobe is run on a file (films, episodes and
// music): "ffprobe -v error -print_format json -show_format -show_streams
// -- FILE". It returns what ffprobe printed. The error wraps ErrToolMissing
// when ffprobe isn't installed and context.DeadlineExceeded when it took
// longer than Timeout; otherwise stderr says why it failed.
func (p FFprobe) Run(ctx context.Context, path string) (stdout []byte, stderr string, err error) {
	bin, err := exec.LookPath(p.bin())
	if err != nil {
		return nil, "", fmt.Errorf("ffprobe: %w", ErrToolMissing)
	}
	t := p.timeout()
	low := lowPriority(ctx)
	ctx, cancel := context.WithTimeout(ctx, t)
	defer cancel()
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", "--", path) //nolint:gosec // path is a library file
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if low {
		err = StartLow(cmd)
	} else {
		err = cmd.Start()
	}
	if err == nil {
		err = cmd.Wait()
	}
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, errOut.String(), fmt.Errorf("took longer than %d seconds: %w", int(t.Seconds()), context.DeadlineExceeded)
	}
	return out.Bytes(), errOut.String(), err
}

type lowPriorityKey struct{}

// LowPriority marks a context so that ffprobe runs started with it are at
// the lowest CPU priority and in the idle I/O class (StartLow): "Read file
// details" uses it, so Plex and the rest of the box come first.
func LowPriority(ctx context.Context) context.Context {
	return context.WithValue(ctx, lowPriorityKey{}, true)
}

func lowPriority(ctx context.Context) bool {
	low, _ := ctx.Value(lowPriorityKey{}).(bool)
	return low
}

// ErrorWords is the useful part of what ffprobe printed when it failed:
// "…/file.mkv: Invalid data found when processing input" becomes "Invalid
// data found when processing input".
func ErrorWords(stderr, path string, err error) string {
	msg := strings.TrimSpace(stderr)
	if i := strings.LastIndex(msg, "\n"); i >= 0 {
		msg = strings.TrimSpace(msg[i+1:]) // the last line says what stopped it
	}
	if i := strings.LastIndex(msg, ": "); i >= 0 && path != "" && strings.Contains(msg, path) {
		msg = msg[i+2:]
	}
	if msg == "" && err != nil {
		msg = err.Error()
	}
	return msg
}

type ffStream struct {
	Index            int               `json:"index"`
	CodecType        string            `json:"codec_type"`
	CodecName        string            `json:"codec_name"`
	Profile          string            `json:"profile"`
	Width            int               `json:"width"`
	Height           int               `json:"height"`
	PixFmt           string            `json:"pix_fmt"`
	BitsPerRawSample string            `json:"bits_per_raw_sample"`
	ColorTransfer    string            `json:"color_transfer"`
	ColorPrimaries   string            `json:"color_primaries"`
	AvgFrameRate     string            `json:"avg_frame_rate"`
	RFrameRate       string            `json:"r_frame_rate"`
	Channels         int               `json:"channels"`
	ChannelLayout    string            `json:"channel_layout"`
	Tags             map[string]string `json:"tags"`
	Disposition      map[string]int    `json:"disposition"`
	SideData         []ffSideData      `json:"side_data_list"`
}

type ffSideData struct {
	Type          string `json:"side_data_type"`
	DVProfile     *int   `json:"dv_profile"`
	DVBLCompatID  *int   `json:"dv_bl_signal_compatibility_id"`
	ELPresentFlag *int   `json:"el_present_flag"`
}

func (s ffStream) tag(k string) string {
	for key, v := range s.Tags {
		if strings.EqualFold(key, k) {
			return v
		}
	}
	return ""
}

// Parse reads "ffprobe -print_format json -show_format -show_streams".
// Size and ProbedAt are the caller's to set (Size comes back as ffprobe
// reported it).
func Parse(b []byte) (Facts, error) {
	var raw struct {
		Streams []ffStream `json:"streams"`
		Format  struct {
			FormatName string `json:"format_name"`
			Duration   string `json:"duration"`
			Size       string `json:"size"`
		} `json:"format"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return Facts{}, fmt.Errorf("read ffprobe output: %w", err)
	}
	f := Facts{V: Version, Container: containerWords(raw.Format.FormatName)}
	f.Duration, _ = strconv.ParseFloat(raw.Format.Duration, 64)
	f.Size, _ = strconv.ParseInt(raw.Format.Size, 10, 64)
	for _, s := range raw.Streams {
		switch s.CodecType {
		case "video":
			// Cover art and thumbnails are "video" streams too.
			if s.Disposition["attached_pic"] == 1 || s.Disposition["timed_thumbnails"] == 1 || f.Video != nil {
				continue
			}
			f.Video = videoFacts(s)
		case "audio":
			f.Audio++
			f.AudioTracks = append(f.AudioTracks, audioFacts(s))
		case "subtitle":
			t := Track{Index: s.Index, Codec: s.CodecName, Title: s.tag("title"), Default: s.Disposition["default"] == 1}
			t.Lang = Normalize(s.tag("language"))
			if t.Lang == "" {
				t.Lang = "und"
			}
			title := strings.ToLower(t.Title)
			t.Forced = s.Disposition["forced"] == 1 || strings.Contains(title, "forced")
			t.HI = s.Disposition["hearing_impaired"] == 1 || strings.Contains(title, "sdh") ||
				strings.Contains(title, "hearing") || strings.Contains(title, "(cc)")
			f.Subtitles = append(f.Subtitles, t)
		}
	}
	return f, nil
}

func videoFacts(s ffStream) *Video {
	v := &Video{Width: s.Width, Height: s.Height, Codec: VideoCodecWords(s.CodecName), BitDepth: bitDepth(s), FrameRate: frameRate(s)}
	pq := strings.EqualFold(s.ColorTransfer, "smpte2084")
	hlg := strings.EqualFold(s.ColorTransfer, "arib-std-b67")
	// PQ in BT.2020 is HDR10. PQ with the primaries left out still counts;
	// PQ with other primaries is something else, and isn't named.
	prim := strings.ToLower(s.ColorPrimaries)
	hdr10 := pq && (prim == "bt2020" || prim == "" || prim == "unknown")
	dv, plus := false, false
	for _, sd := range s.SideData {
		typ := strings.ToLower(sd.Type)
		switch {
		case strings.Contains(typ, "dovi configuration"):
			dv = true
			if sd.DVProfile != nil {
				v.DVProfile = strconv.Itoa(*sd.DVProfile)
				// Profiles 7 and 8 say what the base layer is; 5 has none
				// a non-Dolby player can show.
				if sd.DVBLCompatID != nil && *sd.DVBLCompatID > 0 {
					v.DVProfile += "." + strconv.Itoa(*sd.DVBLCompatID)
				}
			}
			if sd.DVBLCompatID != nil {
				switch *sd.DVBLCompatID {
				case 0:
					// No compatible base layer (profile 5): Dolby Vision only,
					// whatever the stream's colour tags say.
					hdr10, hlg = false, false
				case 1, 6:
					hdr10 = true
				case 4:
					hlg = true
				case 2:
					hdr10, hlg = false, false // an SDR base layer
				}
			}
		case strings.Contains(typ, "smpte2094-40") || strings.Contains(typ, "hdr10+"):
			plus = true
		}
	}
	if dv {
		v.HDR = append(v.HDR, "Dolby Vision")
	}
	if plus {
		v.HDR = append(v.HDR, "HDR10+")
	}
	if hdr10 {
		v.HDR = append(v.HDR, "HDR10")
	}
	if hlg {
		v.HDR = append(v.HDR, "HLG")
	}
	return v
}

func bitDepth(s ffStream) int {
	if n, err := strconv.Atoi(s.BitsPerRawSample); err == nil && n > 0 {
		return n
	}
	// "yuv420p10le", "yuv422p12be", "p010le"; plain "yuv420p" is 8-bit.
	pf := strings.ToLower(s.PixFmt)
	for _, d := range []int{16, 14, 12, 10, 9} {
		ds := strconv.Itoa(d)
		if strings.HasSuffix(pf, "p"+ds+"le") || strings.HasSuffix(pf, "p"+ds+"be") || strings.HasSuffix(pf, "p"+ds) {
			return d
		}
	}
	switch pf {
	case "p010le", "p010be":
		return 10
	case "yuv420p", "yuvj420p", "yuv422p", "yuvj422p", "yuv444p", "yuvj444p", "nv12", "yuv410p", "yuv411p":
		return 8
	}
	return 0
}

func frameRate(s ffStream) float64 {
	for _, r := range []string{s.AvgFrameRate, s.RFrameRate} {
		num, den, ok := strings.Cut(r, "/")
		n, err1 := strconv.ParseFloat(num, 64)
		d := 1.0
		var err2 error
		if ok {
			d, err2 = strconv.ParseFloat(den, 64)
		}
		if err1 != nil || err2 != nil || n <= 0 || d <= 0 {
			continue
		}
		return math.Round(n/d*1000) / 1000
	}
	return 0
}

func audioFacts(s ffStream) AudioTrack {
	a := AudioTrack{Index: s.Index, Channels: s.Channels, Layout: layoutWords(s.ChannelLayout, s.Channels),
		Lang: Normalize(s.tag("language")), Title: s.tag("title"), Default: s.Disposition["default"] == 1}
	profile := strings.ToLower(s.Profile)
	a.Codec = AudioCodecWords(s.CodecName, s.Profile)
	a.Atmos = strings.Contains(profile, "atmos")
	a.DTSX = strings.Contains(profile, "dts:x")
	a.Commentary = s.Disposition["comment"] == 1 || strings.Contains(strings.ToLower(a.Title), "commentary")
	return a
}

// VideoCodecWords names an ffprobe video codec the way people do. A codec
// it doesn't know is given as ffprobe names it, in capitals.
func VideoCodecWords(codec string) string {
	switch strings.ToLower(codec) {
	case "":
		return ""
	case "hevc", "h265":
		return "HEVC"
	case "h264", "avc":
		return "H.264"
	case "av1":
		return "AV1"
	case "mpeg2video":
		return "MPEG-2"
	case "mpeg1video":
		return "MPEG-1"
	case "mpeg4", "msmpeg4v3", "msmpeg4v2":
		return "MPEG-4"
	case "vc1", "wmv3":
		return "VC-1"
	case "vp9":
		return "VP9"
	case "vp8":
		return "VP8"
	case "vvc", "h266":
		return "VVC"
	case "theora":
		return "Theora"
	}
	return strings.ToUpper(codec)
}

// AudioCodecWords names an ffprobe audio codec and profile the way people
// do: TrueHD, DD+, DD, DTS-HD MA, DTS, AAC…
func AudioCodecWords(codec, profile string) string {
	p := strings.ToLower(profile)
	switch c := strings.ToLower(codec); c {
	case "":
		return ""
	case "truehd":
		return "TrueHD"
	case "mlp":
		return "MLP"
	case "eac3":
		return "DD+"
	case "ac3":
		return "DD"
	case "dts":
		switch {
		case strings.Contains(p, "dts-hd ma"):
			return "DTS-HD MA"
		case strings.Contains(p, "dts-hd hra"):
			return "DTS-HD HRA"
		case strings.Contains(p, "dts-es"):
			return "DTS-ES"
		case strings.Contains(p, "express"):
			return "DTS Express"
		}
		return "DTS"
	case "aac", "aac_latm":
		return "AAC"
	case "flac":
		return "FLAC"
	case "opus":
		return "Opus"
	case "vorbis":
		return "Vorbis"
	case "mp3":
		return "MP3"
	case "mp2":
		return "MP2"
	case "alac":
		return "ALAC"
	case "wmav1", "wmav2", "wmapro", "wmalossless":
		return "WMA"
	default:
		if strings.HasPrefix(c, "pcm_") {
			return "PCM"
		}
		return strings.ToUpper(codec)
	}
}

// layoutWords is "7.1", "5.1", "2.0"… from ffprobe's channel_layout, or
// from the channel count when the layout isn't given. "" when neither says.
func layoutWords(layout string, channels int) string {
	l := strings.ToLower(layout)
	if i := strings.IndexByte(l, '('); i > 0 {
		l = l[:i] // "5.1(side)", "7.1(wide)"
	}
	switch l {
	case "mono":
		return "1.0"
	case "stereo", "downmix":
		return "2.0"
	case "quad":
		return "4.0"
	case "hexagonal":
		return "6.0"
	case "octagonal":
		return "8.0"
	case "2.1", "3.0", "3.1", "4.0", "4.1", "5.0", "5.1", "6.0", "6.1", "7.0", "7.1", "5.1.2", "5.1.4", "7.1.2", "7.1.4":
		return l
	}
	switch channels {
	case 1:
		return "1.0"
	case 2:
		return "2.0"
	case 6:
		return "5.1"
	case 7:
		return "6.1"
	case 8:
		return "7.1"
	}
	return ""
}

func containerWords(formatName string) string {
	n := strings.ToLower(formatName)
	has := func(s string) bool {
		for _, part := range strings.Split(n, ",") {
			if part == s {
				return true
			}
		}
		return false
	}
	switch {
	case n == "":
		return ""
	case has("matroska"):
		return "MKV"
	case has("mp4"), has("mov"):
		return "MP4"
	case has("avi"):
		return "AVI"
	case has("mpegts"):
		return "TS"
	case has("mpeg"):
		return "MPEG"
	case has("asf"):
		return "WMV"
	case has("flv"):
		return "FLV"
	case has("ogg"):
		return "OGG"
	}
	first, _, _ := strings.Cut(n, ",")
	return strings.ToUpper(first)
}
