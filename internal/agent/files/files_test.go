// SPDX-License-Identifier: AGPL-3.0-or-later

package files

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newDir(t *testing.T) (*Dir, string) {
	t.Helper()
	base := t.TempDir()
	data := filepath.Join(base, "data")
	if err := os.Mkdir(data, 0o755); err != nil {
		t.Fatal(err)
	}
	// A secret next to the data directory that must stay unreachable.
	if err := os.WriteFile(filepath.Join(base, "secret.key"), []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d, data
}

func TestClean(t *testing.T) {
	ok := map[string]string{"": ".", "/": ".", "a": "a", "/a/b/": "a/b", "a//b": "a/b", "./a": "a"}
	for in, want := range ok {
		if got, err := Clean(in); err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"..", "../x", "a/../../x", "a/..", `a\b`, "a\x00b"} {
		if got, err := Clean(bad); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Clean(%q) = %q, %v; want ErrInvalidPath", bad, got, err)
		}
	}
}

func TestEscapesAreRefused(t *testing.T) {
	d, data := newDir(t)
	// A symlink planted inside (for example by a game plugin) that points out.
	if err := os.Symlink("../secret.key", filepath.Join(data, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("..", filepath.Join(data, "up")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ReadFile("link", 0); err == nil {
		t.Error("read through an escaping symlink succeeded")
	}
	if _, err := d.ReadFile("up/secret.key", 0); err == nil {
		t.Error("read through an escaping directory symlink succeeded")
	}
	if err := d.WriteFile("up/evil", []byte("x")); err == nil {
		t.Error("write through an escaping symlink succeeded")
	}
	if _, err := d.ReadFile("../secret.key", 0); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("read with .. = %v", err)
	}
	if err := d.Delete("."); !errors.Is(err, ErrIsRoot) {
		t.Errorf("delete top folder = %v", err)
	}
	// The listing shows the links but does not resolve them.
	list, err := d.List("/")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || !list[0].IsSymlink {
		t.Errorf("unexpected listing: %+v", list)
	}
	// Deleting a link removes the link only.
	if err := d.Delete("link", "up"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(data), "secret.key")); err != nil {
		t.Error("deleting a symlink removed its target")
	}
}

func TestChunkedWrite(t *testing.T) {
	d, data := newDir(t)
	if _, err := d.WriteChunk("w/a.txt", 0, []byte("hello "), false); err != nil {
		t.Fatal(err)
	}
	// Not visible until the final chunk.
	if _, err := os.Stat(filepath.Join(data, "w/a.txt")); err == nil {
		t.Fatal("partial upload is visible")
	}
	if _, err := d.WriteChunk("w/a.txt", 3, []byte("x"), false); !errors.Is(err, ErrOffset) {
		t.Fatalf("wrong offset: %v", err)
	}
	if n, err := d.WriteChunk("w/a.txt", 6, []byte("world"), true); err != nil || n != 11 {
		t.Fatalf("final chunk: %d, %v", n, err)
	}
	got, err := d.ReadFile("w/a.txt", 0)
	if err != nil || string(got) != "hello world" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := d.WriteChunk("w/b", 5, []byte("x"), true); !errors.Is(err, ErrOffset) {
		t.Errorf("continuing a missing upload: %v", err)
	}
	if _, err := d.ReadFile("w/a.txt", 3); !errors.Is(err, ErrTooLarge) {
		t.Errorf("size limit: %v", err)
	}
}

func TestMoveAndList(t *testing.T) {
	d, _ := newDir(t)
	must(t, d.WriteFile("a.txt", []byte("a")))
	must(t, d.MakeDir("dir/sub"))
	must(t, d.Move("a.txt", "dir")) // into a folder
	if _, err := d.Stat("dir/a.txt"); err != nil {
		t.Fatal(err)
	}
	must(t, d.Move("dir/a.txt", "b.txt")) // rename
	if err := d.Move("dir", "dir/sub/x"); err == nil {
		t.Error("moved a folder into itself")
	}
	must(t, d.WriteFile("c.txt", nil))
	if err := d.Move("b.txt", "c.txt"); err == nil {
		t.Error("move overwrote an existing file")
	}
	list, err := d.List("")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "dir,b.txt,c.txt" {
		t.Errorf("order: %v", names)
	}
}

func TestZipRoundTripAndSlip(t *testing.T) {
	d, data := newDir(t)
	must(t, d.WriteFile("world/level.dat", []byte("level")))
	must(t, d.WriteFile("world/region/r.0.0.mca", bytes.Repeat([]byte("r"), 5000)))
	st, err := d.CreateZip([]string{"world"}, "backup.zip", false)
	if err != nil || st.Files != 2 {
		t.Fatalf("CreateZip: %+v, %v", st, err)
	}
	if _, err := d.Extract("backup.zip", "restored", DefaultLimits); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.ReadFile("restored/world/level.dat", 0); string(got) != "level" {
		t.Fatalf("restored %q", got)
	}

	// A malicious zip with ../ entries and an absolute path.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"../evil.txt", "/abs.txt", `..\win.txt`, "ok/file.txt"} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte("x"))
	}
	must(t, zw.Close())
	must(t, os.WriteFile(filepath.Join(data, "evil.zip"), buf.Bytes(), 0o644))
	if _, err := d.Extract("evil.zip", "out", DefaultLimits); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(data), "evil.txt")); err == nil {
		t.Fatal("zip slip wrote outside the data directory")
	}
	if _, err := d.Stat("out/ok/file.txt"); err != nil {
		t.Error("normal entry missing")
	}
	if _, err := d.Stat("out/abs.txt"); err != nil {
		t.Error("absolute entry should be placed under the destination")
	}
}

