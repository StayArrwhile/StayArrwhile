package migrate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/migrate"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate/migratetest"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

var update = flag.Bool("update", false, "rewrite the plan snapshots in testdata/migrate/plans")

// fakeStack serves a fixture stack and returns endpoints for every kind.
// Apps not in the stack each point at a refused address of their own
// ("not found"), held for the test, so a live fake is never given its port.
func fakeStack(t *testing.T, stack map[string]string, rec *migratetest.Recorder) []migrate.Endpoint {
	t.Helper()
	var eps []migrate.Endpoint
	for _, k := range migrate.Kinds {
		dir, ok := stack[string(k)]
		if !ok {
			eps = append(eps, migrate.Endpoint{Kind: k, URL: testfakes.RefusedURL(t)})
			continue
		}
		srv := httptest.NewServer(migratetest.Handler(string(k), filepath.Join(migratetest.Dir(), dir), migratetest.Key(string(k)), rec))
		t.Cleanup(srv.Close)
		eps = append(eps, migrate.Endpoint{Kind: k, URL: srv.URL, APIKey: migratetest.Key(string(k))})
	}
	oneAddressEach(t, eps)
	return eps
}

// oneAddressEach: no two apps share an address. One app's probe would
// reach another's fake, and normalise would name both after one of them
// (v0.4.4 step 4: Lidarr's snapshot showed Sonarr's address).
func oneAddressEach(t *testing.T, eps []migrate.Endpoint) {
	t.Helper()
	seen := map[string]migrate.Kind{}
	for _, e := range eps {
		if k, dup := seen[e.URL]; dup {
			t.Fatalf("%s and %s share the address %s", k, e.Kind, e.URL)
		}
		seen[e.URL] = e.Kind
	}
}

type memSecrets struct{ m map[string]string }

func (s *memSecrets) put(_ context.Context, ref, v string) error { s.m[ref] = v; return nil }

