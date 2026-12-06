package inbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// A unit is one album found in an inbox: a folder whose tracks sit in it
// or in disc folders ("CD1", "Disc 2"), or loose tracks at the inbox's top
// that name one album in their tags. A folder of album folders
// (Artist/Album) gives a unit per album folder; tracks loose beside those
// folders are grouped by their tags, as at the top.
type Unit struct {
	Key   string   // the folder's path; loose tracks: the folder's path, "#", their album
	Path  string   // the folder (for loose tracks, the folder they sit in)
	Name  string   // what the page calls it
	Loose bool     // loose tracks, not a folder of their own
	Files []string // the audio files, sorted
	Size  int64
	// Newest is the latest change to any of its files: a unit changed in
	// the last QuietFor is still being written, and waits.
	Newest time.Time
	// Stamp is the files' paths, sizes and times: a change since the look
	// means it is looked at again before anything is filed.
	Stamp string
}

// QuietFor is how long a unit's files must have been left alone before it
// is looked at, as for leftovers in the download folder: a copy into the
// inbox, or a download writing there, isn't caught half-way.
const QuietFor = 30 * time.Minute

var discDir = regexp.MustCompile(`(?i)^(?:cd|dis[ck]|disk)[\s._-]*\d{1,2}$`)

// skip: folders a NAS, the OS or StayArrwhile keep, as Found on disk skips.
func skip(name string) bool {
	low := strings.ToLower(name)
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") || strings.HasPrefix(name, "#") ||
		strings.HasPrefix(name, "$") || low == "system volume information" || low == "_recycle" || low == "lost+found"
}

type entry struct {
	path string
	info fs.FileInfo
}

// Units lists the albums in an inbox folder. It only reads: names, sizes
// and times, and the tags of loose tracks (read) to group them. A missing
// inbox has none.
func Units(ctx context.Context, inbox string, read audio.Reader) ([]Unit, error) {
	units, _, err := UnitsRead(ctx, inbox, read)
	return units, err
}

// UnitsRead is Units, and says whether every folder and file under the
// inbox could be read (complete): what a listing that missed some lacks
// may still be there.
func UnitsRead(ctx context.Context, inbox string, read audio.Reader) (units []Unit, complete bool, err error) {
	entries, err := os.ReadDir(inbox)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("read the inbox %s: %w", inbox, err)
	}
	l := &listing{}
	var out []Unit
	var loose []entry
	for _, e := range entries {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		p := filepath.Join(inbox, e.Name())
		if skip(e.Name()) {
			continue
		}
		if !e.IsDir() {
			if parser.IsAudioExtension(filepath.Ext(e.Name())) {
				if info, err := e.Info(); err == nil {
					loose = append(loose, entry{p, info})
				} else {
					l.missed = true
				}
			}
			continue
		}
		if l.hasAudio(p) { // a folder of scans or notes isn't an album
			out = append(out, l.folderUnits(ctx, p, read, 0)...)
		}
	}
	out = append(out, looseUnits(ctx, inbox, loose, read)...)
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Key) < strings.ToLower(out[j].Key) })
	return out, !l.missed, nil
}

// listing reads an inbox's folders; missed: a folder or a file under it
// couldn't be read.
type listing struct{ missed bool }

// folderUnits reads one folder: an album when its tracks sit in it or in
// disc folders, else each album folder inside it (two levels at most:
// Artist/Album), with any loose tracks beside them grouped by their tags.
func (l *listing) folderUnits(ctx context.Context, dir string, read audio.Reader, depth int) []Unit {
	entries, err := os.ReadDir(dir)
	if err != nil {
		l.missed = true
		return nil
	}
	var direct []entry
	var discs, others []string
	for _, e := range entries {
		if skip(e.Name()) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if e.IsDir() {
			if !l.hasAudio(p) {
				continue
			}
			if discDir.MatchString(e.Name()) {
				discs = append(discs, p)
			} else {
				others = append(others, p)
			}
			continue
		}
		if parser.IsAudioExtension(filepath.Ext(e.Name())) {
			if info, err := e.Info(); err == nil {
				direct = append(direct, entry{p, info})
			} else {
				l.missed = true
			}
		}
	}
	if len(others) == 0 || depth >= 1 {
		// One album: its tracks, its disc folders' tracks, and (past the
		// second level) everything under it.
		return []Unit{l.folderUnit(dir)}
	}
	var out []Unit
	for _, o := range others {
		out = append(out, l.folderUnits(ctx, o, read, depth+1)...)
	}
	for _, d := range discs {
		out = append(out, l.folderUnit(d)) // a disc folder beside album folders: its own
	}
	return append(out, looseUnits(ctx, dir, direct, read)...)
}

