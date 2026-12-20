// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// cheap parameters keep tests fast.
var testParams = Argon2Params{MemoryKiB: 1024, Iterations: 1, Parallelism: 1, SaltLen: 16, KeyLen: 32}

func TestHashVerify(t *testing.T) {
	ctx := context.Background()
	h := NewHasher(testParams, 2)
	enc, err := h.Hash(ctx, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "$argon2id$v=19$m=1024,t=1,p=1$") {
		t.Fatalf("unexpected encoding %q", enc)
	}
	if re, err := h.Verify(ctx, "correct horse battery", enc); err != nil || re {
		t.Fatalf("verify: rehash=%v err=%v", re, err)
	}
	if _, err := h.Verify(ctx, "wrong", enc); !errors.Is(err, ErrMismatch) {
		t.Fatalf("want ErrMismatch, got %v", err)
	}
	h2 := NewHasher(DefaultParams, 1)
	if re, err := h2.Verify(ctx, "correct horse battery", enc); err != nil || !re {
		t.Fatalf("expected needsRehash with new params: rehash=%v err=%v", re, err)
	}
}

func TestHashesAreSalted(t *testing.T) {
	h := NewHasher(testParams, 1)
	a, _ := h.Hash(context.Background(), "same password!")
	b, _ := h.Hash(context.Background(), "same password!")
	if a == b {
		t.Fatal("hashes of the same password must differ")
	}
}

func TestRejectMalformedHashes(t *testing.T) {
	h := NewHasher(testParams, 1)
	for _, s := range []string{
		"", "plain", "$2a$10$bcrypt", "$argon2i$v=19$m=1024,t=1,p=1$c2FsdA$a2V5",
		"$argon2id$v=19$m=99999999,t=1,p=1$c2FsdHNhbHRzYWx0$a2V5a2V5a2V5a2V5a2V5",
	} {
		if _, err := h.Verify(context.Background(), "x", s); err == nil || errors.Is(err, ErrMismatch) {
			t.Errorf("%q: want format error, got %v", s, err)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	if ValidatePassword("short") == nil {
		t.Error("short password accepted")
	}
	if ValidatePassword(strings.Repeat("a", MaxPasswordLen+1)) == nil {
		t.Error("huge password accepted")
	}
	if err := ValidatePassword("long enough pw"); err != nil {
		t.Error(err)
	}
}
