// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/secrets"
)

func TestSecretSetting(t *testing.T) {
	s := newStore(t)
	box, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if v, err := s.SecretSetting(ctx, box, "k"); err != nil || v != "" {
		t.Fatalf("%q %v", v, err)
	}
	if err := s.SetSecretSetting(ctx, box, "k", "secret-value"); err != nil {
		t.Fatal(err)
	}
	raw, _ := s.GetSetting(ctx, "k")
	if strings.Contains(raw, "secret-value") {
		t.Fatal("stored in plain text")
	}
	if v, err := s.SecretSetting(ctx, box, "k"); err != nil || v != "secret-value" {
		t.Fatalf("%q %v", v, err)
	}
	if err := s.SetSecretSetting(ctx, box, "k", ""); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.SecretSetting(ctx, box, "k"); v != "" {
		t.Fatal("not removed")
	}
}
