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
//   - a download's own entry that also holds other downloads' files (or
//     other releases' at its path), or is a folder a client saves into,
//     isn't listed, and the look says so;
//   - an own entry that is a folder not named after the download (the
//     release's name, a second copy's number or a tag after it: releaseFolder)
//     is listed only as unknown, saying what is in it, and only when its
//     client lists every folder it saves into; otherwise it isn't listed,
//     and the look says so;
//   - a leftover is what the newest download whose own entry it is says:
//     an older one's import doesn't vouch for newer files;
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

// ownAt is a download, by its own entry or by where its files are.
type ownAt struct {
	d   dbgen.Download
	cfg dbgen.DownloadClient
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
	rowsOf, all, err := s.everyDownload(ctx, clients)
	if err != nil {
		return out, err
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
		mayBeTheirs = who + " couldn't be asked " + have + ", so this may be one of " + its + " downloads: check before you remove it."
		out.Skipped = append(out.Skipped, who+" couldn't be asked "+have+", so what is listed as no one's may be one of "+its+
			" downloads: check before you remove it.")
	}

	// Each download's own entry, and the folders around them.
	owns := map[string]ownAt{}    // by own entry, newest first
	paths := map[string][]ownAt{} // every download whose files are at a path, newest first
	var folders []folderAt
	var direct []folderAt // own entries whose folder isn't read: looked at where they are
	read := map[string]bool{}
	every := map[int64]bool{} // clients that listed every folder they save into
	for _, a := range looked {
		every[a.cfg.ID] = a.guard.folders != nil
		for _, d := range rowsOf[a.cfg.ID] {
			if d.OutputPath == "" {
				continue
			}
			local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, a.cfg.ID, d.OutputPath)))
			own := ownEntry(a.guard, d, local)
			at := ownAt{d, a.cfg}
			if _, ok := owns[pathKey(own)]; !ok {
				owns[pathKey(own)] = at
			}
			paths[pathKey(local)] = append(paths[pathKey(local)], at)
			parent := filepath.Dir(own)
			if !namedAfter(filepath.Base(own), d.Title) || filepath.Dir(parent) == parent {
				// Not named after the download (an uploader's own file name,
				// an indexer's own name for its folder), so its folder isn't a
				// download folder: the entry is looked at where it is. A file
				// is the download's; a folder is never taken whole as its own,
				// and is listed only as unknown (consider), when its client
				// listed every folder it saves into and it isn't straight in
				// a volume's root.
				if fi, err := os.Lstat(own); err == nil && (!fi.IsDir() || (every[a.cfg.ID] && filepath.Dir(parent) != parent)) {
					direct = append(direct, folderAt{own, a.cfg.Name})
				}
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
		fi, err := os.Lstat(p)
		if err != nil {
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
			if at := paths[h.key]; len(at) > 0 && releaseFolder(filepath.Base(p), at[0].d.Title) {
				o, known = at[0], true
			}
		}
		if known && isActive(o.d.Status) {
			return // the queue still has it
		}
		// A folder not named after its download (a folder the client doesn't
		// name now, a season folder jobs are sorted into, an indexer's own
		// name for it) is never taken whole as its own: someone may keep
		// other things in it. It is listed as unknown, for a person to
		// remove after a confirm that says what is in it, and only when its
		// client listed every folder it saves into.
		named := !known || !fi.IsDir() || releaseFolder(filepath.Base(p), o.d.Title)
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
		case !named && !every[o.cfg.ID]:
			notListed[notNamed] = append(notListed[notNamed], p)
			return
		}
		if s.sharedWith(ctx, o.d, p) != "" {
			// The same release grabbed again: the new copy writes here,
			// before its first poll says so (v0.4.3).
			return
		}
		l := Leftover{Path: filepath.ToSlash(p), Name: filepath.Base(p), Client: by}
		size, changed := sizeOf(p)
		l.Size, l.ModifiedAt = size, changed.UnixMilli()
		// What the newest download whose own entry it is says: the files
		// there now are that one's. An older download at the same path that
		// was imported doesn't vouch for a newer one that never was.
		s.classify(ctx, &l, o.d, known)
		if known {
			l.Client = o.cfg.Name
		}
		if !named {
			l.Kind = LeftUnknown // never removed by itself
			l.Note = "Its name isn't the download's (" + o.d.Title + "), so it may hold more than that download's files: it's never removed by itself. " + l.Note
		}
		if l.Kind == LeftUnknown && mayBeTheirs != "" {
			l.Note += " " + mayBeTheirs // Remove's confirm says it too
		}
		if l.Kind == LeftUnknown && fi.IsDir() {
			l.Note += " " + whatsIn(p) // Remove's confirm says it too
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
	for _, why := range []string{"also holds other downloads' files", "is a folder a client saves into", notNamed} {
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

// notNamed is why a download's own folder isn't listed when it isn't named
// after the download.
const notNamed = "isn't named after the download whose files are in it"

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

// whatsIn names what is in an unknown folder, for its line and Remove's
// confirm: a person deciding to delete a folder StayArrwhile can't vouch
// for sees what goes with it. A system's own files (.DS_Store, "._" forks)
// aren't named; every folder is, a system's own too, as it may hold
// anything.
func whatsIn(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "What is in it couldn't be read."
	}
	var names []string
	for _, e := range entries {
		switch {
		case e.IsDir():
			names = append(names, "the folder "+e.Name())
		case !cruft(e):
			names = append(names, e.Name())
		}
	}
	const shown = 5
	switch n := len(names); {
	case n == 0 && len(entries) > 0:
		return "It holds only a system's own files, such as " + entries[0].Name() + "."
	case n == 0:
		return "It's empty."
	case n == 1:
		return "It holds " + names[0] + "."
	case n <= shown:
		return "It holds " + strings.Join(names[:n-1], ", ") + " and " + names[n-1] + "."
	default:
		return fmt.Sprintf("It holds %d things: %s and %d more.", n, strings.Join(names[:shown-1], ", "), n-shown+1)
	}
}

// emptyDir reports whether p is a folder with nothing in it but the
// cruft a system puts there.
func emptyDir(p string) bool {
	entries, err := os.ReadDir(p)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !cruft(e) {
			return false
		}
	}
	return true
}
