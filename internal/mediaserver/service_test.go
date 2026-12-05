package mediaserver_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver/plex"
	"github.com/stayarrwhile/stayarrwhile/internal/pathmatch"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

type env struct {
	svc   *mediaserver.Service
	db    *db.DB
	owner dbgen.User
	sam   dbgen.User
	logs  *bytes.Buffer
	clock *clock.Fake
}

func setup(t *testing.T, p *testfakes.Plex) env {
	t.Helper()
	ctx := context.Background()
	d := dbtest.Open(t)
	fake := clock.NewFake(time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	red := logging.NewRedactor()
	st, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), red, fake)
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewJSONHandler(io.MultiWriter(logs), nil))
	for _, r := range []struct{ path, kind string }{{"/media/films", "film"}, {"/media/tv", "tv"}, {"/media/music", "music"}} {
		if _, err := d.Q.CreateRootFolder(ctx, dbgen.CreateRootFolderParams{Path: r.path, Kind: r.kind, Now: 1}); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := d.Q.CreateUser(ctx, dbgen.CreateUserParams{Username: "owner", DisplayName: "H", Role: "owner", AuthSource: "local", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	sam, err := d.Q.CreateUser(ctx, dbgen.CreateUserParams{Username: "sam", DisplayName: "Sam", Role: "member", AuthSource: "jellyfin", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	svc := &mediaserver.Service{DB: d, Secrets: st, Settings: settings.New(d, fake), Clock: fake, Bus: events.New(fake.Now), Log: log,
		HTTP: httpx.NewClient(5*time.Second, true), Version: "test"}
	if p != nil {
		svc.PlexTV = &plex.TV{BaseURL: p.TV.URL, DiscoverURL: p.TV.URL, AuthURL: p.TV.URL + "/auth"}
		svc.PlexWebURL = "https://app.plex.tv/desktop"
	}
	return env{svc: svc, db: d, owner: owner, sam: sam, logs: logs, clock: fake}
}

func connectPlex(t *testing.T, e env, p *testfakes.Plex) mediaserver.Server {
	t.Helper()
	ctx := context.Background()
	f, err := e.svc.StartPin(ctx, mediaserver.PurposeConnect, e.owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.AuthURL, "code="+f.Code) || !strings.Contains(f.AuthURL, "clientID=stayarrwhile-") {
		t.Fatalf("auth url %q", f.AuthURL)
	}
	// Not approved yet.
	got, err := e.svc.CheckPin(ctx, f.ID, mediaserver.PurposeConnect, e.owner.ID)
	if err != nil || got.Done {
		t.Fatalf("before approval: %+v %v", got, err)
	}
	// The owner approves on app.plex.tv.
	if !p.Approve(f.Code, p.Account("harbour-h").Token) {
		t.Fatal("approve")
	}
	e.clock.Advance(2 * time.Second)
	got, err = e.svc.CheckPin(ctx, f.ID, mediaserver.PurposeConnect, e.owner.ID)
	if err != nil || !got.Done || got.Account != "H" {
		t.Fatalf("after approval: %+v %v", got, err)
	}
	if len(got.Servers) != 1 || got.Servers[0].MachineID != p.MachineID {
		t.Fatalf("servers %+v", got.Servers)
	}
	conns := got.Servers[0].Connections
	if !conns[0].Local || !conns[len(conns)-1].Relay {
		t.Fatalf("connections not local first, relay last: %+v", conns)
	}
	srv, err := e.svc.ConnectPlex(ctx, f.ID, e.owner.ID, p.MachineID, "")
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// TestPlexPinSignInEndToEnd walks the plex.tv PIN flow against the fake:
// start, poll, approve, list servers (local connection first), connect,
// and the three libraries mapped to the root folders by folder name.
func TestPlexPinSignInEndToEnd(t *testing.T) {
	p := testfakes.NewPlex()
	defer p.Close()
	e := setup(t, p)
	srv := connectPlex(t, e, p)
	if srv.URL != p.PMS.URL || srv.Kind != "plex" || srv.Name != "Harbour House (Plex)" || !srv.WatchlistSync {
		t.Fatalf("server %+v", srv)
	}
	if srv.TokenLast4 != "0000" || srv.Status.State != "ok" {
		t.Fatalf("token/status %+v", srv)
	}
	want := map[string]string{"Films": "/media/films", "TV": "/media/tv", "Music": "/media/music"}
	mapped := 0
	for _, l := range srv.Libraries {
		if want[l.Title] != "" && l.RootFolderPath == want[l.Title] && strings.HasPrefix(l.ServerPath, "/data/") {
			mapped++
		}
	}
	if mapped != 3 {
		t.Fatalf("libraries %+v", srv.Libraries)
	}
	// The owner's plex.tv account is linked for the watchlist.
	links, _ := e.db.Q.ListUserLinks(context.Background(), e.owner.ID)
	if len(links) != 1 || links[0].ExternalID != "1001" || links[0].TokenSecretRef == "" {
		t.Fatalf("links %+v", links)
	}
	// Tokens never reach the log.
	for _, tok := range []string{p.ServerToken, p.Account("harbour-h").Token} {
		if strings.Contains(e.logs.String(), tok) {
			t.Fatalf("token %q logged", tok)
		}
	}
	// Connecting the same server twice is refused.
	f2, _ := e.svc.StartPin(context.Background(), mediaserver.PurposeConnect, e.owner.ID)
	p.Approve(f2.Code, p.Account("harbour-h").Token)
	e.clock.Advance(2 * time.Second)
	if got, _ := e.svc.CheckPin(context.Background(), f2.ID, mediaserver.PurposeConnect, e.owner.ID); !got.Servers[0].Connected {
		t.Fatal("server not marked connected")
	}
	if _, err := e.svc.ConnectPlex(context.Background(), f2.ID, e.owner.ID, p.MachineID, ""); err == nil {
		t.Fatal("second connect accepted")
	}
	// Another user can't use the owner's flow.
	f3, _ := e.svc.StartPin(context.Background(), mediaserver.PurposeConnect, e.owner.ID)
	if _, err := e.svc.CheckPin(context.Background(), f3.ID, mediaserver.PurposeConnect, e.sam.ID); err == nil {
		t.Fatal("flow usable by another user")
	}
}

func connectJellyfin(t *testing.T, e env, j *testfakes.Jellyfin) mediaserver.Server {
	t.Helper()
	srv, err := e.svc.ConnectJellyfin(context.Background(), mediaserver.JellyfinInput{URL: j.URL, APIKey: j.APIKey})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func TestJellyfinConnectMapsLibraries(t *testing.T) {
	j := testfakes.NewJellyfin("jf-api-key-0000000000000000000001")
	defer j.Close()
	e := setup(t, nil)
	// A wrong key is refused in plain words.
	if _, err := e.svc.ConnectJellyfin(context.Background(), mediaserver.JellyfinInput{URL: j.URL, APIKey: "wrong"}); err == nil ||
		!strings.Contains(err.Error(), "refused") {
		t.Fatalf("wrong key: %v", err)
	}
	srv := connectJellyfin(t, e, j)
	if srv.Name != "Harbour House" || srv.Version != "10.10.3" || len(srv.Libraries) != 3 {
		t.Fatalf("%+v", srv)
	}
	for _, l := range srv.Libraries {
		if l.RootFolderID == nil {
			t.Fatalf("library %s not mapped", l.Title)
		}
	}
	// An administrator's username and password also work (auth "user").
	j2 := testfakes.NewJellyfin("other-key")
	defer j2.Close()
	j2.ServerID = "another-server"
	if _, err := e.svc.ConnectJellyfin(context.Background(), mediaserver.JellyfinInput{URL: j2.URL, Username: "sam", Password: "sam-jellyfin-pass"}); err == nil {
		t.Fatal("non-admin accepted")
	}
	s2, err := e.svc.ConnectJellyfin(context.Background(), mediaserver.JellyfinInput{URL: j2.URL, Username: "h", Password: "h-jellyfin-pass"})
	if err != nil || s2.Auth != "user" {
		t.Fatalf("admin sign-in connect: %+v %v", s2, err)
	}
	if strings.Contains(e.logs.String(), j.APIKey) || strings.Contains(e.logs.String(), "h-jellyfin-pass") {
		t.Fatal("secret logged")
	}
}

// TestRefreshOnlyTheAffectedPath: after an import, Jellyfin and Plex are
// each asked to rescan only the folder that changed, in their own view of
// the files (/data/... for StayArrwhile's /media/...).
func TestRefreshOnlyTheAffectedPath(t *testing.T) {
	p := testfakes.NewPlex()
	defer p.Close()
	j := testfakes.NewJellyfin("jf-key")
	defer j.Close()
	e := setup(t, p)
	connectPlex(t, e, p)
	connectJellyfin(t, e, j)
	before := len(p.Requests())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.svc.Run(ctx)
	waitSubscribed(t, e.svc.Bus)
	e.svc.Bus.Publish("import.done", events.Everyone, map[string]any{"itemKind": "film", "title": "Saltmarsh",
		"path": "/media/films/Saltmarsh (2026)/Saltmarsh (2026) [Bluray-1080p].mkv"})
	e.svc.Bus.Publish("import.done", events.Everyone, map[string]any{"itemKind": "series", "title": "Undertow",
		"paths": []string{"/media/tv/Undertow (2025)/Season 02/Undertow - S02E04.mkv", "/media/tv/Undertow (2025)/Season 02/Undertow - S02E05.mkv"}})
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && (len(p.Refreshes()) < 2 || len(j.Updates()) < 2) {
		time.Sleep(20 * time.Millisecond)
	}
	wantPlex := []testfakes.PlexRefresh{{Section: "1", Path: "/data/films/Saltmarsh (2026)"}, {Section: "2", Path: "/data/tv/Undertow (2025)/Season 02"}}
	if got := p.Refreshes(); len(got) != 2 || got[0] != wantPlex[0] || got[1] != wantPlex[1] {
		t.Fatalf("plex refreshes %+v", got)
	}
	wantJF := [][]string{{"/data/films/Saltmarsh (2026)"}, {"/data/tv/Undertow (2025)/Season 02"}}
	if got := j.Updates(); len(got) != 2 || strings.Join(got[0], "|") != wantJF[0][0] || strings.Join(got[1], "|") != wantJF[1][0] {
		t.Fatalf("jellyfin updates %+v", got)
	}
	// Nothing else was sent to Plex: no full-library refresh, no writes.
	for _, r := range p.Requests()[before:] {
		if !strings.HasSuffix(r, "/refresh") {
			t.Fatalf("unexpected plex call %q", r)
		}
	}
	for _, r := range j.Requests() {
		if strings.HasPrefix(r, "POST") && r != "POST /Library/Media/Updated" {
			t.Fatalf("unexpected jellyfin write %q", r)
		}
		if strings.Contains(r, "/Refresh") {
			t.Fatalf("full refresh %q", r)
		}
	}
	// A file outside every mapped library refreshes nothing.
	if got := e.svc.RefreshFiles(context.Background(), "x", []string{"/elsewhere/x.mkv"}); len(got) != 0 {
		t.Fatalf("unmapped path refreshed: %+v", got)
	}
	// With refresh-on-import off, nothing is sent.
	servers, _ := e.svc.List(context.Background())
	off := false
	for _, s := range servers {
		if _, err := e.svc.Update(context.Background(), s.ID, mediaserver.Patch{RefreshOnImport: &off}); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.svc.RefreshFiles(context.Background(), "x", []string{"/media/films/A (2020)/a.mkv"}); len(got) != 0 {
		t.Fatalf("refreshed while off: %+v", got)
	}
}

// waitSubscribed waits for Run to be listening. It used to give up after a
// second without a word, and the test then published to nobody (v0.2.3).
func waitSubscribed(t *testing.T, b *events.Bus) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); b.Subscribers() == 0; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("Run never subscribed to the bus")
		}
	}
}

// TestEveryImportRefreshesItsFolder (v0.2.3, hardening E3): Run read the
// bus through a 64-event buffer and makes one media-server call per import.
// While a call was slow, imports past the 64th were dropped: those folders
// were never refreshed, and nothing tried again.
func TestEveryImportRefreshesItsFolder(t *testing.T) {
	p := testfakes.NewPlex()
	defer p.Close()
	e := setup(t, p)
	connectPlex(t, e, p)
	const n = 200
	held, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	p.OnPMS = func(path string) {
		if strings.HasSuffix(path, "/refresh") {
			once.Do(func() { close(held); <-release })
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.svc.Run(ctx)
	waitSubscribed(t, e.svc.Bus)
	imported := func(i int) {
		e.svc.Bus.Publish("import.done", events.Everyone, map[string]any{"itemKind": "film", "title": fmt.Sprintf("Film %d", i),
			"path": fmt.Sprintf("/media/films/Film %d (2026)/Film %d (2026).mkv", i, i)})
	}
	imported(0)
	<-held // Plex is slow to answer the first refresh
	for i := 1; i < n; i++ {
		imported(i) // the rest of a big batch lands meanwhile
	}
	close(release)
	for end := time.Now().Add(60 * time.Second); len(p.Refreshes()) < n; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d of %d imported folders were refreshed in Plex", len(p.Refreshes()), n)
		}
	}
}

func TestTargetTranslatesPaths(t *testing.T) {
	cases := []struct{ file, root, server, want string }{
		{"/media/films/A (2020)/A.mkv", "/media/films", "/data/films", "/data/films/A (2020)"},
		{"/media/films/A (2020)/A.mkv", "/media/films/", "/data/films/", "/data/films/A (2020)"},
		{"C:/media/tv/S (2020)/Season 01/e.mkv", "C:/media/tv", `D:\Media\TV`, `D:\Media\TV\S (2020)\Season 01`},
		{"/media/films/A.mkv", "/media/films", "/data/films", "/data/films"},
	}
	for _, c := range cases {
		got, ok := mediaserver.Target(c.file, c.root, c.server)
		if !ok || got != c.want {
			t.Errorf("Target(%q,%q,%q) = %q,%v; want %q", c.file, c.root, c.server, got, ok, c.want)
		}
	}
	if _, ok := mediaserver.Target("/media/filmsextra/a.mkv", "/media/films", "/data/films"); ok {
		t.Error("prefix of a different folder matched")
	}
}

func TestPlayLinks(t *testing.T) {
	p := testfakes.NewPlex()
	defer p.Close()
	j := testfakes.NewJellyfin("jf-key")
	defer j.Close()
	e := setup(t, p)
	connectPlex(t, e, p)
	connectJellyfin(t, e, j)
	links := e.svc.PlayLinks(context.Background(), mediaserver.Item{Kind: "film", ID: 9, TMDbID: 812002, Title: "Glass Harbour", Year: 2025})
	if len(links) != 2 {
		t.Fatalf("links %+v", links)
	}
	if links[0].Kind != "jellyfin" || links[0].URL != j.URL+"/web/#/details?id=jf-glass-harbour&serverId="+j.ServerID {
		t.Fatalf("jellyfin link %+v", links[0])
	}
	if links[1].URL != "https://app.plex.tv/desktop/#!/server/"+p.MachineID+"/details?key=%2Flibrary%2Fmetadata%2F5101" {
		t.Fatalf("plex link %+v", links[1])
	}
	if got := e.svc.PlayLinks(context.Background(), mediaserver.Item{Kind: "film", ID: 10, TMDbID: 1, Title: "Not There"}); len(got) != 0 {
		t.Fatalf("missing title linked: %+v", got)
	}
}

func TestSignInWithServerAccounts(t *testing.T) {
	p := testfakes.NewPlex()
	defer p.Close()
	j := testfakes.NewJellyfin("jf-key")
	defer j.Close()
	e := setup(t, p)
	ctx := context.Background()
	if _, err := e.svc.SignInJellyfin(ctx, "sam", "sam-jellyfin-pass"); err != mediaserver.ErrNoServer {
		t.Fatalf("no server: %v", err)
	}
	connectPlex(t, e, p)
	connectJellyfin(t, e, j)
	acc, err := e.svc.SignInJellyfin(ctx, "sam", "sam-jellyfin-pass")
	if err != nil || acc.Name != "sam" || acc.Admin {
		t.Fatalf("sam: %+v %v", acc, err)
	}
	if j.Logouts() != 1 {
		t.Fatal("jellyfin sign-in session left open")
	}
	if _, err := e.svc.SignInJellyfin(ctx, "sam", "wrong"); err != mediaserver.ErrSignInRefused {
		t.Fatalf("wrong password: %v", err)
	}
	// Plex: Sam has access to the server; the stranger doesn't.
	f, _ := e.svc.StartPin(ctx, mediaserver.PurposeSignIn, 0)
	p.Approve(f.Code, p.Account("sam-plex").Token)
	e.clock.Advance(2 * time.Second)
	if _, err := e.svc.CheckPin(ctx, f.ID, mediaserver.PurposeSignIn, 0); err != nil {
		t.Fatal(err)
	}
	pa, err := e.svc.FinishPlexSignIn(ctx, f.ID)
	if err != nil || pa.Account.Username != "sam-plex" {
		t.Fatalf("plex sam: %+v %v", pa, err)
	}
	f2, _ := e.svc.StartPin(ctx, mediaserver.PurposeSignIn, 0)
	p.Approve(f2.Code, p.Account("stranger").Token)
	e.clock.Advance(2 * time.Second)
	_, _ = e.svc.CheckPin(ctx, f2.ID, mediaserver.PurposeSignIn, 0)
	if _, err := e.svc.FinishPlexSignIn(ctx, f2.ID); err == nil {
		t.Fatal("stranger signed in")
	}
	// Messages reach Sam's open Jellyfin sessions once he is linked.
	if _, err := e.svc.MessageUser(ctx, e.sam.ID, "StayArrwhile", "hi"); err != mediaserver.ErrNotLinked {
		t.Fatalf("unlinked: %v", err)
	}
	servers, _ := e.svc.List(ctx)
	if err := e.svc.SaveLink(ctx, e.sam.ID, servers[0].ID, acc.UserID, acc.Name, "", "", true); err != nil {
		t.Fatal(err)
	}
	n, err := e.svc.MessageUser(ctx, e.sam.ID, "StayArrwhile", "Saltmarsh is ready to watch")
	if err != nil || n != 2 || len(j.Messages()) != 2 || j.Messages()[0].Text != "Saltmarsh is ready to watch" {
		t.Fatalf("messages %d %v %+v", n, err, j.Messages())
	}
}

func TestWatchlistReadsGuids(t *testing.T) {
	p := testfakes.NewPlex()
	defer p.Close()
	e := setup(t, p)
	srv := connectPlex(t, e, p)
	owner := p.Account("harbour-h")
	p.AddToWatchlist(owner.Token, testfakes.PlexItem{RatingKey: "w1", Type: "movie", Title: "Saltmarsh", Year: 2026, TMDbID: 812010})
	p.AddToWatchlist(owner.Token, testfakes.PlexItem{RatingKey: "w2", Type: "show", Title: "Salt Flats Radio", Year: 2026, TMDbID: 1001020, HideGuids: true})
	items, err := e.svc.Watchlist(context.Background(), e.owner.ID, srv.ID)
	if err != nil || len(items) != 2 {
		t.Fatalf("%+v %v", items, err)
	}
	got := map[string]int{}
	for _, it := range items {
		got[it.Title] = it.TMDbID()
	}
	if got["Saltmarsh"] != 812010 || got["Salt Flats Radio"] != 1001020 {
		t.Fatalf("tmdb ids %+v", got)
	}
	links, _ := e.svc.WatchlistLinks(context.Background())
	if len(links) != 1 || links[0].UserID != e.owner.ID {
		t.Fatalf("watchlist links %+v", links)
	}
}

func TestEmbyIsAStub(t *testing.T) {
	e := setup(t, nil)
	_, err := e.svc.ConnectEmby(context.Background(), "http://192.0.2.10:8096", "key")
	if err == nil || !strings.Contains(err.Error(), "Emby") {
		t.Fatalf("emby: %v", err)
	}
}

// TestLibrariesReReadAndChecked is field-notes item 21. The owner's Plex
// runs on Windows and reports its folders as M:\… or \nas\share\…; the
// share's names (v0.1.3) translate them to /media/… for matching.
//   - A library is suggested only when its folder matches a root folder:
//     "Kids Films" in a folder no root covers stays "Not mapped" (it used
//     to go to the only films root).
//   - The libraries are read again with each health check (Ping), so a
//     Music library added in Plex later appears without pressing Test.
//   - A library mapped to a root its folder doesn't match is warned about.
func TestLibrariesReReadAndChecked(t *testing.T) {
	p := testfakes.NewPlex()
	defer p.Close()
	p.Sections = []testfakes.PlexSection{
		{Key: "1", Type: "movie", Title: "Films", Paths: []string{`M:\Media\films`}},
		{Key: "2", Type: "show", Title: "TV", Paths: []string{`\nas\share\Media\tv`}},
		{Key: "4", Type: "movie", Title: "Kids Films", Paths: []string{`M:\Media\kids`}},
	}
	e := setup(t, p)
	e.svc.HostPaths = pathmatch.Aliases(`//nas/share/Media|M:\Media`, "/media")
	srv := connectPlex(t, e, p)
	ctx := context.Background()
	byTitle := func(s mediaserver.Server) map[string]mediaserver.Library {
		out := map[string]mediaserver.Library{}
		for _, l := range s.Libraries {
			out[l.Title] = l
		}
		return out
	}
	libs := byTitle(srv)
	if libs["Films"].RootFolderPath != "/media/films" || libs["Films"].ServerPath != `M:\Media\films` {
		t.Errorf("Films %+v", libs["Films"])
	}
	if libs["TV"].RootFolderPath != "/media/tv" {
		t.Errorf("TV %+v", libs["TV"])
	}
	if libs["Kids Films"].RootFolderID != nil {
		t.Errorf("Kids Films was suggested %q, but no root folder covers its folder", libs["Kids Films"].RootFolderPath)
	}
	for _, l := range libs {
		if l.Warning != "" {
			t.Errorf("%s warned: %s", l.Title, l.Warning)
		}
	}

	// A Music library added in Plex later: the next health check reads it.
	p.SetSections(append(p.SectionsNow(), testfakes.PlexSection{Key: "5", Type: "artist", Title: "Music", Paths: []string{`M:\Media\music`}}))
	e.svc.Ping(ctx, srv.ID)
	got, err := e.svc.Get(ctx, srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	libs = byTitle(got)
	if l, ok := libs["Music"]; !ok || l.RootFolderPath != "/media/music" {
		t.Errorf("Music after the health check: %+v (ok %v)", l, ok)
	}

	// Films mapped to the TV folder by hand: a warning that says which.
	var tvRoot int64
	for _, l := range got.Libraries {
		if l.Title == "TV" {
			tvRoot = *l.RootFolderID
		}
	}
	got, err = e.svc.MapLibrary(ctx, srv.ID, "1", &tvRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	w := byTitle(got)["Films"].Warning
	if !strings.Contains(w, "/media/films") || !strings.Contains(w, "/media/tv") {
		t.Errorf("crossed mapping warning %q", w)
	}
	// Mapping is still the owner's call: a re-read keeps it.
	e.svc.Ping(ctx, srv.ID)
	got, _ = e.svc.Get(ctx, srv.ID)
	if byTitle(got)["Films"].RootFolderPath != "/media/tv" {
		t.Errorf("a re-read changed the owner's mapping: %+v", byTitle(got)["Films"])
	}

	// A server that answers with no libraries for a moment (starting up)
	// costs no mapping: the automatic re-read only adds and updates.
	all := p.SectionsNow()
	p.SetSections(nil)
	e.svc.Ping(ctx, srv.ID)
	got, _ = e.svc.Get(ctx, srv.ID)
	if libs = byTitle(got); len(libs) != 4 || libs["TV"].RootFolderPath != "/media/tv" {
		t.Errorf("after an empty answer: %+v", got.Libraries)
	}
	// Test still drops a library the server no longer has.
	p.SetSections(all[:len(all)-1]) // Music removed in Plex
	if _, err := e.svc.Test(ctx, srv.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = e.svc.Get(ctx, srv.ID)
	if _, ok := byTitle(got)["Music"]; ok || len(got.Libraries) != 3 {
		t.Errorf("after Test: %+v", got.Libraries)
	}
}
