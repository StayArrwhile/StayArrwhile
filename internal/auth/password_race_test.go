package auth

import (
	"context"
	"errors"
	"testing"
)

// A sign-in checking the old password while the password changes must not
// end with a session: the change ended every session at one moment, and a
// session created just after it would outlive the change (item 159 A-3).
// The change runs between the sign-in's password check and its session,
// where argon2's queue for the hashing slots leaves it in real life.
func TestASignInRacingAPasswordChangeGetsNoSession(t *testing.T) {
	const next = "a brand new long password"
	for _, tc := range []struct {
		name   string
		change func(ctx context.Context, s *Service, userID int64, own string) error
	}{
		{"set by an admin", func(ctx context.Context, s *Service, userID int64, _ string) error {
			return s.SetPassword(ctx, userID, next)
		}},
		{"changed by its owner", func(ctx context.Context, s *Service, userID int64, own string) error {
			return s.ChangePassword(ctx, userID, own, owner.Password, next, "203.0.113.7")
		}},
		{"reset from the box", func(ctx context.Context, s *Service, _ int64, _ string) error {
			_, err := s.ResetOwnerPassword(ctx, next)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newService(t)
			ctx := context.Background()
			u, err := s.CreateOwner(ctx, owner)
			if err != nil {
				t.Fatal(err)
			}
			own, _, err := s.Login(ctx, "owner", owner.Password, "203.0.113.7", "t")
			if err != nil {
				t.Fatal(err)
			}
			changed := false
			s.afterVerify = func() {
				if changed {
					return
				}
				changed = true
				if err := tc.change(ctx, s, u.ID, own); err != nil {
					t.Errorf("change the password: %v", err)
				}
			}
			tok, _, err := s.Login(ctx, "owner", owner.Password, "203.0.113.9", "t")
			if !changed {
				t.Fatal("the password never changed during the sign-in")
			}
			if tok != "" {
				if p, perr := s.FromSession(ctx, tok); perr == nil {
					t.Fatalf("a sign-in with the old password holds a live session as %s after the change", p.Name)
				}
			}
			if !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("err = %v, want ErrInvalidCredentials", err)
			}
			s.afterVerify = nil
			if _, _, err := s.Login(ctx, "owner", next, "203.0.113.10", "t"); err != nil {
				t.Fatalf("the new password: %v", err)
			}
		})
	}
}
