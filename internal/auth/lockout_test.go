package auth

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// TestABurstOfSignInsCantGetAroundTheLock (field notes item 130, R6-4):
// failures were counted only after each password check, and the checks
// queue for 4 hashing slots, so every guess already queued when the lock
// fell was still checked: a burst tried 30+ passwords against a lock at 10,
// and a right one queued behind them still got a session. Each attempt is
// now counted before its check, and one past the limit is refused unchecked.
func TestABurstOfSignInsCantGetAroundTheLock(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	if _, err := s.CreateOwner(ctx, owner); err != nil {
		t.Fatal(err)
	}
	// Every hashing slot is busy: a burst already being checked.
	for i := 0; i < cap(s.hashSlots); i++ {
		s.hashSlots <- struct{}{}
	}
	const wrong = 30
	results := make(chan error, wrong)
	for i := 0; i < wrong; i++ {
		go func(i int) {
			_, _, err := s.Login(ctx, "owner", fmt.Sprintf("guess number %d", i), "203.0.113.7", "t")
			results <- err
		}(i)
	}
	// All but the first MaxFailures are refused at once, without a check
	// (the slots are still full, so a checked one couldn't have returned).
	var le *LockedError
	for i := 0; i < wrong-MaxFailures; i++ {
		select {
		case err := <-results:
			if !errors.As(err, &le) {
				t.Fatalf("a guess past the limit: %v, want locked", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("only %d of the %d guesses past the limit were refused without a check", i, wrong-MaxFailures)
		}
	}
	// The right password, from another address, is refused unchecked too:
	// the account is locked by the guesses still waiting.
	if tok, _, err := s.Login(ctx, "owner", owner.Password, "203.0.113.8", "t"); tok != "" || !errors.As(err, &le) || le.ByIP {
		t.Fatalf("the right password behind the burst: token %v, err %v", tok != "", err)
	}
	for i := 0; i < cap(s.hashSlots); i++ {
		<-s.hashSlots
	}
	for i := 0; i < MaxFailures; i++ {
		if err := <-results; err == nil {
			t.Fatal("a wrong guess signed in")
		}
	}
	if ipf, _ := s.db.Q.GetIPFailures(ctx, "203.0.113.7"); ipf.Failures != MaxFailures {
		t.Fatalf("%d failures counted for the address, want %d", ipf.Failures, MaxFailures)
	}
	if u, _ := s.db.Q.GetUserByUsername(ctx, "owner"); u.FailedLogins != MaxFailures || u.LockedUntil == 0 {
		t.Fatalf("the account: %d failures, locked until %d", u.FailedLogins, u.LockedUntil)
	}
}

// TestTheTenthTryCanStillBeTheRightOne: counting before the check doesn't
// take a try away; the right password on the last allowed try signs in and
// clears the count.
func TestTheTenthTryCanStillBeTheRightOne(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	if _, err := s.CreateOwner(ctx, owner); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxFailures-1; i++ {
		if _, _, err := s.Login(ctx, "owner", "wrong password here", "10.0.0.3", "t"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("try %d: %v", i+1, err)
		}
	}
	if _, _, err := s.Login(ctx, "owner", owner.Password, "10.0.0.3", "t"); err != nil {
		t.Fatalf("the right password on the last try: %v", err)
	}
	if u, _ := s.db.Q.GetUserByUsername(ctx, "owner"); u.FailedLogins != 0 || u.LockedUntil != 0 {
		t.Fatalf("not cleared: %d failures, locked until %d", u.FailedLogins, u.LockedUntil)
	}
	if _, err := s.db.Q.GetIPFailures(ctx, "10.0.0.3"); err == nil {
		t.Fatal("the address's count wasn't cleared")
	}
}

// TestResetOwnerLiftsTheAddressLock (field notes item 130, R6-6): ten
// wrong tries from the owner's PC lock the account and the address;
// reset-owner cleared only the account's, so the new password was refused
// from that PC for up to 15 minutes, though the command promises it works
// at once.
func TestResetOwnerLiftsTheAddressLock(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	if _, err := s.CreateOwner(ctx, owner); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxFailures; i++ {
		_, _, _ = s.Login(ctx, "owner", "wrong password here", "10.0.0.3", "test")
	}
	if err := s.IPLocked(ctx, "10.0.0.3"); err == nil {
		t.Fatal("the address wasn't locked")
	}
	if _, err := s.ResetOwnerPassword(ctx, "a long new password"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, "owner", "a long new password", "10.0.0.3", "test"); err != nil {
		t.Fatalf("the new password from the same PC after reset-owner: %v", err)
	}
}
