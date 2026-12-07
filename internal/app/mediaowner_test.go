package app_test

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// An owner who signs in with Plex or Jellyfin, and never with their
// StayArrwhile password, can still do everything the owner may: nothing
// asks them for a password they don't use. Every operation in openapi.yaml
// is called as the owner signed in each way, as the permission matrix
// calls it, and none may be refused, so an action added later that asks
// for the password is caught here.
func TestAnOwnerWhoSignsInWithPlexOrJellyfinMayDoAllTheOwnerMay(t *testing.T) {
	hw := newHouseholdWorld(t)
	// Connecting Plex links the connecting Plex account to the owner, who
	// may always sign in with it; Jellyfin needs the link and household
	// sign-in.
	connectPlexViaAPI(t, hw)
	var me map[string]any
	expect(t, hw.c.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	expect(t, hw.c.do("POST", fmt.Sprintf("/api/v1/users/%s/links", jsonNum(me["id"].(float64))),
		map[string]any{"serverId": hw.jfID, "externalId": jfUserID(hw, "h")}, nil), http.StatusOK)
	setSignIn(t, hw.c, "local+media")

	viaPlex := hw.h.client()
	var f map[string]any
	expect(t, viaPlex.do("POST", "/api/v1/auth/plex/pin", nil, &f), http.StatusCreated)
	hw.plex.Approve(f["code"].(string), hw.plex.Account("harbour-h").Token)
	flow := f["id"].(string)
	waitFor(t, "the Plex sign-in to be approved", 10*time.Second, func() bool {
		viaPlex.do("GET", "/api/v1/auth/plex/pin/"+flow, nil, &f)
		return f["done"] == true
	})
	expect(t, viaPlex.do("POST", "/api/v1/auth/plex/pin/"+flow+"/finish", nil, nil), http.StatusOK)
	viaJellyfin := hw.h.client()
	expect(t, viaJellyfin.do("POST", "/api/v1/auth/jellyfin", map[string]any{"username": "h", "password": "h-jellyfin-pass"}, nil), http.StatusOK)

	callers := []matrixCaller{
		{name: "the owner via Plex", c: viaPlex, role: "owner", signedIn: true},
		{name: "the owner via Jellyfin", c: viaJellyfin, role: "owner", signedIn: true},
	}
	for _, cl := range callers {
		var who map[string]any
		expect(t, cl.c.do("GET", "/api/v1/auth/me", nil, &who), http.StatusOK)
		if who["role"] != "owner" || who["id"] != me["id"] {
			t.Fatalf("%s is %v, want the owner %v", cl.name, who, me["id"])
		}
	}
	var wrong []string
	for _, op := range matrixOps(t) {
		if op.access == "" || skipWhenAllowed[op.id] != "" {
			continue
		}
		for _, cl := range callers {
			if !allowedFor(op, cl) {
				t.Fatalf("%s (x-access %s) isn't the owner's: this test expects every operation to be", op.id, op.access)
			}
			status, title := matrixCall(t, cl, op)
			refused := status == http.StatusUnauthorized || status == http.StatusForbidden
			if op.access == "public" {
				refused = status == http.StatusUnauthorized && title == "Please sign in"
			}
			if refused {
				wrong = append(wrong, fmt.Sprintf("%s %s (%s, x-access %s) as %s: %d %q", op.method, op.path, op.id, op.access, cl.name, status, title))
			}
		}
	}
	sort.Strings(wrong)
	if len(wrong) > 0 {
		t.Errorf("%d operations refuse an owner who signs in with a media server:\n  %s", len(wrong), strings.Join(wrong, "\n  "))
	}
}

// The same owner has no password they use, so no request asks for the
// caller's own password, except changing it. One that should check it's
// really them asks them to sign in again the way they signed in.
func TestNoRequestAsksForYourOwnPasswordButChangingIt(t *testing.T) {
	raw, err := os.ReadFile("../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths      map[string]map[string]any `yaml:"paths"`
		Components struct {
			Schemas       map[string]any `yaml:"schemas"`
			RequestBodies map[string]any `yaml:"requestBodies"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	ownPassword := regexp.MustCompile(`(?i)^(current|confirm|your|own|old)_?password$|^password_?(confirm|again|check)`)
	var asks []string
	seen := map[string]bool{}
	var walk func(op string, v any)
	walk = func(op string, v any) {
		switch x := v.(type) {
		case map[string]any:
			if ref, ok := x["$ref"].(string); ok {
				if seen[op+ref] {
					return
				}
				seen[op+ref] = true
				name := ref[strings.LastIndex(ref, "/")+1:]
				if strings.Contains(ref, "/requestBodies/") {
					walk(op, spec.Components.RequestBodies[name])
				} else {
					walk(op, spec.Components.Schemas[name])
				}
			}
			if props, ok := x["properties"].(map[string]any); ok {
				for k := range props {
					if ownPassword.MatchString(k) {
						asks = append(asks, op+": "+k)
					}
				}
			}
			for _, e := range x {
				walk(op, e)
			}
		case []any:
			for _, e := range x {
				walk(op, e)
			}
		}
	}
	for _, item := range spec.Paths {
		for _, o := range item {
			op, ok := o.(map[string]any)
			if !ok || op["operationId"] == "changePassword" {
				continue
			}
			id, _ := op["operationId"].(string)
			walk(id, op["requestBody"])
		}
	}
	sort.Strings(asks)
	if len(asks) > 0 {
		t.Errorf("these ask for the caller's own password, which an owner who signs in with Plex or Jellyfin doesn't use; "+
			"ask them to sign in again instead:\n  %s", strings.Join(asks, "\n  "))
	}
}
