package downloads

import (
	"context"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// TestSameFailedTorrentIsNotGrabbedAgain is audit R2-3's backstop (field
// notes item 126): a torrent that already failed for a title (rescued as
// stalled) isn't grabbed again automatically under another name, found by
// its info hash; a person's own choice still is. Only a failure of the
// swarm counts, one whose release went on the blocklist: a download that
// disappeared from the client says nothing of its swarm, and refusing it
// left the title stuck (v0.4.4, item 157 D-1).
func TestSameFailedTorrentIsNotGrabbedAgain(t *testing.T) {
	ctx := context.Background()
	s, _, _ := statusWorld(t, "failed")
	hash := "36cc4c6af2108de89885dd49ac5b37edfdbd1a3d"
	if _, err := s.DB.SQL.ExecContext(ctx, `UPDATE downloads SET download_id = ?`, hash+"#1"); err != nil {
		t.Fatal(err)
	}
	g := GrabRequest{ItemKind: "film", ItemID: 1, ItemName: "Northlight (2024)",
		Decision: decision.Decision{Candidate: decision.Candidate{Title: "Northlight.2024.1080p.BluRay.x264-OTHER", Protocol: decision.Torrent}}}
	magnet := client.Add{URL: "magnet:?xt=urn:btih:" + hash + "&dn=Northlight"}
	// It disappeared, or its files went: nothing blocklisted it.
	if err := s.sameFailedTorrent(ctx, g, magnet); err != nil {
		t.Fatalf("a torrent whose download only disappeared was refused: %v", err)
	}
	// Rescued as stalled, or reported failed by the client: blocklisted.
	if _, err := s.DB.SQL.ExecContext(ctx, `INSERT INTO blocklist (item_kind, item_id, source_title, reason, added_at)
		VALUES ('film', 1, 'Northlight.2024.1080p', 'stalled', 1)`); err != nil {
		t.Fatal(err)
	}
	err := s.sameFailedTorrent(ctx, g, magnet)
	if err == nil {
		t.Fatal("the same failed torrent, renamed, was let through")
	}
	if !ReleaseRefused(err) {
		t.Errorf("a search doesn't know it may take its next release: %v", err)
	}
	g.Manual = true
	if err := s.sameFailedTorrent(ctx, g, magnet); err != nil {
		t.Fatalf("a person's own choice was refused: %v", err)
	}
	g.Manual = false
	other := client.Add{URL: "magnet:?xt=urn:btih:0000000000000000000000000000000000000001&dn=Northlight"}
	if err := s.sameFailedTorrent(ctx, g, other); err != nil {
		t.Fatalf("another torrent was refused: %v", err)
	}
	g.ItemID = 2
	if err := s.sameFailedTorrent(ctx, g, magnet); err != nil {
		t.Fatalf("the torrent failed for another title only, yet was refused: %v", err)
	}
}

// TestNamedAfter: a finished download's folder is deleted only when it is
// named after the download (audit C1-4's guard).
func TestNamedAfter(t *testing.T) {
	for _, c := range []struct {
		folder, title string
		want          bool
	}{
		{"Glass.Harbour.2025.1080p.BluRay.x264-FLUX", "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", true},
		{"Glass Harbour 2025 1080p BluRay x264 FLUX.1", "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", true},
		{"complete", "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", false},
		{"stayarr-films", "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", false},
		{"Glass.Harbour.2025.1080p.BluRay.x264-FLUX", "", false},
	} {
		if got := namedAfter(c.folder, c.title); got != c.want {
			t.Errorf("namedAfter(%q, %q) = %v, want %v", c.folder, c.title, got, c.want)
		}
	}
}
