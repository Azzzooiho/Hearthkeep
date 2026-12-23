// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"

	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

func TestDiskUsage(t *testing.T) {
	data := t.TempDir()
	a := New(Options{InstancesDir: data})
	size := func(path string) (uint64, error) {
		res, err := a.GetDiskUsage(t.Context(), connect.NewRequest(&agentv1.GetDiskUsageRequest{InstanceId: "abc123", Path: path}))
		if err != nil {
			return 0, err
		}
		return res.Msg.GetBytes(), nil
	}
	if n, err := size(""); err != nil || n != 0 {
		t.Fatalf("empty: %d %v", n, err)
	}
	root, err := a.prepare("abc123")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "world", "region"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, n := range map[string]int{"server.jar": 1000, "world/level.dat": 10, "world/region/r.0.0.mca": 200} {
		if err := os.WriteFile(filepath.Join(root, name), make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("/etc", filepath.Join(root, "world", "out")); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]uint64{"": 1210, "world": 210, "world/region": 200, "server.jar": 1000, "missing": 0} {
		if n, err := size(path); err != nil || n != want {
			t.Errorf("%q: %d, want %d (%v)", path, n, want, err)
		}
	}
	for _, path := range []string{"..", "world/../../other"} {
		if n, err := size(path); err == nil && n > 1210 {
			t.Errorf("%q left the folder: %d", path, n)
		}
	}
	if n, _ := size("world/out"); n != 0 {
		t.Errorf("followed a link: %d", n)
	}
}