func scan(t *testing.T, stack map[string]string) (*migrate.Snapshot, *memSecrets, *migratetest.Recorder) {
	t.Helper()
	rec := migratetest.NewRecorder()
	eps := fakeStack(t, stack, rec)
	sec := &memSecrets{m: map[string]string{}}
	c := migrate.NewClient(10e9, false)
	c.SetRate(1e6, 1000)
	snap, err := c.Fetch(context.Background(), eps, "migrate.run.1", sec.put, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap.TakenAt = 1763636280000
	return snap, sec, rec
}

// freshLocal is a new StayArrwhile: the three default profiles, unused.
func freshLocal() migrate.Local {
	return migrate.Local{Profiles: []migrate.LocalProfile{{ID: 1, Name: "HD-1080p"}, {ID: 2, Name: "UHD-2160p"}, {ID: 3, Name: "Any"}}}
}

func diskFS(t *testing.T, stack map[string]string) *migratetest.DiskFS {
	t.Helper()
	fsys, err := migratetest.NewDiskFS(stack)
	if err != nil {
		t.Fatal(err)
	}
	return fsys
}

// normalise replaces the random fake-server ports so snapshots are stable.
func normalise(t *testing.T, p *migrate.Plan) []byte {
	t.Helper()
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, a := range p.Apps {
		if a.URL != "" {
			s = strings.ReplaceAll(s, a.URL, "http://"+string(a.Kind)+".fixture")
		}
	}
	// Ports in "not found" messages.
	return []byte(s + "\n")
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	p := filepath.Join(migratetest.Dir(), "plans", name+".golden.json")
	if *update {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, got, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p) //nolint:gosec // test fixture
	if err != nil {
		t.Fatalf("%v (run go test ./internal/migrate -run TestPlanSnapshots -update)", err)
	}
	want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
	if !bytes.Equal(want, got) {
		gl, wl := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
		for i := range min(len(gl), len(wl)) {
			if gl[i] != wl[i] {
				t.Fatalf("plan %s differs from its snapshot at line %d:\n got: %s\nwant: %s\n(if the change is intended, rerun with -update and review the diff)", name, i+1, gl[i], wl[i])
			}
		}
		t.Fatalf("plan %s differs from its snapshot in length (%d vs %d lines)", name, len(gl), len(wl))
	}
}

// TestPlanSnapshots: the plan builder's output for every fixture version
// set is pinned. Each set's versions all parse into a full plan.
func TestPlanSnapshots(t *testing.T) {
	cases := []struct {
		name  string
		stack map[string]string
		dec   migrate.Decisions
	}{
		{"primary", migratetest.Primary, migrate.Decisions{}},
		{"primary-alternatives", migratetest.Primary, migrate.Decisions{Conflicts: map[string]string{
			"profile:hd-1080p": "separate", "metadata:1": "albums", "missing-files": "skip", "subtitles:1": "first",
		}}},
		{"older", migratetest.Older, migrate.Decisions{}},
		{"mixed", migratetest.Mixed, migrate.Decisions{}},
		{"owner-versions", migratetest.Owner, migrate.Decisions{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			snap, _, _ := scan(t, c.stack)
			for _, a := range snap.Apps {
				if _, in := c.stack[string(a.Kind)]; in && a.Status != migrate.StatusConnected {
					t.Fatalf("%s %s: %s (%s)", a.Kind, c.stack[string(a.Kind)], a.Status, a.Problem)
				}
			}
			p := migrate.BuildPlan(snap, freshLocal(), c.dec, diskFS(t, c.stack))
			golden(t, c.name, normalise(t, p))
		})
	}
}

// TestOnlyGET: a full scan of every fixture version sends GET requests
// and nothing else, and the client refuses any other method before it
// leaves the process.
func TestOnlyGET(t *testing.T) {
	rec := migratetest.NewRecorder()
	for _, stack := range []map[string]string{migratetest.Primary, migratetest.Older, migratetest.Mixed} {
		eps := fakeStack(t, stack, rec)
		c := migrate.NewClient(10e9, false)
		c.SetRate(1e6, 1000)
		if _, err := c.Fetch(context.Background(), eps, "migrate.run.1", (&memSecrets{m: map[string]string{}}).put, nil); err != nil {
			t.Fatal(err)
		}
		if _, refused := c.Requests(); refused != 0 {
			t.Fatalf("the client tried %d non-GET requests", refused)
		}
	}
	m := rec.Methods()
	if m["GET"] < 300 || len(m) != 1 {
		t.Fatalf("methods seen by the fake apps = %v; want only GET (and plenty of them)", m)
	}
	if bad := rec.NonGET(); len(bad) > 0 {
		t.Fatalf("non-GET requests reached the old apps: %v", bad)
	}

	// The guard itself: every other method is refused locally.
	srvRec := migratetest.NewRecorder()
	srv := httptest.NewServer(migratetest.Handler("radarr", filepath.Join(migratetest.Dir(), "radarr/v5"), "k", srvRec))
	defer srv.Close()
	c := migrate.NewClient(10e9, false)
	c.SetRate(1e6, 1000)
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
		req, _ := http.NewRequest(method, srv.URL+"/api/v3/movie/1", nil)
		resp, err := c.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			t.Fatalf("%s was sent", method)
		}
		if !strings.Contains(err.Error(), "only reads") {
			t.Fatalf("%s: unexpected error %v", method, err)
		}
	}
	if n := len(srvRec.Methods()); n != 0 {
		t.Fatalf("refused requests still reached the server: %v", srvRec.Methods())
	}
}

