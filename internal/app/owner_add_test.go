package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Field notes item 109. CI's browser test added Wren from its page as the
// owner, and Wren stayed "requested" with no search note: no film, no
// search, while a long metadata refresh ran beside it. The refresh wasn't
// it (an owner's Add during one is quick and searched). In that lane an
// earlier test had a member ask for "the first title free to ask for",
// which can be Wren. The owner's Add then only added a vote to that
// pending request ("Me too"), so nothing was approved, added or searched.
// An Add from someone whose requests are approved at once is a yes: it
// approves the open request it joins.
func TestAnOwnersAddApprovesSomeoneElsesPendingRequest(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": "Dora", "username": "dora", "email": "dora@home.lan",
		"role": "member", "password": "a long local password dora"}, nil), http.StatusCreated)
	dora := w.h.client()
	expect(t, dora.do("POST", "/api/v1/auth/login", map[string]any{"username": "dora", "password": "a long local password dora"}, nil), http.StatusOK)
	var asked map[string]any
	expect(t, dora.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812007, "source": "discover"}, &asked), http.StatusCreated)
	if r, _ := asked["request"].(map[string]any); r == nil || r["status"] != "pending" {
		t.Fatalf("Dora's request = %v, want pending", asked)
	}

	// The owner presses Add on Wren's page.
	var added map[string]any
	resp := w.c.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812007, "source": "title"}, &added)
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("the owner's Add: %d %v", resp.StatusCode, added)
	}
	waitFor(t, "Wren in the library and searched", 20*time.Second, func() bool {
		var title map[string]any
		w.c.do("GET", "/api/v1/titles/film/812007", nil, &title)
		note, _ := title["searchNote"].(string)
		return title["inLibrary"] == true && note != ""
	})
	// Dora's request is the one approved, with the owner's vote on it.
	var list struct {
		Requests []map[string]any `json:"requests"`
	}
	expect(t, w.c.do("GET", "/api/v1/requests?status=all", nil, &list), http.StatusOK)
	n := 0
	for _, r := range list.Requests {
		if r["tmdbId"] == float64(812007) {
			n++
			if r["status"] == "pending" {
				t.Errorf("Wren's request is still pending: %v", r)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d requests for Wren, want Dora's one", n)
	}
}

// Only someone who may decide requests turns a Me too into a yes: a member
// whose own asks are approved at once, joining someone else's pending
// request, adds a vote and nothing more (R7-7: approving other people's
// requests is its own permission, and the asker's quota pays for theirs).
func TestAnAutoApprovedMembersMeTooOnlyVotes(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	member := func(name string) *client {
		var u map[string]any
		expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": name, "username": strings.ToLower(name),
			"email": strings.ToLower(name) + "@home.lan", "role": "member", "password": "a long local password " + name}, &u), http.StatusCreated)
		c := w.h.client()
		expect(t, c.do("POST", "/api/v1/auth/login", map[string]any{"username": strings.ToLower(name), "password": "a long local password " + name}, nil), http.StatusOK)
		if name == "Eli" {
			expect(t, w.c.do("PATCH", "/api/v1/users/"+jsonNum(u["id"].(float64)), map[string]any{"autoApprove": true}, nil), http.StatusOK)
		}
		return c
	}
	dora, eli := member("Dora"), member("Eli")
	expect(t, dora.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812007, "source": "discover"}, nil), http.StatusCreated)
	var joined map[string]any
	resp := eli.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812007, "source": "discover"}, &joined)
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("Eli's Me too: %d %v", resp.StatusCode, joined)
	}
	r, _ := joined["request"].(map[string]any)
	if joined["merged"] != true || r == nil || r["status"] != "pending" {
		t.Fatalf("Eli's Me too = %v, want a vote on Dora's pending request", joined)
	}
	if votes, _ := r["votes"].([]any); len(votes) != 1 {
		t.Errorf("votes = %v, want Eli's", r["votes"])
	}
	var title map[string]any
	w.c.do("GET", "/api/v1/titles/film/812007", nil, &title)
	if title["inLibrary"] == true {
		t.Errorf("Wren was added by a member's Me too: %v", title)
	}
}

