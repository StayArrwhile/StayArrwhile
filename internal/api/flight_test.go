package api

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/requests"
)

type flightCase struct {
	Name  string          `json:"name"`
	Item  json.RawMessage `json:"item"`
	Title struct {
		Title  string `json:"title"`
		Poster string `json:"poster"`
		Href   string `json:"href"`
		TmdbID int64  `json:"tmdbId"`
	} `json:"title"`
	Flight map[string]any `json:"flight"`
}

func flightCases(t *testing.T) []flightCase {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "flight", "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []flightCase `json:"cases"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	return file.Cases
}

// The harbour board's flights are the same as the web's flightOfQueue
// makes of the live queue: one table (testdata/flight/cases.json), read by
// both (v0.3.3).
func TestFlightOfMatchesTheWeb(t *testing.T) {
	for _, c := range flightCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			var q downloads.QueueItem
			if err := json.Unmarshal(c.Item, &q); err != nil {
				t.Fatal(err)
			}
			f := flightOf(q, true, flightTitle{c.Title.Title, c.Title.Poster, c.Title.Href, c.Title.TmdbID})
			b, _ := json.Marshal(f)
			var got map[string]any
			_ = json.Unmarshal(b, &got)
			for k, want := range c.Flight {
				if !sameJSON(got[k], want) {
					t.Errorf("%s: got %v, want %v", k, got[k], want)
				}
			}
			for k := range got {
				if _, ok := c.Flight[k]; !ok {
					t.Errorf("%s: %v is not in the table", k, got[k])
				}
			}
		})
	}
}

func sameJSON(a, b any) bool {
	fa, okA := a.(float64)
	fb, okB := b.(float64)
	if okA && okB {
		return math.Abs(fa-fb) < 1e-6*math.Max(1, math.Abs(fb))
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// A member's flight never names the indexer or the client, carries no
// score, release name or download id, and says what is happening in the
// household's words (the design review's condition, v0.3.3).
func TestFlightForTheHousehold(t *testing.T) {
	for _, c := range flightCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			var q downloads.QueueItem
			if err := json.Unmarshal(c.Item, &q); err != nil {
				t.Fatal(err)
			}
			f := flightOf(q, false, flightTitle{c.Title.Title, c.Title.Poster, c.Title.Href, c.Title.TmdbID})
			if f.Client != nil || f.Indexer != nil || f.Score != nil || f.Release != nil || f.QueueId != nil {
				t.Fatalf("a member's flight carries the owner's facts: %+v", f)
			}
			if f.Reason != nil {
				for _, name := range []string{q.Client, q.Indexer} {
					if name != "" && strings.Contains(*f.Reason, name) {
						t.Fatalf("reason %q names %q", *f.Reason, name)
					}
				}
			}
			if q.State == downloads.StateDelayed && (f.Reason == nil || *f.Reason != "Held up · being looked at") {
				t.Fatalf("a delayed download for the household: %v", f.Reason)
			}
			if q.State == downloads.StateWaiting && (f.Reason == nil || *f.Reason != "Waiting for its turn") {
				t.Fatalf("waiting for the household: %v", f.Reason)
			}
		})
	}
}

// A request where it stands: waiting for a yes, waiting for a release,
// at sea with its download, docked, or lost when it couldn't be added. A
// declined one isn't in flight.
func TestRequestFlight(t *testing.T) {
	item := int64(12)
	at := downloads.QueueItem{ID: 9, ItemKind: "film", ItemID: 12, Status: "downloading", State: downloads.StateAtSea,
		Progress: 0.5, Size: 100, SizeLeft: 50, Client: "qBittorrent", Indexer: "Jetty", Title: "Northlight.2024"}
	byTitle := queueByTitle([]downloads.QueueItem{at})
	base := requests.View{ID: 3, Kind: "film", TMDbID: 812001, Title: "Northlight", User: requests.Person{ID: 2, Name: "Sam"}, Step: 2, Next: "Being looked for."}
	tests := []struct {
		status, state string
		itemID        *int64
		step          int
	}{
		{requests.Pending, "waiting", nil, 2},
		{requests.Approved, "waiting", nil, 2},
		{requests.Searching, "inflight", &item, 3},
		{requests.Available, "landed", &item, 2},
		{requests.Failed, "lost", nil, 2},
	}
	for _, tt := range tests {
		v := base
		v.Status, v.ItemID = tt.status, tt.itemID
		f := requestFlight(v, byTitle, false, "/title/film/812001")
		if f == nil || string(f.State) != tt.state {
			t.Fatalf("%s: got %+v, want %s", tt.status, f, tt.state)
		}
		if f.Step == nil || *f.Step != tt.step || f.RequestId == nil || *f.RequestId != 3 {
			t.Fatalf("%s: step %v, request %v", tt.status, f.Step, f.RequestId)
		}
		if f.ForName != nil || f.Client != nil {
			t.Fatalf("%s: a member's flight names %v / %v", tt.status, f.ForName, f.Client)
		}
	}
	v := base
	v.Status = requests.Declined
	if f := requestFlight(v, byTitle, true, ""); f != nil {
		t.Fatalf("declined: %+v", f)
	}
	v.Status, v.ItemID = requests.Searching, &item
	if f := requestFlight(v, byTitle, true, ""); f == nil || f.ForName == nil || *f.ForName != "Sam" || f.Client == nil {
		t.Fatalf("admin: %+v", f)
	}
}
