package images

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveArtwork fetches one real poster through the cache. It runs only
// with STAYARR_TMDB_LIVE_KEY_FILE set (the same opt-in as the TMDB check);
// image.tmdb.org itself needs no key.
func TestLiveArtwork(t *testing.T) {
	if os.Getenv("STAYARR_TMDB_LIVE_KEY_FILE") == "" {
		t.Skip("set STAYARR_TMDB_LIVE_KEY_FILE to run against the real TMDB")
	}
	c := New(t.TempDir(), "https://image.tmdb.org/t/p")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p, err := c.Path(ctx, "w185", "pB8BM7pdSp6B6Ih7QZ4DrQ3PmJK.jpg")
	if err != nil {
		t.Fatalf("poster: %v", err)
	}
	st, err := os.Stat(p)
	if err != nil || st.Size() < 1000 {
		t.Fatalf("poster file: %v (%d bytes)", err, st.Size())
	}
	// A second call is served from disk.
	start := time.Now()
	if _, err := c.Path(ctx, "w185", "pB8BM7pdSp6B6Ih7QZ4DrQ3PmJK.jpg"); err != nil || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("cached poster: %v after %s", err, time.Since(start))
	}
	t.Logf("live artwork ok: %d bytes cached", st.Size())
}
