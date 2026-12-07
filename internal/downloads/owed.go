package downloads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// A removal still owed. Rescue and Refuse fail a download, blocklist its
// release and search again before they ask its client to remove it (the
// row is claimed first, so nothing a person or the importer took is
// removed); a person's Remove (and the autopilot's Block and search again)
// marks it removed first, for the same reason. When the client doesn't
// remove it (it is restarting, a dropped connection), the download is still
// there, downloading: the row is failed or removed by then, so no poll
// followed it, and it went on to the end beside the new search's grab. The
// removal is kept owed on the row instead (cleanup "waiting", as an
// imported download waiting to be removed), and each poll tries it again,
// with its data, until the client no longer has it.

// RemovalOwed reports whether a download was failed by Rescue or Refuse, or
// removed by a person, and its client still has it, to be removed. A
// person's Remove on a download whose removal was owed keeps it owed: it
// was taken for an imported download waiting to be removed, and "Remove
// after import" off cleared it while the torrent stayed.
func RemovalOwed(d dbgen.Download) bool {
	return (d.Status == "failed" || d.Status == "removed") && d.Cleanup == "waiting"
}

// NotRemoved is a removal its download client didn't make: it is owed, and
// each poll tries it again. Its words leave out the address the client was
// asked at (plainErr); Unwrap has the whole error, for the log.
type NotRemoved struct {
	Client string
	Err    error
}

func (e *NotRemoved) Error() string { return e.Client + " didn't remove it: " + plainErr(e.Err) }
func (e *NotRemoved) Unwrap() error { return e.Err }

// plainErr is a download client's error in words for a card or a note:
// without the URL it was asked at, which a card showed whole.
func plainErr(err error) string {
	if err == nil {
		return ""
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return "it didn't answer in time"
		}
		err = ue.Err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "it didn't answer in time"
	}
	var oe *net.OpError
	if errors.As(err, &oe) {
		var se *os.SyscallError
		if errors.As(oe.Err, &se) {
			return "it couldn't be reached: " + se.Err.Error()
		}
		return "it couldn't be reached"
	}
	return strings.TrimSuffix(err.Error(), ".")
}

// oweRemoval records that the client of download d, failed by Rescue or
// Refuse or removed by a person, didn't remove it, and says so.
func (s *Service) oweRemoval(ctx context.Context, d dbgen.Download, client string, err error) *NotRemoved {
	s.cleanMu.Lock()
	defer s.cleanMu.Unlock()
	note := fmt.Sprintf("Still in %s, which didn't remove it (%s): it is removed with its data once %s answers", client, plainErr(err), client)
	if err := s.DB.Q.SetDownloadCleanup(ctx, dbgen.SetDownloadCleanupParams{ID: d.ID, Cleanup: "waiting", CleanupNote: note}); err != nil {
		s.Log.Warn("record a removal still owed; it isn't tried again", "download_id", d.ID, "err", err)
	}
	return &NotRemoved{Client: client, Err: err}
}

// removeFromClient asks download d's client to remove it with its data,
// for Rescue, Refuse and a person's Remove; the row is failed or removed
// already. Its data stays when something else uses it (sharedFiles), and
// the clean-up note says so. A removal the client doesn't make, or one it
// can't be asked about, is owed: the error is a *NotRemoved. withData says
// the client was asked to delete the files too.
func (s *Service) removeFromClient(ctx context.Context, d dbgen.Download) (withData bool, err error) {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil {
		return false, s.oweRemoval(ctx, d, "its download client", err)
	}
	user, err := s.sharedFiles(ctx, cfg, d)
	if err != nil {
		s.Log.Warn("ask a download client what it has before a removal; each poll tries again", "download_id", d.ID, "client", cfg.Name, "err", err)
		return false, s.oweRemoval(ctx, d, cfg.Name, err)
	}
	if err := s.client(ctx, cfg).Remove(ctx, d.DownloadID, user == ""); err != nil {
		s.Log.Warn("remove a download from its client; each poll tries again", "download_id", d.ID, "client", cfg.Name, "err", err)
		return false, s.oweRemoval(ctx, d, cfg.Name, err)
	}
	switch {
	case user != "":
		s.Log.Info("removed a download from its client and kept its files, which another download uses", "download_id", d.ID, "client", cfg.Name, "user", user)
		s.cleanMu.Lock()
		s.setCleanup(ctx, d, "removed", "Removed from "+cfg.Name+"; its files were kept: "+user+" uses them")
		s.cleanMu.Unlock()
	case d.Cleanup == "waiting":
		// What was owed, or an import's clean-up waiting, is done.
		s.cleanMu.Lock()
		s.setCleanup(ctx, d, "removed", "Removed from "+cfg.Name+" with its data")
		s.cleanMu.Unlock()
	}
	return user == "", nil
}

