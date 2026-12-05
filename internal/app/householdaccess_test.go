package app_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 131 (audit R7): what household accounts can see and do.

// R7-9: saving Paths & naming in setup deleted a tv or music root that
// still held series or artists (the import adds them in the step before),
// because it counted films only.
func TestSetupPathsKeepARootThatStillHoldsSeries(t *testing.T) {
	hw := newHouseholdWorld(t)
	var sr map[string]any
	expect(t, hw.c.do("POST", "/api/v1/series", map[string]any{"tmdbId": 91011, "monitored": true, "search": false}, &sr), http.StatusCreated)
	sid := int64(sr["id"].(float64))
	var roots []map[string]any
	expect(t, hw.c.do("GET", "/api/v1/root-folders", nil, &roots), http.StatusOK)
	var tvID float64
	for _, r := range roots {
		if r["kind"] == "tv" {
			tvID = r["id"].(float64)
		}
	}
	expect(t, hw.c.do("DELETE", "/api/v1/root-folders/"+jsonNum(tvID), nil, nil), http.StatusConflict)
	var paths map[string]any
	expect(t, hw.c.do("GET", "/api/v1/setup/paths", nil, &paths), http.StatusOK)
	var in []map[string]string
	for _, r := range paths["roots"].([]any) {
		m := r.(map[string]any)
		p := m["path"].(string)
		if m["kind"] == "tv" {
			p = filepath.Join(hw.media, "tv-corrected")
		}
		in = append(in, map[string]string{"kind": m["kind"].(string), "path": p})
	}
	expect(t, hw.c.do("PUT", "/api/v1/setup/paths", map[string]any{"roots": in, "media": paths["media"], "createMissing": true}, nil), http.StatusOK)
	expect(t, hw.c.do("GET", "/api/v1/root-folders", nil, &roots), http.StatusOK)
	kept, added := false, false
	for _, r := range roots {
		kept = kept || r["id"].(float64) == tvID
		added = added || r["path"] == filepath.Join(hw.media, "tv-corrected")
	}
	var rfid any
	if err := hw.h.app.DB.SQL.QueryRow("SELECT root_folder_id FROM series WHERE id = ?", sid).Scan(&rfid); err != nil {
		t.Fatal(err)
	}
	if !kept || rfid == nil || !added {
		t.Fatalf("the tv root holding a series: kept %v, the series' root now %v, the corrected one added %v", kept, rfid, added)
	}
}

// R7-2: /feeds/calendar.ics answered any signed-in session, so a kids
// account without Coming up read every title, whatever its certification.
func TestTheCalendarFeedIsTheKeysAndAdminsOnly(t *testing.T) {
	hw := newHouseholdWorld(t)
	ivy, _ := invite(t, hw.h, hw.c, "Ivy", "kids")
	sam, _ := invite(t, hw.h, hw.c, "Sam", "member")
	ada, _ := invite(t, hw.h, hw.c, "Ada", "admin")
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812010, "monitored": true, "search": false}, nil), http.StatusCreated)
	feed := func(c *client, q string) (int, string) {
		req, _ := http.NewRequest("GET", hw.h.srv.URL+"/feeds/calendar.ics?pastDays=90&futureDays=365"+q, nil)
		resp, err := c.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	expect(t, ivy.do("GET", "/api/v1/forecast", nil, nil), http.StatusForbidden)
	for name, c := range map[string]*client{"kids account Ivy": ivy, "member Sam": sam} {
		if code, body := feed(c, ""); code != http.StatusForbidden || strings.Contains(body, "Saltmarsh") {
			t.Errorf("%s read the calendar feed: %d %.200s", name, code, body)
		}
	}
	if code, body := feed(ada, ""); code != http.StatusOK || !strings.Contains(body, "Saltmarsh") {
		t.Errorf("an admin's feed: %d %.200s", code, body)
	}
	var secret struct{ Key string }
	expect(t, hw.c.do("POST", "/api/v1/settings/apikey/reveal", nil, &secret), http.StatusOK)
	if code, body := feed(hw.h.client(), "&apikey="+secret.Key); code != http.StatusOK || !strings.Contains(body, "Saltmarsh") {
		t.Errorf("a calendar app with the key: %d %.200s", code, body)
	}
}