func TestExtractLimits(t *testing.T) {
	d, data := newDir(t)
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for i := range 3 {
		body := bytes.Repeat([]byte("z"), 1000)
		must(t, tw.WriteHeader(&tar.Header{Name: "f" + string(rune('a'+i)), Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}))
		_, _ = tw.Write(body)
	}
	must(t, tw.WriteHeader(&tar.Header{Name: "link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink}))
	must(t, tw.Close())
	must(t, os.WriteFile(filepath.Join(data, "a.tar"), buf.Bytes(), 0o644))

	if _, err := d.Extract("a.tar", "x", Limits{MaxBytes: 2500}); !errors.Is(err, ErrArchiveLimit) {
		t.Errorf("byte limit: %v", err)
	}
	if _, err := d.Extract("a.tar", "y", Limits{MaxFiles: 2}); !errors.Is(err, ErrArchiveLimit) {
		t.Errorf("file limit: %v", err)
	}
	st, err := d.Extract("a.tar", "z", DefaultLimits)
	if err != nil || st.Files != 3 {
		t.Fatalf("extract: %+v %v", st, err)
	}
	if _, err := os.Lstat(filepath.Join(data, "z/link")); err == nil {
		t.Error("symlink entry was extracted")
	}
}

func TestCopyTo(t *testing.T) {
	src, _ := newDir(t)
	dst, _ := newDir(t)
	must(t, src.WriteFile("a/b.txt", []byte("b")))
	must(t, src.WriteFile("c.txt", []byte("cc")))
	st, err := src.CopyTo(dst)
	if err != nil || st.Files != 2 || st.Bytes != 3 {
		t.Fatalf("CopyTo: %+v %v", st, err)
	}
	if got, _ := dst.ReadFile("a/b.txt", 0); string(got) != "b" {
		t.Error("copy missing")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A server update unpacks over the old files but keeps the config files.
func TestExtractKeepsListedFiles(t *testing.T) {
	d, data := newDir(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"server.properties": "motd=new", "bin/server": "v2", "allowlist.json": "[]"} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	must(t, zw.Close())
	must(t, os.WriteFile(filepath.Join(data, "u.zip"), buf.Bytes(), 0o644))
	must(t, d.WriteFile("srv/server.properties", []byte("motd=mine")))
	must(t, d.WriteFile("srv/bin/server", []byte("v1")))
	lim := DefaultLimits
	lim.Keep = []string{"server.properties", "allowlist.json"}
	st, err := d.Extract("u.zip", "srv", lim)
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 2 {
		t.Errorf("wrote %d files", st.Files)
	}
	for p, want := range map[string]string{"srv/server.properties": "motd=mine", "srv/bin/server": "v2", "srv/allowlist.json": "[]"} {
		if got, _ := d.ReadFile(p, 0); string(got) != want {
			t.Errorf("%s = %q, want %q", p, got, want)
		}
	}
}

func TestSearch(t *testing.T) {
	d, root := newDir(t)
	outside := t.TempDir()
	must(t, os.WriteFile(filepath.Join(outside, "config-secret.yml"), nil, 0o600))
	must(t, os.MkdirAll(filepath.Join(root, "a", "deep"), 0o700))
	for _, p := range []string{"a/deep/config.yml", "a/Config.txt", "zconfig", "other"} {
		must(t, os.WriteFile(filepath.Join(root, p), nil, 0o600))
	}
	must(t, os.Symlink(outside, filepath.Join(root, "link")))
	find := func(q string, n int) string {
		t.Helper()
		l, err := d.Search(context.Background(), q, n)
		must(t, err)
		var ps []string
		for _, i := range l {
			ps = append(ps, i.Path)
		}
		return strings.Join(ps, " ")
	}
	for _, tc := range []struct {
		q    string
		n    int
		want string
	}{
		{"CONFIG", 10, "zconfig a/Config.txt a/deep/config.yml"},
		{"config", 1, "zconfig"},
		{"deep/con", 10, "a/deep/config.yml"},
		{"nothing", 10, ""},
	} {
		if got := find(tc.q, tc.n); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.q, got, tc.want)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.Search(ctx, "config", 1); err == nil {
		t.Error("a cancelled search went on")
	}
}

func TestExtractFromFolder(t *testing.T) {
	d, data := newDir(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"1449/Linux/server", "1449/Linux/lib/a.so", "1449/Windows/server.exe", "1449/Linux2/no", "1449/Linux/../../../out"} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(name))
	}
	must(t, zw.Close())
	must(t, os.WriteFile(filepath.Join(data, "u.zip"), buf.Bytes(), 0o644))
	lim := DefaultLimits
	lim.From = "1449/Linux/"
	st, err := d.Extract("u.zip", ".", lim)
	if err != nil || st.Files != 2 {
		t.Fatalf("%+v %v", st, err)
	}
	must(t, d.SetExecutable("server"))
	if fi, err := os.Stat(filepath.Join(data, "server")); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("%v %v", fi, err)
	}
	must(t, os.Symlink("/etc/passwd", filepath.Join(data, "link")))
	for _, p := range []string{"link", "lib", "../x"} {
		if err := d.SetExecutable(p); err == nil {
			t.Errorf("%s was marked", p)
		}
	}
}
