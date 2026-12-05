package api

import (
	"context"
	"net/http"
)

// A change someone asked for runs to its end, whether or not they wait for
// the answer. A browser cancels its requests when the page reloads or moves
// on, and Go cancels a request's context with them: an Add on a title's
// page followed at once by a reload approved the request, then failed to
// add the film ("add film: context canceled"), so nothing was searched.
//
// So every request that changes something (POST, PUT, PATCH and DELETE, on
// every API the server mounts: the native one, the Radarr, Sonarr and
// Prowlarr ones and the feeds) keeps its request's values but not its
// cancellation. It still stops when StayArrwhile stops (Lifetime). A read
// stops when the browser leaves, as before: nobody is waiting for it.
func (s *Server) finishWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !changes(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
		defer cancel()
		if life, ok := r.Context().Value(lifetimeKey{}).(context.Context); ok {
			defer context.AfterFunc(life, cancel)()
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// changes reports whether a request with this method may change something.
func changes(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

type lifetimeKey struct{}

// Lifetime marks ctx as StayArrwhile's own lifetime, for the HTTP server's
// base context: a change someone asked for stops when ctx ends (the app is
// stopping), never because their browser went away.
func Lifetime(ctx context.Context) context.Context {
	return context.WithValue(ctx, lifetimeKey{}, ctx)
}