// setSignIn sets Settings · General's Sign-in methods.
func setSignIn(t *testing.T, owner *client, methods string) {
	t.Helper()
	var gs struct{ Settings map[string]map[string]any }
	expect(t, owner.do("GET", "/api/v1/settings/general", nil, &gs), http.StatusOK)
	gs.Settings["security"]["signInMethods"] = methods
	expect(t, owner.do("PUT", "/api/v1/settings/general", gs.Settings, nil), http.StatusOK)
}

// R7-3: media-server sign-in ignored Sign-in methods. "Plex only" still
// let any Jellyfin user make themselves a member account, and "Local
// account only" still signed in linked accounts.
func TestMediaSignInFollowsTheSignInMethods(t *testing.T) {
	hw := newHouseholdWorld(t)
	hw.member(t, "Sam", "member", "sam")
	jellyfin := func(user string) int {
		return hw.h.client().do("POST", "/api/v1/auth/jellyfin", map[string]any{"username": user, "password": user + "-jellyfin-pass"}, nil).StatusCode
	}
	plexStart := func() int { return hw.h.client().do("POST", "/api/v1/auth/plex/pin", nil, nil).StatusCode }

	setSignIn(t, hw.c, "plex")
	if code := jellyfin("mia"); code != http.StatusForbidden {
		t.Errorf("'Plex only': a stranger's Jellyfin sign-in = %d, want 403", code)
	}
	if code := jellyfin("sam"); code != http.StatusForbidden {
		t.Errorf("'Plex only': linked Sam's Jellyfin sign-in = %d, want 403", code)
	}
	setSignIn(t, hw.c, "local")
	if code := jellyfin("sam"); code != http.StatusForbidden {
		t.Errorf("'Local account only': linked Sam's Jellyfin sign-in = %d, want 403", code)
	}
	if code := plexStart(); code != http.StatusForbidden {
		t.Errorf("'Local account only': Plex sign-in = %d, want 403", code)
	}
	setSignIn(t, hw.c, "jellyfin")
	if code := plexStart(); code != http.StatusForbidden {
		t.Errorf("'Jellyfin only': Plex sign-in = %d, want 403", code)
	}
	if code := jellyfin("sam"); code != http.StatusOK {
		t.Errorf("'Jellyfin only': Sam's Jellyfin sign-in = %d", code)
	}
	setSignIn(t, hw.c, "local+media")
	if code := jellyfin("sam"); code != http.StatusOK {
		t.Errorf("'Local and media server accounts': Sam's Jellyfin sign-in = %d", code)
	}
	if code := plexStart(); code != http.StatusCreated {
		t.Errorf("'Local and media server accounts': Plex sign-in = %d", code)
	}
}

// R7-4: a title's page gave members the download's release name, indexer,
// client and score; flights, Home and Requests already hid them.
func TestATitlesDownloadIsHouseholdSafe(t *testing.T) {
	hw := newHouseholdWorld(t)
	hw.qbit.Stick("Saltmarsh.2026.1080p.BluRay.x264-SPARKS", testfakes.Stuck{State: "downloading", Seeds: 50, Speed: 1 << 20})
	var film map[string]any
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812010, "monitored": true, "search": true}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	var owner map[string]any
	waitFor(t, "a download", 30*time.Second, func() bool {
		owner = nil
		hw.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &owner)
		return owner["download"] != nil
	})
	if dl := owner["download"].(map[string]any); dl["indexer"] == "" || !strings.Contains(fmt.Sprint(dl["title"]), "SPARKS") {
		t.Fatalf("the owner's view lost the download's details: %v", dl)
	}
	sam, samID := invite(t, hw.h, hw.c, "Sam", "member")
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"pages": []string{"discover", "requests", "overview", "films"}}, nil), http.StatusOK)
	var d map[string]any
	expect(t, sam.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &d), http.StatusOK)
	dl, _ := d["download"].(map[string]any)
	if dl == nil {
		t.Fatal("Sam should still see that it's on its way")
	}
	b, _ := json.Marshal(dl)
	for _, x := range []string{"SPARKS", "Lighthouse", "qBittorrent"} {
		if strings.Contains(string(b), x) {
			t.Errorf("member Sam's film page names %q: %s", x, b)
		}
	}
	if dl["id"].(float64) != 0 || dl["state"] == "" || dl["size"].(float64) == 0 {
		t.Errorf("member Sam's download: %s", b)
	}
}

