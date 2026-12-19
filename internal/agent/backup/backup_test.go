// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, root, rel, content string, mode os.FileMode) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestCreateAndRestore(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "inst")
	write(t, data, "server.properties", "motd=hi\n", 0o644)
	write(t, data, "world/level.dat", "level", 0o644)
	write(t, data, "start.sh", "#!/bin/sh\n", 0o755)
	write(t, data, "logs/latest.log", "noise", 0o644)
	write(t, data, "world/session.lock", "x", 0o644)
	if err := os.MkdirAll(filepath.Join(data, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(data, "link")); err != nil {
		t.Fatal(err)
	}

	archive := filepath.Join(base, "backups", "inst", "b1"+Ext)
	res, err := Create(archive, os.DirFS(data), Options{Exclude: []string{"logs/", "*/session.lock"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 3 || res.Size == 0 || len(res.SHA256) != 64 {
		t.Fatalf("result: %+v", res)
	}
	if _, err := os.Stat(archive + ".part"); !os.IsNotExist(err) {
		t.Fatal("temporary file left behind")
	}

	// Change the server, then restore.
	write(t, data, "server.properties", "motd=changed\n", 0o644)
	write(t, data, "new-file", "added later", 0o644)
	st, err := Restore(archive, data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 3 {
		t.Fatalf("restored %d files", st.Files)
	}
	if b, _ := os.ReadFile(filepath.Join(data, "server.properties")); string(b) != "motd=hi\n" {
		t.Fatalf("server.properties: %q", b)
	}
	for _, gone := range []string{"new-file", "logs", "link", "world/session.lock"} {
		if _, err := os.Lstat(filepath.Join(data, gone)); !os.IsNotExist(err) {
			t.Errorf("%s exists after restore", gone)
		}
	}
	if fi, err := os.Stat(filepath.Join(data, "start.sh")); err != nil || fi.Mode()&0o111 == 0 {
		t.Errorf("start.sh lost its executable bit: %v %v", fi, err)
	}
	if fi, err := os.Stat(filepath.Join(data, "empty")); err != nil || !fi.IsDir() {
		t.Errorf("empty folder not restored")
	}
	entries, _ := os.ReadDir(base)
	for _, e := range entries {
		if e.Name() != "inst" && e.Name() != "backups" {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}

func TestRestoreOfBrokenArchiveKeepsData(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "inst")
	write(t, data, "keep.txt", "precious", 0o644)
	bad := filepath.Join(base, "bad"+Ext)
	if err := os.WriteFile(bad, []byte("not zstd"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(bad, data, nil); err == nil {
		t.Fatal("broken archive restored")
	}
	if b, _ := os.ReadFile(filepath.Join(data, "keep.txt")); string(b) != "precious" {
		t.Fatal("data lost after a failed restore")
	}
}

func TestExcluded(t *testing.T) {
	cases := map[string]bool{
		"logs": true, "logs/latest.log": false, "cache": true, "world/session.lock": true,
		"world": false, "server.jar": false,
	}
	pats := []string{"logs/", "cache/", "*/session.lock"}
	for p, want := range cases {
		if got := excluded(p, pats); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
}

// Bedrock's "save query" lists the files of a consistent copy with their
// lengths: inside the world only those go in, cut to the length.
func TestExactFiles(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "inst")
	write(t, data, "server.properties", "x", 0o644)
	write(t, data, "worlds/W/db/000005.ldb", "0123456789", 0o644)
	write(t, data, "worlds/W/db/000007.log", "written after the query", 0o644)
	write(t, data, "worlds/W/level.dat", "level", 0o644)
	archive := filepath.Join(base, "b"+Ext)
	res, err := Create(archive, os.DirFS(data), Options{
		ExactDirs: []string{"worlds/W"},
		Exact:     map[string]int64{"worlds/W/db/000005.ldb": 4, "worlds/W/level.dat": 5},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 3 || res.Bytes != 1+4+5 {
		t.Fatalf("result: %+v", res)
	}
	out := filepath.Join(base, "restored")
	if _, err := Restore(archive, out, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "worlds/W/db/000005.ldb")); string(b) != "0123" {
		t.Fatalf("cut file: %q", b)
	}
	if _, err := os.Stat(filepath.Join(out, "worlds/W/db/000007.log")); !os.IsNotExist(err) {
		t.Fatal("unlisted file archived")
	}
}

func TestRestoreKeepsProgramFiles(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "inst")
	write(t, data, "bedrock_server", "program v1", 0o755)
	write(t, data, "behavior_packs/vanilla/manifest.json", "vanilla", 0o644)
	write(t, data, "behavior_packs/mine/manifest.json", "mine", 0o644)
	write(t, data, "worlds/w/level.dat", "day 1", 0o644)
	keep := []string{"bedrock_server", "behavior_packs/vanilla*/"}
	archive := filepath.Join(base, "b"+Ext)
	if _, err := Create(archive, os.DirFS(data), Options{Exclude: keep}); err != nil {
		t.Fatal(err)
	}
	// An update replaced the program; the world moved on.
	write(t, data, "bedrock_server", "program v2", 0o755)
	write(t, data, "worlds/w/level.dat", "day 2", 0o644)
	if _, err := Restore(archive, data, keep); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{
		"bedrock_server":                       "program v2",
		"behavior_packs/vanilla/manifest.json": "vanilla",
		"behavior_packs/mine/manifest.json":    "mine",
		"worlds/w/level.dat":                   "day 1",
	} {
		if b, err := os.ReadFile(filepath.Join(data, p)); err != nil || string(b) != want {
			t.Errorf("%s = %q, %v; want %q", p, b, err, want)
		}
	}
	if fi, err := os.Stat(filepath.Join(data, "bedrock_server")); err != nil || fi.Mode()&0o111 == 0 {
		t.Errorf("program lost its executable bit: %v", err)
	}
}
