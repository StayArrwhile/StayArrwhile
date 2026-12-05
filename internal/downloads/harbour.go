package downloads

import (
	"encoding/json"
	"strings"
)

// The harbour's states (F3's board, and since v0.3.3 every place a title in
// flight appears): one code per download, decided here and nowhere else, so
// the Overview's board, the queue, Requests, the household's Home and a
// title's page can't disagree. The UI says Waiting, At sea, Unloading,
// Delayed, Docked and Lost.
const (
	StateWaiting = "waiting"  // not moving yet: a free slot, or a new copy being looked for
	StateAtSea   = "inflight" // downloading (or paused part-way)
	StateTaxiing = "taxiing"  // finished downloading; the files are being placed
	StateDelayed = "delayed"  // stuck: a person, or the client, has to do something
	StateDocked  = "landed"   // in the library
	StateLost    = "lost"     // gone, and nothing will try again
)

// harbour sets q.State and q.Reason from what the download is doing. The
// reason is plain words, for owners and admins; the API gives the household
// its own words (it never names an indexer or a client to them).
func harbour(q *QueueItem) {
	q.State, q.Reason = StateAtSea, ""
	switch q.Status {
	case "queued":
		if q.Stalled {
			q.State, q.Reason = StateDelayed, stalledWhy(q)
			return
		}
		q.State = StateWaiting
		if q.Client != "" {
			q.Reason = "Waiting for a free slot in " + q.Client
		} else {
			q.Reason = "Waiting for a free slot in the download client"
		}
	case "downloading":
		if q.Stalled {
			q.State, q.Reason = StateDelayed, stalledWhy(q)
			return
		}
		q.Reason = q.Note
	case "paused":
		q.Reason = "Paused"
	case "completed", "importing":
		q.State, q.Reason = StateTaxiing, q.Note
	case "blocked":
		q.State, q.Reason = StateDelayed, blockedWhy(q)
	case "failed":
		// A failed download is blocklisted and searched for again
		// (Service.failFrom), so it isn't lost: another copy is on its way.
		q.State, q.Reason = StateWaiting, "The download failed; looking for another copy"
	case "imported":
		q.State = StateDocked
	case "removed":
		q.State, q.Reason = StateLost, "Removed from the queue"
	}
}

// stalledWhy is a stuck download's reason in plain words.
func stalledWhy(q *QueueItem) string {
	if q.Protocol == "torrent" {
		return "No one is sending it right now"
	}
	if q.Client != "" {
		return q.Client + " reports a problem with it"
	}
	return "The download client reports a problem with it"
}

// blockedWhy is a held-up import's reason: the blocked card's own title
// without its "Import blocked:" lead ("The tracks don't clearly match"),
// else the error.
func blockedWhy(q *QueueItem) string {
	var b struct {
		Title string `json:"title"`
	}
	if len(q.Blocked) > 0 && json.Unmarshal(q.Blocked, &b) == nil && b.Title != "" {
		t := b.Title
		for _, lead := range []string{"Import blocked:", "Import needs you:", "Import paused:", "Import waiting:", "Import failed:"} {
			if strings.HasPrefix(t, lead) {
				t = strings.TrimPrefix(t, lead)
				break
			}
		}
		return sentence(t)
	}
	if e := strings.TrimSuffix(strings.TrimSpace(q.Error), "."); e != "" {
		return sentence(e)
	}
	return "Waiting for a decision"
}

// sentence makes "IMPORT BLOCKED" or "import blocked" read "Import blocked".
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	if strings.ToUpper(s) == s {
		s = strings.ToLower(s)
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Harbour sets the item's State and Reason from its Status (for an item
// built outside the service, from a download row alone).
func (q *QueueItem) Harbour() { harbour(q) }
