// SPDX-License-Identifier: AGPL-3.0-or-later

package container

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
)

func TestHostPath(t *testing.T) {
	ms := []container.MountPoint{
		{Source: "/srv/hk/data", Destination: "/var/lib/hearthkeep"},
		{Source: "/big/instances", Destination: "/var/lib/hearthkeep/instances"},
		{Source: "/run/docker.sock", Destination: "/var/run/docker.sock"},
	}
	for p, want := range map[string]string{
		"/var/lib/hearthkeep":              "/srv/hk/data",
		"/var/lib/hearthkeep/steam/a":      "/srv/hk/data/steam/a",
		"/var/lib/hearthkeep/instances/ab": "/big/instances/ab",
		"/var/lib/hearthkeep-other":        "",
		"/etc/hearthkeep":                  "",
	} {
		got, err := hostPath(ms, p)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("hostPath(%s) = %q, %v; want %q", p, got, err, want)
		}
	}
}

func TestMountinfo(t *testing.T) {
	id := strings.Repeat("ab", 32)
	f := filepath.Join(t.TempDir(), "mountinfo")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(f, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &Self{mountinfo: f}
	write("1 2 8:1 /srv/data /var/lib/hearthkeep rw - ext4 /dev/sda1 rw\n" +
		"3 2 8:1 /var/lib/docker/containers/" + id + "/hostname /etc/hostname rw - ext4 /dev/sda1 rw\n" +
		"4 2 8:1 /mnt/hearthkeep /mnt/hearthkeep rw - ext4 /dev/sda1 rw\n")
	if got, err := s.id(); err != nil || got != id {
		t.Errorf("id = %q, %v", got, err)
	}
	if s.OwnDisk("/mnt/hearthkeep") {
		t.Error("a folder of the system disk counts as a backup disk")
	}
	write("4 2 8:1 /mnt/hearthkeep /mnt/hearthkeep rw - ext4 /dev/sda1 rw\n5 4 8:17 / /mnt/hearthkeep rw - ext4 /dev/sdb1 rw\n")
	if !s.OwnDisk("/mnt/hearthkeep") {
		t.Error("a disk is not recognised")
	}
	if _, err := s.id(); err == nil {
		t.Error("found a container where there is none")
	}
}

func TestPickUser(t *testing.T) {
	dir := t.TempDir()
	me, group := os.Getuid(), os.Getgid()
	uid, gid, err := pickUser(dir, "", "")
	wantU, wantG := me, group
	if me == 0 {
		wantU = defaultID
	}
	if group == 0 {
		wantG = wantU
	}
	if err != nil || uid != wantU || gid != wantG {
		t.Errorf("pickUser = %d:%d, %v; want %d:%d", uid, gid, err, wantU, wantG)
	}
	for _, bad := range []string{"0", "-1", "root"} {
		if _, _, err := pickUser(dir, bad, ""); err == nil {
			t.Errorf("PUID %q was accepted", bad)
		}
	}
	if me != 0 {
		if _, _, err := pickUser(dir, "4242", ""); err == nil {
			t.Error("accepted a user who does not own the data")
		}
	}
	if _, _, err := pickUser(filepath.Join(dir, "none"), "", ""); err == nil {
		t.Error("accepted a missing folder")
	}
}

func TestOwnSettings(t *testing.T) {
	c := ownSettings(container.Config{
		Hostname: "abc", Image: "x:latest", Env: []string{"PATH=/bin", "TZ=Europe/Paris"}, Cmd: []string{"serve"}, Entrypoint: []string{"/mine"},
		Labels: map[string]string{"version": "1", "mine": "yes"}, Healthcheck: &container.HealthConfig{},
	}, imageDefaults{Env: []string{"PATH=/bin"}, Cmd: []string{"serve"}, Entrypoint: []string{"/usr/bin/hearthkeep"}, Labels: map[string]string{"version": "1"}})
	if !slices.Equal(c.Env, []string{"TZ=Europe/Paris"}) || c.Cmd != nil || !slices.Equal(c.Entrypoint, []string{"/mine"}) ||
		len(c.Labels) != 1 || c.Labels["mine"] != "yes" || c.Hostname != "" || c.Healthcheck != nil || c.Image != "x:latest" {
		t.Errorf("%+v", c)
	}
}

func TestReadRef(t *testing.T) {
	f := filepath.Join(t.TempDir(), "ref")
	digest := "@sha256:" + strings.Repeat("0a", 32)
	for ref, ok := range map[string]bool{
		"ghcr.io/azzzooiho/hearthkeep" + digest:   true,
		"127.0.0.1:5000/test/hearthkeep" + digest: true,
		"ghcr.io/azzzooiho/hearthkeep:latest":     false,
		"ghcr.io/a/b" + digest + "\nmore":         false,
		"":                                        false,
	} {
		if err := os.WriteFile(f, []byte(ref+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readRef(f); (err == nil) != ok {
			t.Errorf("readRef(%q): %v", ref, err)
		}
	}
}

func TestComposeID(t *testing.T) {
	was, now := imageIDs{"old-all", "old-machine"}, imageIDs{"new-all", "new-machine"}
	for name, c := range map[string]struct {
		label    string
		was, now imageIDs
		want     string
	}{
		"Compose 2":      {"old-all", was, now, "new-all"},
		"Compose 5":      {"old-machine", was, now, "new-machine"},
		"only one ID":    {"old", imageIDs{"old", "old"}, imageIDs{"new", "new"}, "new"},
		"an older label": {"older", was, now, "new-machine"},
	} {
		if got := composeID(c.label, c.was, c.now); got != c.want {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}
