package downloads

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// A removal still owed. Rescue and Refuse fail a download, blocklist its
// release and search again before they ask its client to remove it (the
// row is claimed first, so nothing a person or the importer took is
// removed). When the client doesn't remove it (it is restarting, a dropped
// connection), the download is still there, downloading: the row is failed
// by then, so no poll followed it, and it went on to the end beside the new
// search's grab. The removal is kept owed on the row instead (cleanup
// "waiting", as an imported download waiting to be removed), and each poll
// tries it again, with its data, until the client no longer has it.

// RemovalOwed reports whether a download was failed by Rescue or Refuse and
// its client still has it, to be removed.
func RemovalOwed(d dbgen.Download) bool {
	return d.Status == "failed" && d.Cleanup == "waiting"
}

// oweRemoval records that the client of download d, failed by Rescue or
// Refuse, didn't remove it.
func (s *Service) oweRemoval(ctx context.Context, d dbgen.Download, client string, err error) {
	s.cleanMu.Lock()
	defer s.cleanMu.Unlock()
	note := fmt.Sprintf("Still in %s, which didn't remove it (%v): it is removed with its data once %s answers", client, err, client)
	if err := s.DB.Q.SetDownloadCleanup(ctx, dbgen.SetDownloadCleanupParams{ID: d.ID, Cleanup: "waiting", CleanupNote: note}); err != nil {
		s.Log.Warn("record a removal still owed; it isn't tried again", "download_id", d.ID, "err", err)
	}
}

// removeOwed is a poll's look at a removal still owed (cleanUp, holding
// cleanMu): the download goes with its data, as Rescue and Refuse remove it;
// one the client no longer lists is done.
func (s *Service) removeOwed(ctx context.Context, cfg dbgen.DownloadClient, d dbgen.Download, found bool) error {
	if found {
		if err := s.client(ctx, cfg).Remove(ctx, d.DownloadID, true); err != nil {
			s.Log.Warn("remove a failed download its client still has; the next poll tries again", "download_id", d.ID, "client", cfg.Name, "err", err)
			return fmt.Errorf("%s didn't remove it: %w", cfg.Name, err)
		}
		s.Log.Info("removed a failed download its client hadn't removed", "download_id", d.ID, "title", d.Title, "client", cfg.Name)
		s.setCleanup(ctx, d, "removed", "Removed from "+cfg.Name+" with its data")
		return nil
	}
	s.setCleanup(ctx, d, "removed", cfg.Name+" no longer has it")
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
		return fmt.Errorf("%s didn't answer: %w", cfg.Name, err)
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
