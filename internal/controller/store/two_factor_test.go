// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/secrets"
)

func TestTwoFactorStore(t *testing.T) {
	s := newStore(t)
	box, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "alex", "hash", false)
	if err != nil {
		t.Fatal(err)
	}
	if u.TwoFactor {
		t.Fatal("new users have two-step login off")
	}
	if _, _, err := s.TOTPSecret(ctx, box, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no secret yet: %v", err)
	}
	secret := []byte("0123456789abcdefghij")
	if err := s.SetPendingTOTP(ctx, box, u.ID, secret); err != nil {
		t.Fatal(err)
	}
	if got, err := s.PendingTOTP(ctx, box, u.ID); err != nil || !bytes.Equal(got, secret) {
		t.Fatalf("pending: %q %v", got, err)
	}
	if err := s.EnableTOTP(ctx, box, u.ID, secret, 100, [][]byte{[]byte("a"), []byte("b")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PendingTOTP(ctx, box, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("the pending secret should be cleared")
	}
	u, _ = s.UserByID(ctx, u.ID)
	if !u.TwoFactor {
		t.Fatal("two-step login should be on")
	}
	got, last, err := s.TOTPSecret(ctx, box, u.ID)
	if err != nil || !bytes.Equal(got, secret) || last != 100 {
		t.Fatalf("secret %q last %d: %v", got, last, err)
	}
	if ok, _ := s.UseTOTPStep(ctx, u.ID, 100); ok {
		t.Fatal("the step used to confirm was accepted again")
	}
	if ok, _ := s.UseTOTPStep(ctx, u.ID, 101); !ok {
		t.Fatal("a new step was refused")
	}
	if ok, _ := s.UseRecoveryCode(ctx, u.ID, []byte("a")); !ok {
		t.Fatal("recovery code refused")
	}
	if ok, _ := s.UseRecoveryCode(ctx, u.ID, []byte("a")); ok {
		t.Fatal("recovery code used twice")
	}
	if n, _ := s.RecoveryCodesLeft(ctx, u.ID); n != 1 {
		t.Fatalf("codes left %d", n)
	}
	if err := s.DisableTOTP(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.RecoveryCodesLeft(ctx, u.ID); n != 0 {
		t.Fatal("codes should be gone")
	}
	if u, _ = s.UserByID(ctx, u.ID); u.TwoFactor {
		t.Fatal("two-step login should be off")
	}
}
