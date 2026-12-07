package downloads

import (
	"context"
	"fmt"
	"strings"
	"time"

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

// ResumeTorrent starts one torrent again in its client. It is marked as
// resumed before the client is asked, and the guard deletes its record of
// the pause only after, so a poll that looked at the client while the
// guard had it paused, and decides after the resume, still finds one or
// the other (pausedByGuard).
func (s *Service) ResumeTorrent(ctx context.Context, t TorrentRef) error {
	cfg, err := s.DB.Q.GetDownloadClient(ctx, t.ClientID)
	if err != nil {
		return err
	}
	k := guardKey{t.ClientID, strings.ToLower(t.Hash)}
	s.markResuming(k)
	err = s.client(ctx, cfg).SetPaused(ctx, t.Hash, false)
	s.markResumed(k) // on an error too: the client may have taken it
	if err != nil {
		return fmt.Errorf("%s didn't resume %s: %w", cfg.Name, t.Title, err)
	}
	s.Wake()
	return nil
}

// resumeSettle is how long a torrent the guard resumed has to show its
// client seeding again. Until it does, a stop the client reports may
// still be the guard's pause: a client can take the resume and go on
// reporting the torrent stopped for a moment, and the resume wakes the
// poller at once.
const resumeSettle = time.Minute

// guardKey is a torrent in a client, by its lowercase hash.
type guardKey struct {
	client int64
	hash   string
}

// resumeMark is a torrent the guard resumed: n numbers the resume among
// all of them (0 while its client is being asked), at is when its client
// had been asked.
type resumeMark struct {
	n  uint64
	at time.Time
}

// markResuming marks a torrent the guard is about to resume. Marks an
// hour old go: no answer a client gave before them is still waiting for
// a decision.
func (s *Service) markResuming(k guardKey) {
	s.guardMu.Lock()
	defer s.guardMu.Unlock()
	now := s.Clock.Now()
	for o, m := range s.resumed {
		if m.n != 0 && now.Sub(m.at) >= time.Hour {
			delete(s.resumed, o)
		}
	}
	if s.resumed == nil {
		s.resumed = map[guardKey]resumeMark{}
	}
	s.resumed[k] = resumeMark{}
}

// markResumed numbers a torrent's resume once its client has been asked.
func (s *Service) markResumed(k guardKey) {
	s.guardMu.Lock()
	defer s.guardMu.Unlock()
	s.resumes++
	s.resumed[k] = resumeMark{n: s.resumes, at: s.Clock.Now()}
}

// resumeCount is how many resumes have been numbered. A poll reads it
// before it asks any client: a resume numbered above it may have come
// after the client's answer.
func (s *Service) resumeCount() uint64 {
	s.guardMu.Lock()
	defer s.guardMu.Unlock()
	return s.resumes
}

// justResumed reports whether a client's answer about a torrent, given
// after asOf resumes had been numbered (0: not known when), may still show
// the guard's pause of a torrent it has since resumed. seeding says the
// answer showed it seeding: once an answer given after the resume does
// (or the torrent has had resumeSettle to start), the mark has done its
// work and goes.
func (s *Service) justResumed(clientID int64, hash string, seeding bool, asOf uint64) bool {
	k := guardKey{clientID, strings.ToLower(hash)}
	s.guardMu.Lock()
	defer s.guardMu.Unlock()
	m, ok := s.resumed[k]
	switch {
	case !ok:
		return false
	case m.n == 0 || m.n > asOf:
		return true // the answer may be from before the resume
	case !seeding && s.Clock.Now().Sub(m.at) < resumeSettle:
		return true // the client may not show the resume yet
	}
	delete(s.resumed, k)
	return false
}
