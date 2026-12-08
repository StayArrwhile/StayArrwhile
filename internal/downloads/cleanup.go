package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// AfterImport handles "Remove after import" for a download just imported:
// once the client is done with it (usenet at once; a torrent when seeding
// stops, which needs seeding limits set in the client), it is removed from
// the client with its files. A torrent still seeding is looked at again on
// every poll until then (field notes item 14).
func (s *Service) AfterImport(ctx context.Context, d dbgen.Download, seedingDone bool) {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil || cfg.RemoveCompleted == 0 {
		return
	}
	s.cleanMu.Lock()
	defer s.cleanMu.Unlock()
	if err := s.DB.Q.SetDownloadCleanup(ctx, dbgen.SetDownloadCleanupParams{ID: d.ID, Cleanup: "waiting"}); err != nil {
		s.Log.Warn("mark download for clean-up", "download_id", d.ID, "err", err)
		return
	}
	if d.Protocol == "torrent" && !seedingDone {
		s.Log.Info("imported; removing from the client once seeding stops", "download_id", d.ID, "title", d.Title, "client", cfg.Name)
		return
	}
	// When the importer asked the client isn't known here (0): a resume
	// since may not show in its answer, and the poller decides.
	if s.pausedByGuard(ctx, d, 0) {
		s.Log.Info("imported; the VPN guard paused it, so it is removed once it has seeded after the VPN is back", "download_id", d.ID, "title", d.Title, "client", cfg.Name)
		return
	}
	s.removeImported(ctx, cfg, d, "")
}

// pausedByGuard reports whether a stop the client reported for this
// torrent, in an answer given after asOf resumes had been numbered
// (resumeCount; 0: not known when), may be the VPN guard's pause. A
// finished torrent it paused reads as stopped (stoppedUP), exactly like
// one whose seeding limit stopped it, so "seeding done" can't be trusted
// for it (audit R2-2). The guard records a torrent before pausing it, so
// a poll can't see the pause without the record; and it marks a torrent
// before resuming it and deletes the record after, so an answer from
// before the resume can't be read once the record is gone without the
// mark. The record is read first, since the mark outlives it.
func (s *Service) pausedByGuard(ctx context.Context, d dbgen.Download, asOf uint64) bool {
	if d.Protocol != "torrent" {
		return false
	}
	n, err := s.DB.Q.IsVPNPaused(ctx, dbgen.IsVPNPausedParams{ClientID: d.ClientID, Hash: d.DownloadID})
	if err != nil || n > 0 {
		return true // unsure: keep it, and look again next poll
	}
	return s.justResumed(d.ClientID, d.DownloadID, false, asOf)
}

// cleanUp looks at imported downloads still waiting to be removed: the
// ones the client has stopped seeding go, with their files; the ones it no
// longer lists are done. It looks at the failed ones whose removal is
// still owed too (owed.go). asOf is resumeCount when the poll began, before
// it asked the client.
func (s *Service) cleanUp(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, it client.Item, found bool, asOf uint64) {
	// The import job (AfterImport) may be removing this one right now, and
	// the poll listed it a moment ago: take turns, and look again (v0.2.3,
	// hardening D7).
	s.cleanMu.Lock()
	defer s.cleanMu.Unlock()
	cur, err := s.DB.Q.GetDownload(ctx, d.ID)
	if err != nil || cur.Cleanup != "waiting" {
		return
	}
	if strings.Contains(cur.DownloadID, "#") {
		// The same release was grabbed again: FreeDownloadHash gave this
		// one's hash to the new grab (item 69), so the torrent and its
		// folder are that download's now. Not finding it under the old id
		// doesn't mean the client dropped it, and nothing of it is this
		// one's to remove (v0.4.3, item 124).
		s.setCleanup(ctx, d, "", "The same release was grabbed again; that download looks after these files now")
		return
	}
	if RemovalOwed(cur) {
		_ = s.removeOwed(ctx, cfg, cur, found) // a removal Rescue or Refuse still owes (owed.go)
		return
	}
	if cfg.RemoveCompleted == 0 {
		_ = s.DB.Q.SetDownloadCleanup(ctx, dbgen.SetDownloadCleanupParams{ID: d.ID, Cleanup: "", CleanupNote: "Remove after import was turned off"})
		return
	}
	if !found {
		// The client removed it by itself (its share limit), and only the
		// torrent: the files stayed in the download folder for ever (item
		// 124). They go now, with the same guards as a removal.
		left, later := s.removeLeftFiles(ctx, cfg, d)
		if later {
			return // the client didn't say what it has: a later poll looks again
		}
		note := "Removed in " + cfg.Name
		if left != "" {
			note += "; " + left
		}
		s.setCleanup(ctx, d, "removed", note)
		return
	}
	if d.Protocol == "torrent" && !it.SeedingDone {
		s.justResumed(d.ClientID, d.DownloadID, true, asOf) // seen seeding: a resume has shown
		return
	}
	if s.pausedByGuard(ctx, d, asOf) {
		return
	}
	s.removeImported(ctx, cfg, d, it.OutputPath)
}