// TestMatchesD2Import: with the design fixture, the plan's numbers, rows
// and conflicts are the ones on the D2Import reference screen.
func TestMatchesD2Import(t *testing.T) {
	snap, _, _ := scan(t, migratetest.Primary)
	fsys := diskFS(t, migratetest.Primary)
	p := migrate.BuildPlan(snap, freshLocal(), migrate.Decisions{}, fsys)

	// Discovered apps.
	type app struct{ name, big, holds, becomes string }
	want := []app{
		{"Radarr", "412 films", "3 profiles (HD-1080p, UHD-2160p, Kids) · root /media/films", "Films"},
		{"Sonarr", "86 series", "2 profiles (HD-1080p, Ultra-HD) · root /media/tv", "Series"},
		{"Lidarr", "57 artists", "Metadata profile “Standard” · root /media/music", "Music"},
		{"Prowlarr", "5 indexers", "Harbour, Gull, Lighthouse, Breakwater, Pier · FlareSolverr at :8191", "Indexers"},
		{"Bazarr", "1 language profile", "“English + Welsh” for films and series", "Subtitles"},
		{"Seerr", "3 users · 41 requests", "Sam, Mia and Theo, with their request history", "Requests"},
	}
	for i, w := range want {
		a := p.Apps[i]
		if a.Status != migrate.StatusConnected || a.Name != w.name || a.Big != w.big || a.Holds != w.holds || a.Becomes != w.becomes {
			t.Errorf("app %d = %+v\nwant %+v", i, a, w)
		}
	}

	// "What comes over".
	got := map[string]int{}
	for _, r := range p.Readout {
		got[r.Label] = r.Value
	}
	for k, v := range map[string]int{"Films": 412, "Series": 86, "Artists": 57, "Indexers": 5, "Custom formats": 23, "Users": 3, "Requests": 41} {
		if got[k] != v {
			t.Errorf("readout %s = %d, want %d", k, got[k], v)
		}
	}

	// The four conflicts, suggestions first, in the screen's order.
	type con struct{ id, title, suggested, result string }
	wantC := []con{
		{"profile:hd-1080p", "Both apps have a profile called “HD-1080p”", "merge", "One “HD-1080p” profile for 318 films and 77 series."},
		{"metadata:1", "“Standard” has no direct equivalent", "albums-eps", "57 artists monitored for albums and EPs. Singles and live sets are ignored."},
		{"missing-files", "3 films point at files that no longer exist", "wanted", "All 412 films come over. These 3 are marked wanted and searched for again."},
		{"subtitles:1", "“English + Welsh” becomes a subtitle profile", "map", "Subtitle profile “English + Welsh” applied to every film and series."},
	}
	if len(p.Conflicts) != 4 {
		t.Fatalf("%d conflicts, want 4: %+v", len(p.Conflicts), p.Conflicts)
	}
	for i, w := range wantC {
		c := p.Conflicts[i]
		if c.ID != w.id || c.Title != w.title || c.Suggested != w.suggested || c.Options[0].Result != w.result || c.Decided {
			t.Errorf("conflict %d = %s %q %s %q, want %+v", i, c.ID, c.Title, c.Suggested, c.Options[0].Result, w)
		}
	}
	if b := p.Conflicts[2].Body; b != "Marrowfield (2019), Tidewrack (2021) and Ninth Lantern (2016) are in Radarr, but their files are gone from /media/films." {
		t.Errorf("missing files body = %q", b)
	}
	alts := map[string]string{
		"profile:hd-1080p": "Two profiles: “HD-1080p (Films)” and “HD-1080p (Series)”.",
		"metadata:1":       "57 artists monitored for studio albums only.",
		"missing-files":    "409 films come over. These 3 stay behind in Radarr.",
		"subtitles:1":      "Subtitle profile “English”. Welsh subtitles already on disk are kept.",
	}
	for _, c := range p.Conflicts {
		if c.Options[1].Result != alts[c.ID] {
			t.Errorf("%s alternative = %q, want %q", c.ID, c.Options[1].Result, alts[c.ID])
		}
	}

	// Profile mapping rows.
	type row struct{ app, kind, src, dst, used, status string }
	wantP := []row{
		{"Radarr", "quality", "HD-1080p", "HD-1080p", "318 films", "◐ MERGED"},
		{"Sonarr", "quality", "HD-1080p", "HD-1080p", "77 series", "◐ MERGED"},
		{"Radarr", "quality", "UHD-2160p", "UHD-2160p", "82 films", "● SAME QUALITIES"},
		{"Sonarr", "quality", "Ultra-HD", "UHD-2160p", "9 series", "● SAME QUALITIES"},
		{"Radarr", "quality", "Kids", "Kids", "12 films", "● DIRECT"},
		{"Lidarr", "metadata", "Standard", "Albums + EPs", "57 artists", "◐ CLOSEST MATCH"},
		{"Lidarr", "music quality", "Lossless", "Lossless", "57 artists", "○ KEPT FOR PHASE 8"},
		{"Bazarr", "language", "English + Welsh", "Subtitles: English + Welsh", "films + series", "● CONVERTED"},
	}
	if len(p.Profiles) != len(wantP) {
		t.Fatalf("%d profile rows, want %d: %+v", len(p.Profiles), len(wantP), p.Profiles)
	}
	for i, w := range wantP {
		r := p.Profiles[i]
		if (row{r.App, r.Kind, r.Source, r.Becomes, r.Used, r.Status}) != w {
			t.Errorf("profile row %d = %+v, want %+v", i, r, w)
		}
	}
	if p.ProfMeta != "5 quality profiles → 3 · 1 music · 1 metadata · 1 language" {
		t.Errorf("profile meta = %q", p.ProfMeta)
	}

	// Root folders: same paths, files stay where they are.
	wantR := map[string]string{"/media/films": "412 films", "/media/tv": "86 series", "/media/music": "57 artists"}
	for _, r := range p.Roots {
		if r.Label != "● SAME PATH" || r.Holds != wantR[r.Source] || r.Local != r.Source {
			t.Errorf("root %+v", r)
		}
	}
	if len(p.Roots) != 3 || len(p.Blockers) != 0 {
		t.Errorf("roots %d, blockers %+v", len(p.Roots), p.Blockers)
	}

	// The dry-run summary.
	wantS := map[string][2]string{
		"films":            {"412", "409 on disk · 3 marked wanted"},
		"series":           {"86", "1019 of 1019 episode files matched by path"},
		"artists":          {"57", "albums + EPs monitored"},
		"qualityProfiles":  {"3", "5 found · 2 pairs combined"},
		"customFormats":    {"23", "scores kept · TRaSH sync continues"},
		"indexers":         {"5", "Pier stays disabled · 5 through Prowlarr, until replaced by direct connections · FlareSolverr carried to Settings · Indexers"},
		"downloadClients":  {"2", "1 path mapping · passwords to re-enter"},
		"subtitleProfiles": {"1", "English + Welsh"},
		"users":            {"3", "Sam, Mia, Theo · Seerr history kept"},
		"requests":         {"41", "statuses carried over"},
	}
	for _, s := range p.Summary {
		w, ok := wantS[s.Key]
		if !ok {
			t.Errorf("unexpected summary row %+v", s)
			continue
		}
		if s.Value != w[0] || s.Note != w[1] {
			t.Errorf("summary %s = %s · %q, want %s · %q", s.Key, s.Value, s.Note, w[0], w[1])
		}
		delete(wantS, s.Key)
	}
	for k := range wantS {
		t.Errorf("summary row %s missing", k)
	}

	// Every decision changes the summary.
	alt := migrate.BuildPlan(snap, freshLocal(), migrate.Decisions{Conflicts: map[string]string{
		"profile:hd-1080p": "separate", "metadata:1": "albums", "missing-files": "skip", "subtitles:1": "first",
	}}, fsys)
	sum := map[string][2]string{}
	for _, s := range alt.Summary {
		sum[s.Key] = [2]string{s.Value, s.Note}
	}
	for k, w := range map[string][2]string{
		"films":            {"409", "409 on disk · 3 skipped"},
		"qualityProfiles":  {"4", "5 found · HD-1080p kept as two"},
		"artists":          {"57", "albums only"},
		"subtitleProfiles": {"1", "English"},
	} {
		if sum[k] != w {
			t.Errorf("after decisions, %s = %v, want %v", k, sum[k], w)
		}
	}
	if alt.Counts.Decided != 4 {
		t.Errorf("decided = %d", alt.Counts.Decided)
	}
	var dsts []string
	for _, r := range alt.Profiles[:2] {
		dsts = append(dsts, r.Becomes+" "+r.Status)
	}
	sort.Strings(dsts)
	if strings.Join(dsts, "|") != "HD-1080p (Films) ● KEPT SEPARATE|HD-1080p (Series) ● KEPT SEPARATE" {
		t.Errorf("separate rows = %v", dsts)
	}
}

