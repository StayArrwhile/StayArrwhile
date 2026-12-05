package app_test

import (
	"bytes"
	"net/http"
	"testing"
)

// TestDecidingRequestsChecksThePermissionFirst is from the permission
// matrix (F35 stage 2): approving or declining someone's request needs the
// "Approve other people's requests" permission, and the handlers read the
// body before the requests service checked it, so a member without it got
// "That request couldn't be read" for a body it couldn't send, instead of
// "Not available to your account". Class: every access check runs before
// anything in the request is read; TestPermissionMatrix holds every
// operation to it with a body no handler can read.
func TestDecidingRequestsChecksThePermissionFirst(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, nil, nil)
	expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": "Sam", "username": "sam", "email": "sam@home.lan",
		"role": "member", "password": "a long local password sam"}, nil), http.StatusCreated)
	sam := w.h.client()
	expect(t, sam.do("POST", "/api/v1/auth/login", map[string]any{"username": "sam", "password": "a long local password sam"}, nil), http.StatusOK)
	for _, verb := range []string{"approve", "decline"} {
		req, _ := http.NewRequest("POST", w.h.srv.URL+"/api/v1/requests/1/"+verb, bytes.NewReader([]byte("[]")))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", w.h.srv.URL)
		resp, err := sam.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s as a member without the permission, with a body it can't read: %d, want 403 before the body is read", verb, resp.StatusCode)
		}
	}
}
