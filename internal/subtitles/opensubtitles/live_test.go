package opensubtitles

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
)

type noRegistrar struct{}

func (noRegistrar) Register(string) {}
func (noRegistrar) Forget(string)   {}

// liveKey reads the API key from the owner's secrets file: the line that
// starts "OpenSubtitles: API:". The key is never printed.
func liveKey(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // developer-supplied path
	if err != nil {
		t.Fatalf("open the secrets file: %v", err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "OpenSubtitles: API:"); ok {
			if k := strings.TrimSpace(rest); k != "" {
				return k
			}
		}
	}
	t.Fatal(`no "OpenSubtitles: API:" line in the secrets file`)
	return ""
}

// TestLiveOpenSubtitles is the owner-approved, read-only check against the
// real OpenSubtitles.com: it stores the key encrypted the way StayArrwhile
// does, confirms the key with a read-only call, and makes one search. It
// never downloads (downloads count against the owner's quota) and never
// prints the key. It only runs when STAYARR_OPENSUBTITLES_LIVE_SECRETS
// names the secrets file.
func TestLiveOpenSubtitles(t *testing.T) {
	path := os.Getenv("STAYARR_OPENSUBTITLES_LIVE_SECRETS")
	if path == "" {
		t.Skip("set STAYARR_OPENSUBTITLES_LIVE_SECRETS to run one read-only check against the real OpenSubtitles.com")
	}
	key := liveKey(t, path)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	// Encrypted at rest: the row holds no plaintext, and it opens again.
	d := dbtest.Open(t)
	sk, err := secrets.LoadOrCreateKey(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := secrets.New(d, sk, noRegistrar{}, clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	ref := "subtitles.opensubtitles.apikey"
	if err := store.Put(ctx, ref, key); err != nil {
		t.Fatal(err)
	}
	var ct []byte
	if err := d.SQL.QueryRowContext(ctx, `SELECT ciphertext FROM secrets WHERE ref = ?`, ref).Scan(&ct); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte(key)) {
		t.Fatal("the stored row contains the key in plain text")
	}
	stored, err := store.Get(ctx, ref)
	if err != nil || stored != key {
		t.Fatalf("the key didn't come back from the store (err %v)", err)
	}
	t.Log("API key stored encrypted and read back; the row holds no plain text")

	c := New(DefaultBaseURL, stored, "", "", "live-check", httpx.NewClient(30*time.Second, true))

	// 1. The key, with a read-only info call (no account: only the key is set).
	_, err = c.Check(ctx)
	switch {
	case err != nil && strings.Contains(err.Error(), "The API key works"):
		t.Log("key check: accepted; downloading would need the account's username and password")
	case errors.Is(err, subtitles.ErrAuth):
		t.Fatalf("key check: %v", err)
	default:
		t.Fatalf("key check: unexpected answer: %v", err)
	}

	// 2. One search (searches don't count against the download quota).
	cs, err := c.Search(ctx, subtitles.Query{Kind: "film", Title: "Night of the Living Dead", Year: 1968, Languages: []string{"en"}, HI: "include"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	t.Logf("search: %d English candidates", len(cs))
	for i, x := range cs {
		if i == 3 {
			break
		}
		if x.ID == "" || x.Lang != "en" {
			t.Fatalf("candidate %d is incomplete: id %q lang %q", i, x.ID, x.Lang)
		}
		t.Logf("  %s · %d downloads · trusted %v · HI %v", x.Release, x.Downloads, x.FromTrust, x.HI)
	}
	if len(cs) == 0 {
		t.Fatal("the search found nothing; the request shape may be wrong")
	}
}
