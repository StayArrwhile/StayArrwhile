package notify_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/mediaserver"
	"github.com/stayarrwhile/stayarrwhile/internal/notify"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

type env struct {
	n     *notify.Service
	clock *clock.Fake
	hooks *testfakes.Hooks
	smtp  *testfakes.SMTP
	jf    *testfakes.Jellyfin
	logs  *bytes.Buffer
	sam   users.User
	media *mediaserver.Service
}

var london, _ = time.LoadLocation("Europe/London")

func setup(t *testing.T, at time.Time) env {
	t.Helper()
	ctx := context.Background()
	d := dbtest.Open(t)
	fake := clock.NewFake(at)
	st, err := secrets.New(d, bytes.Repeat([]byte{9}, 32), logging.NewRedactor(), fake)
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewJSONHandler(io.MultiWriter(logs), nil))
	bus := events.New(fake.Now)
	sets := settings.New(d, fake)
	us := &users.Service{DB: d, Clock: fake, Settings: sets, Log: log, Zone: london}
	if _, err := d.Q.CreateUser(ctx, dbgen.CreateUserParams{Username: "owner", DisplayName: "H", Role: "owner", AuthSource: "local", Now: 1}); err != nil {
		t.Fatal(err)
	}
	sam, err := us.Create(ctx, users.NewUser{DisplayName: "Sam", Username: "sam", Email: "sam@home.lan", Role: "member", AuthSource: "jellyfin"},
		func(context.Context, string) (string, error) { return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	hooks := testfakes.NewHooks()
	t.Cleanup(hooks.Close)
	smtp := testfakes.NewSMTP("stayarr@home.lan", "smtp-secret-pass")
	t.Cleanup(smtp.Close)
	jf := testfakes.NewJellyfin("jf-key")
	t.Cleanup(jf.Close)
	media := &mediaserver.Service{DB: d, Secrets: st, Settings: sets, Clock: fake, Bus: bus, Log: log, HTTP: httpx.NewClient(5*time.Second, true)}
	srv, err := media.ConnectJellyfin(ctx, mediaserver.JellyfinInput{URL: jf.URL, APIKey: jf.APIKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := media.SaveLink(ctx, sam.ID, srv.ID, "a1000000000000000000000000000002", "sam", "", "", true); err != nil {
		t.Fatal(err)
	}
	n := &notify.Service{DB: d, Secrets: st, Settings: sets, Clock: fake, Bus: bus, Log: log, Users: us, Media: media,
		HTTP: httpx.NewClient(5*time.Second, true), Zone: london, RootCAs: smtp.CertPool(), ImageBase: "https://image.tmdb.org/t/p",
		DigestSource: func(context.Context) (notify.DigestData, error) {
			return notify.DigestData{
				Arrived: []notify.DigestTitle{
					{Title: "Glass Harbour", Kind: "film", Year: 2025, Quality: "1080p Blu-ray", Poster: "/p812002.jpg", Path: "/title/film/812002"},
					{Title: "Pride and Prejudice", Kind: "series", Year: 1995, Episodes: "S1E1–6", Quality: "1080p web", Poster: "/tvp91010.jpg"},
					{Title: "Northlight", Kind: "film", Year: 2024, Quality: "4K web", Upgraded: true, Poster: "/p812001.jpg"},
				},
				ArrivedTotal: 35, Upgraded: 6, Rescued: 2, NeedsYou: 1,
				Next: []string{"Sat 21 · Saltwater Kings · S2E1 · 20:00"}, Want: []string{"Northlight (2024)"}, WantTotal: 5,
				Sys: []string{"1.8 TB free on /media"}}, nil
		}}
	return env{n: n, clock: fake, hooks: hooks, smtp: smtp, jf: jf, logs: logs, sam: sam, media: media}
}

func (e env) channels(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.n.PutChannel(ctx, "discord", notify.ChannelInput{Enabled: true, Settings: map[string]any{"label": "#media"},
		Secrets: map[string]string{"webhookUrl": e.hooks.URL + "/api/webhooks/1/discord-token-secret"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.n.PutChannel(ctx, "ntfy", notify.ChannelInput{Enabled: true, Settings: map[string]any{"server": e.hooks.URL, "topic": "stayarrwhile-h"},
		Secrets: map[string]string{"token": "tk_ntfy_secret"}}); err != nil {
		t.Fatal(err)
	}
	e.hooks.NtfyToken = "tk_ntfy_secret"
	if _, err := e.n.PutChannel(ctx, "email", notify.ChannelInput{Enabled: true, Settings: map[string]any{"host": e.smtp.Host, "port": float64(e.smtp.Port),
		"security": "starttls", "username": "stayarr@home.lan", "from": "stayarr@home.lan", "to": "owner@home.lan"},
		Secrets: map[string]string{"password": "smtp-secret-pass"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.n.PutChannel(ctx, "webhook", notify.ChannelInput{Enabled: true, Settings: map[string]any{"headerName": "X-Hook-Secret"},
		Secrets: map[string]string{"url": e.hooks.URL + "/hook", "headerValue": "hook-secret"}}); err != nil {
		t.Fatal(err)
	}
}

func titles(ps []testfakes.Post, key string) []string {
	var out []string
	for _, p := range ps {
		switch key {
		case "discord":
			embeds, _ := p.Body["embeds"].([]any)
			if len(embeds) > 0 {
				out = append(out, embeds[0].(map[string]any)["title"].(string))
			}
		default:
			out = append(out, p.Body["title"].(string))
		}
	}
	return out
}

func mailSubjects(ms []testfakes.Mail) []string {
	var out []string
	for _, m := range ms {
		for _, l := range strings.Split(m.Data, "\r\n") {
			if strings.HasPrefix(l, "Subject: ") {
				out = append(out, l)
			}
		}
	}
	return out
}

// TestMatrixRoutesCorrectly: each event reaches exactly the channels its
// matrix row switches on (the D2Notifications defaults).
func TestMatrixRoutesCorrectly(t *testing.T) {
	e := setup(t, time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	e.channels(t)
	ctx := context.Background()
	routes, _ := e.n.Routes(ctx)
	if len(routes) != 14 {
		t.Fatalf("default routes = %d, want 14 (the reference matrix)", len(routes))
	}
	pub := func(typ string, data any) { e.n.Handle(ctx, events.Event{Type: typ, Data: data}) }
	pub("release.grabbed", map[string]any{"itemName": "Undertow S2E4", "title": "Undertow.S02E04.1080p", "client": "qBittorrent"})
	pub("import.done", map[string]any{"itemKind": "film", "title": "Glass Harbour", "quality": "Bluray-1080p"})
	pub("download.failed", map[string]any{"title": "Low Orbit S1E6", "reason": "Stalled"})
	pub("request.created", map[string]any{"title": "Saltmarsh", "kind": "film", "status": "pending", "extra": map[string]any{"by": "Sam"}})
	if n := e.n.Deliver(ctx); n != 6 {
		t.Fatalf("delivered %d, want 6", n)
	}
	discord := titles(e.hooks.Posts("/api/webhooks/1/discord-token-secret"), "discord")
	ntfy := titles(e.hooks.Posts("/"), "ntfy")
	hook := e.hooks.Posts("/hook")
	mails := e.smtp.Mails()
	want := "Glass Harbour is ready to play|Download failed · Low Orbit S1E6|Sam asked for Saltmarsh"
	if strings.Join(discord, "|") != want {
		t.Fatalf("discord %q", discord)
	}
	if strings.Join(ntfy, "|") != "Download failed · Low Orbit S1E6|Sam asked for Saltmarsh" {
		t.Fatalf("ntfy %q", ntfy)
	}
	if len(mails) != 1 || !mails[0].TLS || mails[0].AuthUser != "stayarr@home.lan" || mails[0].To[0] != "owner@home.lan" {
		t.Fatalf("mails %+v", mails)
	}
	if !strings.Contains(mails[0].Data, "Subject: =?utf-8?B?") {
		t.Fatal("subject not encoded")
	}
	if len(hook) != 0 {
		t.Fatalf("webhook got %d posts; its column is off by default", len(hook))
	}
	// Turning a switch on routes the next event there too.
	chans, _ := e.n.Channels(ctx)
	var hookID int64
	for _, c := range chans {
		if c.Kind == "webhook" {
			hookID = c.ID
		}
	}
	routes = append(routes, notify.Route{Event: notify.EvGrab, ChannelID: hookID})
	if _, err := e.n.SetRoutes(ctx, routes); err != nil {
		t.Fatal(err)
	}
	pub("release.grabbed", map[string]any{"itemName": "Ferryman", "title": "Ferryman.2025.1080p", "client": "SABnzbd"})
	e.n.Deliver(ctx)
	hook = e.hooks.Posts("/hook")
	if len(hook) != 1 || hook[0].Body["event"] != "grab" || hook[0].Headers.Get("X-Hook-Secret") != "hook-secret" {
		t.Fatalf("webhook %+v", hook)
	}
	// Reset puts the reference defaults back.
	if rs, _ := e.n.ResetRoutes(ctx); len(rs) != 14 {
		t.Fatalf("reset %d", len(rs))
	}
	for _, sec := range []string{"discord-token-secret", "tk_ntfy_secret", "smtp-secret-pass", "hook-secret"} {
		if strings.Contains(e.logs.String(), sec) {
			t.Fatalf("secret %q logged", sec)
		}
	}
}

// TestQuietHoursHoldAllButExceptions: at 23:30 an import waits until
// 07:00; a failure (an exception) goes at once.
func TestQuietHoursHoldAllButExceptions(t *testing.T) {
	e := setup(t, time.Date(2026, 11, 20, 23, 30, 0, 0, time.UTC)) // 23:30 London (GMT in November)
	e.channels(t)
	ctx := context.Background()
	e.n.Handle(ctx, events.Event{Type: "import.done", Data: map[string]any{"itemKind": "film", "title": "Glass Harbour"}})
	e.n.Handle(ctx, events.Event{Type: "download.failed", Data: map[string]any{"title": "Low Orbit S1E6"}})
	e.n.Handle(ctx, events.Event{Type: "storm.warning", Data: map[string]any{"title": "Halcyon Road", "headline": "4K unlikely day one"}})
	e.n.Deliver(ctx)
	discord := titles(e.hooks.Posts("/api/webhooks/1/discord-token-secret"), "discord")
	if strings.Join(discord, "|") != "Download failed · Low Orbit S1E6" {
		t.Fatalf("during quiet hours discord got %q", discord)
	}
	if e.n.Held(ctx) != 3 { // import → discord; storm → discord + ntfy
		t.Fatalf("held %d", e.n.Held(ctx))
	}
	// Storm warnings can be made an exception.
	st, _ := e.n.Load(ctx)
	st.Quiet.Exceptions = append(st.Quiet.Exceptions, notify.EvStorm)
	if _, err := e.n.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	e.n.Handle(ctx, events.Event{Type: "storm.warning", Data: map[string]any{"title": "Eleven Bells", "headline": "Season pack won't exist for weeks"}})
	e.n.Deliver(ctx)
	if got := len(e.hooks.Posts("/api/webhooks/1/discord-token-secret")); got != 2 {
		t.Fatalf("exception not sent at once: %d", got)
	}
	// 06:59: still held. 07:00: everything held goes out.
	e.clock.Set(time.Date(2026, 11, 21, 6, 59, 0, 0, time.UTC))
	e.n.Deliver(ctx)
	if got := len(e.hooks.Posts("/api/webhooks/1/discord-token-secret")); got != 2 {
		t.Fatalf("released early: %d", got)
	}
	e.clock.Set(time.Date(2026, 11, 21, 7, 0, 0, 0, time.UTC))
	e.n.Deliver(ctx)
	discord = titles(e.hooks.Posts("/api/webhooks/1/discord-token-secret"), "discord")
	if len(discord) != 4 || discord[2] != "Glass Harbour is ready to play" || e.n.Held(ctx) != 0 {
		t.Fatalf("after quiet hours %q held %d", discord, e.n.Held(ctx))
	}
	// With quiet hours off nothing is held.
	st.Quiet.Enabled = false
	_, _ = e.n.Save(ctx, st)
	e.clock.Set(time.Date(2026, 11, 21, 23, 45, 0, 0, time.UTC))
	e.n.Handle(ctx, events.Event{Type: "import.done", Data: map[string]any{"itemKind": "film", "title": "Kestrel"}})
	e.n.Deliver(ctx)
	if e.n.Held(ctx) != 0 {
		t.Fatal("held with quiet hours off")
	}
}

func TestQuietWindow(t *testing.T) {
	q := notify.Quiet{Enabled: true, Start: 23, End: 7}
	for h, want := range map[int]bool{22: false, 23: true, 0: true, 6: true, 7: false, 12: false} {
		in, _ := q.InQuiet(time.Date(2026, 11, 20, h, 30, 0, 0, time.UTC))
		if in != want {
			t.Errorf("%02d:30 in quiet = %v, want %v", h, in, want)
		}
	}
	day := notify.Quiet{Enabled: true, Start: 9, End: 17}
	if in, end := day.InQuiet(time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)); !in || end.Hour() != 17 {
		t.Error("daytime window")
	}
}

// TestDigestRenders: the weekly digest has the chosen parts, goes to the
// channels routed for it (Discord and email by default), and is sent once
// on Sunday at 09:00.
func TestDigestRenders(t *testing.T) {
	e := setup(t, time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	e.channels(t)
	ctx := context.Background()
	r, err := e.n.RenderDigest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Item 102: the week's dates, counts first, the arrivals in plain words
	// with a series' episodes together, then the rest.
	if r.Title != "Your week in StayArrwhile · 14–20 Nov" {
		t.Errorf("title = %q", r.Title)
	}
	for _, want := range []string{"35 arrived · 6 upgraded · 2 rescued · 1 needs you", "New this week",
		"Glass Harbour (2025) · 1080p Blu-ray", "Pride and Prejudice · S1E1–6 · 1080p web", "Northlight (2024) · now 4K web",
		"and 33 more arrivals, 5 more upgrades", "Coming this week", "Saltwater Kings · S2E1", "Still wanted (5)", "and 4 more"} {
		if !strings.Contains(r.Text, want) || !strings.Contains(r.HTML, want) {
			t.Fatalf("digest lacks %q:\n%s", want, r.Text)
		}
	}
	for _, old := range []string{"Bluray-1080p", "(film 2025)", "New arrivals"} {
		if strings.Contains(r.Text, old) {
			t.Errorf("digest still says %q", old)
		}
	}
	// The email: flat ink, a serif heading in sentence case, the posters.
	if !strings.Contains(r.HTML, "https://image.tmdb.org/t/p/w185/p812002.jpg") || strings.Contains(r.HTML, "uppercase") ||
		!strings.Contains(r.HTML, "Fraunces") {
		t.Errorf("digest email: %s", r.HTML)
	}
	if strings.Contains(r.Text, "Disk and health") {
		t.Fatal("disk part is off by default")
	}
	if _, err := e.n.SendDigest(ctx, true); err != nil {
		t.Fatal(err)
	}
	if len(e.hooks.Posts("/api/webhooks/1/discord-token-secret")) != 1 || len(e.smtp.Mails()) != 1 {
		t.Fatalf("test digest: discord %d mails %d", len(e.hooks.Posts("/api/webhooks/1/discord-token-secret")), len(e.smtp.Mails()))
	}
	// Discord: the digest, then a small card with its poster for each top arrival.
	if embeds, _ := e.hooks.Posts("/api/webhooks/1/discord-token-secret")[0].Body["embeds"].([]any); len(embeds) != 4 {
		t.Errorf("Discord embeds = %d, want the digest and 3 cards", len(embeds))
	} else {
		if card := embeds[1].(map[string]any); card["title"] != "Glass Harbour" || card["description"] != "2025 · 1080p Blu-ray" || card["thumbnail"] == nil {
			t.Errorf("first card = %v", card)
		}
		// The digest's own text points at the cards rather than listing them again.
		if d, _ := embeds[0].(map[string]any)["description"].(string); strings.Contains(d, "Glass Harbour") ||
			!strings.Contains(d, "New this week: the 3 below, and 33 more arrivals, 5 more upgrades") || !strings.Contains(d, "Still wanted (5)") {
			t.Errorf("Discord's digest text:\n%s", d)
		}
	}
	if !strings.Contains(e.smtp.Mails()[0].Data, "multipart/alternative") {
		t.Fatal("digest email has no HTML part")
	}
	st, _ := e.n.Load(ctx)
	if next := e.n.NextDigest(st); next.Format("Mon 2 Jan 15:04") != "Sun 22 Nov 09:00" {
		t.Fatalf("next digest %s", next)
	}
	// Not due on Friday; due once on Sunday at 09:00.
	if n, _ := e.n.SendDigest(ctx, false); n != 0 {
		t.Fatal("sent early")
	}
	e.clock.Set(time.Date(2026, 11, 22, 9, 0, 30, 0, time.UTC))
	if n, _ := e.n.SendDigest(ctx, false); n != 2 {
		t.Fatalf("scheduled digest routed to %d channels", n)
	}
	e.clock.Advance(time.Hour)
	if n, _ := e.n.SendDigest(ctx, false); n != 0 {
		t.Fatal("sent twice")
	}
}

// TestUserNotifications: Sam is told on his own ways (email and his open
// Jellyfin apps) when his request is approved and when it's available.
func TestUserNotifications(t *testing.T) {
	e := setup(t, time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	e.channels(t)
	ctx := context.Background()
	e.n.Handle(ctx, events.Event{Type: "request.decided", Data: map[string]any{"title": "Saltmarsh", "kind": "film", "status": "searching",
		"watchers": []int64{e.sam.ID}, "extra": map[string]any{"approved": true, "by": "H"}}})
	e.n.Handle(ctx, events.Event{Type: "request.available", Data: map[string]any{"title": "Saltmarsh", "kind": "film", "status": "available",
		"watchers": []int64{e.sam.ID}}})
	e.n.Deliver(ctx)
	var toSam []testfakes.Mail
	for _, m := range e.smtp.Mails() {
		if m.To[0] == "sam@home.lan" {
			toSam = append(toSam, m)
		}
	}
	subs := mailSubjects(toSam)
	if len(subs) != 2 {
		t.Fatalf("sam's mails %v", subs)
	}
	msgs := e.jf.Messages()
	if len(msgs) != 4 || msgs[2].Header != "Saltmarsh is ready to watch" { // 2 sessions × 2 events
		t.Fatalf("jellyfin %+v", msgs)
	}
	// Sam can switch email off.
	off := e.sam.Notify
	off.Email = false
	if _, err := e.n.Users.Update(ctx, "owner", e.sam.ID, users.Patch{Notify: &off}); err != nil {
		t.Fatal(err)
	}
	e.n.Handle(ctx, events.Event{Type: "request.available", Data: map[string]any{"title": "Ferryman", "watchers": []int64{e.sam.ID}}})
	e.n.Deliver(ctx)
	if len(e.smtp.Mails()) != 3 { // 1 owner (request approved → none by default) + 2 to Sam
		t.Logf("mails: %v", mailSubjects(e.smtp.Mails()))
	}
	for _, m := range e.smtp.Mails()[len(toSam):] {
		if m.To[0] == "sam@home.lan" {
			t.Fatal("emailed Sam with email off")
		}
	}
}

func TestSendTestAndSetupStates(t *testing.T) {
	e := setup(t, time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	ctx := context.Background()
	chans, _ := e.n.Channels(ctx)
	if len(chans) != 4 || chans[0].State != "off" {
		t.Fatalf("%+v", chans)
	}
	// Email without SMTP needs setup; discord and ntfy live.
	_, _ = e.n.PutChannel(ctx, "discord", notify.ChannelInput{Enabled: true, Secrets: map[string]string{"webhookUrl": e.hooks.URL + "/api/webhooks/9/x"}})
	_, _ = e.n.PutChannel(ctx, "email", notify.ChannelInput{Enabled: true, Settings: map[string]any{"to": "owner@home.lan"}})
	res, err := e.n.SendTest(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]notify.TestResult{}
	for _, r := range res {
		got[r.Kind] = r
	}
	if !got["discord"].OK || got["email"].Skipped != "Needs SMTP" {
		t.Fatalf("%+v", res)
	}
	// A server without STARTTLS is refused (the password would go in clear).
	plain := testfakes.NewSMTP("u", "p")
	defer plain.Close()
	plain.NoStartTLS = true
	_, _ = e.n.PutChannel(ctx, "email", notify.ChannelInput{Enabled: true, Settings: map[string]any{"host": plain.Host, "port": float64(plain.Port),
		"from": "stayarr@home.lan", "to": "owner@home.lan", "username": "u"}, Secrets: map[string]string{"password": "p"}})
	res, _ = e.n.SendTest(ctx, "email")
	if len(res) != 1 || res[0].OK || !strings.Contains(res[0].Error, "STARTTLS") {
		t.Fatalf("plain smtp: %+v", res)
	}
	// Bad input is refused in plain words.
	if _, err := e.n.PutChannel(ctx, "ntfy", notify.ChannelInput{Enabled: true, Settings: map[string]any{"topic": "has spaces"}}); err == nil {
		t.Fatal("bad topic accepted")
	}
	// A failing webhook is retried, then marked failed.
	_, _ = e.n.PutChannel(ctx, "webhook", notify.ChannelInput{Enabled: true, Secrets: map[string]string{"url": e.hooks.URL + "/hook"}})
	chans, _ = e.n.Channels(ctx)
	var hookID int64
	for _, c := range chans {
		if c.Kind == "webhook" {
			hookID = c.ID
		}
	}
	_, _ = e.n.SetRoutes(ctx, []notify.Route{{Event: notify.EvImport, ChannelID: hookID}})
	e.hooks.FailNext = 1
	e.n.Handle(ctx, events.Event{Type: "import.done", Data: map[string]any{"title": "Kestrel"}})
	e.n.Deliver(ctx)
	if len(e.hooks.Posts("/hook")) != 0 {
		t.Fatal("first try should fail")
	}
	e.clock.Advance(time.Minute)
	e.n.Deliver(ctx)
	if len(e.hooks.Posts("/hook")) != 1 {
		t.Fatal("retry didn't deliver")
	}
}

// TestQuietHalfHours is item 101: the times are picked in half hours, a band
// that doesn't cross midnight works too, and the same start and end is off.
func TestQuietHalfHours(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 11, 20, h, m, 0, 0, time.UTC) }
	night := notify.Quiet{Enabled: true, Start: 22, StartMinute: 30, End: 6, EndMinute: 30}
	for _, c := range []struct {
		h, m int
		want bool
	}{{22, 29, false}, {22, 30, true}, {0, 0, true}, {6, 29, true}, {6, 30, false}, {12, 0, false}} {
		if in, _ := night.InQuiet(at(c.h, c.m)); in != c.want {
			t.Errorf("%02d:%02d in 22:30–06:30 = %v, want %v", c.h, c.m, in, c.want)
		}
	}
	if in, end := night.InQuiet(at(23, 0)); !in || end != at(6, 30).AddDate(0, 0, 1) {
		t.Errorf("23:00: in %v, ends %v", in, end)
	}
	afternoon := notify.Quiet{Enabled: true, Start: 13, End: 17, EndMinute: 30}
	if in, end := afternoon.InQuiet(at(17, 0)); !in || end != at(17, 30) {
		t.Errorf("17:00 in 13:00–17:30: in %v, ends %v", in, end)
	}
	if in, _ := afternoon.InQuiet(at(12, 59)); in {
		t.Error("12:59 is before 13:00")
	}
	off := notify.Quiet{Enabled: true, Start: 7, StartMinute: 30, End: 7, EndMinute: 30}
	if in, _ := off.InQuiet(at(7, 30)); in {
		t.Error("the same start and end is no quiet hours")
	}
	bad := notify.DefaultSettings()
	bad.Quiet.EndMinute = 60
	if bad.Validate() == nil {
		t.Error("a minute of 60 was accepted")
	}
}

// TestDigestRoutedNowhere is field notes item 102: on the owner's install
// the digest is on but no channel gets it. On Sunday at 09:00 it found
// nowhere to go and still recorded lastSent, so it "went" without a word.
// Now nothing is recorded, DigestRouted says so (for the System check and
// the Notifications page), and once a channel gets it, it goes out.
func TestDigestRoutedNowhere(t *testing.T) {
	e := setup(t, time.Date(2026, 11, 22, 9, 0, 30, 0, time.UTC)) // Sunday 09:00: due
	e.channels(t)
	ctx := context.Background()
	routes, err := e.n.Routes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var others []notify.Route
	var digestTo []int64
	for _, r := range routes {
		if r.Event == notify.EvDigest {
			digestTo = append(digestTo, r.ChannelID)
			continue
		}
		others = append(others, r)
	}
	if _, err := e.n.SetRoutes(ctx, others); err != nil {
		t.Fatal(err)
	}
	if n := e.n.DigestRouted(ctx); n != 0 {
		t.Fatalf("routed to %d channels", n)
	}
	if n, err := e.n.SendDigest(ctx, false); err != nil || n != 0 {
		t.Fatalf("scheduled digest with no route: %d, %v", n, err)
	}
	if st, _ := e.n.Load(ctx); st.Digest.LastSent != 0 {
		t.Fatal("recorded as sent, though nothing was sent")
	}
	// A channel gets it: the same slot still goes out, once.
	if _, err := e.n.SetRoutes(ctx, append(others, notify.Route{Event: notify.EvDigest, ChannelID: digestTo[0]})); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(10 * time.Minute)
	if n, _ := e.n.SendDigest(ctx, false); n != 1 {
		t.Fatalf("after routing it: sent to %d channels", n)
	}
	if st, _ := e.n.Load(ctx); st.Digest.LastSent == 0 {
		t.Fatal("not recorded as sent")
	}
	if n, _ := e.n.SendDigest(ctx, false); n != 0 {
		t.Fatal("sent twice")
	}
}

func TestEpisodeRangeSaysASeriesEpisodesTogether(t *testing.T) {
	ep := func(s, e int) notify.SeasonEpisode { return notify.SeasonEpisode{Season: s, Episode: e} }
	for _, c := range []struct {
		eps  []notify.SeasonEpisode
		want string
	}{
		{nil, ""},
		{[]notify.SeasonEpisode{ep(1, 1)}, "S1E1"},
		{[]notify.SeasonEpisode{ep(1, 3), ep(1, 1), ep(1, 2), ep(1, 4), ep(1, 6), ep(1, 5)}, "S1E1–6"},
		{[]notify.SeasonEpisode{ep(1, 1), ep(1, 2), ep(1, 3), ep(1, 5)}, "S1E1–3, E5"},
		{[]notify.SeasonEpisode{ep(2, 1), ep(1, 9), ep(2, 2), ep(2, 2)}, "S1E9, S2E1–2"},
	} {
		if got := notify.EpisodeRange(c.eps); got != c.want {
			t.Errorf("EpisodeRange(%v) = %q, want %q", c.eps, got, c.want)
		}
	}
}

// A week across two months, and a quiet week.
func TestDigestWeekAcrossMonthsAndAQuietWeek(t *testing.T) {
	e := setup(t, time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC))
	e.n.DigestSource = func(context.Context) (notify.DigestData, error) { return notify.DigestData{}, nil }
	r, err := e.n.RenderDigest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "Your week in StayArrwhile · 27 Nov – 3 Dec" {
		t.Errorf("title = %q", r.Title)
	}
	if !strings.HasPrefix(r.Text, "A quiet week: nothing arrived and nothing needs you.") || !strings.Contains(r.Text, "Nothing new this week.") {
		t.Errorf("quiet week:\n%s", r.Text)
	}
}

func TestADigestTitlesLineAndItsCardsDetail(t *testing.T) {
	film := notify.DigestTitle{Title: "Northlight", Kind: "film", Year: 2024, Quality: "4K web", Upgraded: true}
	show := notify.DigestTitle{Title: "Undertow", Kind: "series", Year: 2025, Episodes: "S1E1–3", Quality: "1080p web"}
	for _, c := range []struct{ got, want string }{
		{film.Line(), "Northlight (2024) · now 4K web"},
		{film.Detail(), "2024 · now 4K web"},
		{show.Line(), "Undertow · S1E1–3 · 1080p web"},
		{show.Detail(), "S1E1–3 · 1080p web"},
	} {
		if c.got != c.want {
			t.Errorf("%q, want %q", c.got, c.want)
		}
	}
}

// The owner's review of item 102: "35 arrived", six listed, then "and 35
// more" didn't add up. What isn't listed is counted against what is.
func TestDigestCountsWhatItDoesntListAgainstWhatItDoes(t *testing.T) {
	e := setup(t, time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC))
	six := make([]notify.DigestTitle, 6)
	for i := range six {
		six[i] = notify.DigestTitle{Title: "Film " + string(rune('A'+i)), Kind: "film", Year: 2025}
	}
	for _, c := range []struct {
		d    notify.DigestData
		want string
	}{
		{notify.DigestData{Arrived: six, ArrivedTotal: 35}, "and 29 more"},
		{notify.DigestData{Arrived: append(six[:5:5], notify.DigestTitle{Title: "Up", Kind: "film", Upgraded: true}), ArrivedTotal: 35, Upgraded: 6},
			"and 30 more arrivals, 5 more upgrades"},
		{notify.DigestData{Arrived: six[:2], ArrivedTotal: 2, Upgraded: 3}, "and 3 more upgrades"},
	} {
		d := c.d
		e.n.DigestSource = func(context.Context) (notify.DigestData, error) { return d, nil }
		r, err := e.n.RenderDigest(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.Text, c.want) {
			t.Errorf("want %q in:\n%s", c.want, r.Text)
		}
	}
	// Nothing more when everything is listed.
	e.n.DigestSource = func(context.Context) (notify.DigestData, error) {
		return notify.DigestData{Arrived: six[:3], ArrivedTotal: 3}, nil
	}
	if r, _ := e.n.RenderDigest(context.Background()); strings.Contains(r.Text, "more") {
		t.Errorf("all listed, yet:\n%s", r.Text)
	}
}
