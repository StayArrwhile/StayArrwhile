package images

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestCacheFetchesOnceAndPrunes is the phase 9 image-cache check: an
// image is fetched from TMDB once, however many viewers ask at the same
// moment; later asks come from disk; and Prune keeps the cache under its
// size, oldest-used first. Only a local fake is contacted.
func TestCacheFetchesOnceAndPrunes(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		time.Sleep(50 * time.Millisecond) // long enough for the others to wait on it
		_, _ = w.Write(make([]byte, 1000))
	}))
	defer srv.Close()
	c := New(t.TempDir(), srv.URL)
	ctx := context.Background()

	var wg sync.WaitGroup
	paths := make([]string, 20)
	for i := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := c.Path(ctx, "w342", "abc.jpg")
			if err != nil {
				t.Error(err)
			}
			paths[i] = p
		}()
	}
	wg.Wait()
	if hits.Load() != 1 {
		t.Fatalf("20 concurrent asks fetched %d times, want 1", hits.Load())
	}
	for _, p := range paths {
		if p != paths[0] {
			t.Fatalf("paths differ: %v", paths)
		}
	}
	if _, err := c.Path(ctx, "w342", "abc.jpg"); err != nil || hits.Load() != 1 {
		t.Fatalf("a cached image was fetched again (%d hits, %v)", hits.Load(), err)
	}
	if _, err := c.Path(ctx, "huge", "abc.jpg"); err == nil {
		t.Fatal("an unknown size was served")
	}
	if _, err := c.Path(ctx, "w342", "../secret.jpg"); err == nil {
		t.Fatal("a path outside the cache was accepted")
	}

	// Four more images, used in order; prune to two files' worth.
	for i, name := range []string{"b.jpg", "c.jpg", "d.jpg", "e.jpg"} {
		p, err := c.Path(ctx, "w342", name)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(time.Duration(i-10) * time.Minute)
		_ = os.Chtimes(p, at, at)
	}
	removed, err := c.Prune(2000)
	if err != nil || removed != 3 {
		t.Fatalf("pruned %d, %v; want 3", removed, err)
	}
	left, _ := filepath.Glob(filepath.Join(c.Dir, "w342", "*.jpg"))
	if len(left) != 2 {
		t.Fatalf("left %v", left)
	}
}
