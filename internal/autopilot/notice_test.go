package autopilot

import (
	"context"
	"testing"
)

// TestNoticeCard: a one-time notice an upgrade left (v0.4.5, migration
// 00040) is listed with the cards, survives the autopilot's rounds, and
// any of its choices closes it.
func TestNoticeCard(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	if _, err := w.db.SQL.ExecContext(ctx, `INSERT INTO autopilot_cards (card_key, area, title, detail, href, choices_json, created_at, updated_at)
		VALUES ('notice:upscaled', 'notice', 'Upscaled releases aren''t grabbed any more', 'StayArrwhile now recognises AI-upscaled releases.', '/profiles',
		'[{"action":"open","label":"Open Profiles"},{"action":"dismiss","label":"Got it","primary":true}]', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	w.ap.tidyStalled(ctx)
	w.ap.fallbackTick(ctx)
	cs, err := w.ap.Cards(ctx)
	if err != nil || len(cs) != 1 || cs[0].Area != AreaNotice || len(cs[0].Choices) != 2 {
		t.Fatalf("cards %+v, %v; want the notice", cs, err)
	}
	if err := w.ap.Resolve(ctx, cs[0].ID, "nonsense"); err != ErrUnknownChoice {
		t.Errorf("a choice the notice doesn't offer: %v", err)
	}
	if err := w.ap.Resolve(ctx, cs[0].ID, "dismiss"); err != nil {
		t.Fatal(err)
	}
	if cs, _ := w.ap.Cards(ctx); len(cs) != 0 {
		t.Errorf("the notice is still open after Got it: %+v", cs)
	}
}
