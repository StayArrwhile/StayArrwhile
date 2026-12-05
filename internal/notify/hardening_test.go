package notify_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/notify"
)

// TestTwoDeliveriesSendOnce (v0.2.3, hardening N1): Deliver lists the due
// messages, sends each, then marks it sent. It runs from the delivery loop
// and from "send the digest now" (a web request). Two at once each listed
// the same messages and sent them: the same Discord post twice.
func TestTwoDeliveriesSendOnce(t *testing.T) {
	e := setup(t, time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	ctx := context.Background()
	if _, err := e.n.PutChannel(ctx, "discord", notify.ChannelInput{Enabled: true, Settings: map[string]any{"label": "#media"},
		Secrets: map[string]string{"webhookUrl": e.hooks.URL + "/api/webhooks/1/discord-token-secret"}}); err != nil {
		t.Fatal(err)
	}
	e.n.Handle(ctx, events.Event{Type: "download.failed", Data: map[string]any{"title": "Low Orbit S1E6", "reason": "Stalled"}})

	second := make(chan int, 1)
	var once sync.Once
	e.hooks.OnPost = func() {
		once.Do(func() {
			// While the first delivery's post is on its way, another delivery
			// starts. Before the fix it sent the same message at once (a
			// second arrival); now it waits its turn, and this wait runs out.
			go func() { second <- e.n.Deliver(ctx) }()
			e.hooks.WaitArrivals(2, 500*time.Millisecond)
		})
	}
	first := e.n.Deliver(ctx)
	if n := first + <-second; n != 1 {
		t.Errorf("two deliveries sent %d messages, want 1", n)
	}
	if posts := e.hooks.Posts("/api/webhooks/1/discord-token-secret"); len(posts) != 1 {
		t.Errorf("Discord got %d posts for one message, want 1", len(posts))
	}
}

// TestDigestKeepsSettingsSavedMeanwhile (v0.2.3, hardening N2): the weekly
// digest loaded the notification settings, built and routed the digest,
// then saved the whole settings again to record when it went out. Anything
// the owner saved in between was written over.
func TestDigestKeepsSettingsSavedMeanwhile(t *testing.T) {
	e := setup(t, time.Date(2026, 11, 22, 9, 30, 0, 0, time.UTC)) // Sunday 09:30: the digest is due
	e.channels(t)                                                 // routed somewhere: a digest routed nowhere isn't sent (item 102)
	ctx := context.Background()
	source := e.n.DigestSource
	e.n.DigestSource = func(ctx context.Context) (notify.DigestData, error) {
		// While the digest is being put together, the owner turns quiet
		// hours off.
		st, err := e.n.Load(ctx)
		if err != nil {
			t.Error(err)
		}
		st.Quiet.Enabled = false
		if _, err := e.n.Save(ctx, st); err != nil {
			t.Error(err)
		}
		return source(ctx)
	}
	if _, err := e.n.SendDigest(ctx, false); err != nil {
		t.Fatal(err)
	}
	st, err := e.n.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Quiet.Enabled {
		t.Error("the digest wrote the old settings back: quiet hours are on again")
	}
	if st.Digest.LastSent == 0 {
		t.Error("the digest didn't record that it went out")
	}
}
