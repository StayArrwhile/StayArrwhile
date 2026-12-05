package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/musicscan"
)

// musicDryRun reads a music folder (names, tags, lengths), finds its albums
// on MusicBrainz and says how an import would match them, without writing
// anything in the folder: no database, cover, sidecar or temp file. The
// report goes to --report, which may not be inside the folder. A listing of
// the folder (names, sizes, times) taken before and after is compared and
// recorded in the report.
func musicDryRun(args []string) error {
	fl := flag.NewFlagSet("music-dryrun", flag.ContinueOnError)
	root := fl.String("root", "", "the music folder to read (required)")
	report := fl.String("report", "", "where to write the JSON report (required; not inside --root)")
	mbURL := fl.String("musicbrainz", firstNonEmpty(os.Getenv("STAYARR_MUSICBRAINZ_URL"), musicbrainz.DefaultBaseURL), "MusicBrainz server")
	ffprobe := fl.String("ffprobe", os.Getenv("STAYARR_FFPROBE"), "ffprobe to read tags with (default: on PATH, else the built-in FLAC/MP3 reader)")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if *root == "" || *report == "" {
		return errors.New("music-dryrun needs --root and --report")
	}
	absRoot, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	absReport, err := filepath.Abs(*report)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(absRoot, absReport); err == nil && !strings.HasPrefix(rel, "..") {
		return fmt.Errorf("the report can't go inside %s: nothing is written there", absRoot)
	}
	if st, err := os.Stat(absRoot); err != nil || !st.IsDir() {
		return fmt.Errorf("%s isn't a folder StayArrwhile can read", absRoot)
	}

	var reader audio.Reader = audio.Native{}
	readerName := "built-in FLAC/MP3 reader"
	if p := *ffprobe; p != "" {
		reader, readerName = audio.Auto{FF: &audio.FFprobe{Path: p}}, "ffprobe ("+p+"), else the built-in reader"
	} else if p, err := exec.LookPath("ffprobe"); err == nil {
		reader, readerName = audio.Auto{FF: &audio.FFprobe{Path: p}}, "ffprobe, else the built-in reader"
	}
	mb := musicbrainz.New(*mbURL)
	mb.UserAgent = func() string { return musicbrainz.UserAgentFor(version, "") }
	// The app's own retry policy: up to 5 tries, backing off 2, 4, 8, 16 s or
	// as long as MusicBrainz's Retry-After says.
	mb.Cache = &memCache{m: map[string][]byte{}}

	before, err := listing(absRoot)
	if err != nil {
		return err
	}
	fmt.Printf("music-dryrun: %d entries under %s · tags by %s · MusicBrainz %s, one request a second\n", len(before), absRoot, readerName, *mbURL)
	ctx := context.Background()
	rep, err := musicscan.Scan(ctx, musicscan.Options{Root: absRoot, Reader: reader, MB: mb,
		Progress: func(folder string) { fmt.Printf("  reading %s\n", folder) }})
	if err != nil {
		return err
	}
	after, err := listing(absRoot)
	if err != nil {
		return err
	}
	out := struct {
		*musicscan.Report
		Reader    string `json:"reader"`
		UserAgent string `json:"userAgent"`
		Unchanged bool   `json:"unchanged"` // the folder's listing is the same before and after
		Entries   int    `json:"entries"`
	}{rep, readerName, mb.UserAgent(), strings.Join(before, "\n") == strings.Join(after, "\n"), len(after)}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(absReport), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(absReport, b, 0o600); err != nil {
		return err
	}
	t := rep.Totals
	fmt.Printf("music-dryrun: %d folders · %d audio files (%d readable) · %d artists and %d albums found · %d would import · %d would wait in Needs you · %d not found · %d unreadable · %d of %d tracks matched · %d MusicBrainz requests · folder unchanged: %t · report %s\n",
		t.Folders, t.AudioFiles, t.Readable, t.Artists, t.Albums, t.WouldImport, t.NeedsYou, t.NotFound, t.Unreadable, t.TracksMatched, t.Tracks, rep.MusicBrainz.Requests, out.Unchanged, absReport)
	if !out.Unchanged {
		return errors.New("the folder's listing changed during the dry run (something else wrote there?)")
	}
	return nil
}

// listing is every entry under root with its size and modification time.
func listing(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out = append(out, fmt.Sprintf("%s|%d|%s", rel, info.Size(), info.ModTime().UTC().Format(time.RFC3339Nano)))
		return nil
	})
	sort.Strings(out)
	return out, err
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// memCache keeps MusicBrainz answers for one run (nothing on disk).
type memCache struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (c *memCache) Get(_ context.Context, key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.m[key]
	return b, ok
}

func (c *memCache) Put(_ context.Context, key string, value []byte, _ time.Duration) {
	c.mu.Lock()
	c.m[key] = value
	c.mu.Unlock()
}
