// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClusterFolder(t *testing.T) {
	rt := &Runtime{}
	if _, err := rt.clusterFolder("a"); err == nil {
		t.Fatal("cluster folder without a clusters directory")
	}
	rt.clusterDir = filepath.Join(t.TempDir(), "clusters")
	dir, err := rt.clusterFolder("My_cluster-1")
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() || filepath.Dir(dir) != rt.clusterDir {
		t.Fatalf("%s: %v", dir, err)
	}
	for _, bad := range []string{"", "../x", "a/b", "-a", "x y", "a.b"} {
		if _, err := rt.clusterFolder(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
