// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

func (h *harness) writeFile(t *testing.T, id, p, content string) {
	t.Helper()
	full := filepath.Join(h.agent.dir, id, p)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) rcons(id string) []string {
	h.agent.mu.Lock()
	defer h.agent.mu.Unlock()
	return slices.Clone(h.agent.rcons[id])
}

func wait(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-t.Context().Done():
		t.Fatal("timed out")
		return nil
	}
}

func TestBackupAndRestore(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	h.writeFile(t, in.ID, "world/level.dat", "day 1")
	h.writeFile(t, in.ID, "logs/latest.log", "noise")

	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)

	// A running server is told to stop saving, flush, and save again.
	b, done, err := h.m.Backup(ctx, in.ID, BackupRequest{Kind: store.BackupManual, Note: "first", By: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	if got := h.rcons(in.ID); !slices.Equal(got, []string{"save-off", "save-all flush", "save-on"}) {
		t.Fatalf("save commands: %v", got)
	}
	b, err = h.m.GetBackup(ctx, in.ID, b.ID)
	if err != nil || b.Status != store.BackupOK || b.Files == 0 || b.Size == 0 || len(b.SHA256) != 64 || b.CreatedBy != "admin" {
		t.Fatalf("backup = %+v, %v", b, err)
	}
	var buf bytes.Buffer
	if err := h.m.DownloadBackup(ctx, in.ID, b.ID, false, &buf); err != nil || int64(buf.Len()) != b.Size {
		t.Fatalf("download: %d bytes, %v", buf.Len(), err)
	}

	// Restore needs a stopped server.
	if _, err := h.m.Restore(ctx, in.ID, RestoreRequest{BackupID: b.ID}); !errors.Is(err, ErrState) {
		t.Fatalf("restore while running: %v", err)
	}
	if err := h.m.Stop(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateStopped)
	h.writeFile(t, in.ID, "world/level.dat", "day 2")
	props := h.agent.file(in.ID, "server.properties")

	done, err = h.m.Restore(ctx, in.ID, RestoreRequest{BackupID: b.ID, Safety: true, By: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	if got := h.agent.file(in.ID, "world/level.dat"); got != "day 1" {
		t.Fatalf("world after restore: %q", got)
	}
	if got := h.agent.file(in.ID, "logs/latest.log"); got != "" {
		t.Fatalf("excluded logs came back: %q", got)
	}
	if got := h.agent.file(in.ID, "server.properties"); got != props {
		t.Fatalf("restored config does not match the panel's:\n%s\nwant\n%s", got, props)
	}
	list, _ := h.m.Backups(ctx, in.ID)
	if len(list) != 2 || list[0].Kind != store.BackupPreRestore || list[0].Status != store.BackupOK {
		t.Fatalf("backups after restore: %+v", list)
	}

	// The safety backup holds day 2.
	done, err = h.m.Restore(ctx, in.ID, RestoreRequest{BackupID: list[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	if got := h.agent.file(in.ID, "world/level.dat"); got != "day 2" {
		t.Fatalf("world after undo: %q", got)
	}

	if err := h.m.Delete(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(h.agent.backupsDir, in.ID)); !os.IsNotExist(err) {
		t.Fatalf("backups outlived their server: %v", err)
	}
}

func TestSaveOnAfterFailedBackup(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	if err := h.m.Start(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, in.ID, StateRunning)
	h.agent.mu.Lock()
	h.agent.backupErr = errors.New("disk full")
	h.agent.mu.Unlock()

	b, done, err := h.m.Backup(ctx, in.ID, BackupRequest{Kind: store.BackupManual})
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("backup error: %v", err)
	}
	if got := h.rcons(in.ID); !slices.Equal(got, []string{"save-off", "save-all flush", "save-on"}) {
		t.Fatalf("autosave was not turned back on: %v", got)
	}
	if b, _ = h.m.GetBackup(ctx, in.ID, b.ID); b.Status != store.BackupFailed || !strings.Contains(b.Error, "disk full") {
		t.Fatalf("failed backup = %+v", b)
	}
	if st := h.state(t, in.ID); !strings.Contains(st.Message, "disk full") {
		t.Fatalf("status message: %q", st.Message)
	}
}

func TestRetentionAndPinning(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	if err := h.m.SetBackupRetention(ctx, in.ID, 2, 0); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i := range 4 {
		b, done, err := h.m.Backup(ctx, in.ID, BackupRequest{Kind: store.BackupScheduled})
		if err != nil {
			t.Fatal(err)
		}
		if err := wait(t, done); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, b.ID)
		if i == 0 {
			if _, err := h.m.PinBackup(ctx, in.ID, b.ID, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	list, _ := h.m.Backups(ctx, in.ID)
	var got []string
	for _, b := range list {
		got = append(got, b.ID)
	}
	slices.Sort(got)
	want := []string{ids[0], ids[2], ids[3]}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("kept %v, want the pinned one and the newest two %v", got, want)
	}
	if _, err := os.Stat(filepath.Join(h.agent.backupsDir, in.ID, ids[1]+".tar.zst")); !os.IsNotExist(err) {
		t.Fatalf("expired archive still on disk: %v", err)
	}
	if err := h.m.SetBackupRetention(ctx, in.ID, 0, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("keep 0: %v", err)
	}
	// Unpinning applies the policy at once.
	if _, err := h.m.PinBackup(ctx, in.ID, ids[0], false); err != nil {
		t.Fatal(err)
	}
	if list, _ = h.m.Backups(ctx, in.ID); len(list) != 2 {
		t.Fatalf("after unpin: %d backups", len(list))
	}
}

func TestUpdateBacksUpFirst(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := h.create(t, map[string]int{"game": freePort(t)})
	if err := h.m.Install(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "update finished", func() bool { return h.state(t, in.ID).Busy == "" })
	list, _ := h.m.Backups(ctx, in.ID)
	if len(list) != 1 || list[0].Kind != store.BackupPreUpdate || list[0].Status != store.BackupOK {
		t.Fatalf("backups: %+v", list)
	}

	// A failed backup stops the update.
	h.agent.mu.Lock()
	h.agent.backupErr = errors.New("disk full")
	h.agent.mu.Unlock()
	if err := h.m.Install(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "update refused", func() bool { return h.state(t, in.ID).Busy == "" })
	got, _ := h.m.Get(ctx, in.ID)
	if got.InstallState != store.InstallInstalled || !strings.Contains(got.InstallError, "update was not started") {
		t.Fatalf("after failed backup: state %s, %q", got.InstallState, got.InstallError)
	}
}

func TestParseHeldFiles(t *testing.T) {
	got, err := parseHeldFiles("Bedrock level/db/000005.ldb:1234, Bedrock level/db/CURRENT:16, Bedrock level/level.dat:2000\r")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got["Bedrock level/db/CURRENT"] != 16 || got["Bedrock level/level.dat"] != 2000 {
		t.Fatalf("got %v", got)
	}
	for _, bad := range []string{"", "no length here", "../escape:10", "/abs:1", "a:-1"} {
		if _, err := parseHeldFiles(bad); err == nil {
			t.Errorf("%q must not parse", bad)
		}
	}
}