// hasAudio says whether a folder holds an audio file at any depth.
func (l *listing) hasAudio(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			l.missed = true
			return filepath.SkipDir
		}
		if found {
			return filepath.SkipDir
		}
		if d.IsDir() && p != dir && skip(d.Name()) {
			return filepath.SkipDir
		}
		if !d.IsDir() && parser.IsAudioExtension(filepath.Ext(d.Name())) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// folderUnit is a folder as one album: every audio file under it.
func (l *listing) folderUnit(dir string) Unit {
	var es []entry
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			l.missed = true
			return nil //nolint:nilerr // a folder we can't read is skipped, and noted
		}
		if d.IsDir() {
			if p != dir && skip(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if parser.IsAudioExtension(filepath.Ext(d.Name())) {
			if info, err := d.Info(); err == nil {
				es = append(es, entry{p, info})
			} else {
				l.missed = true
			}
		}
		return nil
	})
	return unitOf(dir, dir, filepath.Base(dir), false, es)
}

// looseUnits groups loose tracks by the album their tags name (album
// artist, or artist, and album); tracks whose tags don't say make one unit
// of their own, which nothing can identify.
func looseUnits(ctx context.Context, dir string, es []entry, read audio.Reader) []Unit {
	if len(es) == 0 {
		return nil
	}
	if read == nil {
		read = audio.Native{}
	}
	groups := map[string][]entry{}
	names := map[string]string{}
	for _, e := range es {
		key, name := "untagged", "Loose tracks whose tags don't name their album"
		if info, err := read.Read(ctx, e.path); err == nil {
			artist := strings.TrimSpace(info.Tags.AlbumArtist)
			if artist == "" {
				artist = strings.TrimSpace(info.Tags.Artist)
			}
			if album := strings.TrimSpace(info.Tags.Album); album != "" {
				key = strings.ToLower(artist + "\x00" + album)
				name = album
				if artist != "" {
					name = artist + " - " + album
				}
			}
		}
		groups[key] = append(groups[key], e)
		names[key] = name
	}
	out := make([]Unit, 0, len(groups))
	for key, g := range groups {
		out = append(out, unitOf(dir, dir+"#"+key, names[key], true, g))
	}
	return out
}

func unitOf(dir, key, name string, loose bool, es []entry) Unit {
	sort.Slice(es, func(i, j int) bool { return es[i].path < es[j].path })
	u := Unit{Key: filepath.ToSlash(key), Path: dir, Name: name, Loose: loose}
	h := sha256.New()
	for _, e := range es {
		u.Files = append(u.Files, e.path)
		u.Size += e.info.Size()
		if t := e.info.ModTime(); t.After(u.Newest) {
			u.Newest = t
		}
		rel, _ := filepath.Rel(dir, e.path)
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00%d\n", filepath.ToSlash(rel), e.info.Size(), e.info.ModTime().UnixNano())
	}
	u.Stamp = hex.EncodeToString(h.Sum(nil))[:16]
	return u
}

// Stamp reads a unit's files again and gives their stamp now ("" when one
// has gone): filing goes ahead only when it is still the look's. Like the
// listing, it reads each name itself, not what a link points to.
func Stamp(u Unit) string {
	var es []entry
	for _, p := range u.Files {
		info, err := os.Lstat(p)
		if err != nil {
			return ""
		}
		es = append(es, entry{p, info})
	}
	return unitOf(u.Path, u.Key, u.Name, u.Loose, es).Stamp
}
