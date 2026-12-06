package downloads

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// The look at the download folders. What it lists, Remove and Remove all
// imported (and the autopilot's Automatic) delete whole, so:
//   - a download's leftover is that download's own entry (ownEntry), and
//     never a folder that merely holds downloads' files;
//   - nothing any client that was asked still has is listed, whichever
//     client's download led the look to its folder;
//   - nothing in, or holding, a folder a client saves into is listed, nor
//     anything in a folder of a client that couldn't say what it has;
//   - a download's own entry that also holds other downloads' files, or
//     is a folder a client saves into, isn't listed, and the look says so;
//   - only a known download's own entry is imported or partial (and only
//     imported ones go by themselves); when a client couldn't be asked
//     what it has (turned off, or not answering), what is listed as no
//     one's says it may be that client's, and the look names the client.

// asked is a client the look could ask what it has and where it saves.
type asked struct {
	cfg   dbgen.DownloadClient
	items []client.Item
	guard ownGuard
}

// ownAt is a download, by its own entry or by where its files are (local,
// a path key).
type ownAt struct {
	d     dbgen.Download
	cfg   dbgen.DownloadClient
	local string
}

// folderAt is a folder the look reads, and the client whose download led
// it there.
type folderAt struct {
	path, client string
}

func (s *Service) findLeftovers(ctx context.Context) (Leftovers, error) {
	out := Leftovers{Items: []Leftover{}, Skipped: []string{}, CheckedAt: s.Clock.Now().UnixMilli()}
	clients, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return out, fmt.Errorf("read the download clients: %w", err)
	}
	// Every download's files, any client's: a folder holding another
	// download's is never one download's own (ownEntry).
	rowsOf := map[int64][]dbgen.Download{}
	var all []entryAt
	for _, cfg := range clients {
		rows, err := s.DB.Q.ListDownloadsOfClient(ctx, cfg.ID)
		if err != nil {
			return out, fmt.Errorf("read %s's downloads: %w", cfg.Name, err)
		}
		rowsOf[cfg.ID] = rows
		for _, d := range rows {
			if d.OutputPath != "" {
				all = append(all, entryAt{d.ID, pathKey(s.LocalPath(ctx, cfg.ID, d.OutputPath)), isActive(d.Status)})
			}
		}
	}
	held := holders(all)

	// Each client: where it saves and what it has. One that can't say
	// where it saves isn't looked at; one that can't say what it has isn't
	// either, and nothing in the folders it saves into is listed.
	//
	// Every client is asked what it has, StayArrwhile's downloads in it or
	// not: its torrents are never anyone's leftovers. One that couldn't be
	// asked (turned off, or not answering) may have torrents in a folder
	// another client's look reads, so what is listed as no one's says so.
	var looked, answered []asked
	var unasked []string
	var saves, unsure ownGuard
	for _, cfg := range clients {
		rows := len(rowsOf[cfg.ID]) > 0
		if cfg.Enabled == 0 {
			unasked = append(unasked, cfg.Name)
			if rows {
				out.Skipped = append(out.Skipped, cfg.Name+" is turned off, so its folders weren't looked at.")
			}
			continue
		}
		items, err := s.client(ctx, cfg).Items(ctx, "")
		if err != nil {
			unasked = append(unasked, cfg.Name)
			if g := s.guardFor(ctx, cfg, held); !g.failed {
				unsure.folders = append(unsure.folders, g.folders...)
				saves.folders = append(saves.folders, g.folders...)
			}
			if rows {
				out.Skipped = append(out.Skipped, cfg.Name+" couldn't be asked what it has, so its folders weren't looked at.")
			}
			continue
		}
		g := s.guardFor(ctx, cfg, held)
		saves.folders = append(saves.folders, g.folders...)
		answered = append(answered, asked{cfg, items, g})
		if !rows {
			continue
		}
		if g.failed {
			// Without every folder it saves into, a category's folder could
			// be taken for a leftover and deleted whole.
			out.Skipped = append(out.Skipped, cfg.Name+" couldn't say which folders it saves into, so its folders weren't looked at.")
			continue
		}
		looked = append(looked, asked{cfg, items, g})
	}
	mayBeTheirs := ""
	if len(unasked) > 0 {
		who, have, its := unasked[0], "what it has", "its"
		if len(unasked) > 1 {
			who = strings.Join(unasked[:len(unasked)-1], ", ") + " and " + unasked[len(unasked)-1]
			have, its = "what they have", "their"
		}
		mayBeTheirs = who + " couldn't be asked " + have + ", so this may be one of " + its + " torrents: check before you remove it."
		out.Skipped = append(out.Skipped, who+" couldn't be asked "+have+", so what is listed as no one's may be one of "+its+
			" torrents: check before you remove it.")
	}

	// Each download's own entry, and the folders around them.
	owns := map[string]ownAt{}    // by own entry, newest first
	paths := map[string][]ownAt{} // every download whose files are at a path, newest first
	var folders []folderAt
	var direct []folderAt // own entries whose folder isn't read: looked at where they are
	read := map[string]bool{}
	for _, a := range looked {
		for _, d := range rowsOf[a.cfg.ID] {
			if d.OutputPath == "" {
				continue
			}
			local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, a.cfg.ID, d.OutputPath)))
			own := ownEntry(a.guard, d, local)
			at := ownAt{d, a.cfg, pathKey(local)}
			if _, ok := owns[pathKey(own)]; !ok {
				owns[pathKey(own)] = at
			}
			paths[pathKey(local)] = append(paths[pathKey(local)], at)
			parent := filepath.Dir(own)
			if !namedAfter(filepath.Base(own), d.Title) || filepath.Dir(parent) == parent {
				// Not named after the download (an uploader's own file name),
				// so its folder isn't a download folder: the entry itself is
				// looked at.
				direct = append(direct, folderAt{own, a.cfg.Name})
				continue
			}
			if !read[pathKey(parent)] {
				read[pathKey(parent)] = true
				if s.insideLibrary(ctx, parent) == "" {
					folders = append(folders, folderAt{parent, a.cfg.Name})
				}
			}
		}
	}

	listed := map[string]bool{}
	notListed := map[string][]string{} // why → folders
	consider := func(p, by string) {
		key := pathKey(p)
		if listed[key] {
			return
		}
		listed[key] = true // looked at once, listed or not
		if _, err := os.Lstat(p); err != nil {
			return // gone, or not visible from here
		}
		// Anything a client that was asked still has: at it, inside it (a
		// one-file torrent in a folder: qBittorrent's content_path is the
		// file) or around it (item 157 D-4), whichever client's download
		// led here. Two clients may share a folder.
		for _, a := range answered {
			if _, used := s.itemAt(ctx, a.cfg, a.items, p, ""); used {
				return
			}
		}
		if unsure.within(p) || s.insideLibrary(ctx, p) != "" {
			return
		}
		// Inside another download's own entry, which is listed whole: not
		// again by itself (the same release grabbed again, its row's file in
		// the first one's folder).
		for k := filepath.Dir(key); k != filepath.Dir(k); k = filepath.Dir(k) {
			if _, own := owns[k]; own && !held[k].mixed {
				return
			}
		}
		o, known := owns[key]
		h, holds := held[key]
		if !known && holds && !h.mixed && filepath.Dir(h.key) == key && emptyDir(p) {
			// A download's own folder emptied since (its file removed, a
			// stray file after it): no one else's, and nothing in it.
			if at := paths[h.key]; len(at) > 0 {
				o, known = at[0], true
			}
		}
		if known && isActive(o.d.Status) {
			return // the queue still has it
		}
		switch {
		case saves.clientFolder(p):
			if known {
				notListed["is a folder a client saves into"] = append(notListed["is a folder a client saves into"], p)
			}
			return
		case known && holds && h.mixed:
			notListed["also holds other downloads' files"] = append(notListed["also holds other downloads' files"], p)
			return
		case !known && holds:
			return // a folder holding downloads' files, not one download's own
		}
		if s.sharedWith(ctx, o.d, p) != "" {
			// The same release grabbed again: the new copy writes here,
			// before its first poll says so (v0.4.3).
			return
		}
		l := Leftover{Path: filepath.ToSlash(p), Name: filepath.Base(p), Client: by}
		size, changed := sizeOf(p)
		l.Size, l.ModifiedAt = size, changed.UnixMilli()
		s.classify(ctx, &l, o.d, known)
		if known {
			l.Client = o.cfg.Name
			// The same files may be another row's too (the release grabbed
			// again): it is what the one that was imported says.
			for _, other := range paths[o.local] {
				if l.Kind == LeftImported {
					break
				}
				if other.d.ID != o.d.ID && !isActive(other.d.Status) {
					alt := Leftover{Path: l.Path, Name: l.Name, Size: l.Size, ModifiedAt: l.ModifiedAt}
					if s.classify(ctx, &alt, other.d, true); alt.Kind == LeftImported {
						alt.Client = other.cfg.Name
						l = alt
					}
				}
			}
		}
		if l.Kind == LeftUnknown && mayBeTheirs != "" {
			l.Note += " " + mayBeTheirs // Remove's confirm says it too
		}
		if l.Kind == LeftImported {
			l.Wait, l.WaitUntil = s.waitFor(changed)
		}
		out.Items = append(out.Items, l)
		out.Total += l.Size
		if l.Kind == LeftImported {
			out.Imported += l.Size
		}
	}
	for _, f := range folders {
		entries, err := os.ReadDir(f.path)
		if err != nil {
			continue // gone, or not visible from here
		}
		for _, e := range entries {
			name := e.Name()
			if systemEntry(name) || strings.HasPrefix(name, "_UNPACK_") {
				continue // the system's own (.DS_Store, @eaDir, #recycle), or SABnzbd unpacking
			}
			consider(filepath.Join(f.path, name), f.client)
		}
	}
	for _, f := range direct {
		consider(f.path, f.client)
	}
	for _, why := range []string{"also holds other downloads' files", "is a folder a client saves into"} {
		for _, p := range notListed[why] {
			out.Skipped = append(out.Skipped, filepath.ToSlash(p)+" holds what a download left, but it "+why+
				", so it wasn't listed: delete what you're sure of by hand.")
		}
	}
	order := map[string]int{LeftImported: 0, LeftPartial: 1, LeftUnknown: 2}
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.Kind != b.Kind {
			return order[a.Kind] < order[b.Kind]
		}
		return a.Size > b.Size
	})
	return out, nil
}

// within reports whether p is, holds or is inside one of the folders.
func (g ownGuard) within(p string) bool {
	key, sep := pathKey(p), string(filepath.Separator)
	for _, f := range g.folders {
		if f == key || strings.HasPrefix(f, key+sep) || strings.HasPrefix(key, f+sep) {
			return true
		}
	}
	return false
}

// emptyDir reports whether p is a folder with nothing in it but the
// cruft a system puts there.
func emptyDir(p string) bool {
	entries, err := os.ReadDir(p)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !cruft(e.Name()) {
			return false
		}
	}
	return true
}
