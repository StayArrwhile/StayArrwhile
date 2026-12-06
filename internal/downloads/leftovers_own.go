package downloads

import (
	"context"
	"os"
	"path/filepath"
	"strings"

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

// entryAt is where a download's files are, as a path key, and whether the
// download is still on its way.
type entryAt struct {
	id     int64
	key    string
	active bool
}

// heldBy is what the downloads' files under a folder are.
type heldBy struct {
	// key is the one path every download under it has; mixed when
	// downloads at different paths are under it. Downloads of the same
	// release at the same path (a re-grab's own row) are one.
	key   string
	mixed bool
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
				h.key = e.key
			case h.key != e.key:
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

// ownEntry is download d's own entry, from local, where the client says its
// files are: local itself, or the folder it is in when local is a file or
// folder named after d in a folder named after d that ownRefused allows.
// Never more than one level up.
func ownEntry(g ownGuard, d dbgen.Download, local string) string {
	parent := filepath.Dir(local)
	if filepath.Dir(parent) == parent || !namedAfter(filepath.Base(local), d.Title) || !namedAfter(filepath.Base(parent), d.Title) {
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
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "it couldn't be looked in"
	}
	for _, e := range entries {
		if !namedAfter(e.Name(), d.Title) {
			return "it holds " + e.Name() + ", which isn't named after the download"
		}
	}
	return ""
}
