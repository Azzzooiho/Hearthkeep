// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/auth"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/db"
	"github.com/azzzooiho/hearthkeep/internal/secrets"
)

func writeConfig(t *testing.T) (cfgPath, dataDir string) {
	t.Helper()
	dir := t.TempDir()
	dataDir = filepath.Join(dir, "var", "lib", "hearthkeep")
	if err := os.MkdirAll(filepath.Join(dataDir, "instances", "abc"), 0o750); err != nil {
		t.Fatal(err)
	}
	cfgPath = filepath.Join(dir, "config.yaml")
	body := "data_dir: " + dataDir + "\nsecret_key_file: " + filepath.Join(dir, "secret.key") + "\ndocker:\n  host: unix://" + filepath.Join(dir, "no-docker.sock") + "\n"
	if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfgPath, dataDir
}

func TestUninstallDeleteDataNeedsExactPhrase(t *testing.T) {
	cfg, data := writeConfig(t)
	var out, errb bytes.Buffer
	err := run([]string{"uninstall", "--config", cfg, "--delete-game-data"}, strings.NewReader("yes\n"), &out, &errb)
	if err == nil || err.Error() != "aborted" {
		t.Fatalf("want aborted, got %v", err)
	}
	if _, err := os.Stat(data); err != nil {
		t.Fatal("data must survive an aborted uninstall")
	}
	err = run([]string{"uninstall", "--config", cfg, "--delete-game-data"}, strings.NewReader(deleteConfirmation+"\n"), &out, &errb)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Fatal("data should be deleted after confirmation")
	}
}

func TestUninstallKeepsDataByDefault(t *testing.T) {
	cfg, data := writeConfig(t)
	var out, errb bytes.Buffer
	if err := run([]string{"uninstall", "--config", cfg, "--yes"}, strings.NewReader(""), &out, &errb); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(data); err != nil {
		t.Fatal("data must be kept without --delete-game-data")
	}
}

func TestRemoveDataDirGuards(t *testing.T) {
	for _, p := range []string{"/", "/var/lib", "/home", "/etc", "relative/path", "/x"} {
		if err := removeDataDir(p); err == nil {
			t.Errorf("removeDataDir(%q) should refuse", p)
		}
	}
}

func TestSetupTokenCommand(t *testing.T) {
	cfg, data := writeConfig(t)
	var out, errb bytes.Buffer
	if err := run([]string{"setup-token", "--config", cfg}, nil, &out, &errb); err == nil {
		t.Fatal("expected error when no token exists")
	}
	if err := os.WriteFile(filepath.Join(data, "setup-token"), []byte("AAAAA-BBBBB\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"setup-token", "--config", cfg}, nil, &out, &errb); err != nil || out.String() != "AAAAA-BBBBB\n" {
		t.Fatalf("got %q %v", out.String(), err)
	}
}

func TestUnknownCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if err := run([]string{"bogus"}, nil, &out, &errb); err == nil {
		t.Fatal("expected error")
	}
	if err := run([]string{"version"}, nil, &out, &errb); err != nil || !strings.HasPrefix(out.String(), "hearthkeep ") {
		t.Fatalf("version: %q %v", out.String(), err)
	}
}

func TestResetPassword(t *testing.T) {
	cfg, data := writeConfig(t)
	var out, errb bytes.Buffer
	if err := run([]string{"reset-password", "--config", cfg, "admin"}, strings.NewReader("a-new-password\n"), &out, &errb); err == nil {
		t.Fatal("expected error without a database")
	}
	// Create a database with one user.
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(data, "db", "hearthkeep.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(database)
	u, err := st.CreateUser(ctx, "Admin", "old-hash", true)
	if err != nil {
		t.Fatal(err)
	}
	_ = database.Close()

	if err := run([]string{"reset-password", "--config", cfg, "admin"}, strings.NewReader("short\n"), &out, &errb); err == nil {
		t.Fatal("weak password accepted")
	}
	if err := run([]string{"reset-password", "--config", cfg, "nobody"}, strings.NewReader("a-new-password\n"), &out, &errb); err == nil {
		t.Fatal("unknown user accepted")
	}
	if err := run([]string{"reset-password", "--config", cfg, "admin"}, strings.NewReader("a-new-password\n"), &out, &errb); err != nil {
		t.Fatal(err)
	}
	database, _ = db.Open(ctx, filepath.Join(data, "db", "hearthkeep.db"), nil)
	defer func() { _ = database.Close() }()
	got, _ := store.New(database).UserByID(ctx, u.ID)
	if _, err := auth.NewHasher(auth.DefaultParams, 1).Verify(ctx, "a-new-password", got.PasswordHash); err != nil {
		t.Fatalf("new password does not verify: %v", err)
	}
}

func TestResetTwoFactor(t *testing.T) {
	cfg, data := writeConfig(t)
	ctx := context.Background()
	database, err := db.Open(ctx, filepath.Join(data, "db", "hearthkeep.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(database)
	u, err := st.CreateUser(ctx, "admin", "hash", true)
	if err != nil {
		t.Fatal(err)
	}
	box, _ := secrets.New(make([]byte, 32))
	if err := st.EnableTOTP(ctx, box, u.ID, []byte("0123456789abcdefghij"), 1, nil); err != nil {
		t.Fatal(err)
	}
	_ = database.Close()
	var out, errb bytes.Buffer
	if err := run([]string{"reset-2fa", "--config", cfg, "nobody"}, nil, &out, &errb); err == nil {
		t.Fatal("unknown user accepted")
	}
	if err := run([]string{"reset-2fa", "--config", cfg, "admin"}, nil, &out, &errb); err != nil {
		t.Fatal(err)
	}
	database, _ = db.Open(ctx, filepath.Join(data, "db", "hearthkeep.db"), nil)
	defer func() { _ = database.Close() }()
	if got, _ := store.New(database).UserByID(ctx, u.ID); got.TwoFactor {
		t.Fatal("two-step login is still on")
	}
}
