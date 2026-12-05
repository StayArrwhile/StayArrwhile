package secrets

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
)

func TestStoreEncryptsAtRest(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	keyPath := filepath.Join(t.TempDir(), "secret.key")
	key, err := LoadOrCreateKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(keyPath); st.Size() != 32 {
		t.Fatalf("key file size %d", st.Size())
	}
	again, err := LoadOrCreateKey(keyPath)
	if err != nil || !bytes.Equal(key, again) {
		t.Fatalf("reloaded key differs: %v", err)
	}

	red := logging.NewRedactor()
	s, err := New(d, key, red, clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	const plain = "sab-api-key-0123456789abcdef"
	if err := s.Put(ctx, "client:1", plain); err != nil {
		t.Fatal(err)
	}

	raw, err := d.Q.GetSecret(ctx, "client:1")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(plain)) || bytes.Contains(raw, []byte("0123456789")) {
		t.Fatal("ciphertext contains the plaintext")
	}
	got, err := s.Get(ctx, "client:1")
	if err != nil || got != plain {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if red.Scrub("key is "+plain) == "key is "+plain {
		t.Fatal("secret was not registered with the redactor")
	}

	// A ciphertext moved to another ref must not decrypt.
	if err := d.Q.PutSecret(ctx, putParams("client:2", raw)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "client:2"); err == nil {
		t.Fatal("ciphertext opened under a different ref")
	}

	// A different key cannot read it.
	other, _ := LoadOrCreateKey(filepath.Join(t.TempDir(), "other.key"))
	s2, _ := New(d, other, red, clock.Real{})
	if _, err := s2.Get(ctx, "client:1"); err == nil {
		t.Fatal("decrypted with the wrong key")
	}

	if err := s.Delete(ctx, "client:1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "client:1"); err != ErrNotFound {
		t.Fatalf("after delete err = %v", err)
	}
}

// TestJSONSecretsAreRedactedFieldByField (field notes item 130, R6-3): a
// notification channel keeps its fields as one JSON document; a log line
// holds one field (the bare webhook address), which must be masked too,
// also after a restart.
func TestJSONSecretsAreRedactedFieldByField(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	key := bytes.Repeat([]byte{7}, 32)
	const hook = "https://discord.com/api/webhooks/42/discordTOKENabcdef0123456789"
	red := logging.NewRedactor()
	s, err := New(d, key, red, clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "notify:discord", `{"webhookUrl":"`+hook+`"}`); err != nil {
		t.Fatal(err)
	}
	line := `couldn't reach Discord: Post "` + hook + `": dial tcp: refused`
	if got := red.Scrub(line); strings.Contains(got, "discordTOKEN") {
		t.Fatalf("after Put: %s", got)
	}
	fresh := logging.NewRedactor()
	again, err := New(d, key, fresh, clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	if err := again.RegisterAll(ctx); err != nil {
		t.Fatal(err)
	}
	if got := fresh.Scrub(line); strings.Contains(got, "discordTOKEN") {
		t.Fatalf("after a restart: %s", got)
	}
}
