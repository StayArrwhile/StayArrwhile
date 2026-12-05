package notify_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/notify"
)

// Field notes item 134, R10-9: a series import's notice said only
// "Imported Undertow": the importer sends its episodes as a list, and the
// notice read only single values.
func TestASeriesImportNoticeNamesItsEpisodes(t *testing.T) {
	e := setup(t, time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	ctx := context.Background()
	if _, err := e.n.PutChannel(ctx, "discord", notify.ChannelInput{Enabled: true, Settings: map[string]any{"label": "#media"},
		Secrets: map[string]string{"webhookUrl": e.hooks.URL + "/api/webhooks/1/discord-token-secret"}}); err != nil {
		t.Fatal(err)
	}
	e.n.Handle(ctx, events.Event{Type: "import.done", Data: map[string]any{"itemKind": "series", "title": "Undertow",
		"episodes": []string{"S02E04", "S02E05"}, "quality": "WEBDL-1080p"}})
	var body string
	if err := e.n.DB.SQL.QueryRowContext(ctx, `SELECT body FROM notify_outbox ORDER BY id DESC LIMIT 1`).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "S02E04, S02E05") {
		t.Fatalf("the notice: %q", body)
	}
}
