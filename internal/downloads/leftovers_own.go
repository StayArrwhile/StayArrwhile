package downloads

import (
	"context"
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
// up at most, and never a folder the client saves into (or one holding
// such a folder), never in or holding a library folder, and never one
// holding another download's files.

// entryAt is where a download's files are, as a path key.
type entryAt struct {
	id  int64
	key string
}

// holders maps every folder that holds a download's files (and the files'
// own path) to that download's id, or to -1 when it holds more than one
// download's.
func holders(entries []entryAt) map[string]int64 {
	out := map[string]int64{}
	for _, e := range entries {
		for k := e.key; ; {
			if id, ok := out[k]; !ok {
				out[k] = e.id
			} else if id != e.id {
				out[k] = -1
			}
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
	// folders are the client's download folders, as path keys; nil when
	// the client can't say where it saves, and then no folder is taken.
	folders []string
	// roots are the library's root folders (unknown: no folder is taken).
	roots      []dbgen.RootFolder
	rootsKnown bool
	// held is holders of every download's files, any client's.
	held map[string]int64
}

// guardFor asks the client where it saves: its save folder, its folder for
// unfinished downloads, its categories' own folders, and StayArrwhile's
// categories under the first two (where qBittorrent puts a category with
// no folder of its own), as this machine sees them.
func (s *Service) guardFor(ctx context.Context, cfg dbgen.DownloadClient, held map[string]int64) ownGuard {
	g := ownGuard{held: held}
	if roots, err := s.DB.Q.ListRootFolders(ctx); err == nil {
		g.roots, g.rootsKnown = roots, true
	}
	fc, ok := s.client(ctx, cfg).(client.Folders)
	if !ok {
		return g
	}
	folders, err := fc.SaveFolders(ctx)
	if err != nil || len(folders) == 0 {
		return g
	}
	g.folders = []string{}
	for _, f := range folders {
		local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, cfg.ID, f.Path)))
		g.folders = append(g.folders, pathKey(local))
		if f.Role != "save" && f.Role != "incomplete" {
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

// ownEntry is download d's own entry, from local, where the client says its
// files are: local itself, or the folder it is in when local is a file or
// folder named after d in a folder named after d that ownRefused allows.
// Never more than one level up.
func ownEntry(g ownGuard, d dbgen.Download, local string) string {
	parent := filepath.Dir(local)
	if filepath.Dir(parent) == parent || !namedAfter(filepath.Base(local), d.Title) || !namedAfter(filepath.Base(parent), d.Title) {
		return local
	}
	if ownRefused(g, d.ID, parent) != "" {
		return local
	}
	return parent
}

// ownRefused says why dir can't be download id's own folder ("" when it
// can).
func ownRefused(g ownGuard, id int64, dir string) string {
	if g.folders == nil {
		return "the client didn't say where it saves"
	}
	key, sep := pathKey(dir), string(filepath.Separator)
	for _, f := range g.folders {
		if f == key || strings.HasPrefix(f, key+sep) {
			return "it is, or holds, a folder the client saves into"
		}
	}
	if !g.rootsKnown {
		return "the library's folders couldn't be read"
	}
	if root := rootAround(g.roots, dir); root != "" {
		return "it is in, or holds, the library folder " + root
	}
	if held, ok := g.held[key]; ok && held != id {
		return "another download's files are in it"
	}
	return ""
}
