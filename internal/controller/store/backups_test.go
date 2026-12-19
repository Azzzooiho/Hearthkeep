// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestBackupRecords(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	mustInstance(t, s, "srv1")
	in, err := s.Instance(ctx, "srv1")
	if err != nil {
		t.Fatal(err)
	}
	if in.BackupKeepLast != 1 || in.BackupKeepDaily != 0 {
		// mustInstance leaves the policy zero, which CreateInstance clamps.
		t.Fatalf("retention = %d/%d", in.BackupKeepLast, in.BackupKeepDaily)
	}
	if err := s.SetBackupRetention(ctx, "srv1", 3, 2); err != nil {
		t.Fatal(err)
	}
	if in, _ = s.Instance(ctx, "srv1"); in.BackupKeepLast != 3 || in.BackupKeepDaily != 2 {
		t.Fatalf("retention = %d/%d", in.BackupKeepLast, in.BackupKeepDaily)
	}

	b, err := s.CreateBackup(ctx, Backup{ID: "b1", InstanceID: "srv1", Kind: BackupManual, Note: "before the update", CreatedBy: "admin"})
	if err != nil || b.Status != BackupRunning || b.Note != "before the update" {
		t.Fatalf("create = %+v, %v", b, err)
	}
	b.Status, b.Files, b.Size, b.SHA256 = BackupOK, 3, 100, "abc"
	if err := s.FinishBackup(ctx, b); err != nil {
		t.Fatal(err)
	}
	if b, _ = s.Backup(ctx, "srv1", "b1"); b.Status != BackupOK || b.FinishedAt == nil || b.SHA256 != "abc" {
		t.Fatalf("finished = %+v", b)
	}
	if _, err := s.Backup(ctx, "other", "b1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("backup of another instance: %v", err)
	}
	if b, err = s.SetBackupPinned(ctx, "srv1", "b1", true); err != nil || !b.Pinned {
		t.Fatalf("pin = %+v, %v", b, err)
	}

	if _, err := s.CreateBackup(ctx, Backup{ID: "b2", InstanceID: "srv1", Kind: BackupScheduled}); err != nil {
		t.Fatal(err)
	}
	failed, err := s.FailInterruptedBackups(ctx)
	if err != nil || len(failed) != 1 || failed[0].ID != "b2" {
		t.Fatalf("interrupted = %+v, %v", failed, err)
	}
	list, _ := s.Backups(ctx, "srv1")
	if len(list) != 2 || list[0].Status != BackupFailed && list[1].Status != BackupFailed {
		t.Fatalf("list = %+v", list)
	}

	if err := s.DeleteBackup(ctx, "srv1", "b2"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInstance(ctx, "srv1"); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.Backups(ctx, "srv1"); len(list) != 0 {
		t.Fatalf("backups outlived their server: %+v", list)
	}
}

func TestExpiredBackups(t *testing.T) {
	loc := time.FixedZone("test", 2*3600)
	day := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, loc) }
	b := func(id string, at time.Time, status string) Backup {
		return Backup{ID: id, Status: status, CreatedAt: at}
	}
	// Newest first, as Store.Backups returns them.
	list := []Backup{
		b("fail-new", day(10, 23), BackupFailed),
		b("d10b", day(10, 12), BackupOK),
		b("d10a", day(10, 6), BackupOK),
		b("run", day(9, 22), BackupRunning),
		b("d9b", day(9, 18), BackupOK),
		b("fail-old", day(9, 12), BackupFailed),
		b("d9a", day(9, 6), BackupOK),
		b("d8", day(8, 6), BackupOK),
		b("d7", day(7, 6), BackupOK),
		b("d6", day(6, 6), BackupOK),
	}
	list[len(list)-1].Pinned = true
	ids := func(bs []Backup) []string {
		var out []string
		for _, b := range bs {
			out = append(out, b.ID)
		}
		return out
	}

	// Last 2, plus the newest of each of 3 days (10, 9, 8).
	got := ids(ExpiredBackups(list, 2, 3, loc))
	want := []string{"fail-old", "d9a", "d7"}
	if !slices.Equal(got, want) {
		t.Fatalf("expired = %v, want %v", got, want)
	}

	// Days are counted in the panel's time zone: 23:30 UTC on the 9th is
	// already the 10th at UTC+2.
	late := []Backup{b("x", time.Date(2026, 12, 9, 23, 30, 0, 0, time.UTC), BackupOK), b("y", time.Date(2026, 12, 9, 21, 0, 0, 0, time.UTC), BackupOK)}
	if got := ids(ExpiredBackups(late, 1, 2, loc)); len(got) != 0 {
		t.Fatalf("UTC+2 should see two days, expired %v", got)
	}
	if got := ids(ExpiredBackups(late, 1, 2, time.UTC)); !slices.Equal(got, []string{"y"}) {
		t.Fatalf("UTC should see one day, expired %v", got)
	}
}
