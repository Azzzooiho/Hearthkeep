// SPDX-License-Identifier: AGPL-3.0-or-later

package sftpd

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type fakeAuth struct {
	mu       sync.Mutex
	folders  []Folder
	disabled bool
}

func (a *fakeAuth) Login(_ context.Context, user, pass, _ string) (int64, bool, error) {
	switch {
	case user == "alice" && pass == "correct horse battery":
		return 1, false, nil
	case user == "bob" && pass == "bobs long password":
		return 2, true, nil // bob uses two-step login
	}
	return 0, false, errors.New("wrong username or password")
}

func (a *fakeAuth) SecondFactor(_ context.Context, uid int64, _, code, _ string) error {
	if uid == 2 && code == "123456" {
		return nil
	}
	return errors.New("wrong code")
}

func (a *fakeAuth) Folders(context.Context, int64) ([]Folder, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.disabled {
		return nil, errors.New("account disabled")
	}
	return slices.Clone(a.folders), nil
}

type env struct {
	data   string
	auth   *fakeAuth
	addr   string
	server *Server
}

func start(t *testing.T) *env {
	t.Helper()
	data := t.TempDir()
	for _, id := range []string{"srv1", "srv2"} {
		if err := os.MkdirAll(filepath.Join(data, id), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	a := &fakeAuth{folders: []Folder{
		{Name: "Survival", InstanceID: "srv1", Write: true},
		{Name: "Creative/Test", InstanceID: "srv2"},
	}}
	s, err := New(Options{
		HostKeyFile: filepath.Join(t.TempDir(), "key"),
		DataDir:     func(id string) (string, error) { return filepath.Join(data, id), nil },
		Auth:        a,
		Log:         slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = s.Serve(ctx, ln)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return &env{data: data, auth: a, addr: ln.Addr().String(), server: s}
}

func (e *env) dial(t *testing.T, user, pass string, more ...ssh.AuthMethod) (*sftp.Client, error) {
	t.Helper()
	var hostKey ssh.PublicKey
	conn, err := ssh.Dial("tcp", e.addr, &ssh.ClientConfig{
		User: user, Auth: append([]ssh.AuthMethod{ssh.Password(pass)}, more...),
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			hostKey = k
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	if got := ssh.FingerprintSHA256(hostKey); got != e.server.Fingerprint() {
		t.Fatalf("host key %s, server says %s", got, e.server.Fingerprint())
	}
	c, err := sftp.NewClient(conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	t.Cleanup(func() {
		_ = c.Close()
		_ = conn.Close()
	})
	return c, nil
}

func names(t *testing.T, c *sftp.Client, dir string) []string {
	t.Helper()
	fis, err := c.ReadDir(dir)
	if err != nil {
		t.Fatalf("list %s: %v", dir, err)
	}
	var out []string
	for _, fi := range fis {
		out = append(out, fi.Name())
	}
	return out
}

func TestSFTP(t *testing.T) {
	e := start(t)
	if _, err := e.dial(t, "alice", "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
	c, err := e.dial(t, "alice", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}

	// One folder per server; names are made safe.
	if got := names(t, c, "/"); !slices.Equal(got, []string{"Creative_Test", "Survival"}) {
		t.Fatalf("root: %v", got)
	}

	// Upload, read back, rename, list.
	w, err := c.Create("/Survival/server.properties")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("motd=hello\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := c.Mkdir("/Survival/world"); err != nil {
		t.Fatal(err)
	}
	if err := c.Rename("/Survival/server.properties", "/Survival/world/copy.properties"); err != nil {
		t.Fatal(err)
	}
	r, err := c.Open("/Survival/world/copy.properties")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if string(b) != "motd=hello\n" {
		t.Fatalf("read back %q", b)
	}
	if got, _ := os.ReadFile(filepath.Join(e.data, "srv1", "world", "copy.properties")); string(got) != "motd=hello\n" {
		t.Fatalf("on disk %q", got)
	}
	if st, err := c.Stat("/Survival"); err != nil || !st.IsDir() || st.Name() != "Survival" {
		t.Fatalf("stat folder: %v %v", st, err)
	}

	// The read-only server: reading works, changes do not.
	if err := os.WriteFile(filepath.Join(e.data, "srv2", "level.dat"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := names(t, c, "/Creative_Test"); !slices.Equal(got, []string{"level.dat"}) {
		t.Fatalf("read-only listing: %v", got)
	}
	if _, err := c.Create("/Creative_Test/new.txt"); err == nil {
		t.Fatal("wrote to a read-only server")
	}
	if err := c.Remove("/Creative_Test/level.dat"); err == nil {
		t.Fatal("deleted on a read-only server")
	}

	// Nothing at the top level can change, and nothing moves between servers.
	if err := c.Mkdir("/Other"); err == nil {
		t.Fatal("made a folder at the top level")
	}
	if err := c.RemoveDirectory("/Survival"); err == nil {
		t.Fatal("removed a server folder")
	}
	if err := c.Rename("/Survival/world/copy.properties", "/Creative_Test/copy.properties"); err == nil {
		t.Fatal("moved a file to another server")
	}
	if _, err := c.Open("/Missing/file"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unknown folder: %v", err)
	}

	// No way out: "..", absolute links and symbolic links stay inside.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(e.data, "srv1", "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Open("/Survival/link"); err == nil {
		t.Fatal("followed a symbolic link out of the server folder")
	}
	if _, err := c.Open("/Survival/../../" + outside); err == nil {
		t.Fatal("escaped with ..")
	}
	if err := c.Symlink("/etc/passwd", "/Survival/passwd"); err == nil {
		t.Fatal("made a symbolic link")
	}

	// Losing access ends it within the cache time.
	e.auth.mu.Lock()
	e.auth.disabled = true
	e.auth.mu.Unlock()
	c2, err := e.dial(t, "alice", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c2.ReadDir("/"); err == nil {
		t.Fatal("a disabled user can still list")
	}
}

func TestSFTPTwoStepLogin(t *testing.T) {
	e := start(t)
	code := func(c string) ssh.AuthMethod {
		return ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			if len(questions) != 1 {
				return nil, errors.New("expected one question")
			}
			return []string{c}, nil
		})
	}
	if _, err := e.dial(t, "bob", "bobs long password"); err == nil {
		t.Fatal("password alone signed in an account with two-step login")
	}
	if _, err := e.dial(t, "bob", "bobs long password", code("000000")); err == nil {
		t.Fatal("a wrong code was accepted")
	}
	c, err := e.dial(t, "bob", "bobs long password", code("123456"))
	if err != nil {
		t.Fatalf("password and code: %v", err)
	}
	if _, err := c.ReadDir("/"); err != nil {
		t.Fatal(err)
	}
}

func TestHostKeyIsKept(t *testing.T) {
	file := filepath.Join(t.TempDir(), "key")
	o := Options{HostKeyFile: file, DataDir: func(string) (string, error) { return "", nil }, Auth: &fakeAuth{}}
	a, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	if a.Fingerprint() != b.Fingerprint() {
		t.Fatal("host key changed between starts")
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o600 {
		t.Fatalf("host key mode %v", st.Mode().Perm())
	}
}
