package auth

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
)

// FastArgon keeps tests quick; production uses DefaultArgon2.
var FastArgon = Argon2Params{Memory: 1024, Time: 1, Threads: 1}

func newService(t *testing.T) (*Service, *clock.Fake) {
	t.Helper()
	d := dbtest.Open(t)
	fake := clock.NewFake(time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	key, err := secrets.LoadOrCreateKey(filepath.Join(t.TempDir(), "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := secrets.New(d, key, logging.NewRedactor(), fake)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(d, st, fake, slog.New(slog.NewTextHandler(io.Discard, nil)), FastArgon)
	if err != nil {
		t.Fatal(err)
	}
	return s, fake
}

var owner = NewOwner{DisplayName: "H", Username: "owner", Email: "owner@home.lan", Password: "correct horse battery"}

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("hunter2hunter2", FastArgon)
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := VerifyPassword("hunter2hunter2", h); !ok {
		t.Fatal("correct password rejected")
	}
	if ok, _ := VerifyPassword("hunter3hunter3", h); ok {
		t.Fatal("wrong password accepted")
	}
	if _, err := VerifyPassword("x", "$2a$10$bcrypt"); err == nil {
		t.Fatal("foreign hash accepted")
	}
}

func TestCreateOwnerOnce(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	if need, _ := s.NeedsOwner(ctx); !need {
		t.Fatal("fresh DB should need an owner")
	}

	bad := owner
	bad.Password = "short"
	bad.Username = "-bad"
	var ve *ValidationError
	if _, err := s.CreateOwner(ctx, bad); !errors.As(err, &ve) || len(ve.Fields) != 2 {
		t.Fatalf("validation err = %v", err)
	}

	// Two concurrent setups: exactly one wins.
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.CreateOwner(ctx, owner)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	wins := 0
	for err := range results {
		if err == nil {
			wins++
		} else if !errors.Is(err, ErrOwnerExists) {
			t.Fatalf("unexpected err %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("owners created = %d", wins)
	}
	if need, _ := s.NeedsOwner(ctx); need {
		t.Fatal("still needs owner")
	}
}

func TestLoginSessionLogout(t *testing.T) {
	s, fake := newService(t)
	ctx := context.Background()
	if _, err := s.CreateOwner(ctx, owner); err != nil {
		t.Fatal(err)
	}
	tok, u, err := s.Login(ctx, "OWNER", owner.Password, "192.0.2.30", "test")
	if err != nil || u.Role != RoleOwner {
		t.Fatalf("login: %v %+v", err, u)
	}
	p, err := s.FromSession(ctx, tok)
	if err != nil || p.Role != RoleOwner || p.Name != "H" || !p.IsAdmin() {
		t.Fatalf("session principal %+v %v", p, err)
	}
	// Sliding expiry: still valid after 29 days of use every day.
	for i := 0; i < 29; i++ {
		fake.Advance(24 * time.Hour)
		if _, err := s.FromSession(ctx, tok); err != nil {
			t.Fatalf("day %d: %v", i, err)
		}
	}
	// Expired after 31 idle days.
	fake.Advance(31 * 24 * time.Hour)
	if _, err := s.FromSession(ctx, tok); !errors.Is(err, ErrNoSession) {
		t.Fatalf("idle session err = %v", err)
	}

	tok2, _, _ := s.Login(ctx, "owner", owner.Password, "192.0.2.30", "test")
	if err := s.Logout(ctx, tok2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FromSession(ctx, tok2); !errors.Is(err, ErrNoSession) {
		t.Fatalf("after logout err = %v", err)
	}
	if _, err := s.FromSession(ctx, "garbage"); !errors.Is(err, ErrNoSession) {
		t.Fatalf("garbage token err = %v", err)
	}
}

func TestAccountLockout(t *testing.T) {
	s, fake := newService(t)
	ctx := context.Background()
	if _, err := s.CreateOwner(ctx, owner); err != nil {
		t.Fatal(err)
	}
	// Failures from many addresses so only the account lock applies.
	for i := 0; i < MaxFailures-1; i++ {
		_, _, err := s.Login(ctx, "owner", "wrong password!", ipN(i), "")
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d err = %v", i, err)
		}
	}
	_, _, err := s.Login(ctx, "owner", "wrong password!", ipN(99), "")
	var le *LockedError
	if !errors.As(err, &le) || le.ByIP || !le.Until.Equal(fake.Now().Add(LockFor).Truncate(time.Millisecond)) {
		t.Fatalf("10th failure err = %v", err)
	}
	// Even the right password is refused while locked.
	if _, _, err := s.Login(ctx, "owner", owner.Password, ipN(100), ""); !errors.As(err, &le) {
		t.Fatalf("locked login err = %v", err)
	}
	// After 15 minutes it works again, and one more failure doesn't re-lock.
	fake.Advance(LockFor + time.Second)
	if _, _, err := s.Login(ctx, "owner", "wrong password!", ipN(101), ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("after lock expiry, failure err = %v", err)
	}
	if _, _, err := s.Login(ctx, "owner", owner.Password, ipN(102), ""); err != nil {
		t.Fatalf("after lock expiry: %v", err)
	}
}

func TestIPLockout(t *testing.T) {
	s, fake := newService(t)
	ctx := context.Background()
	if _, err := s.CreateOwner(ctx, owner); err != nil {
		t.Fatal(err)
	}
	// Ten guesses at unknown usernames from one address lock that address,
	// but not the owner signing in from elsewhere.
	var le *LockedError
	for i := 0; i < MaxFailures; i++ {
		_, _, err := s.Login(ctx, "nobody", "whatever-whatever", "10.0.0.66", "")
		if i < MaxFailures-1 && !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d err = %v", i, err)
		}
		if i == MaxFailures-1 && (!errors.As(err, &le) || !le.ByIP) {
			t.Fatalf("10th err = %v", err)
		}
	}
	if _, _, err := s.Login(ctx, "owner", owner.Password, "10.0.0.66", ""); !errors.As(err, &le) {
		t.Fatalf("locked address err = %v", err)
	}
	if _, _, err := s.Login(ctx, "owner", owner.Password, "192.0.2.30", ""); err != nil {
		t.Fatalf("other address: %v", err)
	}
	fake.Advance(LockFor + time.Second)
	if _, _, err := s.Login(ctx, "owner", owner.Password, "10.0.0.66", ""); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
}

func TestAPIKeyRegenerate(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	if err := s.EnsureAPIKey(ctx); err != nil {
		t.Fatal(err)
	}
	first, err := s.RevealAPIKey(ctx)
	if err != nil || len(first) != 32 {
		t.Fatalf("key %q %v", first, err)
	}
	if err := s.EnsureAPIKey(ctx); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.RevealAPIKey(ctx); again != first {
		t.Fatal("EnsureAPIKey replaced an existing key")
	}
	p, err := s.FromAPIKey(ctx, first)
	if err != nil || p.Via != "apikey" || !p.IsAdmin() {
		t.Fatalf("principal %+v %v", p, err)
	}
	info, _ := s.DefaultAPIKeyInfo(ctx)
	if info.Last4 != first[28:] {
		t.Fatalf("last4 = %q", info.Last4)
	}

	second, err := s.RegenerateAPIKey(ctx)
	if err != nil || second == first {
		t.Fatalf("regenerate %q %v", second, err)
	}
	if _, err := s.FromAPIKey(ctx, first); !errors.Is(err, ErrBadAPIKey) {
		t.Fatalf("old key still works: %v", err)
	}
	if _, err := s.FromAPIKey(ctx, second); err != nil {
		t.Fatalf("new key rejected: %v", err)
	}
}

func ipN(i int) string { return "192.168.2." + string(rune('0'+i%10)) + string(rune('0'+i/10)) }

// TestResetOwnerPassword is item 98: the owner's new password works at
// once, the old one doesn't, every old session ends and a lock is lifted.
func TestResetOwnerPassword(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	if _, err := s.ResetOwnerPassword(ctx, "a long new password"); !errors.Is(err, ErrNoOwner) {
		t.Fatalf("with no owner: %v", err)
	}
	if _, err := s.CreateOwner(ctx, owner); err != nil {
		t.Fatal(err)
	}
	tok, _, err := s.Login(ctx, "owner", owner.Password, "10.0.0.2", "test")
	if err != nil {
		t.Fatal(err)
	}
	// Lock the account with wrong passwords.
	for i := 0; i < MaxFailures; i++ {
		_, _, _ = s.Login(ctx, "owner", "wrong password here", "10.0.0.3", "test")
	}
	var locked *LockedError
	if _, _, err := s.Login(ctx, "owner", owner.Password, "10.0.0.4", "test"); !errors.As(err, &locked) {
		t.Fatalf("expected the account locked, got %v", err)
	}
	if _, err := s.ResetOwnerPassword(ctx, "short"); err == nil {
		t.Fatal("a short password was accepted")
	}
	u, err := s.ResetOwnerPassword(ctx, "a long new password")
	if err != nil || u.Username != "owner" {
		t.Fatalf("reset: %v %v", u.Username, err)
	}
	if _, err := s.FromSession(ctx, tok); err == nil {
		t.Fatal("the old session still works")
	}
	if _, _, err := s.Login(ctx, "owner", owner.Password, "10.0.0.5", "test"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("the old password: %v", err)
	}
	if _, _, err := s.Login(ctx, "owner", "a long new password", "10.0.0.6", "test"); err != nil {
		t.Fatalf("the new password: %v", err)
	}
}
