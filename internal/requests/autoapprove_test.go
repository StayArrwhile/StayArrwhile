package requests

import (
	"context"
	"strings"
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/notify"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Field notes item 134, R10-6: when auto-approve failed, the owner was
// still told "Approved automatically and searching now", while the request
// waited for their decision. The request.created event now goes out after
// the attempt, saying how it went.
func TestAFailedAutoApproveSaysSo(t *testing.T) {
	ctx := context.Background()
	s, _ := requestWorld(t, "searching", false)
	s.Users = &users.Service{DB: s.DB, Clock: s.Clock, Log: s.Log}
	s.Films = &library.Films{DB: s.DB, Log: s.Log, Bus: s.Bus} // no TMDB: adding the film fails
	for _, q := range []string{
		`INSERT INTO notify_channels (id, kind, name, created_at, updated_at) VALUES (1, 'discord', 'Discord', 1, 1)`,
	} {
		if _, err := s.DB.SQL.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DB.SQL.ExecContext(ctx, `INSERT INTO notify_routes (event, channel_id) VALUES (?, 1)`, notify.EvRequest); err != nil {
		t.Fatal(err)
	}
	sub := s.Bus.Subscribe(16, func(e events.Event) bool { return e.Type == EventCreated })
	defer sub.Close()
	owner, _ := s.Users.Get(ctx, 1)
	if _, err := s.Create(ctx, owner, NewRequest{Kind: "film", TMDbID: 812099, Meta: &Lookup{Kind: "film", TMDbID: 812099, Title: "Glass Harbour", Year: 2025}}); err != nil {
		t.Fatal(err)
	}
	r, _ := s.DB.Q.FindOpenRequest(ctx, dbgen.FindOpenRequestParams{Kind: "film", TmdbID: 812099})
	if r.Status != Pending {
		t.Fatalf("the test needs the auto-approve to fail: request is %s", r.Status)
	}
	n := &notify.Service{DB: s.DB, Settings: settings.New(s.DB, s.Clock), Clock: s.Clock, Bus: s.Bus, Log: s.Log}
	n.Handle(ctx, <-sub.C)
	var body string
	if err := s.DB.SQL.QueryRowContext(ctx, `SELECT body FROM notify_outbox ORDER BY id DESC LIMIT 1`).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "waiting for your decision") || strings.Contains(body, "Approved automatically") {
		t.Errorf("the request is pending (%s), but the owner was told %q", r.Reason, body)
	}
}
