package subtitles

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"time"
)

// Self-check: prove ffprobe and the sync tool work on this machine without
// touching any library file. It writes a short WAV of speech-like sound in
// a temp folder, a subtitle whose cues are early by Shift, and asks alass to
// line them up.

// SelfCheckShift is how early the test subtitle starts.
const SelfCheckShift = 2 * time.Second

// SelfCheckResult says what happened.
type SelfCheckResult struct {
	FFprobe     string `json:"ffprobe"`
	Sync        string `json:"sync"`
	AudioFound  bool   `json:"audioFound"`
	OffsetMs    int64  `json:"offsetMs"` // what alass moved the cues by (want ≈ +2000)
	OK          bool   `json:"ok"`
	Problem     string `json:"problem,omitempty"`
	ElapsedMs   int64  `json:"elapsedMs"`
	ExpectedMs  int64  `json:"expectedMs"`
	ToleranceMs int64  `json:"toleranceMs"`
}

// speechCues are the test lines: when "someone speaks" in the audio. The
// lengths and gaps are irregular, so there's only one way to line them up.
func speechCues() []Cue {
	lengths := []int{1300, 2100, 900, 1700, 2600, 1100, 1500, 2300, 800, 1900}
	gaps := []int{1600, 3700, 1200, 2900, 1900, 4400, 1400, 2500, 3300, 0}
	var cues []Cue
	at := 3 * time.Second
	for i, l := range lengths {
		d := time.Duration(l) * time.Millisecond
		cues = append(cues, Cue{Start: at, End: at + d, Text: fmt.Sprintf("Line %d", i+1)})
		at += d + time.Duration(gaps[i])*time.Millisecond
	}
	return cues
}

// speechLength is how long the test audio runs: past the last line.
func speechLength(cues []Cue) time.Duration { return cues[len(cues)-1].End + 3*time.Second }

// WriteSpeechWAV writes 16 kHz mono 16-bit PCM: a voiced sound (harmonics
// of 140 Hz shaped like a vowel, in syllables) during each cue, near
// silence between them.
func WriteSpeechWAV(path string, cues []Cue, length time.Duration) error {
	const rate = 16000
	n := int(length.Seconds() * rate)
	samples := make([]int16, n)
	rng := rand.New(rand.NewPCG(7, 11)) //nolint:gosec // test signal, not security
	formant := func(f float64) float64 {
		g := 0.0
		for _, c := range [][2]float64{{700, 130}, {1220, 170}, {2600, 250}} {
			x := (f - c[0]) / c[1]
			g += math.Exp(-x * x)
		}
		return g + 0.05
	}
	for i := range samples {
		t := float64(i) / rate
		v := rng.NormFloat64() * 0.0005 // room tone
		for _, c := range cues {
			if t < c.Start.Seconds() || t > c.End.Seconds() {
				continue
			}
			rel := t - c.Start.Seconds()
			f0 := 140 + 12*math.Sin(2*math.Pi*0.7*t)
			env := 0.55 + 0.45*math.Sin(2*math.Pi*4.2*rel-math.Pi/2) // syllables
			s := 0.0
			for k := 1; k*int(f0) < 3800; k++ {
				f := float64(k) * f0
				s += formant(f) * math.Sin(2*math.Pi*f*t+float64(k)) / math.Sqrt(float64(k))
			}
			v += 0.12*env*s + rng.NormFloat64()*0.01
		}
		samples[i] = int16(max(-1, min(1, v)) * 32000)
	}
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+2*n)) //nolint:gosec // short test file
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate * 2), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(2*n)) //nolint:gosec // short test file
	_ = binary.Write(&b, binary.LittleEndian, samples)
	return os.WriteFile(path, b.Bytes(), 0o600)
}

// SelfCheck runs ffprobe and the sync tool on generated media in a temp
// folder (removed afterwards).
func SelfCheck(ctx context.Context, prober Prober, syncer Syncer) (res SelfCheckResult) {
	res = SelfCheckResult{ExpectedMs: SelfCheckShift.Milliseconds(), ToleranceMs: 400}
	start := time.Now()
	defer func() { res.ElapsedMs = time.Since(start).Milliseconds() }()
	if v, err := prober.Version(ctx); err == nil {
		res.FFprobe = v
	} else {
		res.Problem = toolErr(err, "ffprobe")
		return res
	}
	if v, err := syncer.Version(ctx); err == nil {
		res.Sync = v
	} else {
		res.Problem = toolErr(err, "alass")
		return res
	}
	dir, err := os.MkdirTemp("", "stayarr-selfcheck-")
	if err != nil {
		res.Problem = err.Error()
		return res
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cues := speechCues()
	wav := filepath.Join(dir, "speech.wav")
	if err := WriteSpeechWAV(wav, cues, speechLength(cues)); err != nil {
		res.Problem = err.Error()
		return res
	}
	p, err := prober.Probe(ctx, wav)
	if err != nil {
		res.Problem = err.Error()
		return res
	}
	res.AudioFound = p.Audio == 1
	if !res.AudioFound {
		res.Problem = fmt.Sprintf("ffprobe saw %d audio streams in the test file, not 1", p.Audio)
		return res
	}
	early := Shift(cues, -SelfCheckShift)
	in, out := filepath.Join(dir, "early.srt"), filepath.Join(dir, "synced.srt")
	if err := os.WriteFile(in, FormatSRT(early), 0o600); err != nil {
		res.Problem = err.Error()
		return res
	}
	if err := syncer.Sync(ctx, wav, in, out); err != nil {
		res.Problem = err.Error()
		return res
	}
	b, err := os.ReadFile(out) //nolint:gosec // our temp file
	if err != nil {
		res.Problem = err.Error()
		return res
	}
	after, err := ParseSRT(b)
	if err != nil {
		res.Problem = "the sync tool wrote a subtitle that can't be read: " + err.Error()
		return res
	}
	off := MedianOffset(early, after)
	res.OffsetMs = off.Milliseconds()
	if math.Abs(float64(res.OffsetMs-res.ExpectedMs)) > float64(res.ToleranceMs) {
		res.Problem = fmt.Sprintf("alass moved the test subtitle by %s; it should have been about %s", FormatOffset(off), FormatOffset(SelfCheckShift))
		return res
	}
	res.OK = true
	return res
}

// ErrSelfCheck wraps a failed self-check.
var ErrSelfCheck = errors.New("subtitle tools self-check failed")
