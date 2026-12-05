package musicbrainz_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

func TestClientAgainstFake(t *testing.T) {
	fake := testfakes.NewMusicBrainz()
	defer fake.Close()
	c := musicbrainz.New(fake.URL)
	c.UserAgent = func() string { return musicbrainz.UserAgentFor("1.2.3", "") }
	ctx := context.Background()

	hits, err := c.SearchArtists(ctx, "The Northern Arc", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || hits[0].Name != "The Northern Arc" || hits[0].ID != testfakes.ArtistMBID(1) {
		t.Fatalf("search: %+v", hits)
	}
	a, err := c.Artist(ctx, testfakes.ArtistMBID(1))
	if err != nil || a.SortName != "Northern Arc, The" || len(a.Aliases) != 1 || len(a.Genres) != 2 {
		t.Fatalf("artist: %+v %v", a, err)
	}
	groups, err := c.ReleaseGroups(ctx, a.ID)
	if err != nil || len(groups) != 9 {
		t.Fatalf("groups: %d %v", len(groups), err)
	}
	rels, err := c.Releases(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	var live *musicbrainz.Release
	for i := range rels {
		if rels[i].ID == "00000000-0000-4000-a000-000000010502" {
			live = &rels[i]
		}
	}
	if live == nil || live.Formats() != "2×CD" || live.TrackCount() != 8 || live.ReleaseGroup == nil || live.ReleaseGroup.ID != testfakes.GroupMBID(105) {
		t.Fatalf("live 2×CD: %+v", live)
	}
	if live.Media[1].Tracks[0].Title != "Isobar (live)" || live.Media[1].Tracks[0].Length != 255_000 {
		t.Errorf("disc 2: %+v", live.Media[1].Tracks[0])
	}
	if _, err := c.Artist(ctx, "00000000-0000-4000-9000-000000000999"); err != musicbrainz.ErrNotFound {
		t.Errorf("unknown artist: %v", err)
	}
	for _, r := range fake.Requests() {
		if r.UserAgent != "StayArrwhile/1.2.3 ( https://github.com/StayArrwhile/StayArrwhile )" {
			t.Errorf("User-Agent %q", r.UserAgent)
		}
		if r.Status != 200 && r.Status != 404 {
			t.Errorf("%s answered %d", r.Path, r.Status)
		}
	}
	if v := fake.Violations(); v != 0 {
		t.Errorf("%d requests broke the 1 per second limit", v)
	}
}

// TestRateLimitIsGlobal sends from many goroutines at once; the fake
// answers 503 to any request less than a second after the previous one.
func TestRateLimitIsGlobal(t *testing.T) {
	if testing.Short() {
		t.Skip("takes 5 s")
	}
	fake := testfakes.NewMusicBrainz()
	defer fake.Close()
	c := musicbrainz.New(fake.URL)
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Artist(context.Background(), testfakes.ArtistMBID(1+i%3)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if v := fake.Violations(); v != 0 {
		t.Errorf("%d requests broke the limit", v)
	}
	if n := len(fake.Requests()); n != 6 {
		t.Errorf("%d requests", n)
	}
	if d := time.Since(start); d < 5*time.Second {
		t.Errorf("6 requests took %s; at 1 a second they need at least 5 s", d)
	}
	if st := c.Stats(); st.Requests != 6 || st.Waited < 5 {
		t.Errorf("stats %+v", st)
	}
}

func TestBacksOffOn503(t *testing.T) {
	fake := testfakes.NewMusicBrainz()
	defer fake.Close()
	c := musicbrainz.New(fake.URL)
	var slept []time.Duration
	c.Sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); time.Sleep(d); return nil }
	fake.FailNext(2)
	a, err := c.Artist(context.Background(), testfakes.ArtistMBID(2))
	if err != nil || a.Name != "Brightwater" {
		t.Fatalf("after back-off: %+v %v", a, err)
	}
	rs := fake.Requests()
	if len(rs) != 3 || rs[0].Status != 503 || rs[1].Status != 503 || rs[2].Status != 200 {
		t.Fatalf("requests %+v", rs)
	}
	if len(slept) != 2 || slept[0] < 2*time.Second || slept[1] < 4*time.Second {
		t.Errorf("back-off waits %v; want 2 s then 4 s", slept)
	}
	if st := c.Stats(); st.BackOffs != 2 {
		t.Errorf("stats %+v", st)
	}
	fake.FailNext(10)
	c.MaxAttempts = 2
	c.Sleep = func(context.Context, time.Duration) error { return nil }
	if _, err := c.Artist(context.Background(), testfakes.ArtistMBID(3)); err == nil || !strings.Contains(err.Error(), "gave up after 2 tries") {
		t.Errorf("give up: %v", err)
	}
}

func TestUserAgentRequired(t *testing.T) {
	fake := testfakes.NewMusicBrainz()
	defer fake.Close()
	c := musicbrainz.New(fake.URL)
	c.UserAgent = func() string { return "Go-http-client/1.1" }
	if _, err := c.Artist(context.Background(), testfakes.ArtistMBID(1)); err == nil {
		t.Error("the fake must refuse a request without a meaningful User-Agent")
	}
	if ua := musicbrainz.UserAgentFor("0.8.0", "owner@example.invalid"); ua != "StayArrwhile/0.8.0 ( owner@example.invalid )" {
		t.Errorf("contact: %q", ua)
	}
}
