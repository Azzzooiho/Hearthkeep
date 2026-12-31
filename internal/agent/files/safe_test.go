// SPDX-License-Identifier: AGPL-3.0-or-later

package files

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A plugin can leave a pipe or a socket where a file is expected.
func TestNothingWaitsForAPipe(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir) // socket paths must be short
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: "socket"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if err := os.WriteFile(filepath.Join(dir, "real.txt"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	for name, do := range map[string]func() error{
		"read":        func() error { _, err := d.ReadFile("pipe.zip", 0); return err },
		"read socket": func() error { _, err := d.ReadFile("socket", 0); return err },
		"list":        func() error { _, err := d.List("pipe.zip"); return err },
		"unpack":      func() error { _, err := d.Extract("pipe.zip", "x", DefaultLimits); return err },
		"backup":      func() error { _, err := d.FS().Open("pipe.zip"); return err },
		"write":       func() error { _, err := OpenRegular(d.root, "pipe.zip", os.O_WRONLY|os.O_TRUNC, 0o644); return err },
	} {
		done := make(chan error, 1)
		go func() { done <- do() }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: accepted", name)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: waits for ever", name)
		}
	}
	if b, err := fs.ReadFile(d.FS(), "real.txt"); err != nil || string(b) != "hi" {
		t.Errorf("a real file: %q, %v", b, err)
	}
	if st, err := d.CreateZip([]string{"."}, "all.zip", true); err != nil || st.Files != 1 {
		t.Errorf("packing: %+v, %v", st, err)
	}
}

func TestRoomKeepsAReserve(t *testing.T) {
	const gb = 1 << 30
	free := uint64(3 * gb)
	r := &Room{stat: func(string) (uint64, uint64, error) { return 100 * gb, free, nil }}
	looks := 0
	inner := r.stat
	r.stat = func(d string) (uint64, uint64, error) { looks++; return inner(d) }
	if err := r.Take(10); err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		if err := r.Take(1000); err != nil {
			t.Fatal(err)
		}
	}
	if looks != 1 {
		t.Errorf("looked %d times for 1 MB", looks)
	}
	if err := r.Take(gb + 1); !errors.Is(err, ErrDiskFull) {
		t.Errorf("into the reserve: %v", err)
	}
	free = 2*gb + 5
	if err := r.Take(checkEvery); !errors.Is(err, ErrDiskFull) {
		t.Errorf("the disk filled up meanwhile: %v", err)
	}
	small := &Room{stat: func(string) (uint64, uint64, error) { return 10 * gb, gb, nil }}
	if err := small.Take(100 << 20); err != nil {
		t.Errorf("small disk: %v", err)
	}
	if err := small.Take(700 << 20); !errors.Is(err, ErrDiskFull) {
		t.Errorf("small disk, into its reserve: %v", err)
	}
}

func TestUnpackingStopsBeforeTheDiskIsFull(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, err := zw.Create("big")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(w, strings.NewReader(strings.Repeat("0", 1<<20)))
	_ = zw.Close()
	free := uint64(2<<30 + 10<<10) // less than one piece above the reserve
	c := &counter{room: &Room{stat: func(string) (uint64, uint64, error) { return 100 << 30, free, nil }}}
	zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	if err := d.writeEntry("big", rc, 0o644, c); !errors.Is(err, ErrDiskFull) {
		t.Fatalf("got %v", err)
	}
}