// R7-5: artist and album pages gave the household the artist folder, the
// album folder and every track's file; films and series leave them out.
func TestMusicPagesLeaveOutPathsForTheHousehold(t *testing.T) {
	w := newMusicWorld(t, nil)
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "none"})
	ar = w.waitArtistReady(t, ar["id"].(float64), 20*time.Second)
	sam, samID := invite(t, w.h, w.c, "Sam", "member")
	expect(t, w.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"pages": []string{"discover", "requests", "overview", "music"}}, nil), http.StatusOK)
	var got, owners map[string]any
	expect(t, sam.do("GET", "/api/v1/music/artists/"+jsonNum(ar["id"].(float64)), nil, &got), http.StatusOK)
	expect(t, w.c.do("GET", "/api/v1/music/artists/"+jsonNum(ar["id"].(float64)), nil, &owners), http.StatusOK)
	if got["path"] != "" || owners["path"] == "" {
		t.Errorf("artist path: member %q, owner %q", got["path"], owners["path"])
	}
	aid := got["albums"].([]any)[0].(map[string]any)["id"].(float64)
	var al map[string]any
	expect(t, sam.do("GET", "/api/v1/music/albums/"+jsonNum(aid), nil, &al), http.StatusOK)
	b, _ := json.Marshal(al)
	if strings.Contains(string(b), `"k":"path"`) || strings.Contains(string(b), `"path":`) {
		t.Errorf("member's album view still has a path: %.600s", b)
	}
	expect(t, w.c.do("GET", "/api/v1/music/albums/"+jsonNum(aid), nil, &al), http.StatusOK)
	if b, _ := json.Marshal(al); !strings.Contains(string(b), `"k":"path"`) {
		t.Errorf("the owner's album view lost its folder: %.600s", b)
	}
}

// R7-10: a film or series took a music quality profile, which no film
// release can pass, so it stayed wanted for good with no word why.
func TestFilmsAndSeriesRefuseAMusicProfile(t *testing.T) {
	hw := newHouseholdWorld(t)
	var mprofiles []map[string]any
	expect(t, hw.c.do("GET", "/api/v1/profiles?kind=music", nil, &mprofiles), http.StatusOK)
	music := int64(mprofiles[0]["id"].(float64))
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812010, "monitored": true, "search": false, "profileId": music}, nil), http.StatusUnprocessableEntity)
	if body, _ := lastBody.Load().(string); !strings.Contains(body, "profileId") {
		t.Errorf("the refusal should point at the profile: %s", body)
	}
	var f2 map[string]any
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812013, "monitored": true, "search": false}, &f2), http.StatusCreated)
	expect(t, hw.c.do("PUT", fmt.Sprintf("/api/v1/films/%d", int64(f2["id"].(float64))), map[string]any{"monitored": true, "profileId": music, "minimumAvailability": "released"}, nil), http.StatusUnprocessableEntity)
	expect(t, hw.c.do("POST", "/api/v1/series", map[string]any{"tmdbId": 91011, "monitored": true, "search": false, "profileId": music}, nil), http.StatusUnprocessableEntity)
	// A member whose allowed list starts with a music profile asks for a
	// film with the right kind, or is told there's none.
	var vprofiles []map[string]any
	expect(t, hw.c.do("GET", "/api/v1/profiles", nil, &vprofiles), http.StatusOK)
	var video int64
	for _, p := range vprofiles {
		if p["kind"] != "music" {
			video = int64(p["id"].(float64))
			break
		}
	}
	sam, samID := invite(t, hw.h, hw.c, "Sam", "member")
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"allowedProfiles": []int64{music, video}}, nil), http.StatusOK)
	var created map[string]any
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812011}, &created), http.StatusCreated)
	if got := int64(created["request"].(map[string]any)["profileId"].(float64)); got == music {
		t.Errorf("a film request took the music profile")
	}
}

