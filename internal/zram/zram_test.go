// SPDX-License-Identifier: AGPL-3.0-or-later

package zram

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

const noSwap = "Filename\tType\tSize\tUsed\tPriority\n"

func machine(t *testing.T, swaps string) (*Setup, *[]string, func(string) string) {
	t.Helper()
	dir := t.TempDir()
	put := func(p, v string) {
		t.Helper()
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("proc/swaps", swaps)
	put("proc/meminfo", "MemTotal:       14000000 kB\nMemFree: 1 kB\n")
	put(control+"/hot_add", "3\n")
	put(control+"/hot_remove", "")
	put("sys/block/zram3/reset", "")
	put("run/x", "")
	calls := &[]string{}
	s := New(&bytes.Buffer{})
	s.root, s.wait = dir, 0
	s.run = func(_ context.Context, name string, args ...string) error {
		*calls = append(*calls, name+" "+strings.Join(args, " "))
		return nil
	}
	return s, calls, func(p string) string {
		b, _ := os.ReadFile(filepath.Join(dir, p)) //nolint:gosec // a test folder
		return string(b)
	}
}

func TestEnableAndDisable(t *testing.T) {
	s, calls, get := machine(t, noSwap)
	if err := s.Enable(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := "mkswap --label hearthkeep /dev/zram3\nswapon --priority 100 /dev/zram3\nsystemctl enable --now --quiet " + Unit
	if got := strings.Join(*calls, "\n"); got != want {
		t.Fatalf("ran\n%s", got)
	}
	if get("sys/block/zram3/disksize") != "7167016960" || get("sys/block/zram3/comp_algorithm") != "zstd" || get(state) != "3" {
		t.Fatalf("size %s", get("sys/block/zram3/disksize"))
	}
	*calls = nil
	if err := os.WriteFile(s.path("proc/swaps"), []byte(noSwap+"/dev/zram3 partition 1 0 100\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Disable(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(*calls, "\n"); got != "swapoff /dev/zram3\nsystemctl disable --now --quiet "+Unit || get(control+"/hot_remove") != "3" || get(state) != "" {
		t.Fatalf("ran\n%s", got)
	}
}

func TestOthersAreLeftAlone(t *testing.T) {
	s, calls, _ := machine(t, noSwap+"/dev/zram0 partition 1 0 100\n")
	if err := errors.Join(s.Start(context.Background()), s.Stop(context.Background())); err != nil || len(*calls) != 0 {
		t.Fatalf("%v, ran %v", err, *calls)
	}
}

func TestFailuresLeaveNothing(t *testing.T) {
	for _, bad := range []string{"mkswap", "swapon"} {
		s, _, get := machine(t, noSwap)
		s.run = func(_ context.Context, name string, _ ...string) error {
			if name == bad {
				return errors.New("no")
			}
			return nil
		}
		if err := s.Start(context.Background()); err == nil || get(control+"/hot_remove") != "3" || get(state) != "" {
			t.Errorf("%s: %v, removed %q, state %q", bad, err, get(control+"/hot_remove"), get(state))
		}
	}
	s, _, _ := machine(t, noSwap)
	if err := os.RemoveAll(s.path(control)); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(context.Background()); !errors.Is(err, errRefused) {
		t.Errorf("without the kernel's part: %v", err)
	}
}

func TestStopWaitsForABusyDevice(t *testing.T) {
	s, _, get := machine(t, noSwap)
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	busy := 3
	s.put = func(p, v string) error {
		if strings.HasSuffix(p, "/reset") && busy > 0 {
			busy--
			return &os.PathError{Op: "write", Path: p, Err: unix.EBUSY}
		}
		return put(p, v)
	}
	if err := s.Stop(context.Background()); err != nil || busy != 0 || get(control+"/hot_remove") != "3" {
		t.Fatalf("%v, busy %d", err, busy)
	}
}

func TestActive(t *testing.T) {
	got := Active(noSwap + "/dev/zram1 partition 4 0 100\n/zram12\tpartition\t8\t0\t100\n/swapfile file 9 0 -1\n/zram2 file 9 0 -1\n/dev/zramx partition 9 0 -1\n")
	if len(got) != 2 || got["zram1"] != 4096 || got["zram12"] != 8192 {
		t.Fatal(got)
	}
}
