package events

import (
	"testing"
	"time"
)

func TestBus(t *testing.T) {
	b := New(time.Now)
	all := b.Subscribe(4, nil)
	jobsOnly := b.Subscribe(4, func(e Event) bool { return e.Type == JobProgress })
	slow := b.Subscribe(1, nil)

	b.Publish(JobProgress, Admins, map[string]int{"id": 1})
	b.Publish(SettingsChanged, Admins, nil)

	if e := <-all.C; e.Type != JobProgress || e.ID != 1 {
		t.Fatalf("first = %+v", e)
	}
	if e := <-all.C; e.Type != SettingsChanged || e.ID != 2 {
		t.Fatalf("second = %+v", e)
	}
	if e := <-jobsOnly.C; e.Type != JobProgress {
		t.Fatalf("filtered = %+v", e)
	}
	select {
	case e := <-jobsOnly.C:
		t.Fatalf("filter let through %+v", e)
	default:
	}
	if b.Dropped() != 1 {
		t.Fatalf("dropped = %d, want 1 (slow subscriber)", b.Dropped())
	}
	<-slow.C

	all.Close()
	all.Close() // idempotent
	if _, ok := <-all.C; ok {
		t.Fatal("closed subscription still open")
	}
	if b.Subscribers() != 2 {
		t.Fatalf("subscribers = %d", b.Subscribers())
	}
	b.Publish(HealthChanged, Everyone, nil) // must not panic on closed sub
}

// TestQueuedSubscriberLosesNothing (v0.2.3, hardening E1–E4): a subscriber
// that acts on events (send a notification, refresh a media server) was
// given a buffer of 64 to 256; a burst past that while it was busy was
// dropped, and the work never happened. A queued subscriber gets every
// event, in order, however late it reads.
func TestQueuedSubscriberLosesNothing(t *testing.T) {
	b := New(time.Now)
	lossy := b.Subscribe(64, nil) // as mediaserver.Run and subtitles.Run subscribed
	queued := b.SubscribeQueued(func(e Event) bool { return e.Type == "import.done" })
	const n = 1000
	for i := 0; i < n; i++ {
		b.Publish("import.done", Everyone, i) // nobody is reading yet: the subscriber is busy
		b.Publish("something.else", Everyone, nil)
	}
	if got := len(lossy.C); got != 64 {
		t.Fatalf("the buffered subscriber holds %d events, want its 64", got)
	}
	if lost := lossy.TakeDropped(); lost != 2*n-64 || lossy.TakeDropped() != 0 {
		t.Errorf("the buffered subscriber was told it missed %d, want %d (then 0)", lost, 2*n-64)
	}
	for i := 0; i < n; i++ {
		select {
		case e := <-queued.C:
			if e.Data != i {
				t.Fatalf("event %d arrived as %v: out of order or lost", i, e.Data)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d of %d events reached the queued subscriber", i, n)
		}
	}
	if queued.TakeDropped() != 0 || queued.Waiting() != 0 {
		t.Errorf("queued subscriber: %d dropped, %d waiting", queued.TakeDropped(), queued.Waiting())
	}
	queued.Close()
	queued.Close()
	if _, ok := <-queued.C; ok {
		t.Fatal("a closed queued subscription still delivers")
	}
	b.Publish("import.done", Everyone, nil) // must not panic or block on the closed one
	if b.Subscribers() != 1 {
		t.Fatalf("subscribers = %d, want the buffered one", b.Subscribers())
	}
}

// TestQueuedSubscriberCloseWhileFull: Close mustn't wait for a reader.
func TestQueuedSubscriberCloseWhileFull(t *testing.T) {
	b := New(time.Now)
	s := b.SubscribeQueued(nil)
	for i := 0; i < 100; i++ {
		b.Publish("x", Everyone, i)
	}
	done := make(chan struct{})
	go func() { s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close blocked on events nobody read")
	}
	for range s.C { // whatever the pump had in hand; then it closes
	}
}