// The owner's "Add with…" on a title a member has asked for approves with
// the owner's choices (item 158 Q-3): it approved with the member's
// profile and empty options, so the film was added in 1080p, followed and
// searched at once, against the owner's 4K and unticked Follow and Search
// now, and the dialog closed as if they had been kept.
func TestAnOwnersAddWithChoicesKeepsThemOnAPendingRequest(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": "Dora", "username": "dora", "email": "dora@home.lan",
		"role": "member", "password": "a long local password dora"}, nil), http.StatusCreated)
	dora := w.h.client()
	expect(t, dora.do("POST", "/api/v1/auth/login", map[string]any{"username": "dora", "password": "a long local password dora"}, nil), http.StatusOK)
	var asked map[string]any
	expect(t, dora.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812007, "source": "discover"}, &asked), http.StatusCreated)
	uhd := w.profiles["UHD-2160p"]
	if r, _ := asked["request"].(map[string]any); r == nil || r["profileId"] == float64(uhd) {
		t.Fatalf("Dora's request = %v, want another profile than UHD-2160p", asked)
	}

	var added map[string]any
	resp := w.c.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812007, "source": "palette",
		"profileId": uhd, "monitored": false, "searchNow": false}, &added)
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("the owner's Add with…: %d %v", resp.StatusCode, added)
	}
	var film map[string]any
	waitFor(t, "Wren in the library", 20*time.Second, func() bool {
		var list struct {
			Items []map[string]any `json:"items"`
		}
		w.c.do("GET", "/api/v1/films", nil, &list)
		for _, f := range list.Items {
			if f["tmdbId"] == float64(812007) {
				film = f
				return true
			}
		}
		return false
	})
	if film["profileId"] != float64(uhd) || film["monitored"] != false {
		t.Errorf("the owner chose UHD-2160p (%d), not followed, no search; Wren was added with profile %v, monitored %v",
			uhd, film["profileId"], film["monitored"])
	}
	var title map[string]any
	w.c.do("GET", "/api/v1/titles/film/812007", nil, &title)
	if note, _ := title["searchNote"].(string); note != "" {
		t.Errorf("Wren was searched against the owner's unticked Search now: %q", note)
	}
}

// A member who may approve requests, but isn't an admin, can't approve
// someone's request with a profile outside their own list by joining it,
// as Approve refuses it (R7-7); nothing is voted or approved.
func TestAnApproversAddCantPickAProfileTheyMayNotUse(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	member := func(name string, extra map[string]any) *client {
		var u map[string]any
		expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": name, "username": strings.ToLower(name),
			"email": strings.ToLower(name) + "@home.lan", "role": "member", "password": "a long local password " + name}, &u), http.StatusCreated)
		if extra != nil {
			expect(t, w.c.do("PATCH", "/api/v1/users/"+jsonNum(u["id"].(float64)), extra, nil), http.StatusOK)
		}
		c := w.h.client()
		expect(t, c.do("POST", "/api/v1/auth/login", map[string]any{"username": strings.ToLower(name), "password": "a long local password " + name}, nil), http.StatusOK)
		return c
	}
	dora := member("Dora", nil)
	expect(t, dora.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812007, "source": "discover"}, nil), http.StatusCreated)
	eli := member("Eli", map[string]any{"autoApprove": true, "permissions": []string{"request_film", "request_series", "manage_requests"},
		"allowedProfiles": []int64{w.profiles["HD-1080p"]}})
	var p map[string]any
	expect(t, eli.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812007, "source": "palette", "profileId": w.profiles["UHD-2160p"]}, &p), http.StatusForbidden)
	if p["title"] != "Profile not allowed" {
		t.Errorf("Eli's Add: %v", p)
	}
	var title map[string]any
	w.c.do("GET", "/api/v1/titles/film/812007", nil, &title)
	if title["inLibrary"] == true {
		t.Errorf("Wren was added: %v", title)
	}
}
