package downloads

import (
	"context"
	"fmt"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// --- The VPN guard (v0.4.0, F15) ---

// ClientBinding is one torrent client's network binding. Supported is
// false for a client that can't say (Err is set when asking failed).
type ClientBinding struct {
	Client    string
	Supported bool
	Binding   client.Binding
	Err       error
}

// Bindings asks every enabled torrent client what it is bound to.
func (s *Service) Bindings(ctx context.Context) []ClientBinding {
	rows, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return nil
	}
	var out []ClientBinding
	for _, r := range rows {
		if r.Enabled == 0 || protocolOf(r.Kind) != "torrent" {
			continue
		}
		cb := ClientBinding{Client: r.Name}
		if b, ok := s.client(ctx, r).(client.Bound); ok {
			cb.Supported = true
			cb.Binding, cb.Err = b.Binding(ctx)
		}
		out = append(out, cb)
	}
	return out
}

// TorrentRef is one torrent in a client.
type TorrentRef struct {
	ClientID int64
	Hash     string
	Title    string
}

// PauseTorrents pauses every torrent the enabled torrent clients have
// going, in every category (another app's too: nothing should leave the
// house without the VPN), and returns the ones it paused. Torrents already
// paused, or finished and stopped, are left as they are, so a resume only
// ever restarts what this paused. failed says, in words, what didn't.
// Each is recorded in vpn_paused before it is paused (audit R2-2: the
// clean-up reads that record, and a poll between the pause and a later
// record would take the pause for seeding done).
func (s *Service) PauseTorrents(ctx context.Context) (paused []TorrentRef, failed []string) {
	rows, err := s.DB.Q.ListDownloadClients(ctx)
	if err != nil {
		return nil, []string{err.Error()}
	}
	for _, r := range rows {
		if r.Enabled == 0 || protocolOf(r.Kind) != "torrent" {
			continue
		}
		c := s.client(ctx, r)
		items, err := c.Items(ctx, "")
		if err != nil {
			failed = append(failed, r.Name+": "+err.Error())
			continue
		}
		for _, it := range items {
			if it.State == client.Paused || it.SeedingDone {
				continue
			}
			ref := TorrentRef{ClientID: r.ID, Hash: strings.ToLower(it.ID), Title: it.Title}
			if err := s.markGuardPaused(ctx, ref); err != nil {
				failed = append(failed, r.Name+" didn't pause "+it.Title+": "+err.Error())
				continue
			}
			if err := c.SetPaused(ctx, it.ID, true); err != nil {
				_ = s.DB.Q.DeleteVPNPaused(ctx, dbgen.DeleteVPNPausedParams{ClientID: ref.ClientID, Hash: ref.Hash})
				failed = append(failed, r.Name+" didn't pause "+it.Title+": "+err.Error())
				continue
			}
			paused = append(paused, ref)
		}
	}
	s.Wake()
	return paused, failed
}

// PauseTorrent pauses one torrent in its client for the VPN guard (a grab
// while the VPN is down), recording it first as PauseTorrents does.
func (s *Service) PauseTorrent(ctx context.Context, cfg dbgen.DownloadClient, hash, title string) error {
	ref := TorrentRef{ClientID: cfg.ID, Hash: strings.ToLower(hash), Title: title}
	if err := s.markGuardPaused(ctx, ref); err != nil {
		return err
	}
	if err := s.client(ctx, cfg).SetPaused(ctx, hash, true); err != nil {
		_ = s.DB.Q.DeleteVPNPaused(ctx, dbgen.DeleteVPNPausedParams{ClientID: ref.ClientID, Hash: ref.Hash})
		return err
	}
	return nil
}

// markGuardPaused records a torrent the VPN guard is about to pause.
func (s *Service) markGuardPaused(ctx context.Context, t TorrentRef) error {
	if err := s.DB.Q.AddVPNPaused(ctx, dbgen.AddVPNPausedParams{ClientID: t.ClientID, Hash: t.Hash, Title: t.Title, PausedAt: s.Clock.Now().UnixMilli()}); err != nil {
		return fmt.Errorf("record the pause: %w", err)
	}
	return nil
}

// ResumeTorrent starts one torrent again in its client.
func (s *Service) ResumeTorrent(ctx context.Context, t TorrentRef) error {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, t.ClientID)
	if err != nil {
		return err
	}
	if err := s.client(ctx, cfg).SetPaused(ctx, t.Hash, false); err != nil {
		return fmt.Errorf("%s didn't resume %s: %w", cfg.Name, t.Title, err)
	}
	s.Wake()
	return nil
}
