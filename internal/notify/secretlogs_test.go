package notify_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/notify"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// TestWebhookURLsStayOutOfLogsAndErrors (field notes item 130, R6-3): a
// Discord or webhook address holds the secret token. When the service
// can't be reached, the error named the whole address: it went into the
// log, the channel's last error and the Test result, which is what people
// attach to issues.
func TestWebhookURLsStayOutOfLogsAndErrors(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	fake := clock.NewFake(time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	red := logging.NewRedactor()
	st, err := secrets.New(d, bytes.Repeat([]byte{9}, 32), red, fake)
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	log := slog.New(logging.NewRedactHandler(slog.NewJSONHandler(logs, nil), red))
	sets := settings.New(d, fake)
	us := &users.Service{DB: d, Clock: fake, Settings: sets, Log: log, Zone: london}
	n := &notify.Service{DB: d, Secrets: st, Settings: sets, Clock: fake, Bus: events.New(fake.Now), Log: log, Users: us,
		HTTP: httpx.NewClient(3*time.Second, true), Zone: london}
	const token, hookToken = "discordTOKENabcdef0123456789", "homeAssistantHook0123456789"
	// Port 9 on the loopback: nothing listens, so the service "can't be reached".
	for kind, url := range map[string]string{"discord": "http://127.0.0.1:9/api/webhooks/42/" + token,
		"webhook": "http://127.0.0.1:9/api/webhook/" + hookToken} {
		if _, err := n.PutChannel(ctx, kind, notify.ChannelInput{Enabled: true, Settings: map[string]any{"label": "#media"},
			Secrets: map[string]string{"webhookUrl": url, "url": url}}); err != nil {
			t.Fatal(err)
		}
	}
	n.Handle(ctx, events.Event{Type: "download.failed", Data: map[string]any{"title": "Low Orbit S1E6", "reason": "Stalled"}})
	n.Deliver(ctx)
	var shown []string
	for _, kind := range []string{"discord", "webhook"} {
		res, _ := n.SendTest(ctx, kind)
		for _, r := range res {
			shown = append(shown, "test result: "+r.Error)
		}
	}
	chans, _ := n.Channels(ctx)
	for _, c := range chans {
		shown = append(shown, c.Kind+" last error: "+c.LastError)
	}
	for _, l := range strings.Split(logs.String(), "\n") {
		shown = append(shown, "log: "+l)
	}
	var leaks []string
	saidWhere := false
	for _, s := range shown {
		if strings.Contains(s, token) || strings.Contains(s, hookToken) {
			leaks = append(leaks, s)
		}
		if strings.Contains(s, "couldn't reach Discord at 127.0.0.1:9") {
			saidWhere = true
		}
	}
	if len(leaks) > 0 {
		t.Fatalf("a webhook token leaked:\n%s", strings.Join(leaks, "\n"))
	}
	if !saidWhere {
		t.Fatalf("the error should still name the host it couldn't reach:\n%s", strings.Join(shown, "\n"))
	}
}