// removeImported removes an imported download from its client and deletes
// its files there. Imports from torrents hardlink or copy, so the library
// has its own copy; but the files are kept (only the torrent goes) when
// they sit inside a library root folder, and nothing is removed while any
// file the import placed is missing from the library. The caller holds
// cleanMu.
func (s *Service) removeImported(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, remote string) {
	if remote == "" {
		remote = d.OutputPath
	}
	if missing := s.missingImports(ctx, d); missing != "" {
		note := "Not removed: the imported file " + missing + " isn't in the library any more, so the download may be the only copy."
		s.setCleanup(ctx, d, "kept", note)
		s.Log.Warn("kept a download after import", "download_id", d.ID, "title", d.Title, "reason", note)
		return
	}
	deleteData := true
	note := "Removed from " + cfg.Name + " with its files"
	local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, d.ClientID, remote)))
	if remote == "" {
		deleteData, note = false, "Removed from "+cfg.Name+"; it didn't say where the files are, so they were kept"
	} else if root := s.insideLibrary(ctx, local); root != "" {
		deleteData, note = false, "Removed from "+cfg.Name+"; its files were kept because they are inside the library folder "+root
	} else if other := s.sharedWith(ctx, d, local); other != "" {
		// The same release grabbed again shares these files: the client
		// would delete them from under it (v0.4.3).
		deleteData, note = false, "Removed from "+cfg.Name+"; its files were kept: the download "+other+" uses the same folder"
	}
	if deleteData {
		// A cross-seeded torrent (another hash, the same files) seeds from
		// them, in this client or another, and the client would delete them
		// from under it. When a client can't say, the next poll asks again.
		clients, err := s.askEveryClient(ctx)
		if err != nil {
			s.Log.Warn("remove imported download from client", "download_id", d.ID, "client", cfg.Name, "err", err)
			return
		}
		if user := s.usedBy(ctx, clients, d, local); user != "" {
			deleteData, note = false, "Removed from "+cfg.Name+"; its files were kept: "+user+" uses them too"
		}
	}
	if err := s.client(ctx, cfg).Remove(ctx, d.DownloadID, deleteData); err != nil {
		s.Log.Warn("remove imported download from client", "download_id", d.ID, "client", cfg.Name, "err", err)
		return // tried again on the next poll
	}
	if deleteData && d.Protocol == "usenet" {
		_, kept, err := s.removeOwnFolder(ctx, cfg, d, remote, false)
		if err != nil {
			s.Log.Warn("keep a finished download's folder: a download client didn't say what it has", "download_id", d.ID, "err", err)
			kept = "its folder was kept: a download client didn't say what it has, so Left in the download folder looks at it later"
		}
		if kept != "" {
			note = "Removed from " + cfg.Name + "; " + kept
		}
	}
	s.setCleanup(ctx, d, "removed", note)
	s.Log.Info("removed an imported download from the client", "download_id", d.ID, "title", d.Title, "client", cfg.Name,
		"files_deleted", deleteData, "path", filepath.ToSlash(local))
}

// setCleanup records what became of a download after its import, on the
// download and on its import's history lines (item 124).
func (s *Service) setCleanup(ctx context.Context, d dbgen.Download, state, note string) {
	_ = s.DB.Q.SetDownloadCleanup(ctx, dbgen.SetDownloadCleanupParams{ID: d.ID, Cleanup: state, CleanupNote: note})
	if note != "" {
		_ = s.DB.Q.SetHistoryCleanup(ctx, dbgen.SetHistoryCleanupParams{Note: note, DownloadID: &d.ID, Since: d.GrabbedAt})
	}
}

