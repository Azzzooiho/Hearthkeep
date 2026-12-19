// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func (p *testPanel) startSFTP() string {
	p.t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		p.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = p.app.sftp.Serve(ctx, ln)
		close(done)
	}()
	p.t.Cleanup(func() {
		cancel()
		<-done
	})
	return ln.Addr().String()
}

func sftpDial(t *testing.T, addr, user, pass string) (*sftp.Client, error) {
	t.Helper()
	conn, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User: user, Auth: []ssh.AuthMethod{ssh.Password(pass)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // test server
		Timeout:         5 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	c, err := sftp.NewClient(conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	t.Cleanup(func() { _ = c.Close(); _ = conn.Close() })
	return c, nil
}

func dirNames(t *testing.T, c *sftp.Client, dir string) []string {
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

func TestSFTPUsesPanelAccounts(t *testing.T) {
	admin := adminPanel(t)
	a := admin.newInstance("Alpha")
	admin.newInstance("Beta")
	addr := admin.startSFTP()

	info := admin.mustDo(200, "GET", "/api/v1/sftp", nil)
	if info["enabled"] != true || info["port"] != 2022.0 || info["username"] != "admin" || info["fingerprint"] == "" {
		t.Fatalf("sftp info: %v", info)
	}

	if _, err := sftpDial(t, addr, "admin", "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
	ac, err := sftpDial(t, addr, "admin", "a-long-password")
	if err != nil {
		t.Fatal(err)
	}
	if got := dirNames(t, ac, "/"); !slices.Equal(got, []string{"Alpha", "Beta"}) {
		t.Fatalf("admin sees %v", got)
	}
	w, err := ac.Create("/Alpha/ops.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("[]"))
	_ = w.Close()
	// The file manager sees what SFTP wrote.
	if out := admin.mustDo(200, "GET", "/api/v1/instances/"+a+"/files/text?path=ops.json", nil); out["content"] != "[]" {
		t.Fatalf("via the panel: %v", out)
	}

	// An Operator reads files but can't change them, and sees only Alpha.
	admin.invite(map[string]any{"roleId": admin.roleID("Operator"), "instanceId": a}, "sam")
	sc, err := sftpDial(t, addr, "sam", "friend-password")
	if err != nil {
		t.Fatal(err)
	}
	if got := dirNames(t, sc, "/"); !slices.Equal(got, []string{"Alpha"}) {
		t.Fatalf("operator sees %v", got)
	}
	r, err := sc.Open("/Alpha/ops.json")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if string(b) != "[]" {
		t.Fatalf("read %q", b)
	}
	if _, err := sc.Create("/Alpha/evil.jar"); err == nil {
		t.Fatal("an operator wrote a file")
	}

	// Taking the access away ends it within seconds, on the open connection.
	grants := admin.mustDo(200, "GET", "/api/v1/instances/"+a+"/grants", nil)["grants"].([]any)
	gid := int64(grants[0].(map[string]any)["id"].(float64))
	admin.mustDo(204, "DELETE", fmt.Sprintf("/api/v1/grants/%d", gid), nil)
	deadline := time.Now().Add(10 * time.Second)
	for {
		fis, err := sc.ReadDir("/")
		if err == nil && len(fis) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("access not withdrawn: %v %v", fis, err)
		}
		time.Sleep(250 * time.Millisecond)
	}
}
