// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// A folder on the system disk is no backup disk, even when it looks like
// one: otherwise copies would fill the disk they should protect from.
func TestCopiesNeedTheirOwnDisk(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	copies := filepath.Join(dir, "mnt", "copies")
	a := New(Options{InstancesDir: filepath.Join(dir, "i"), BackupsDir: filepath.Join(dir, "b"), CopiesDir: copies})
	state := func() agentv1.CopyDiskState {
		res, err := a.GetCopyDisk(ctx, connect.NewRequest(&agentv1.GetCopyDiskRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetState()
	}
	if s := state(); s != agentv1.CopyDiskState_COPY_DISK_STATE_ABSENT {
		t.Fatalf("no folder: %v", s)
	}
	if err := os.MkdirAll(copies, 0o750); err != nil {
		t.Fatal(err)
	}
	if s := state(); s != agentv1.CopyDiskState_COPY_DISK_STATE_ABSENT {
		t.Fatalf("folder on the same disk: %v", s)
	}
	if _, err := a.CopyBackup(ctx, connect.NewRequest(&agentv1.CopyBackupRequest{InstanceId: "a", BackupId: "b"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("copied anyway: %v", err)
	}
}

// Links on a disk from elsewhere lead nowhere.
func TestCopiesFollowNoLinks(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	copies, secret := filepath.Join(dir, "copies"), filepath.Join(dir, "secret")
	a := New(Options{InstancesDir: filepath.Join(dir, "i"), BackupsDir: filepath.Join(dir, "b"), CopiesDir: copies, CopiesAnyDisk: true})
	for p, c := range map[string]string{"secret/x.tar.zst": "x", "secret/x.json": "{}", "copies/srv/ok.tar.zst": "ok", "copies/srv/ok.json": "{}"} {
		f := filepath.Join(dir, p)
		_ = os.MkdirAll(filepath.Dir(f), 0o750)
		if err := os.WriteFile(f, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for from, to := range map[string]string{"linked": secret, "srv/l.tar.zst": secret + "/x.tar.zst", "srv/n.json": secret + "/x.json"} {
		if err := os.Symlink(to, filepath.Join(copies, from)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(copies, "srv/n.tar.zst"), []byte("n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := a.ListCopies(ctx, connect.NewRequest(&agentv1.ListCopiesRequest{}))
	if err != nil || len(res.Msg.GetCopies()) != 1 || res.Msg.GetCopies()[0].GetBackupId() != "ok" {
		t.Fatalf("list = %v, %v", res, err)
	}
	for _, c := range [][2]string{{"linked", "x"}, {"srv", "l"}, {"..", "secret"}} {
		if _, err := a.DeleteCopy(ctx, connect.NewRequest(&agentv1.DeleteCopyRequest{InstanceId: c[0], BackupId: c[1]})); err == nil {
			t.Errorf("%v was followed", c)
		}
	}
	if _, err := os.Stat(secret + "/x.tar.zst"); err != nil {
		t.Fatal(err)
	}
}
