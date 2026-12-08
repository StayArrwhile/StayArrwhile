package downloads

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// A download's own entry in its download folder is what the look lists,
// and what Remove and Remove all imported delete. qBittorrent names a
// torrent of one file in a folder of its own by the file, and that folder,
// taken for a download folder, had the file listed as a leftover beside
// the folder: its size counted twice, and removing the file left the folder
// behind. So the folder may be the entry instead, guarded: it is one level
// up at most, only when everything in it is named after the download, and
// never a folder the client saves into (or one holding such a folder),
// never in or holding a library folder, and never one holding another
// download's files.

// entryAt is where a download's files are, as a path key, the release it
// was (its title, normalised), and whether it is still on its way.
type entryAt struct {
	id      int64
	key     string
	active  bool
	release string
}

// heldBy is what the downloads' files under a folder are.
type heldBy struct {
	// key is the one path every download under it has, and release the
	// one release they were; mixed when downloads at different paths, or
	// of different releases at the same path (episode jobs sorted into
	// one season folder), are under it. Rows of the same release at the
	// same path (a re-grab's own row) are one.
	key, release string
	mixed        bool
	// active is a download still on its way under it: its id, -1 for
	// several, 0 for none.
	active int64
}

// holders maps every folder that holds a download's files (and the files'
// own path) to what is under it.
func holders(entries []entryAt) map[string]heldBy {
	out := map[string]heldBy{}
	for _, e := range entries {
		for k := e.key; ; {
			h, seen := out[k]
			switch {
			case !seen:
				h.key, h.release = e.key, e.release
			case h.key != e.key || h.release != e.release:
				h.mixed = true
			}
			if e.active {
				switch h.active {
				case 0:
					h.active = e.id
				case e.id:
				default:
					h.active = -1
				}
			}
			out[k] = h
			up := filepath.Dir(k)
			if up == k {
				break
			}
			k = up
		}
	}
	return out
}

// ownGuard is what ownEntry checks a folder against, for one client.
type ownGuard struct {
	// folders are every folder the client saves into, as path keys; nil
	// when the client can't list them all, and then no folder is taken.
	folders []string
	// failed is set when the client lists its folders but its answer
	// failed: its folders aren't looked at at all (findLeftovers).
	failed bool
	// roots are the library's root folders (unknown: no folder is taken).
	roots      []dbgen.RootFolder
	rootsKnown bool
	// held is holders of every download's files, any client's.
	held map[string]heldBy
}

// guardFor asks the client for every folder it saves into (its save
// folder, its folder for unfinished downloads, every category's), and adds
// StayArrwhile's categories under the first two, as this machine sees them.
func (s *Service) guardFor(ctx context.Context, cfg dbgen.DownloadClient, held map[string]heldBy) ownGuard {
	g := ownGuard{held: held}
	if roots, err := s.DB.Q.ListRootFolders(ctx); err == nil {
		g.roots, g.rootsKnown = roots, true
	}
	fc, ok := s.client(ctx, cfg).(client.EveryFolder)
	if !ok {
		return g
	}
	folders, err := fc.DownloadFolders(ctx)
	if err != nil || len(folders) == 0 {
		g.failed = true
		return g
	}
	g.folders = []string{}
	for _, f := range folders {
		local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, cfg.ID, f.Path)))
		g.folders = append(g.folders, pathKey(local))
		if (f.Role != "save" && f.Role != "incomplete") || f.Category != "" {
			continue
		}
		for _, c := range []string{cfg.Category, cfg.TvCategory, cfg.MusicCategory} {
			if c = strings.TrimSpace(c); c != "" {
				g.folders = append(g.folders, pathKey(filepath.Join(local, filepath.FromSlash(c))))
			}
		}
	}
	return g
}

// clientFolder reports whether p is, or holds, a folder the client saves
// into: never a leftover, and never one download's own.
func (g ownGuard) clientFolder(p string) bool {
	key, sep := pathKey(p), string(filepath.Separator)
	for _, f := range g.folders {
		if f == key || strings.HasPrefix(f, key+sep) {
			return true
		}
	}
	return false
}

// systemEntry is a name the look passes over: hidden, or a NAS's own
// (.DS_Store, @eaDir, #recycle). It is never listed by itself.
func systemEntry(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") || strings.HasPrefix(name, "#")
}

