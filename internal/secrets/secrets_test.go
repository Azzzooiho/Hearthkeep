// SPDX-License-Identifier: AGPL-3.0-or-later

package secrets

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestKeyCreateAndReload(t *testing.T) {
	p := filepath.Join(t.TempDir(), "etc", "secret.key")
	k1, err := LoadOrCreateKey(p)
	if err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", fi.Mode().Perm())
	}
	k2, err := LoadOrCreateKey(p)
	if err != nil || !bytes.Equal(k1, k2) {
		t.Fatalf("reload mismatch: %v", err)
	}
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateKey(p); err == nil {
		t.Fatal("expected error for world-readable key")
	}
}

func TestSealOpen(t *testing.T) {
	b, err := New(bytes.Repeat([]byte{7}, KeySize))
	if err != nil {
		t.Fatal(err)
	}
	ct, err := b.Seal([]byte("hunter2"), []byte("user:1:steam"))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := b.Open(ct, []byte("user:1:steam"))
	if err != nil || string(pt) != "hunter2" {
		t.Fatalf("open = %q, %v", pt, err)
	}
	if _, err := b.Open(ct, []byte("user:2:steam")); err == nil {
		t.Fatal("open with wrong aad must fail")
	}
	ct[len(ct)-1] ^= 1
	if _, err := b.Open(ct, []byte("user:1:steam")); err == nil {
		t.Fatal("open of tampered ciphertext must fail")
	}
}
