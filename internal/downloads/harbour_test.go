package downloads

import (
	"encoding/json"
	"strings"
	"testing"
)

// One state per download, whatever page shows it (v0.3.3).
func TestHarbourStates(t *testing.T) {
	blocked := json.RawMessage(`{"code":"low_confidence","title":"Import needs you: the tracks don't clearly match"}`)
	tests := []struct {
		name         string
		q            QueueItem
		state, words string
	}{
		{"queued", QueueItem{Status: "queued", Client: "qBittorrent"}, StateWaiting, "Waiting for a free slot in qBittorrent"},
		{"queued, no client name", QueueItem{Status: "queued"}, StateWaiting, "Waiting for a free slot in the download client"},
		{"downloading", QueueItem{Status: "downloading"}, StateAtSea, ""},
		{"downloading while the client moves files", QueueItem{Status: "downloading", Note: "qBittorrent is moving the finished files"}, StateAtSea, "qBittorrent is moving the finished files"},
		{"paused", QueueItem{Status: "paused"}, StateAtSea, "Paused"},
		{"stalled torrent", QueueItem{Status: "downloading", Stalled: true, Protocol: "torrent"}, StateDelayed, "No one is sending it right now"},
		{"stalled usenet", QueueItem{Status: "queued", Stalled: true, Protocol: "usenet", Client: "SABnzbd"}, StateDelayed, "SABnzbd reports a problem with it"},
		{"completed", QueueItem{Status: "completed"}, StateTaxiing, ""},
		{"importing", QueueItem{Status: "importing"}, StateTaxiing, ""},
		{"blocked with a card", QueueItem{Status: "blocked", Blocked: blocked}, StateDelayed, "The tracks don't clearly match"},
		{"blocked with an error only", QueueItem{Status: "blocked", Error: "DISK FULL."}, StateDelayed, "Disk full"},
		{"blocked with nothing said", QueueItem{Status: "blocked"}, StateDelayed, "Waiting for a decision"},
		// A failed download is searched for again, so it isn't lost.
		{"failed", QueueItem{Status: "failed", Error: "dead torrent"}, StateWaiting, "The download failed; looking for another copy"},
		{"imported", QueueItem{Status: "imported"}, StateDocked, ""},
		{"removed", QueueItem{Status: "removed"}, StateLost, "Removed from the queue"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := tt.q
			harbour(&q)
			if q.State != tt.state || q.Reason != tt.words {
				t.Fatalf("got %q %q, want %q %q", q.State, q.Reason, tt.state, tt.words)
			}
		})
	}
}

// The words never use the client's own status words as a status.
func TestHarbourWordsAvoidClientWords(t *testing.T) {
	for _, st := range []string{"queued", "downloading", "paused", "completed", "importing", "blocked", "failed", "imported", "removed"} {
		for _, stalled := range []bool{false, true} {
			q := QueueItem{Status: st, Stalled: stalled, Protocol: "torrent"}
			harbour(&q)
			for _, w := range []string{"downloading", "importing", "stalled", "Downloading", "Importing", "Stalled"} {
				if strings.Contains(q.Reason, w) {
					t.Errorf("%s (stalled %v): %q says %q", st, stalled, q.Reason, w)
				}
			}
		}
	}
}
