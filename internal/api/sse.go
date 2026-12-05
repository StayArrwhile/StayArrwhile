package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

// CloseStreams ends every open event stream (the server is shutting down
// or restarting), so a graceful shutdown doesn't wait on them.
func (s *Server) CloseStreams() {
	s.closeOnce.Do(func() { close(s.streamsDone) })
}

// resyncEvery is the least time between two "resync" events on one stream.
const resyncEvery = 5 * time.Second

// StreamEvents implements GET /events (Server-Sent Events).
func (s *Server) StreamEvents(w http.ResponseWriter, r *http.Request) {
	p, ok := requireUser(w, r)
	if !ok {
		return
	}
	rc := http.NewResponseController(w)
	// The server's write timeout would cut a long-lived stream.
	_ = rc.SetWriteDeadline(time.Time{})

	// Who this stream is for, checked again while it's open (sse_viewer.go,
	// item 131 R7-1 and R7-8). Armed before reading, so a change made from
	// here on is never missed.
	changed := s.access.wait()
	v, err := s.streamViewerFor(r.Context(), p)
	if err != nil {
		s.fail(w, r, "open the event stream", err)
		return
	}
	admin := v.admin
	sub := s.Bus.Subscribe(256, func(e events.Event) bool { return admin || e.Audience == events.Everyone })
	defer sub.Close()
	// recheck ends the stream (false) when its rights no longer hold; a role
	// change ends it too, so the subscription's filter above stays right.
	recheck := func() bool {
		changed = s.access.wait()
		return s.recheck(r, &v)
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx: don't buffer
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, "retry: 3000\n: connected\n\n"); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		return
	}

	hb := time.NewTicker(s.Heartbeat)
	defer hb.Stop()
	var lastResync time.Time
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.streamsDone:
			return
		case <-changed:
			if !recheck() {
				return
			}
			continue
		case <-hb.C:
			if !recheck() {
				return
			}
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
		case e, open := <-sub.C:
			if !open {
				return
			}
			// A change that came in with this event is applied first.
			select {
			case <-changed:
				if !recheck() {
					return
				}
			default:
			}
			e, ok := s.shape(r.Context(), v, e)
			if !ok {
				continue
			}
			b, err := json.Marshal(e)
			if err != nil {
				s.log.Error("encode event", "type", e.Type, "err", err)
				continue
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", e.ID, e.Type, b); err != nil {
				return
			}
		}
		// This stream fell behind and the bus dropped events for it (it never
		// waits for a subscriber). Say so once, in their place, and the page
		// refetches what it shows, as it does after a reconnect (v0.2.3,
		// hardening E6).
		//
		// At most one every resyncEvery: each makes the page refetch
		// everything, and a stream that stays behind during a flood must not
		// turn every event into one (field notes item 25 was such a flood).
		if time.Since(lastResync) >= resyncEvery {
			if missed := sub.TakeDropped(); missed > 0 {
				lastResync = time.Now()
				b, _ := json.Marshal(events.Event{Type: events.Resync, At: time.Now().UTC(), Data: map[string]any{"missed": missed}})
				if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", events.Resync, b); err != nil {
					return
				}
				s.log.Info("event stream fell behind; told the page to refetch", "missed", missed)
			}
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}
