package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// SetMinGap (field notes item 132, R8-2): a key with a site's own gap waits
// that long between requests; a gap no slower than the default, or 0,
// leaves the default.
func TestSetMinGap(t *testing.T) {
	l := NewLimiter(50, 2)
	l.SetMinGap("slow", 200*time.Millisecond)
	ctx := context.Background()
	start := time.Now()
	for i := 0; i < 3; i++ {
		if err := l.Wait(ctx, "slow"); err != nil {
			t.Fatal(err)
		}
		l.Done("slow")
	}
	if took := time.Since(start); took < 390*time.Millisecond {
		t.Fatalf("three requests with a 200 ms gap took %s", took)
	}
	// A gap no slower than the default changes nothing.
	l.SetMinGap("fast", 10*time.Millisecond)
	if _, ok := l.gaps["fast"]; ok {
		t.Fatal("a gap faster than the default was kept")
	}
	l.SetMinGap("slow", 0)
	if _, ok := l.gaps["slow"]; ok {
		t.Fatal("0 should clear the gap")
	}
}

// Item 145: a site's own gap counts from when the previous answer ended,
// not from when its request left: a slow answer let the next request reach
// the site early (282 ms of a 300 ms delay). Every request to the key goes
// one at a time, two at once included, and a key without its own gap isn't
// held up.
func TestAGapCountsFromTheAnswer(t *testing.T) {
	const gap, slow = 300 * time.Millisecond, 250 * time.Millisecond
	var mu sync.Mutex
	var arrived, answered []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		arrived = append(arrived, time.Now())
		mu.Unlock()
		time.Sleep(slow) // a slow site
		mu.Lock()
		answered = append(answered, time.Now())
		mu.Unlock()
	}))
	defer srv.Close()
	l := NewLimiter(50, 2)
	l.SetMinGap("site", gap)
	get := func() {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
		resp, err := Do(srv.Client(), l, "site", req)
		if err != nil {
			t.Error(err)
			return
		}
		_ = resp.Body.Close()
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() { defer wg.Done(); get() }()
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if len(arrived) != 3 {
		t.Fatalf("%d requests arrived", len(arrived))
	}
	for i := 1; i < 3; i++ {
		// The site's clock: from its previous answer to this request.
		if d := arrived[i].Sub(answered[i-1]); d < gap-20*time.Millisecond {
			t.Errorf("request %d reached the site %s after the previous answer, want at least %s", i+1, d, gap)
		}
	}
	// Another key isn't held up by this one's turns.
	start := time.Now()
	if err := l.Wait(context.Background(), "other"); err != nil {
		t.Fatal(err)
	}
	l.Done("other")
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Errorf("another key waited %s", d)
	}
}
