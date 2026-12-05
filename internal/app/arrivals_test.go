package app_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/postercolour"
)

// redPosters serves every artwork as a deep red picture, so the poster
// tint has a colour to find.
func redPosters(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 40; x++ {
			img.SetRGBA(x, y, color.RGBA{150, 20, 35, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(b.Bytes())
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

type overviewF3 struct {
	Landed []map[string]any `json:"landed"`
	Board  []map[string]any `json:"board"`
	Tint   *struct {
		Accent string `json:"accent"`
		Light  string `json:"light"`
		From   string `json:"from"`
	} `json:"tint"`
}

func boardRow(o overviewF3, state string) map[string]any {
	for _, r := range o.Board {
		if r["state"] == state {
			return r
		}
	}
	return nil
}

// TestArrivalsBoardInFlightAndDelayed is F3 part 2: a download shows on
// the Arrivals board as in flight with its progress; a blocked one is
// delayed, with why and a link to Needs you for the owner and only plain
// words for a member (who may open the Overview).
func TestArrivalsBoardInFlightAndDelayed(t *testing.T) {
	w := newFilmWorld(t, northlightReleases[:1], nil)
	t.Parallel()
	w.qbit.Step = 0.0001 // stays downloading
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	var o overviewF3
	expect(t, w.c.do("GET", "/api/v1/overview", nil, &o), http.StatusOK)
	if len(o.Board) != 0 || len(o.Landed) != 0 || o.Tint != nil {
		t.Fatalf("before any grab: %+v", o)
	}
	grab(t, w, id, 0)
	waitFor(t, "the board to show it in flight", 10*time.Second, func() bool {
		expect(t, w.c.do("GET", "/api/v1/overview", nil, &o), http.StatusOK)
		r := boardRow(o, "inflight")
		return r != nil && r["progress"] != nil && r["progress"].(float64) > 0
	})
	// v0.3.3: each row is a Flight, linking to the title's own page; the
	// fix is in Needs you. (A fresh answer each time: decoding into the
	// last one would keep its keys.)
	r := boardRow(o, "inflight")
	if r["title"] != "Northlight" || r["kind"] != "film" || r["href"] != "/title/film/812001" || r["quality"] != "Bluray-1080p" ||
		r["client"] != "qBittorrent" || r["queueId"] == nil {
		t.Errorf("in flight row = %v", r)
	}

	// Blocked: delayed, first on the board. (A poll under way can't write
	// "downloading" back over it: field notes item 28.)
	if _, err := w.h.app.DB.SQL.Exec("UPDATE downloads SET status = 'blocked', error = 'No video file was found in the download.'"); err != nil {
		t.Fatal(err)
	}
	o = overviewF3{}
	expect(t, w.c.do("GET", "/api/v1/overview", nil, &o), http.StatusOK)
	if len(o.Board) == 0 || o.Board[0]["state"] != "delayed" || o.Board[0]["href"] != "/title/film/812001" ||
		o.Board[0]["reason"] != "No video file was found in the download" {
		t.Fatalf("owner's delayed row = %v", o.Board)
	}

	// The board is the owner's: a member's Home (GET /home, v0.3.0) has no
	// board at all, and the Overview and its week are closed to them.
	var u map[string]any
	expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": "Sam", "username": "sam", "email": "sam@home.lan", "role": "member",
		"password": "a long local password sam"}, &u), http.StatusCreated)
	sam := w.h.client()
	expect(t, sam.do("POST", "/api/v1/auth/login", map[string]any{"username": "sam", "password": "a long local password sam"}, nil), http.StatusOK)
	var home map[string]any
	expect(t, sam.do("GET", "/api/v1/home", nil, &home), http.StatusOK)
	if raw := fmt.Sprint(home); home["board"] != nil || strings.Contains(raw, "video file") || strings.Contains(raw, "/activity") {
		t.Errorf("member's Home carries the board or the stuck download: %v", home)
	}
	for _, path := range []string{"/api/v1/overview", "/api/v1/overview/week"} {
		var prob map[string]any
		expect(t, sam.do("GET", path, nil, &prob), http.StatusForbidden)
		if d, _ := prob["detail"].(string); !strings.Contains(d, "owner's Home") {
			t.Errorf("%s: 403 problem = %v", path, prob)
		}
	}
	_ = id
}

// TestJustLandedTintAndWeek is F3 parts 1, 3 and 4: once a film is
// imported it lands on the board with its time, becomes the Just landed
// hero's slide (backdrop, short quality, Play), tints the Overview from its
// poster (clamped to the palette's contrast), and counts in This week; a
// week later it counts as last week's.
func TestJustLandedTintAndWeek(t *testing.T) {
	posters := redPosters(t)
	w := newFilmWorld(t, northlightReleases[:1], func(o *app.Options) { o.ImageBaseURL = posters })
	t.Parallel()
	var week struct {
		Since, Until      int64
		Current, Previous struct {
			Films, Episodes, Albums int
			Bytes                   int64
		}
	}
	expect(t, w.c.do("GET", "/api/v1/overview/week", nil, &week), http.StatusOK)
	if week.Current.Films != 0 || week.Previous.Films != 0 || week.Until-week.Since != 7*24*3600*1000 {
		t.Fatalf("empty week = %+v", week)
	}
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	grab(t, w, id, 0)
	waitFor(t, "the import", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	var o overviewF3
	waitFor(t, "the poster tint", 10*time.Second, func() bool {
		expect(t, w.c.do("GET", "/api/v1/overview", nil, &o), http.StatusOK)
		return o.Tint != nil
	})
	if len(o.Landed) != 1 {
		t.Fatalf("landed = %v", o.Landed)
	}
	sl := o.Landed[0]
	if sl["title"] != "Northlight" || sl["year"] != float64(2024) || sl["quality"] != "1080p" || sl["playable"] != true ||
		sl["kind"] != "film" || !strings.HasPrefix(sl["backdropPath"].(string), "/b") || sl["href"] != "/title/film/812001" || sl["at"].(float64) <= 0 {
		t.Errorf("slide = %v", sl)
	}
	r := boardRow(o, "landed")
	if r == nil || r["title"] != "Northlight" || r["quality"] != "1080p" || r["at"] == nil {
		t.Errorf("landed row = %v (board %v)", r, o.Board)
	}
	if boardRow(o, "inflight") != nil {
		t.Errorf("still in flight after landing: %v", o.Board)
	}
	if r != nil && r["upgrade"] != nil || sl["upgrade"] != nil {
		t.Errorf("a new arrival reads as an upgrade: row %v, slide %v", r["upgrade"], sl["upgrade"])
	}
	// Item 92: an upgrade says what it is, on the board and in the hero, so
	// it doesn't read as a new arrival.
	if _, err := w.h.app.DB.SQL.Exec("UPDATE history SET event = 'upgraded', source_title = 'Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-GULL' WHERE item_kind = 'film' AND event = 'imported'"); err != nil {
		t.Fatal(err)
	}
	var up overviewF3
	expect(t, w.c.do("GET", "/api/v1/overview", nil, &up), http.StatusOK)
	if r := boardRow(up, "landed"); r == nil || r["upgrade"] != "REPACK" || len(up.Landed) != 1 || up.Landed[0]["upgrade"] != "REPACK" {
		t.Errorf("an upgrade: row %v, slides %v", r, up.Landed)
	}
	// The tint keeps the poster's red, at a contrast the palette allows.
	if o.Tint.From != "Northlight" || !strings.HasPrefix(o.Tint.Accent, "#") {
		t.Fatalf("tint = %+v", o.Tint)
	}
	c := hexColour(t, o.Tint.Accent)
	if c.R <= c.G || c.R <= c.B {
		t.Errorf("tint %s isn't red", o.Tint.Accent)
	}
	for name, bg := range postercolour.Surfaces {
		if postercolour.Contrast(c, bg) < 4.5 {
			t.Errorf("tint %s on %s: %.2f:1", o.Tint.Accent, name, postercolour.Contrast(c, bg))
		}
	}

	// The owner can switch the tint off (Settings · General · Interface).
	var gen struct{ Settings map[string]map[string]any }
	expect(t, w.c.do("GET", "/api/v1/settings/general", nil, &gen), http.StatusOK)
	if gen.Settings["interface"]["posterTint"] != true {
		t.Errorf("posterTint default = %v", gen.Settings["interface"]["posterTint"])
	}
	gen.Settings["interface"]["posterTint"] = false
	expect(t, w.c.do("PUT", "/api/v1/settings/general", gen.Settings, nil), http.StatusOK)
	var off overviewF3
	expect(t, w.c.do("GET", "/api/v1/overview", nil, &off), http.StatusOK)
	if off.Tint != nil || len(off.Landed) != 1 {
		t.Errorf("tint switched off: %+v", off.Tint)
	}

	expect(t, w.c.do("GET", "/api/v1/overview/week", nil, &week), http.StatusOK)
	if week.Current.Films != 1 || week.Current.Bytes <= 0 || week.Current.Episodes != 0 || week.Previous.Films != 0 {
		t.Errorf("this week = %+v", week)
	}
	// Eight days later it's last week's, and off the board.
	if _, err := w.h.app.DB.SQL.Exec("UPDATE history SET at = at - ?", int64(8*24*time.Hour/time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	expect(t, w.c.do("GET", "/api/v1/overview/week", nil, &week), http.StatusOK)
	if week.Current.Films != 0 || week.Previous.Films != 1 || week.Previous.Bytes <= 0 {
		t.Errorf("a week on = %+v", week)
	}
	expect(t, w.c.do("GET", "/api/v1/overview", nil, &o), http.StatusOK)
	if boardRow(o, "landed") != nil || len(o.Landed) != 1 {
		t.Errorf("a week on: board %v, landed %d (the hero keeps the latest arrivals)", o.Board, len(o.Landed))
	}
}

func hexColour(t *testing.T, s string) color.RGBA {
	t.Helper()
	var c color.RGBA
	c.A = 255
	if _, err := fmt.Sscanf(s, "#%02x%02x%02x", &c.R, &c.G, &c.B); err != nil {
		t.Fatalf("colour %q: %v", s, err)
	}
	return c
}

// TestDiskScanSaysMissingFilesOnce: a disk scan that finds many files
// missing (a share that dropped, say) says so once, with how many, instead
// of one health.changed per file. Thousands of events used to make every
// open page refetch System's health thousands of times (found while testing
// v0.2.2: "net::ERR_INSUFFICIENT_RESOURCES").
func TestDiskScanSaysMissingFilesOnce(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	t.Parallel()
	d := w.h.app.DB.SQL
	for i := 0; i < 5; i++ {
		var film map[string]any
		expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001 + i, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
		id := int64(film["id"].(float64))
		res, err := d.Exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('film', ?, ?, 1000, 0, 1)`,
			id, filepath.ToSlash(filepath.Join(w.media, "films", fmt.Sprintf("gone-%d.mkv", i))))
		if err != nil {
			t.Fatal(err)
		}
		fid, _ := res.LastInsertId()
		if _, err := d.Exec("UPDATE films SET file_id = ? WHERE id = ?", fid, id); err != nil {
			t.Fatal(err)
		}
	}
	sub := w.h.app.Bus.Subscribe(64, func(e events.Event) bool { return e.Type == events.HealthChanged })
	defer sub.Close()
	job := runJob(t, w.c, "disk_scan")
	if !strings.Contains(job["message"].(string), "5 files missing") {
		t.Fatalf("scan: %v", job["message"])
	}
	var got []events.Event
	deadline := time.After(2 * time.Second)
loop:
	for {
		select {
		case e := <-sub.C:
			if m, ok := e.Data.(map[string]any); ok && m["kind"] == "file_missing" {
				got = append(got, e)
			}
		case <-deadline:
			break loop
		}
	}
	if len(got) != 1 {
		t.Fatalf("%d file_missing events, want 1", len(got))
	}
	if m := got[0].Data.(map[string]any); m["count"] != 5 || m["title"] == "" || m["path"] == "" {
		t.Errorf("event = %v", m)
	}
}