// R7-7: a member allowed to approve others' requests could approve with
// the owner-only "Add with…" choices and any quality profile.
func TestApproversWhoArentAdminsApproveAsAsked(t *testing.T) {
	hw := newHouseholdWorld(t)
	var profiles []map[string]any
	expect(t, hw.c.do("GET", "/api/v1/profiles", nil, &profiles), http.StatusOK)
	var ids []int64
	for _, p := range profiles {
		if p["kind"] != "music" {
			ids = append(ids, int64(p["id"].(float64)))
		}
	}
	allowed, other := ids[0], ids[len(ids)-1]
	sam, samID := invite(t, hw.h, hw.c, "Sam", "member")
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{
		"permissions": []string{"request_film", "request_series", "see_others", "manage_requests"}, "allowedProfiles": []int64{allowed}}, nil), http.StatusOK)
	theo, _ := invite(t, hw.h, hw.c, "Theo", "kids")
	var created map[string]any
	expect(t, theo.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812011}, &created), http.StatusCreated)
	rid := int64(created["request"].(map[string]any)["id"].(float64))
	approve := func(body map[string]any) *http.Response {
		return sam.do("POST", fmt.Sprintf("/api/v1/requests/%d/approve", rid), body, nil)
	}
	expect(t, approve(map[string]any{"profileId": other}), http.StatusForbidden)
	expect(t, approve(map[string]any{"monitored": false, "searchNow": false}), http.StatusForbidden)
	var v map[string]any
	expect(t, sam.do("POST", fmt.Sprintf("/api/v1/requests/%d/approve", rid), map[string]any{}, &v), http.StatusOK)
	var f map[string]any
	expect(t, hw.c.do("GET", fmt.Sprintf("/api/v1/films/%d", int64(v["itemId"].(float64))), nil, &f), http.StatusOK)
	if f["monitored"] != true || int64(f["profileId"].(float64)) == other {
		t.Errorf("approved as asked, the film should be followed with the request's profile: %v %v", f["monitored"], f["profileName"])
	}
}

// Field notes item 136, D1-5: removing a person deleted other people's
// "Me too" votes with their requests. Each request someone else said "Me
// too" to now passes to the earliest of them.
func TestRemovingSomeoneHandsTheirVotedRequestsOn(t *testing.T) {
	hw := newHouseholdWorld(t)
	alex, alexID := hw.member(t, "Alex", "member", "")
	mia, miaID := hw.member(t, "Mia", "member", "")
	var created map[string]any
	expect(t, alex.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010}, &created), http.StatusCreated)
	expect(t, mia.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010}, &created), http.StatusCreated)
	if created["merged"] != true {
		t.Fatalf("Mia's ask wasn't merged: %v", created)
	}
	// One nobody else wants goes with Alex.
	expect(t, alex.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812012}, nil), http.StatusCreated)
	expect(t, hw.c.do("DELETE", fmt.Sprintf("/api/v1/users/%d", alexID), nil, nil), http.StatusNoContent)
	count := func(q string, a ...any) int {
		var n int
		if err := hw.h.app.DB.SQL.QueryRow(q, a...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM requests WHERE tmdb_id = 812010 AND user_id = ?`, miaID); n != 1 {
		t.Errorf("Saltmarsh's request should now be Mia's: %d", n)
	}
	if n := count(`SELECT count(*) FROM request_votes WHERE user_id = ?`, miaID); n != 0 {
		t.Errorf("Mia's vote should have become her request: %d votes left", n)
	}
	if n := count(`SELECT count(*) FROM requests WHERE tmdb_id = 812012`); n != 0 {
		t.Errorf("Alex's own request should go with Alex: %d", n)
	}
	var page struct{ Requests []map[string]any }
	expect(t, mia.do("GET", "/api/v1/requests", nil, &page), http.StatusOK)
	if len(page.Requests) != 1 {
		t.Errorf("Mia's requests page: %v", page.Requests)
	}
}