// sharedFiles names what else uses download d's files ("" when nothing): a
// download on its way at, in or around them (the same release grabbed
// again, by hand under another hash), or another of the client's items (a
// cross-seed). Removing d with its data would take them from under it, as
// removeImported already knew. An error means the client couldn't say.
func (s *Service) sharedFiles(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download) (string, error) {
	if d.OutputPath == "" {
		return "", nil // no files known yet (a magnet still fetching): the client deletes only its own
	}
	local := filepath.Clean(filepath.FromSlash(s.LocalPath(ctx, d.ClientID, d.OutputPath)))
	if other := s.sharedWith(ctx, d, local); other != "" {
		return "the download " + other, nil
	}
	user, err := s.clientUses(ctx, cfg, local, d.DownloadID)
	if err != nil || user == "" {
		return "", err
	}
	return user + " in " + cfg.Name, nil
}

// removeOwed is a poll's look at a removal still owed (cleanUp, holding
// cleanMu): the download goes with its data, as Rescue and Refuse remove it,
// unless something else uses its files (sharedFiles); one the client no
// longer lists is done.
func (s *Service) removeOwed(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, found bool) error {
	if !found {
		s.setCleanup(ctx, d, "removed", cfg.Name+" no longer has it")
		return nil
	}
	user, err := s.sharedFiles(ctx, cfg, d)
	if err != nil {
		s.Log.Warn("ask a download client what it has before a removal; the next poll tries again", "download_id", d.ID, "client", cfg.Name, "err", err)
		return &NotRemoved{Client: cfg.Name, Err: err}
	}
	if err := s.client(ctx, cfg).Remove(ctx, d.DownloadID, user == ""); err != nil {
		s.Log.Warn("remove a download its client still has; the next poll tries again", "download_id", d.ID, "client", cfg.Name, "err", err)
		return &NotRemoved{Client: cfg.Name, Err: err}
	}
	note := "Removed from " + cfg.Name + " with its data"
	if user != "" {
		note = "Removed from " + cfg.Name + "; its files were kept: " + user + " uses them"
	}
	s.Log.Info("removed a download its client hadn't removed", "download_id", d.ID, "title", d.Title, "client", cfg.Name, "files_deleted", user == "")
	s.setCleanup(ctx, d, "removed", note)
	return nil
}

// RemoveOwed tries a removal still owed now (a card's "Try again now"): nil
// once the client no longer has the download, or when nothing is owed.
func (s *Service) RemoveOwed(ctx context.Context, id int64) error {
	s.cleanMu.Lock()
	defer s.cleanMu.Unlock()
	d, err := s.DB.Q.GetDownload(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !RemovalOwed(d)) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the download: %w", err)
	}
	if strings.Contains(d.DownloadID, "#") {
		s.setCleanup(ctx, d, "", "The same release was grabbed again; that download looks after these files now")
		return nil
	}
	cfg, err := s.DB.Q.GetDownloadClient(ctx, d.ClientID)
	if err != nil {
		return fmt.Errorf("its download client couldn't be read: %w", err)
	}
	items, err := s.client(ctx, cfg).Items(ctx, "")
	if err != nil {
		return &NotRemoved{Client: cfg.Name, Err: err}
	}
	found := false
	for _, it := range items {
		found = found || strings.EqualFold(it.ID, d.DownloadID)
	}
	return s.removeOwed(ctx, cfg, d, found)
}

// LeaveToOwner gives a removal still owed up: the owner removes the
// download in its client themselves (a card's "I'll remove it myself").
func (s *Service) LeaveToOwner(ctx context.Context, id int64) error {
	s.cleanMu.Lock()
	defer s.cleanMu.Unlock()
	d, err := s.DB.Q.GetDownload(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !RemovalOwed(d)) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the download: %w", err)
	}
	s.setCleanup(ctx, d, "kept", "Left in its download client for you to remove")
	return nil
}
