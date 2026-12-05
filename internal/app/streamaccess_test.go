package app_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

// stream opens c's live event stream. The channel closes when the server
// ends it.
func stream(t *testing.T, h *harness, c *client) <-chan sseEvent {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", h.srv.URL+"/api/v1/events", nil)
	if c.key != "" {
		req.Header.Set("X-Api-Key", c.key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream answered %d", resp.StatusCode)
	}
	ch := make(chan sseEvent, 4096)
	go func() {
		defer resp.Body.Close()
		defer close(ch)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var ev sseEvent
				if json.Unmarshal([]byte(data), &ev) == nil {
					ch <- ev
				}
			}
		}
	}()
	return ch
}

// upTo reads ch until an event of type marker (published after everything
// the test wants to see, so the stream has passed all of it).
func upTo(t *testing.T, ch <-chan sseEvent, marker string) []sseEvent {
	t.Helper()
	var out []sseEvent
	deadline := time.After(20 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("the stream ended before %s", marker)
			}
			if ev.Type == marker {
				return out
			}
			out = append(out, ev)
		case <-deadline:
			t.Fatalf("no %s on the stream", marker)
		}
	}
}

// R7-1: a household stream carried what the REST API hides from it: titles
// above a kid's limit, other people's requests with the owner's notes, and
// import paths. It now gets each event cut down to its ids, and only the
// ones it may see.
func TestHouseholdStreamsCarryOnlyWhatTheyMaySee(t *testing.T) {
	hw := newHouseholdWorld(t)
	ivy, _ := invite(t, hw.h, hw.c, "Ivy", "kids")
	sam, samID := invite(t, hw.h, hw.c, "Sam", "member")
	kid, member, owner := stream(t, hw.h, ivy), stream(t, hw.h, sam), stream(t, hw.h, hw.c)

	var film map[string]any // Saltmarsh: above a kid's limit
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812010, "monitored": true, "search": false}, &film), http.StatusCreated)
	var created map[string]any
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812012}, &created), http.StatusCreated)
	rid := int64(created["request"].(map[string]any)["id"].(float64))
	expect(t, hw.c.do("POST", fmt.Sprintf("/api/v1/requests/%d/decline", rid), map[string]any{"note": "OWNER-PRIVATE-NOTE"}, nil), http.StatusOK)
	// An import, as the importer publishes it.
	hw.h.app.Bus.Publish("import.done", events.Everyone, map[string]any{"downloadId": 7, "itemKind": "film", "itemId": 999,
		"title": "Low Tide", "path": "/media/films/Low Tide (2025)/Low.Tide.2025.2160p.mkv", "method": "hardlink"})
	hw.h.app.Bus.Publish("test.marker", events.Everyone, nil)

	secret := []string{"Saltmarsh", "OWNER-PRIVATE-NOTE", "Low.Tide", "/media/", "hardlink", "Ferryman"}
	check := func(who string, got []sseEvent, wantRequests int) {
		t.Helper()
		requests := 0
		for _, e := range got {
			s := string(e.Data)
			for _, x := range secret {
				if strings.Contains(s, x) {
					t.Errorf("%s's stream: %s %s", who, e.Type, s)
				}
			}
			if strings.Contains(s, fmt.Sprintf(`"userId":%d`, samID)) {
				t.Errorf("%s's stream names the requester: %s %s", who, e.Type, s)
			}
			if strings.HasPrefix(e.Type, "request.") {
				requests++
			}
			if e.Type == "item.added" && who == "kids account Ivy" {
				t.Errorf("Ivy was told of a title above her limit: %s", s)
			}
		}
		if requests != wantRequests {
			t.Errorf("%s's stream had %d request events, want %d", who, requests, wantRequests)
		}
	}
	check("kids account Ivy", upTo(t, kid, "test.marker"), 0)
	gotSam := upTo(t, member, "test.marker")
	check("member Sam", gotSam, 2) // their own request: created and declined
	imported := false
	for _, e := range gotSam {
		imported = imported || (e.Type == "import.done" && strings.Contains(string(e.Data), `"itemId":999`))
	}
	if !imported {
		t.Error("Sam should still hear that a title was imported (its id, to refetch)")
	}
	// The owner's stream is as it was.
	full := false
	for _, e := range upTo(t, owner, "test.marker") {
		full = full || strings.Contains(string(e.Data), "OWNER-PRIVATE-NOTE")
	}
	if !full {
		t.Error("the owner's stream lost the request's note")
	}
}

// R7-8: an open stream kept the rights it had when it opened, after the
// account was suspended or demoted. It now ends; the page reconnects with
// what the account has now.
func TestAStreamEndsWhenItsAccountLosesItsRights(t *testing.T) {
	hw := newHouseholdWorld(t)
	ada, adaID := invite(t, hw.h, hw.c, "Ada", "admin")
	bea, beaID := invite(t, hw.h, hw.c, "Bea", "admin")
	cy, _ := invite(t, hw.h, hw.c, "Cy", "admin")
	chA, chB, chC := stream(t, hw.h, ada), stream(t, hw.h, bea), stream(t, hw.h, cy)
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", adaID), map[string]any{"suspended": true}, nil), http.StatusOK)
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", beaID), map[string]any{"role": "member"}, nil), http.StatusOK)
	hw.h.app.Bus.Publish("test.admins-only", events.Admins, map[string]string{"release": "Secret.Release-GRP"})
	for _, x := range []struct {
		name string
		ch   <-chan sseEvent
	}{{"suspended Ada", chA}, {"demoted Bea", chB}} {
		deadline := time.After(10 * time.Second)
	read:
		for {
			select {
			case e, ok := <-x.ch:
				if !ok {
					break read
				}
				if e.Type == "test.admins-only" {
					t.Errorf("%s's open stream still received an admins-only event", x.name)
				}
			case <-deadline:
				t.Fatalf("%s's stream is still open", x.name)
			}
		}
	}
	// Cy, untouched, keeps theirs.
	upTo(t, chC, "test.admins-only")
}