// cruft is what a system puts beside a file on its own, and nothing anyone
// keeps: a folder holding it besides the download's file is still only the
// download's (and goes with it). Narrower than systemEntry: a "#notes"
// file or a .hidden folder may be someone's. Files and folders apart: a
// system's own file names (.DS_Store, Thumbs.db, a Mac's "._" resource
// fork) and its own folders (a NAS's @eaDir, .AppleDouble); a folder called
// "._stash" or "Thumbs.db" is someone's.
func cruft(e fs.DirEntry) bool {
	name := strings.ToLower(e.Name())
	if e.IsDir() {
		return name == "@eadir" || name == ".appledouble"
	}
	switch name {
	case ".ds_store", "thumbs.db", "desktop.ini":
		return true
	}
	return strings.HasPrefix(name, "._") // a Mac's resource fork beside a file
}

// releaseFolder reports whether a folder's name is the release's own, as a
// client names a torrent's folder: the whole name, letters and digits
// alike, with a number the client added for a second copy (".1"), or with
// a tag after the title (titleTag: "…-QUAY[TGx]", "…-QUAY-xpost"), as an
// indexer's torrent names its folder when its title leaves the tag out.
// namedAfter's prefix test is too loose for a folder that may be deleted
// whole: "uploads" starts with "Up".
func releaseFolder(folder, title string) bool {
	rest, ok := afterTitle(folder, title)
	if !ok {
		return false
	}
	digits := true
	for _, r := range normName(rest) {
		digits = digits && r >= '0' && r <= '9'
	}
	return digits || titleTag.MatchString(rest)
}

// titleTag is what may follow a release's title in its own folder's name,
// and nothing else: one to three of a tracker's or uploader's tag, one word
// of letters, digits, dots, dashes or underscores in square or round
// brackets ("[TGx]", " [rarbg]", "(eztv.re)"), or a usenet poster's repost word
// after a dash ("-xpost", "-postbot", "-Obfuscated": the words Radarr
// strips from a group). A word that merely follows the title (".PROPER",
// "-x", " Extras"), words in brackets ("(another copy)", "(Director's
// Cut)") and a media server's braces ("{tmdb-438631}") are no tag: such a
// folder may be another release's, or someone's.
var titleTag = regexp.MustCompile(`^(?:[ ._-]*(?:\[[A-Za-z0-9._-]{1,32}\]|\([A-Za-z0-9._-]{1,32}\))|` +
	`-(?i:xpost|postbot|obfuscated|obfuscation|scrambled|rp|nzbgeek|rakuv[a-z0-9]*|whiterev|buymore|asrequested|` +
	`alternativetorequested|gerov|z0ids3n|chamele0n|4p|4planet|altezachen|repackpost)){1,3}\s*$`)

// afterTitle is what follows a release's title in a name, as written: ok
// when the name's letters and digits start with the title's (normName), and
// rest is everything after the last of the title's.
func afterTitle(name, title string) (rest string, ok bool) {
	t := []rune(normName(title))
	if len(t) == 0 {
		return "", false
	}
	i, end := 0, 0
	for at, r := range name {
		l := unicode.ToLower(r) // as normName lowers it
		if !unicode.IsLetter(l) && !unicode.IsDigit(l) {
			continue
		}
		if i == len(t) {
			break
		}
		if l != t[i] {
			return "", false
		}
		i, end = i+1, at+utf8.RuneLen(r)
	}
	if i < len(t) {
		return "", false
	}
	return name[end:], true
}

// ownEntry is download d's own entry, from local, where the client says its
// files are: local itself, or the folder it is in when local is named after
// d and the folder is d's own by name (releaseFolder), isn't itself in a
// folder named after d (a one-file torrent nested deeper keeps its file:
// the safe choice), and ownRefused allows it. Never more than one level up.
func ownEntry(g ownGuard, d dbgen.Download, local string) string {
	parent := filepath.Dir(local)
	if filepath.Dir(parent) == parent || !namedAfter(filepath.Base(local), d.Title) || !releaseFolder(filepath.Base(parent), d.Title) ||
		namedAfter(filepath.Base(filepath.Dir(parent)), d.Title) {
		return local
	}
	if ownRefused(g, d, local, parent) != "" {
		return local
	}
	return parent
}

