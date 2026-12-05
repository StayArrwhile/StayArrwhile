package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"

	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// What a live event stream sends, and to whom (field notes item 131).
//
// R7-1: every "everyone" event went to members and kids as it was: import
// paths, other people's requests with the owner's notes, titles above a
// kid's limit. The page only needs to know what to refetch, so a household
// stream gets each event cut down to its ids, and only the ones it may see.
//
// R7-8: a stream kept the rights it had when it opened. It now checks its
// credentials again on every heartbeat and whenever someone's access
// changes, and ends when they no longer hold or the role is different; the
// page reconnects with what it has now.

// accessSignal tells open streams that someone's access changed.
type accessSignal struct {
	mu sync.Mutex
	ch chan struct{}
}

// wait returns a channel closed at the next fire.
func (a *accessSignal) wait() <-chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ch == nil {
		a.ch = make(chan struct{})
	}
	return a.ch
}

func (a *accessSignal) fire() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ch != nil {
		close(a.ch)
		a.ch = nil
	}
}

// accessChanged makes every open event stream check its rights again: call
// it after changing an account's role, pages, permissions, suspension or
// sessions, or the API key.
func (s *Server) accessChanged() { s.access.fire() }

// streamViewer is who a stream is for.
type streamViewer struct {
	p      auth.Principal
	admin  bool
	user   users.User
	filter users.Filter
}

func (s *Server) streamViewerFor(ctx context.Context, p auth.Principal) (streamViewer, error) {
	v := streamViewer{p: p, admin: p.IsAdmin()}
	if v.admin || s.Users == nil {
		return v, nil
	}
	u, err := s.Users.Get(ctx, p.UserID)
	if err != nil {
		return v, err
	}
	v.user, v.filter = u, s.viewFilter(ctx, p)
	return v, nil
}

// principalNow reads the stream request's credentials again, as the
// middleware did when it opened.
func (s *Server) principalNow(r *http.Request) (auth.Principal, error) {
	key := r.Header.Get("X-Api-Key")
	if key == "" {
		key = r.URL.Query().Get("apikey")
	}
	if key != "" {
		return s.Auth.FromAPIKey(r.Context(), key)
	}
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		return s.Auth.FromSession(r.Context(), c.Value)
	}
	return auth.Principal{}, auth.ErrNoSession
}

// recheck refreshes v from the request's credentials. It reports false when
// the stream must end: the session or key is gone, or the role changed.
func (s *Server) recheck(r *http.Request, v *streamViewer) bool {
	p, err := s.principalNow(r)
	if err != nil || p.UserID != v.p.UserID || p.Role != v.p.Role || p.Via != v.p.Via {
		return false
	}
	nv, err := s.streamViewerFor(r.Context(), p)
	if err != nil {
		return false
	}
	*v = nv
	return true
}

// streamKeys are the parts of an event a household stream gets: enough to
// know what to refetch, nothing about files, downloads or other people.
var streamKeys = []string{"id", "kind", "itemKind", "itemId", "artistId", "albumId", "requestId", "mediaFileId", "status", "ok",
	"key", "step", "completed"}

// shape returns e as v may see it, or false when v mustn't see it at all.
func (s *Server) shape(ctx context.Context, v streamViewer, e events.Event) (events.Event, bool) {
	if v.admin {
		return e, true
	}
	if e.Audience != events.Everyone {
		return e, false
	}
	if re, ok := e.Data.(requests.Event); ok {
		// Their own requests and the ones they said "Me too" to; everyone's
		// with "see others" or "approve", as on the Requests page.
		if !slices.Contains(re.Watchers, v.p.UserID) && re.UserID != v.p.UserID &&
			!v.user.Can(users.PermSeeOthers) && !v.user.Can(users.PermManage) {
			return e, false
		}
	}
	data := map[string]any{}
	if b, err := json.Marshal(e.Data); err == nil {
		var all map[string]any
		if json.Unmarshal(b, &all) == nil {
			for _, k := range streamKeys {
				if val, ok := all[k]; ok {
					data[k] = val
				}
			}
		}
	}
	// Kids see nothing of a title above their limit.
	if !v.filter.Unlimited() {
		kind, _ := data["kind"].(string)
		if ik, ok := data["itemKind"].(string); ok {
			kind = ik
		}
		id, _ := data["itemId"].(float64)
		if id == 0 && (kind == "film" || kind == "series") {
			id, _ = data["id"].(float64)
		}
		if (kind == "film" || kind == "series") && id > 0 && e.Type != "item.deleted" && !s.itemAllowed(ctx, v.filter, kind, int64(id)) {
			return e, false
		}
	}
	e.Data = data
	return e, true
}
