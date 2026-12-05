package subtitles

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
)

// TestMain doubles as fake ffprobe and fake alass, so the exec wrappers run
// for real without the tools installed (the CI image runs the real ones in
// TestRealTools).
func TestMain(m *testing.M) {
	switch os.Getenv("STAYARR_FAKE_TOOL") {
	case "ffprobe":
		fakeFFprobe(os.Args[1:])
		return
	case "alass":
		fakeAlass(os.Args[1:])
		return
	case "tools": // ffmpeg and alass both (item 58)
		if len(os.Args) > 1 && os.Args[1] == "-nostdin" {
			fakeFFmpeg(os.Args[1:])
		}
		fakeAlass(os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

func fakeFFprobe(args []string) {
	if len(args) > 0 && args[0] == "-version" {
		fmt.Println("ffprobe version 6.1.2 Copyright (c) 2007-2024 the FFmpeg developers")
		os.Exit(0)
	}
	path := args[len(args)-1]
	if strings.Contains(path, "broken") {
		fmt.Fprintln(os.Stderr, path+": Invalid data found when processing input")
		os.Exit(1)
	}
	fmt.Print(ffprobeSample)
	os.Exit(0)
}

func fakeAlass(args []string) {
	if len(args) > 0 && args[0] == "--version" {
		fmt.Println("alass-cli 2.0.0")
		os.Exit(0)
	}
	fakeLog("alass", args)
	video, in, out := args[len(args)-3], args[len(args)-2], args[len(args)-1]
	if strings.Contains(video, "noaudio") {
		fmt.Fprintln(os.Stderr, "[1/3] extracting audio ... 10%")
		fmt.Fprintln(os.Stderr, "error: no audio stream found in reference file")
		fmt.Fprintln(os.Stderr, "not: run with environment variable 'RUST_BACKTRACE=1' for detailed stack traces")
		os.Exit(1)
	}
	b, _ := os.ReadFile(in)
	cues, err := ParseSRT(b)
	if err != nil {
		os.Exit(2)
	}
	_ = os.WriteFile(out, FormatSRT(Shift(cues, 1500*time.Millisecond)), 0o600)
	os.Exit(0)
}

const ffprobeSample = `{
  "streams": [
    {"index": 0, "codec_type": "video", "codec_name": "h264"},
    {"index": 1, "codec_type": "audio", "codec_name": "eac3", "tags": {"language": "eng"}},
    {"index": 2, "codec_type": "subtitle", "codec_name": "subrip", "tags": {"language": "eng", "title": "English"}, "disposition": {"default": 1, "forced": 0}},
    {"index": 3, "codec_type": "subtitle", "codec_name": "subrip", "tags": {"LANGUAGE": "eng", "title": "English (SDH)"}},
    {"index": 4, "codec_type": "subtitle", "codec_name": "hdmv_pgs_subtitle", "tags": {"language": "wel"}, "disposition": {"forced": 1}},
    {"index": 5, "codec_type": "subtitle", "codec_name": "ass"}
  ],
  "format": {"duration": "2612.480000", "size": "2362232012"}
}`

func TestParseFFprobe(t *testing.T) {
	p, err := ParseFFprobe([]byte(ffprobeSample))
	if err != nil {
		t.Fatal(err)
	}
	if p.Audio != 1 || p.Size != 2362232012 || p.Duration < 2612 || len(p.Subtitles) != 4 {
		t.Fatalf("probe = %+v", p)
	}
	want := []Track{
		{Index: 2, Lang: "en", Codec: "subrip", Title: "English", Default: true}, // the default flag is kept since v0.3.2
		{Index: 3, Lang: "en", Codec: "subrip", Title: "English (SDH)", HI: true},
		{Index: 4, Lang: "cy", Codec: "hdmv_pgs_subtitle", Forced: true},
		{Index: 5, Lang: "und", Codec: "ass"},
	}
	for i, w := range want {
		if p.Subtitles[i] != w {
			t.Errorf("track %d = %+v, want %+v", i, p.Subtitles[i], w)
		}
	}
}

func TestToolsThroughExec(t *testing.T) {
	t.Setenv("STAYARR_FAKE_TOOL", "") // set per command below
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	dir := t.TempDir()

	t.Setenv("STAYARR_FAKE_TOOL", "ffprobe")
	fp := FFprobe{Path: self}
	if v, err := fp.Version(ctx); err != nil || v != "ffprobe 6.1.2" {
		t.Fatalf("ffprobe version = %q, %v", v, err)
	}
	p, err := fp.Probe(ctx, filepath.Join(dir, "Film.mkv"))
	if err != nil || len(p.Subtitles) != 4 {
		t.Fatalf("probe = %+v, %v", p, err)
	}
	if _, err := fp.Probe(ctx, filepath.Join(dir, "broken.mkv")); err == nil || !strings.Contains(err.Error(), "Invalid data found") {
		t.Fatalf("broken file: %v", err)
	}
	// At low priority, as "Read file details" runs it (v0.3.2): the same answers.
	low := mediainfo.LowPriority(ctx)
	if p, err := fp.Probe(low, filepath.Join(dir, "Film.mkv")); err != nil || len(p.Subtitles) != 4 || p.Audio != 1 {
		t.Fatalf("low-priority probe = %+v, %v", p, err)
	}
	if _, err := fp.Probe(low, filepath.Join(dir, "broken.mkv")); err == nil || err.Error() != "ffprobe couldn't read the file: Invalid data found when processing input" {
		t.Fatalf("low-priority probe of a broken file: %v", err)
	}
	// The music reader goes through the same runner.
	if _, _, err := (mediainfo.FFprobe{Path: self}).Run(ctx, filepath.Join(dir, "Film.mkv")); err != nil {
		t.Fatalf("run: %v", err)
	}
	if _, err := (FFprobe{Path: filepath.Join(dir, "no-such-ffprobe")}).Probe(ctx, "x"); !errors.Is(err, ErrToolMissing) {
		t.Fatalf("missing ffprobe: %v", err)
	}

	t.Setenv("STAYARR_FAKE_TOOL", "alass")
	// No ffmpeg (as on a machine without it): alass reads the video itself.
	al := Alass{Path: self, FFmpeg: filepath.Join(dir, "no-such-ffmpeg")}
	if v, err := al.Version(ctx); err != nil || v != "alass 2.0.0" {
		t.Fatalf("alass version = %q, %v", v, err)
	}
	in, out := filepath.Join(dir, "in.srt"), filepath.Join(dir, "out.srt")
	cues := []Cue{{Start: 2 * time.Second, End: 4 * time.Second, Text: "Hello"}, {Start: 6 * time.Second, End: 8 * time.Second, Text: "Again"}}
	if err := os.WriteFile(in, FormatSRT(cues), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := al.Sync(ctx, filepath.Join(dir, "Film.mkv"), in, out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	after, _ := ParseSRT(b)
	if got := MedianOffset(cues, after); got != 1500*time.Millisecond {
		t.Fatalf("offset = %v", got)
	}
	err = al.Sync(ctx, filepath.Join(dir, "noaudio.mkv"), in, filepath.Join(dir, "out2.srt"))
	if err == nil || !strings.Contains(err.Error(), "no audio stream found") || strings.Contains(err.Error(), "10%") ||
		strings.Contains(err.Error(), "RUST_BACKTRACE") {
		t.Fatalf("alass failure = %v", err)
	}
}

func TestSRTReadWrite(t *testing.T) {
	// BOM, CRLF, a dot in the timestamp, no counter, Windows-1252 é.
	in := []byte("\xEF\xBB\xBF1\r\n00:00:01,500 --> 00:00:03,000\r\nCaf\xe9 at the pier\r\n\r\n00:00:04.250 --> 00:00:05,000 X1:0\r\nSecond\r\nline\r\n")
	cues, err := ParseSRT(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 2 || cues[0].Text != "Café at the pier" || cues[1].Start != 4250*time.Millisecond || cues[1].Text != "Second\nline" {
		t.Fatalf("cues = %+v", cues)
	}
	out := FormatSRT(cues)
	if !bytes.HasPrefix(out, []byte("1\n00:00:01,500 --> 00:00:03,000\nCafé at the pier\n\n2\n")) {
		t.Fatalf("formatted = %q", out)
	}
	if _, err := ParseSRT([]byte("<html>Too many requests</html>")); !errors.Is(err, ErrNotSubtitle) {
		t.Fatalf("junk = %v", err)
	}
	// UTF-16 LE with BOM.
	u16 := []byte{0xFF, 0xFE}
	for _, r := range "1\n00:00:01,000 --> 00:00:02,000\nHi\n" {
		u16 = append(u16, byte(r), 0)
	}
	if c, err := ParseSRT(u16); err != nil || c[0].Text != "Hi" {
		t.Fatalf("utf-16 = %v %v", c, err)
	}
	if FormatOffset(-420*time.Millisecond) != "−0.42 s" || FormatOffset(192*time.Second) != "+3 min 12 s" {
		t.Fatal(FormatOffset(-420*time.Millisecond), FormatOffset(192*time.Second))
	}
}

func TestMovieHash(t *testing.T) {
	dir := t.TempDir()
	// 128 KiB: the first word is 1 and the last word is 2, the rest zero,
	// so the hash is size + 1 + 2.
	b := make([]byte, 128*1024)
	binary.LittleEndian.PutUint64(b, 1)
	binary.LittleEndian.PutUint64(b[len(b)-8:], 2)
	p := filepath.Join(dir, "f.mkv")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := MovieHash(p)
	if err != nil || h != fmt.Sprintf("%016x", 128*1024+3) {
		t.Fatalf("hash = %s, %v", h, err)
	}
	// A file shorter than two chunks overlaps them, as OpenSubtitles does.
	small := make([]byte, 70*1024)
	binary.LittleEndian.PutUint64(small, 5)
	p2 := filepath.Join(dir, "s.mkv")
	_ = os.WriteFile(p2, small, 0o600)
	if h, err := MovieHash(p2); err != nil || h != fmt.Sprintf("%016x", 70*1024+5) {
		t.Fatalf("small hash = %s, %v", h, err)
	}
	_ = os.WriteFile(p2, []byte("tiny"), 0o600)
	if _, err := MovieHash(p2); err == nil {
		t.Fatal("tiny file hashed")
	}
}

func TestSidecarNames(t *testing.T) {
	for _, c := range []struct {
		suffix     string
		lang       string
		forced, hi bool
	}{
		{".en", "en", false, false},
		{".en.forced", "en", true, false},
		{".en.hi", "en", false, true},
		{".en.forced.hi", "en", true, true},
		{".hi", "hi", false, false}, // Hindi
		{".eng.sdh", "en", false, true},
		{".English", "en", false, false},
		{".cy", "cy", false, false},
		{".wel", "cy", false, false},
		{".pt-BR", "pt-BR", false, false},
		{".en.cc", "en", false, true},
		{".foreign.fr", "fr", true, false},
		{"", "und", false, false},
		{".default.1", "und", false, false},
	} {
		lang, forced, hi := ParseSidecarName(c.suffix)
		if lang != c.lang || forced != c.forced || hi != c.hi {
			t.Errorf("%q = %s forced=%v hi=%v, want %s %v %v", c.suffix, lang, forced, hi, c.lang, c.forced, c.hi)
		}
	}
	v := filepath.Join("media", "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv")
	if got := SidecarPath(v, "en", false, false, ""); filepath.Base(got) != "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].en.srt" {
		t.Fatal(got)
	}
	if got := SidecarPath(v, "en", true, true, ".srt"); filepath.Base(got) != "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].en.forced.hi.srt" {
		t.Fatal(got)
	}

	dir := t.TempDir()
	for _, n := range []string{"Film.mkv", "Film.en.srt", "Film.cy.forced.srt", "Film.en.hi.srt", "Film.sub", "Film.idx",
		"Film 2.en.srt", "Film.nfo", ".stayarr-sub-x.srt", "stayarr-sub-y.srt", "Other.en.srt"} {
		_ = os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600)
	}
	cars, err := ScanSidecars(filepath.Join(dir, "Film.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range cars {
		got = append(got, fmt.Sprintf("%s:%s:%v:%v", filepath.Base(c.Path), c.Lang, c.Forced, c.HI))
	}
	want := "Film.cy.forced.srt:cy:true:false Film.en.hi.srt:en:false:true Film.en.srt:en:false:false Film.idx:und:false:false"
	if strings.Join(got, " ") != want {
		t.Fatalf("sidecars = %s", strings.Join(got, " "))
	}
}

func TestLanguages(t *testing.T) {
	for in, want := range map[string]string{"eng": "en", "EN": "en", "wel": "cy", "cym": "cy", "Welsh": "cy", "pt-PT": "pt",
		"pt_BR": "pt-BR", "pob": "pt-BR", "en-GB": "en", "zz": "", "": "", "ger": "de", "chi": "zh"} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
	if LanguageName("cy") != "Welsh" || LanguageName("eng") != "English" {
		t.Fatal(LanguageName("cy"))
	}
}

// TestScoreTiers: a hash match beats the release group, which beats source
// and resolution, which beat the title (each tier outweighs everything
// below it together).
func TestScoreTiers(t *testing.T) {
	target := NewTarget("episode", "Undertow", 2025, 2, 3, "Undertow.S02E03.Salt.in.the.Wiring.1080p.WEB-DL.DDP5.1.H.264-HARBOUR")
	mk := func(rel string, hash bool) Candidate {
		c := Candidate{Release: rel, HashMatch: hash}
		Score(&c, target)
		return c
	}
	hash := mk("Something.Else.Entirely", true)
	group := mk("Undertow.S02E03.720p.HDTV.x264-HARBOUR", false)                       // group + title
	srcRes := mk("Undertow.S02E03.Salt.in.the.Wiring.1080p.WEB-DL.H.264-OTHER", false) // source + resolution + title
	title := mk("Undertow.S02E03.720p.HDTV.x264-FGT", false)                           // title only
	other := mk("Halcyon.Road.2026.1080p.WEB-DL-HARBOUR", false)                       // group + source + resolution, wrong title
	for _, c := range []struct {
		name string
		got  int
		want int
	}{
		{"hash", hash.Score, 100}, {"group+title", group.Score, 55}, {"source+res+title", srcRes.Score, 40}, {"title", title.Score, 10},
		{"group+source+res", other.Score, 75},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
	if hash.Score <= ScoreGroup+ScoreSource+ScoreResolution+ScoreTitle || ScoreGroup <= ScoreSource+ScoreResolution+ScoreTitle ||
		ScoreSource+ScoreResolution <= ScoreTitle || ScoreSource <= ScoreTitle || ScoreResolution <= ScoreTitle {
		t.Fatal("tiers don't dominate")
	}
	if strings.Join(srcRes.Matched, ", ") != "source WEB, 1080p, title" {
		t.Fatalf("matched = %v", srcRes.Matched)
	}
	ai := mk("Undertow.S02E03.1080p.WEB-DL-HARBOUR", false)
	ai.AI = true
	Score(&ai, target)
	if ai.Score != 85-PenaltyMachine {
		t.Fatalf("machine-translated = %d", ai.Score)
	}
	// Ranking: score first, then the profile's HI preference.
	cs := []Candidate{{ID: "hi", Score: 40, HI: true}, {ID: "plain", Score: 40}, {ID: "top", Score: 55, HI: true}}
	Rank(cs, "avoid")
	if cs[0].ID != "top" || cs[1].ID != "plain" {
		t.Fatalf("avoid = %v", cs)
	}
	Rank(cs, "prefer")
	if cs[0].ID != "top" || cs[1].ID != "hi" {
		t.Fatalf("prefer = %v", cs)
	}
}

func TestProfileWants(t *testing.T) {
	p := Profile{Name: " English + Welsh ", Languages: []string{"eng", "cy", "en"}, Forced: "also"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if p.Name != "English + Welsh" || strings.Join(p.Languages, ",") != "en,cy" || p.HearingImpaired != "avoid" {
		t.Fatalf("profile = %+v", p)
	}
	if got := fmt.Sprint(p.Wants()); got != "[{en false} {en true} {cy false} {cy true}]" {
		t.Fatal(got)
	}
	p.Forced = "only"
	if got := fmt.Sprint(p.Wants()); got != "[{en true} {cy true}]" {
		t.Fatal(got)
	}
	for _, bad := range []Profile{{Name: "x"}, {Name: "", Languages: []string{"en"}}, {Name: "x", Languages: []string{"klingon"}},
		{Name: "x", Languages: []string{"en"}, MinScore: 101}, {Name: "x", Languages: []string{"en"}, Forced: "maybe"}} {
		if err := bad.Validate(); err == nil {
			t.Errorf("%+v validated", bad)
		}
	}
}

// fakeLog appends "tool nice=N args…" to $STAYARR_FAKE_LOG, if set.
func fakeLog(tool string, args []string) {
	p := os.Getenv("STAYARR_FAKE_LOG")
	if p == "" {
		return
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the test's own temp file
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = fmt.Fprintf(f, "%s nice=%s %s\n", tool, niceness(), strings.Join(args, " "))
}

// niceness reads this process's nice value on Linux ("?" elsewhere).
func niceness() string {
	b, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return "?"
	}
	s := string(b)
	if i := strings.LastIndexByte(s, ')'); i >= 0 {
		if f := strings.Fields(s[i+1:]); len(f) > 16 {
			return f[16] // field 19 of stat: nice
		}
	}
	return "?"
}

// fakeFFmpeg writes a small "wav" at its last argument, or fails like
// ffmpeg for a video with no audio.
func fakeFFmpeg(args []string) {
	fakeLog("ffmpeg", args)
	in := ""
	for i, a := range args {
		if a == "-i" && i+1 < len(args) {
			in = args[i+1]
		}
	}
	if strings.Contains(in, "noaudio") {
		fmt.Fprintln(os.Stderr, "Stream map '0:a:0' matches no streams.")
		os.Exit(1)
	}
	_ = os.WriteFile(args[len(args)-1], []byte("RIFF fake audio"), 0o600)
	os.Exit(0)
}

// TestSyncReadsOneAudioStreamGently is field notes item 58: a sync takes
// only the first audio stream, mono at 8 kHz, at a steady pace when
// gentle, then alass reads that; both at the lowest priority, and nothing
// is left in the temp folder.
func TestSyncReadsOneAudioStreamGently(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("STAYARR_FAKE_TOOL", "tools")
	dir, tmp := t.TempDir(), t.TempDir()
	log := filepath.Join(dir, "tools.log")
	t.Setenv("STAYARR_FAKE_LOG", log)
	in, out := filepath.Join(dir, "in.srt"), filepath.Join(dir, "out.srt")
	cues := []Cue{{Start: 2 * time.Second, End: 4 * time.Second, Text: "Hello"}}
	if err := os.WriteFile(in, FormatSRT(cues), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, gentle := range []bool{true, false} {
		_ = os.Remove(log)
		al := Alass{Path: self, FFmpeg: self, TempDir: tmp, Gentle: func(context.Context) bool { return gentle }}
		if err := al.Sync(ctx, filepath.Join(dir, "Film.mkv"), in, out); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(log)
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) != 2 || !strings.HasPrefix(lines[0], "ffmpeg ") || !strings.HasPrefix(lines[1], "alass ") {
			t.Fatalf("calls:\n%s", b)
		}
		ff := lines[0]
		for _, want := range []string{"-map 0:a:0", "-vn -sn -dn", "-ac 1 -ar 8000", "-threads 1", "-i " + filepath.Join(dir, "Film.mkv")} {
			if !strings.Contains(ff, want) {
				t.Errorf("ffmpeg call lacks %q: %s", want, ff)
			}
		}
		if paced := strings.Contains(ff, "-readrate 15 -i"); paced != gentle {
			t.Errorf("gentle %v, but the ffmpeg call is %s", gentle, ff)
		}
		if !strings.Contains(lines[1], "audio.wav "+in+" "+out) {
			t.Errorf("alass should read the extracted audio: %s", lines[1])
		}
		if runtime.GOOS == "linux" {
			for _, l := range lines {
				if !strings.Contains(l, " nice=19 ") {
					t.Errorf("not at the lowest priority: %s", l)
				}
			}
		}
		if left, _ := os.ReadDir(tmp); len(left) != 0 {
			t.Fatalf("left in the temp folder: %v", left)
		}
	}
	// No audio: plain words.
	al := Alass{Path: self, FFmpeg: self, TempDir: tmp}
	if err := al.Sync(ctx, filepath.Join(dir, "noaudio.mkv"), in, out); err == nil || err.Error() != "the video has no audio stream to sync to" {
		t.Fatalf("no audio = %v", err)
	}
}
