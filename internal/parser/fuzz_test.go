package parser

import (
	"math/rand/v2"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Tokens real release names are made of, plus hostile ones.
var fuzzTokens = []string{
	"The", "Movie", "Title", "Northlight", "Undertow", "A", "Of", "U.N.C.L.E", "2024", "1999", "2160p", "1080p",
	"720p", "480p", "576p", "4K", "UHD", "BluRay", "Blu-Ray", "BDRip", "BRRip", "REMUX", "WEB-DL", "WEBRip", "WEB",
	"HDTV", "PDTV", "DVDRip", "DVD", "CAM", "TS", "TC", "SCR", "R5", "x264", "x265", "H.264", "HEVC", "AV1",
	"DTS-HD.MA", "TrueHD", "Atmos", "DDP5.1", "AAC", "FLAC", "HDR", "HDR10+", "DV", "PROPER", "REPACK", "REAL",
	"INTERNAL", "MULTi", "GERMAN", "FRENCH", "ITA", "NORDiC", "S01E01", "S02", "S01-S03", "1x05", "E01-E04",
	"Season 2", "Episode 12", "Part.1", "2026.11.13", "[SubsPlease]", "[ABCD1234]", "(2025)", "[1080p]", "-",
	"-GROUP", "-FLUX", "-NTb", "-SPARKS", "www.site.org", "[rarbg]", "Directors.Cut", "IMAX", "sample",
	"((((", "))))", "[[[[", "]]]]", "\\", "/", "\x00", "ÿ", "日本語", "😀", "....", "____", "    ", "v2", "#",
	"999999999999999999999", "-1", "S99E999", "S0001E00001",
}

var fuzzSeps = []string{".", " ", "_", "-", "", "[", "]", "(", ")"}

func randomTitle(rng *rand.Rand) string {
	if rng.IntN(20) == 0 { // pure noise
		b := make([]byte, rng.IntN(200))
		for i := range b {
			b[i] = byte(rng.IntN(256))
		}
		return string(b)
	}
	var sb strings.Builder
	n := 1 + rng.IntN(16)
	for i := 0; i < n; i++ {
		sb.WriteString(fuzzTokens[rng.IntN(len(fuzzTokens))])
		sb.WriteString(fuzzSeps[rng.IntN(len(fuzzSeps))])
	}
	if rng.IntN(4) == 0 {
		sb.WriteString(strconv.Itoa(rng.IntN(100000)))
	}
	return sb.String()
}

// TestFuzzNoPanic parses one million random titles (FUZZ_TITLES overrides
// the count) and fails on any panic. parse() recovers internally, so the
// test calls the unguarded pieces directly.
func TestFuzzNoPanic(t *testing.T) {
	total := 1_000_000
	if v, err := strconv.Atoi(os.Getenv("FUZZ_TITLES")); err == nil {
		total = v
	} else if testing.Short() {
		total = 20_000
	} else if raceEnabled {
		total = 5_000 // race-detector builds are ~30× slower; the 1M run has its own CI step
	}
	workers := runtime.GOMAXPROCS(0)
	var done atomic.Int64
	var wg sync.WaitGroup
	var failure atomic.Value
	start := time.Now()
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(seed uint64) {
			defer wg.Done()
			rng := rand.New(rand.NewPCG(seed, 2026))
			for done.Add(1) <= int64(total) {
				title := randomTitle(rng)
				func() {
					defer func() {
						if v := recover(); v != nil {
							failure.Store(title)
						}
					}()
					parseUnguarded(title)
				}()
			}
		}(uint64(w) + 1)
	}
	wg.Wait()
	if f := failure.Load(); f != nil {
		t.Fatalf("parser panicked on %q", f)
	}
	t.Logf("%d random titles parsed without a panic in %s", total, time.Since(start).Round(time.Millisecond))
}

// parseUnguarded runs every parser stage without parse()'s recover.
func parseUnguarded(title string) {
	clean := preClean(title)
	_ = ParseQuality(title)
	_ = ParseLanguages(title)
	_ = ParseReleaseGroup(title)
	_ = ParseEdition(title)
	_ = parseFlags(title)
	_, _, _ = parseAudio(title)
	_ = parseHDR(title)
	var r Release
	_ = parseEpisodeInto(&r, clean)
	var f Release
	_ = parseFilmInto(&f, clean)
	// Music (phase 8).
	_, _, _ = splitMusic(clean)
	_ = ParseMusicQuality(title)
	_, _ = parseHiRes(title)
	_ = parseAudioSource(title)
	_ = musicGroup(clean)
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"Northlight.2024.2160p.UHD.BluRay.REMUX-FGT", "Undertow.S02E04.1080p.WEB-DL-NTb", "[Sub] Show - 07 [ABCD1234]", "The_Northern_Arc-Glass_Weather-24BIT-WEB-FLAC-2022-GRP"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		parseUnguarded(s)
	})
}