// removeLeftFiles deletes what an imported download's client left in the
// download folder when it removed the download by itself (item 124), and
// says what it did, for the clean-up note ("" when nothing was left). Only
// the download's own folder or file goes (removeOwnFolder's guards), only
// when every file its import placed is still in the library, only once
// every client has said nothing it still has uses them, and only when
// nothing in it changed in the last half hour. later is true when a client
// couldn't say: nothing is done, and a later poll looks again.
func (s *Service) removeLeftFiles(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download) (note string, later bool) {
	if d.OutputPath == "" {
		return "", false
	}
	local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, d.ClientID, d.OutputPath)))
	if _, err := os.Stat(local); errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	if missing := s.missingImports(ctx, d); missing != "" {
		return "its files were kept: the imported file " + missing + " isn't in the library any more, so the download may be the only copy", false
	}
	gone, kept, err := s.removeOwnFolder(ctx, cfg, d, d.OutputPath, true)
	switch {
	case err != nil:
		s.Log.Info("a dropped download's files wait for the download clients to answer", "download_id", d.ID, "err", err)
		return "", true
	case kept != "":
		return kept, false
	case gone == "":
		return "", false
	}
	return "StayArrwhile deleted " + gone + ", which it had left behind", false
}

// removeOwnFolder deletes a finished download's own folder (usenet; and a
// torrent the client removed by itself, item 124).
// SABnzbd's "delete with files" removes only a job's incomplete folder,
// never the finished one, so it was left behind (audit C1-4); Sonarr deletes
// it itself the same way. It deletes only what exists, isn't in (or
// holding) a library root folder, and is named after the download: a
// folder by its whole name, as SABnzbd names a job's folder (releaseFolder:
// with a second copy's number or a tag after the title, never a folder
// whose name only starts with the title, which may be a category's or
// someone's), a file by its start. Nothing any enabled client has is at,
// in or around it, and a one-file torrent's file goes with the folder of
// its own it is in, within the look's bounds (oneFileFolder). With quiet,
// nothing in it may have changed in the last half hour.
//
// It reads the database and asks every client first, and looks at what is
// on disk last, just before it deletes: a file written while a client was
// being asked is seen, and keeps what it is in.
//
// gone says what went ("the folder …", "" when nothing was there), kept
// why it stayed, in words for the clean-up note. An error: a client
// couldn't be asked what it has, nothing was deleted, and a later look
// decides.
func (s *Service) removeOwnFolder(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, remote string, quiet bool) (gone, kept string, err error) {
	if remote == "" {
		return "", "it didn't say where the files are, so they were kept", nil
	}
	local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, d.ClientID, remote)))
	fi, err := os.Stat(local)
	if errors.Is(err, os.ErrNotExist) {
		return "", "", nil
	} else if err != nil {
		return "", "its files couldn't be looked at (" + err.Error() + "), so they were kept", nil
	}
	what := "its folder " + filepath.ToSlash(local)
	if !fi.IsDir() {
		what = "its file " + filepath.ToSlash(local)
	}
	if root := s.insideLibrary(ctx, local); root != "" {
		return "", "its files were kept because they are inside the library folder " + root, nil
	}
	if fi.IsDir() && !releaseFolder(filepath.Base(local), d.Title) || !fi.IsDir() && !namedAfter(filepath.Base(local), d.Title) {
		return "", what + " isn't named after the download, so it was kept", nil
	}
	if other := s.sharedWith(ctx, d, local); other != "" {
		return "", what + " was kept: the download " + other + " uses it now", nil
	}
	asked, err := s.askEveryClient(ctx)
	if err != nil {
		return "", "", err
	}
	if user := s.usedBy(ctx, asked, d, local); user != "" {
		return "", what + " was kept: " + user + " still uses it", nil
	}
	own := local
	if !fi.IsDir() {
		own = s.oneFileFolder(ctx, cfg, d, local, asked) // what is on disk last
	}
	if own == local && quiet {
		if _, changed := sizeOf(local); s.recent(changed) {
			// Something wrote there in the last half hour: perhaps the same
			// release grabbed again (v0.4.3). Left in the download folder
			// looks again once it has been quiet.
			return "", what + " changed in the last half hour, so it was kept for now", nil
		}
	}
	if own != local {
		what = "its folder " + filepath.ToSlash(own)
	}
	if err := os.RemoveAll(own); err != nil {
		s.Log.Warn("delete a finished download's folder", "download_id", d.ID, "path", filepath.ToSlash(own), "err", err)
		return "", what + " couldn't be deleted: " + err.Error(), nil
	}
	s.Log.Info("deleted a finished download's folder", "download_id", d.ID, "path", filepath.ToSlash(own))
	return "the " + strings.TrimPrefix(what, "its "), "", nil
}