// TestMissingAppsAreNotFound: the owner's real stack has no Lidarr or
// Bazarr; they show as "not found", not as errors, and the rest plans.
func TestMissingAppsAreNotFound(t *testing.T) {
	stack := migratetest.Owner
	snap, _, _ := scan(t, stack)
	p := migrate.BuildPlan(snap, freshLocal(), migrate.Decisions{}, diskFS(t, stack))
	for _, a := range p.Apps {
		_, in := stack[string(a.Kind)]
		switch {
		case in && a.Status != migrate.StatusConnected:
			t.Errorf("%s: %s", a.Kind, a.Status)
		case !in && a.Status != migrate.StatusNotFound:
			t.Errorf("%s should be not-found, is %s (%s)", a.Kind, a.Status, a.Problem)
		case !in && !strings.HasPrefix(a.Problem, "Nothing answered at "):
			t.Errorf("%s problem %q", a.Kind, a.Problem)
		}
	}
	for _, c := range p.Conflicts {
		if strings.HasPrefix(c.ID, "metadata:") || strings.HasPrefix(c.ID, "subtitles:") {
			t.Errorf("conflict for a missing app: %s", c.ID)
		}
	}
	for _, r := range p.Readout {
		if r.Key == "artists" {
			t.Error("artists readout without Lidarr")
		}
	}
	if p.Counts.Films != 5 || p.Counts.Series != 86 || p.Counts.Indexers != 3 || p.Counts.Requests != 6 {
		t.Errorf("counts %+v", p.Counts)
	}
	// Radarr 6 is a tested version now (no warning).
	if p.Apps[0].Warning != "" {
		t.Errorf("radarr warning %q", p.Apps[0].Warning)
	}
	// A same-name profile that differs is suggested "keep separate", and
	// the question says what differs.
	c := p.Conflicts[0]
	if c.ID != "profile:hd-1080p" || c.Suggested != "separate" || !strings.Contains(c.Body, "Radarr also allows Remux-1080p") {
		t.Errorf("clash = %s %s %q", c.ID, c.Suggested, c.Body)
	}
}

// TestSecretsLeaveTheSnapshot: keys found in old apps are handed to the
// secret store and replaced by refs; the stored snapshot holds none.
func TestSecretsLeaveTheSnapshot(t *testing.T) {
	snap, sec, _ := scan(t, migratetest.Older)
	if len(sec.m) == 0 {
		t.Fatal("no secrets were found in the legacy fixtures")
	}
	blob, err := snap.Encode()
	if err != nil {
		t.Fatal(err)
	}
	back, err := migrate.DecodeSnapshot(blob)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(back)
	for ref, v := range sec.m {
		if bytes.Contains(raw, []byte(v)) {
			t.Errorf("secret %s is still in the snapshot", ref)
		}
		if !bytes.Contains(raw, []byte(migrate.SecretPrefix+ref)) {
			t.Errorf("ref %s missing from the snapshot", ref)
		}
	}
	if bytes.Contains(raw, []byte("seerr-own-key-is-dropped-from-snapshots")) {
		t.Error("Seerr's own API key is in the snapshot")
	}
}