// ownRefused says why dir can't be download d's own folder ("" when it
// can); local is where d's files are, in it.
func ownRefused(g ownGuard, d dbgen.Download, local, dir string) string {
	if g.folders == nil {
		return "the client didn't say every folder it saves into"
	}
	if g.clientFolder(dir) {
		return "it is, or holds, a folder the client saves into"
	}
	if !g.rootsKnown {
		return "the library's folders couldn't be read"
	}
	if root := rootAround(g.roots, dir); root != "" {
		return "it is in, or holds, the library folder " + root
	}
	h := g.held[pathKey(dir)]
	if h.mixed || h.key != pathKey(local) {
		return "another download's files are in it"
	}
	if h.active != 0 && h.active != d.ID {
		return "a download still on its way uses it"
	}
	return onlyItsOwn(dir, d.Title)
}

// everyDownload reads every client's downloads, and where each one's files
// are, for holders: a folder holding another download's files is never one
// download's own (ownEntry).
func (s *Service) everyDownload(ctx context.Context, clients []dbgen.DownloadClient) (map[int64][]dbgen.Download, []entryAt, error) {
	rowsOf := map[int64][]dbgen.Download{}
	var all []entryAt
	for _, cfg := range clients {
		rows, err := s.DB.Q.ListDownloadsOfClient(ctx, cfg.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("read %s's downloads: %w", cfg.Name, err)
		}
		rowsOf[cfg.ID] = rows
		for _, d := range rows {
			if d.OutputPath != "" {
				all = append(all, entryAt{d.ID, pathKey(s.LocalPath(ctx, cfg.ID, d.OutputPath)), isActive(d.Status), normName(d.Title)})
			}
		}
	}
	return rowsOf, all, nil
}

// oneFileFolder is what a clean-up deletes for download d whose file is at
// local (removeOwnFolder): the folder of its own a one-file torrent is in,
// within ownEntry's bounds (one level up, named after the release, holding
// only what is named after it, never a folder a client saves into, a
// library folder or one holding another download's files), and only when
// nothing any enabled client has (clients: what each said) is at, in or
// around it, no download on its way uses it, and it has been quiet for
// half an hour. Otherwise the file alone: its folder stays, and Left in the
// download folder lists it once it is empty.
//
// The database and the clients come first; what is on disk (what the
// folder holds, and when it last changed) is read last, just before the
// folder is handed back to be deleted, so a file written while a client was
// being asked keeps the folder.
func (s *Service) oneFileFolder(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, local string, clients []asked) string {
	parent := filepath.Dir(local)
	if s.sharedWith(ctx, d, parent) != "" || s.insideLibrary(ctx, parent) != "" || s.usedBy(ctx, clients, d, parent) != "" {
		return local
	}
	rows, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return local
	}
	_, all, err := s.everyDownload(ctx, rows)
	if err != nil {
		return local
	}
	g, ok := s.everyFolderGuard(ctx, cfg, rows, holders(all))
	if !ok {
		return local
	}
	// What is on disk, last.
	if ownEntry(g, d, local) != parent {
		return local
	}
	if _, changed := sizeOf(parent); s.recent(changed) {
		return local
	}
	return parent
}

// everyFolderGuard is cfg's guard (guardFor) with the folders every other
// enabled client saves into added, as the look never takes a folder any
// client saves into. ok is false when cfg can't list its folders, or
// another client that lists them didn't answer.
func (s *Service) everyFolderGuard(ctx context.Context, cfg dbgen.DownloadClient, rows []dbgen.DownloadClient, held map[string]heldBy) (ownGuard, bool) {
	g := s.guardFor(ctx, cfg, held)
	if g.folders == nil {
		return g, false
	}
	for _, o := range rows {
		if o.ID == cfg.ID || o.Enabled == 0 {
			continue
		}
		og := s.guardFor(ctx, o, held)
		if og.failed {
			return g, false
		}
		g.folders = append(g.folders, og.folders...)
	}
	return g, true
}

// onlyItsOwn says what in dir isn't named after the download ("" when
// everything is, but for a system's cruft).
func onlyItsOwn(dir, title string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "it couldn't be looked in"
	}
	for _, e := range entries {
		if !cruft(e) && !namedAfter(e.Name(), title) {
			return "it holds " + e.Name() + ", which isn't named after the download"
		}
	}
	return ""
}