// askEveryClient asks every enabled download client what it has, in every
// category. A download's files may be seeded by another client too (two
// clients saving into one folder, a cross-seed). An error: one couldn't be
// asked, and has said nothing, so the caller deletes nothing.
func (s *Service) askEveryClient(ctx context.Context) ([]asked, error) {
	clients, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the download clients: %w", err)
	}
	var out []asked
	for _, cfg := range clients {
		if cfg.Enabled == 0 {
			continue
		}
		items, err := s.client(ctx, cfg).Items(ctx, "")
		if err != nil {
			return nil, fmt.Errorf("ask %s what it has: %w", cfg.Name, err)
		}
		out = append(out, asked{cfg: cfg, items: items})
	}
	return out, nil
}

// usedBy names an item the clients have, other than download d itself,
// whose files are at local, in it or around it ("" when none).
func (s *Service) usedBy(ctx context.Context, clients []asked, d dbgen.Download, local string) string {
	for _, a := range clients {
		self := ""
		if a.cfg.ID == d.ClientID {
			self = d.DownloadID
		}
		if it, ok := s.itemAt(ctx, a.cfg, a.items, local, self); ok {
			if it.Title != "" {
				return it.Title + " in " + a.cfg.Name
			}
			return it.ID + " in " + a.cfg.Name
		}
	}
	return ""
}

// sharedWith names another download still on its way whose files are, or
// will be, at local ("" when there is none): the same release grabbed
// again downloads into the old copy's folder, so deleting that folder
// takes the new copy's files (v0.4.3's media run). A new download's row
// doesn't say where its files are until its first poll, so a download
// named after the folder counts too. When the downloads can't be read,
// the folder is kept.
func (s *Service) sharedWith(ctx context.Context, d dbgen.Download, local string) string {
	rows, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return "(one StayArrwhile couldn't read)"
	}
	key, sep := pathKey(local), string(filepath.Separator)
	for _, o := range rows {
		if o.ID == d.ID {
			continue
		}
		if o.OutputPath != "" {
			other := pathKey(s.LocalPath(ctx, o.ClientID, o.OutputPath))
			if other == key || strings.HasPrefix(other, key+sep) || strings.HasPrefix(key, other+sep) {
				return o.Title
			}
		}
		if namedAfter(filepath.Base(local), o.Title) {
			return o.Title
		}
	}
	return ""
}

// namedAfter reports whether a folder name is a release's (the client may
// have changed its punctuation or added ".1" for a second copy).
func namedAfter(folder, title string) bool {
	f, t := normName(folder), normName(title)
	return t != "" && strings.HasPrefix(f, t)
}

// normName is a name's letters and digits, in lower case.
func normName(x string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(x) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// insideLibrary returns the root folder p is in (or is), or "".
func (s *Service) insideLibrary(ctx context.Context, p string) string {
	roots, err := s.DB.Q.ListRootFolders(ctx)
	if err != nil {
		return "unknown (the root folders couldn't be read)"
	}
	return rootAround(roots, p)
}

// rootAround returns the root folder p is in, is or holds, or "".
func rootAround(roots []dbgen.RootFolder, p string) string {
	for _, r := range roots {
		root := filepath.Clean(filepath.FromSlash(r.Path))
		if rel, err := filepath.Rel(root, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return r.Path
		}
		if rel, err := filepath.Rel(p, root); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return r.Path // the download folder holds a root folder
		}
	}
	return ""
}

// missingImports returns a library path the download's import placed that
// is no longer on disk, or "".
func (s *Service) missingImports(ctx context.Context, d dbgen.Download) string {
	rows, err := s.DB.Q.HistoryForDownload(ctx, &d.ID)
	if err != nil {
		return "(history unreadable)"
	}
	for _, h := range rows {
		if h.Event != "imported" && h.Event != "upgraded" {
			continue
		}
		var data struct {
			Path string `json:"path"`
		}
		if json.Unmarshal([]byte(h.DataJson), &data) != nil || data.Path == "" {
			continue
		}
		if _, err := os.Stat(filepath.FromSlash(data.Path)); err != nil {
			return data.Path
		}
	}
	return ""
}
