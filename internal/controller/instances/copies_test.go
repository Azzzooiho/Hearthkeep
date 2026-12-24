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
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

func (f *fakeAgent) GetCopyDisk(ctx context.Context, req *connect.Request[agentv1.GetCopyDiskRequest]) (*connect.Response[agentv1.GetCopyDiskResponse], error) {
	res, err := f.Agent.GetCopyDisk(ctx, req)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil && f.copyFree != nil {
		res.Msg.FreeBytes = *f.copyFree
	}
	return res, err
}

func (h *harness) plugIn(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(h.agent.copiesDir, 0o750); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) backUp(t *testing.T, id string) store.Backup {
	t.Helper()
	b, done, err := h.m.Backup(context.Background(), id, BackupRequest{Kind: store.BackupManual, By: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	return b
}

func (h *harness) copies(t *testing.T) CopyStatus {
	t.Helper()
	st, err := h.m.CopyStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// told returns what the activity log says about the disk, oldest first.
func (h *harness) told(t *testing.T) []string {
	t.Helper()
	list, err := h.store.FindAudit(context.Background(), store.AuditFilter{Action: "backup.", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range list {
		if !strings.HasPrefix(e.Action, "backup.copy_") {
			continue
		}
		p, _ := e.Details["problem"].(string)
		out = append(out, strings.TrimSpace(strings.TrimPrefix(e.Action, "backup.copy_")+" "+p))
	}
	slices.Reverse(out)
	return out
}

func TestBackupsAreCopied(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	in := h.create(t, nil)
	h.waitState(t, in.ID, StateStopped)
	h.writeFile(t, in.ID, "world/level.dat", "old world")
	first := h.backUp(t, in.ID)

	h.m.copyRound(ctx)
	if st := h.copies(t); st.Enabled || st.State != "absent" || st.Problem != "" {
		t.Fatalf("without a disk: %+v", st)
	}
	// Backups from before the disk are copied, too.
	h.plugIn(t)
	h.m.copyRound(ctx)
	second := h.backUp(t, in.ID)
	eventually(t, "both copies", func() bool { return len(h.m.copiesOf(in.ID)) == 2 })
	h.m.copyRound(ctx) // wait for the round to end
	st := h.copies(t)
	if !st.Enabled || st.State != "ready" || st.Problem != "" || st.Total == 0 || len(st.Servers) != 1 || st.Servers[0].Copies != 2 || !st.Servers[0].Known {
		t.Fatalf("status = %+v", st)
	}
	a, err1 := os.ReadFile(filepath.Join(h.agent.backupsDir, in.ID, first.ID+".tar.zst"))
	b, err2 := os.ReadFile(filepath.Join(h.agent.copiesDir, in.ID, first.ID+".tar.zst"))
	if err := errors.Join(err1, err2); err != nil || !bytes.Equal(a, b) {
		t.Fatalf("the copy differs: %v", err)
	}
	if note, err := os.ReadFile(filepath.Join(h.agent.copiesDir, in.ID, first.ID+".json")); err != nil || bytes.Contains(note, []byte("ecret")) {
		t.Fatalf("note: %s %v", note, err)
	}

	// A copy outlives its backup, and can only be deleted after it.
	if err := h.m.DeleteCopy(ctx, in.ID, second.ID); !errors.Is(err, ErrState) {
		t.Fatalf("delete a copy that would come back: %v", err)
	}
	if err := h.m.DeleteBackup(ctx, in.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	h.m.copyRound(ctx)
	if _, err := h.m.GetCopy(in.ID, first.ID); err != nil {
		t.Fatalf("the copy went with its backup: %v", err)
	}
	var buf bytes.Buffer
	if err := h.m.DownloadBackup(ctx, in.ID, first.ID, true, &buf); err != nil || !bytes.Equal(buf.Bytes(), a) {
		t.Fatalf("download the copy: %v", err)
	}

	// Restore it.
	h.writeFile(t, in.ID, "world/level.dat", "broken")
	done, err := h.m.Restore(ctx, in.ID, RestoreRequest{BackupID: first.ID, FromCopy: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(h.agent.path(in.ID, "world/level.dat")); string(got) != "old world" {
		t.Fatalf("restored %q", got)
	}

	// A damaged copy is refused and the server's files stay.
	file := filepath.Join(h.agent.copiesDir, in.ID, first.ID+".tar.zst")
	b[len(b)/2] ^= 1
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	h.writeFile(t, in.ID, "world/level.dat", "current")
	done, err = h.m.Restore(ctx, in.ID, RestoreRequest{BackupID: first.ID, FromCopy: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(t, done); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("a damaged copy was restored: %v", err)
	}
	if got, _ := os.ReadFile(h.agent.path(in.ID, "world/level.dat")); string(got) != "current" {
		t.Fatalf("files after a refused restore: %q", got)
	}
	if err := h.m.DeleteCopy(ctx, in.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(h.agent.copiesDir, in.ID, first.ID+"*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestBackupDiskProblems(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.m.copyPatience = 0
	in := h.create(t, nil)
	h.waitState(t, in.ID, StateStopped)
	h.plugIn(t)
	h.m.copyRound(ctx)
	if got := h.told(t); len(got) != 0 {
		t.Fatalf("told %v without a problem", got)
	}

	// Pulled out: said once, not at every round.
	away := h.agent.copiesDir + "-away"
	if err := os.Rename(h.agent.copiesDir, away); err != nil {
		t.Fatal(err)
	}
	h.m.copyRound(ctx)
	h.backUp(t, in.ID)
	h.m.copyRound(ctx)
	if st := h.copies(t); st.Problem != CopyMissing || st.State != "absent" {
		t.Fatalf("pulled out: %+v", st)
	}
	if _, err := os.Stat(h.agent.copiesDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("something was written where the disk was: %v", err)
	}
	if err := os.Rename(away, h.agent.copiesDir); err != nil {
		t.Fatal(err)
	}
	none := uint64(1000)
	h.agent.mu.Lock()
	h.agent.copyFree = &none
	h.agent.mu.Unlock()
	h.m.copyRound(ctx)
	if st := h.copies(t); st.Problem != CopyFull || len(h.m.copiesOf(in.ID)) != 0 {
		t.Fatalf("full: %+v", st)
	}
	h.agent.mu.Lock()
	h.agent.copyFree = nil
	h.agent.mu.Unlock()
	h.m.copyRound(ctx)
	if st := h.copies(t); st.Problem != "" || len(h.m.copiesOf(in.ID)) != 1 {
		t.Fatalf("room again: %+v", st)
	}

	// A backup that is damaged itself is not copied, and not tried all the
	// time.
	h.m.copyMu.Lock() // no round of its own until the damage is done
	bad := h.backUp(t, in.ID)
	if err := os.WriteFile(filepath.Join(h.agent.backupsDir, in.ID, bad.ID+".tar.zst"), []byte("rust"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.m.copyMu.Unlock()
	for range 2 {
		h.m.copyRound(ctx)
		if st := h.copies(t); st.Problem != CopyFailed || !strings.Contains(st.Detail, "damaged") {
			t.Fatalf("damaged backup: %+v", st)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(h.agent.copiesDir, in.ID, bad.ID+"*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if err := h.m.DeleteBackup(ctx, in.ID, bad.ID); err != nil {
		t.Fatal(err)
	}
	h.m.copyRound(ctx)
	if got, want := h.told(t), []string{"problem missing", "problem full", "ok_again", "problem failed", "ok_again"}; !slices.Equal(got, want) {
		t.Fatalf("told %v, want %v", got, want)
	}

	// Turned off: no copies and no complaints, also not after a restart.
	if err := h.m.SetCopies(ctx, false, CopyRules{KeepLast: 3}); err != nil {
		t.Fatal(err)
	}
	h.backUp(t, in.ID)
	h.m.copyRound(ctx)
	if st := h.copies(t); st.Enabled || len(h.m.copiesOf(in.ID)) != 1 || st.Rules.KeepLast != 3 {
		t.Fatalf("turned off: %+v", st)
	}
	if err := h.m.SetCopies(ctx, true, CopyRules{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("keep nothing: %v", err)
	}
}

func TestPlanCopies(t *testing.T) {
	day := func(id string, d int, pinned bool) store.Backup {
		return store.Backup{ID: id, Status: store.BackupOK, Pinned: pinned, CreatedAt: time.Date(2026, 5, d, 12, 0, 0, 0, time.Local)}
	}
	ids := func(l []store.Backup) string {
		var s []string
		for _, b := range l {
			s = append(s, b.ID)
		}
		return strings.Join(s, " ")
	}
	failed := day("failed", 9, false)
	failed.Status = store.BackupFailed
	add, drop := planCopies(
		[]store.Backup{failed, day("new", 8, false), day("mid", 7, false), day("old", 2, false), day("dear", 1, true)},
		[]store.Backup{day("mid", 7, false), day("gone", 6, false), day("ancient", 1, false)},
		CopyRules{KeepLast: 3})
	// "gone" was deleted on the panel by hand and stays; "old" would be
	// removed right away, so it is not copied; pinned ones always are.
	if ids(add) != "new dear" || ids(drop) != "ancient" {
		t.Fatalf("add %q, drop %q", ids(add), ids(drop))
	}
}

// A new machine with nothing but the disk gets the servers back.
func TestBringBack(t *testing.T) {
	ctx := context.Background()
	old := newHarness(t)
	in := old.create(t, nil)
	old.waitState(t, in.ID, StateStopped)
	if _, err := old.m.SaveSettings(ctx, in.ID, map[string]any{"memory": 3072}); err != nil {
		t.Fatal(err)
	}
	old.writeFile(t, in.ID, "world/level.dat", "our world")
	props, err := os.ReadFile(old.agent.path(in.ID, "server.properties"))
	if err != nil {
		t.Fatal(err)
	}
	old.writeFile(t, in.ID, "server.properties", strings.ReplaceAll(string(props), "difficulty=easy", "difficulty=hard")+"\nmy-own-line=yes\n")
	old.plugIn(t)
	old.backUp(t, in.ID)
	old.m.copyRound(ctx)
	was, _ := old.m.Get(ctx, in.ID)
	if err := old.m.DeleteCopiedServer(ctx, in.ID); !errors.Is(err, ErrState) {
		t.Fatalf("delete the copies of a living server: %v", err)
	}

	h := newHarness(t)
	if err := os.Rename(old.agent.copiesDir, h.agent.copiesDir); err != nil {
		t.Fatal(err)
	}
	// Rubbish on the disk does no harm.
	for p, c := range map[string]string{"evil/x.tar.zst": "x", "evil/x.json": `{"version":1}`, "Bad Name/y.tar.zst": "", in.ID + "/half.tar.zst.part": "x", in.ID + "/alone.tar.zst": "x"} {
		f := filepath.Join(h.agent.copiesDir, p)
		_ = os.MkdirAll(filepath.Dir(f), 0o750)
		if err := os.WriteFile(f, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h.m.copyRound(ctx)
	st := h.copies(t)
	if len(st.Servers) != 1 || st.Servers[0].Known || st.Servers[0].Name != "Survival" || st.Servers[0].Copies != 1 {
		t.Fatalf("servers on the disk: %+v", st.Servers)
	}
	if _, err := h.m.BringBack(ctx, in.ID, "", false, "admin"); !errors.Is(err, ErrEULARequired) {
		t.Fatalf("without the licence: %v", err)
	}
	if _, err := h.m.BringBack(ctx, "nobody", "", true, "admin"); !errors.Is(err, ErrBackupNotFound) {
		t.Fatalf("a server that is not there: %v", err)
	}

	// The disk is pulled out at the worst moment: trying again must not
	// make an empty server.
	away := h.agent.copiesDir + "-away"
	if err := os.Rename(h.agent.copiesDir, away); err != nil {
		t.Fatal(err)
	}
	back, err := h.m.BringBack(ctx, in.ID, "", true, "admin")
	if err != nil {
		t.Fatal(err)
	}
	h.waitState(t, back.ID, StateInstallFailed)
	if err := os.Rename(away, h.agent.copiesDir); err != nil {
		t.Fatal(err)
	}
	if err := h.m.Install(ctx, back.ID); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, back.ID, StateStopped)

	now, err := h.m.Get(ctx, back.ID)
	if err != nil || now.ID != in.ID || now.Name != "Survival" || now.Settings["memory"] != was.Settings["memory"] ||
		now.Install["version"] != was.Install["version"] || now.Ports[0].Port != was.Ports[0].Port {
		t.Fatalf("back: %+v, %v\nwas: %+v", now, err, was)
	}
	if got, _ := os.ReadFile(h.agent.path(back.ID, "world/level.dat")); string(got) != "our world" {
		t.Fatalf("world = %q", got)
	}
	got, _ := os.ReadFile(h.agent.path(back.ID, "server.properties"))
	if !strings.Contains(string(got), "difficulty=hard") || !strings.Contains(string(got), "my-own-line=yes") {
		t.Fatalf("server.properties lost what was in it:\n%s", got)
	}
	// Later installs are normal ones.
	if r, err := h.m.pendingBack(ctx, back.ID); r != nil || err != nil {
		t.Fatalf("still pending: %+v, %v", r, err)
	}
	h.m.copyRound(ctx)
	if c := h.m.copiesOf(back.ID); len(c) != 1 {
		t.Fatalf("its copies: %+v", c)
	}
	if _, err := h.m.BringBack(ctx, in.ID, "", true, "admin"); !errors.Is(err, ErrState) {
		t.Fatalf("twice: %v", err)
	}
	if err := h.m.Delete(ctx, back.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.m.DeleteCopiedServer(ctx, back.ID); err != nil || len(h.copies(t).Servers) != 0 {
		t.Fatalf("delete the copies: %v", err)
	}
}
