package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveMusicBrainz is the owner-approved, one-off read-only check of the
// real MusicBrainz and Cover Art Archive (phase 8): four GET requests, one a
// second, JSON only, for "Daft Punk", decoded into the shapes this client
// reads. Never in CI: it runs only with STAYARR_MUSICBRAINZ_LIVE=1.
//
//	(a) /ws/2/artist?query=artist:"Daft Punk"&limit=1
//	(b) /ws/2/release-group?artist=<mbid>&type=album|ep&limit=5
//	(c) /ws/2/release?release-group=<first group>&inc=recordings+media&limit=1
//	(d) coverartarchive.org/release-group/<first group> (the JSON index; no image)
//
// The run on 21 Nov 2026 followed (d)'s redirect to archive.org's
// index.json (two more GETs of JSON); (d) now stops at the redirect, so the
// check never sends more than its four requests.
func TestLiveMusicBrainz(t *testing.T) {
	if os.Getenv("STAYARR_MUSICBRAINZ_LIVE") != "1" {
		t.Skip("set STAYARR_MUSICBRAINZ_LIVE=1 to run the one read-only check against the real MusicBrainz")
	}
	version := os.Getenv("STAYARR_MUSICBRAINZ_LIVE_VERSION")
	ua := UserAgentFor(version, "")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := New(DefaultBaseURL)
	c.UserAgent = func() string { return ua }
	c.MaxAttempts = 1 // a 503 is reported, never retried: four requests at most
	// Every request that leaves is timed and counted here.
	var sent []string
	var at []time.Time
	base := c.HTTP.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	timed := roundTrip(func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.Method+" "+r.URL.String())
		at = append(at, time.Now())
		return base.RoundTrip(r)
	})
	c.HTTP.Transport = timed
	t.Logf("User-Agent: %s", ua)

	// (a) the artist.
	var a struct {
		Count   int      `json:"count"`
		Artists []Artist `json:"artists"`
	}
	if err := c.get(ctx, "/artist", url.Values{"query": {`artist:"Daft Punk"`}, "limit": {"1"}}, 0, &a); err != nil {
		t.Fatalf("(a) artist search: %v", err)
	}
	if len(a.Artists) != 1 {
		t.Fatalf("(a) %d artists", len(a.Artists))
	}
	ar := a.Artists[0]
	t.Logf("(a) %d matches; first: %q %s · type %q · country %q · since %q · score %d · sort %q · %d aliases · %d tags",
		a.Count, ar.Name, ar.ID, ar.Type, ar.Country, ar.LifeSpan.Begin, ar.Score, ar.SortName, len(ar.Aliases), len(ar.Tags))
	if ar.Name != "Daft Punk" || !validMBID(ar.ID) || ar.SortName == "" || ar.Type == "" || ar.Score <= 0 {
		t.Errorf("(a) fields the client reads are missing: %+v", ar)
	}

	// (b) its albums and EPs.
	var b struct {
		Count  int            `json:"release-group-count"`
		Groups []ReleaseGroup `json:"release-groups"`
	}
	if err := c.get(ctx, "/release-group", url.Values{"artist": {ar.ID}, "type": {"album|ep"}, "limit": {"5"}}, 0, &b); err != nil {
		t.Fatalf("(b) release groups: %v", err)
	}
	if len(b.Groups) == 0 {
		t.Fatalf("(b) no release groups")
	}
	for _, g := range b.Groups {
		t.Logf("(b) %s %q · %s %v · first released %q", g.ID, g.Title, g.PrimaryType, g.SecondaryTypes, g.FirstReleaseDate)
		if !validMBID(g.ID) || g.Title == "" || (g.PrimaryType != "Album" && g.PrimaryType != "EP") {
			t.Errorf("(b) fields the client reads are missing or not album/EP: %+v", g)
		}
	}
	t.Logf("(b) %d release groups in all (albums and EPs)", b.Count)
	first := b.Groups[0]

	// (c) one release of the first group, with its track list.
	var r struct {
		Count    int       `json:"release-count"`
		Releases []Release `json:"releases"`
	}
	if err := c.get(ctx, "/release", url.Values{"release-group": {first.ID}, "inc": {"recordings+media"}, "limit": {"1"}}, 0, &r); err != nil {
		t.Fatalf("(c) releases: %v", err)
	}
	if len(r.Releases) != 1 {
		t.Fatalf("(c) %d releases", len(r.Releases))
	}
	rel := r.Releases[0]
	tracks, withLength, withRecording := 0, 0, 0
	for _, m := range rel.Media {
		for _, tr := range m.Tracks {
			tracks++
			if tr.Length > 0 || tr.Recording.Length > 0 {
				withLength++
			}
			if validMBID(tr.Recording.ID) {
				withRecording++
			}
		}
	}
	t.Logf("(c) %d releases of %q; first: %s %q · %s · %s · %q · %d media (%s) · %d tracks, %d with a length, %d with a recording id",
		r.Count, first.Title, rel.ID, rel.Title, rel.Status, rel.Country, rel.Date, len(rel.Media), formats(rel), tracks, withLength, withRecording)
	if len(rel.Media) > 0 && len(rel.Media[0].Tracks) > 0 {
		tr := rel.Media[0].Tracks[0]
		t.Logf("(c) track 1: position %d · number %q · %q · %d ms · recording %s", tr.Position, tr.Number, tr.Title, tr.Length, tr.Recording.ID)
	}
	if !validMBID(rel.ID) || tracks == 0 || withLength != tracks || withRecording != tracks || rel.Media[0].TrackCount != len(rel.Media[0].Tracks) {
		t.Errorf("(c) fields the client reads are missing: %+v", rel)
	}

	// (d) the Cover Art Archive's answer for the group, a second after (c).
	// Its index lives on archive.org: a redirect is reported, not followed.
	if d := time.Until(at[len(at)-1].Add(time.Second + spacingMargin)); d > 0 {
		time.Sleep(d)
	}
	hc := &http.Client{Timeout: 30 * time.Second, Transport: timed, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://coverartarchive.org/release-group/"+first.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", ua)
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("(d) cover art index: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	t.Logf("(d) %s · %s", resp.Status, resp.Header.Get("Location"))
	switch {
	case resp.StatusCode == http.StatusNotFound:
		t.Logf("(d) the group has no cover art (the client shows its CSS geometry then)")
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		if loc := resp.Header.Get("Location"); !strings.HasSuffix(loc, "/index.json") {
			t.Errorf("(d) redirected somewhere unexpected: %q", loc)
		}
	case resp.StatusCode == http.StatusOK:
		var idx struct {
			Images []struct {
				Front      bool              `json:"front"`
				Thumbnails map[string]string `json:"thumbnails"`
			} `json:"images"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&idx); err != nil {
			t.Fatalf("(d) cover art index isn't JSON: %v", err)
		}
		t.Logf("(d) %d images", len(idx.Images))
	default:
		t.Errorf("(d) %s", resp.Status)
	}

	// Only MusicBrainz's three are bound by its one-a-second rule, but all
	// four keep it.
	for i, u := range sent {
		gap := ""
		if i > 0 {
			d := at[i].Sub(at[i-1])
			gap = " (+" + d.Round(time.Millisecond).String() + ")"
			if d < time.Second {
				t.Errorf("request %d left %v after the one before", i+1, d)
			}
		}
		t.Logf("sent %d%s: %s", i+1, gap, u)
	}
	if len(sent) != 4 {
		t.Errorf("%d requests left, not 4", len(sent))
	}
	st := c.Stats()
	t.Logf("MusicBrainz requests sent: %d (back-offs %d); Cover Art Archive: 1", st.Requests, st.BackOffs)
	if st.Requests != 3 || st.BackOffs != 0 {
		t.Errorf("sent %d MusicBrainz requests with %d back-offs", st.Requests, st.BackOffs)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Error("ran out of time")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func formats(r Release) string {
	var f []string
	for _, m := range r.Media {
		f = append(f, m.Format)
	}
	return strings.Join(f, ", ")
}
