// SPDX-License-Identifier: AGPL-3.0-or-later

package backupdisk

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const system = `{"path":"/dev/sda","type":"disk","size":34359738368,"fstype":null,"label":null,"uuid":null,"mountpoints":[null],"model":"QEMU HARDDISK","tran":null,"ro":false,"children":[
 {"path":"/dev/sda1","type":"part","size":33000000000,"fstype":"ext4","label":null,"uuid":"x","mountpoints":["/"],"model":null,"tran":null,"ro":false}]}`

const others = `{"path":"/dev/sr0","type":"rom","size":1073741312,"fstype":null,"mountpoints":[null],"ro":false},
{"path":"/dev/sdd","type":"disk","size":500000000000,"fstype":"LVM2_member","mountpoints":[null],"model":"Lonely LVM","ro":false},
{"path":"/dev/sde","type":"disk","size":500000000000,"fstype":null,"mountpoints":[null],"model":"Swap","ro":false,"children":[{"path":"/dev/sde1","type":"part","fstype":"swap","mountpoints":["[SWAP]"]}]},
{"path":"/dev/sdf","type":"disk","size":500000000000,"fstype":null,"mountpoints":[null],"model":"Locked","ro":false}`

const usb = `{"path":"/dev/sdb","type":"disk","size":1000204886016,"fstype":null,"label":null,"uuid":null,"mountpoints":[null],"model":"Elements\u001b[2J 25A3","tran":"usb","ro":false,"children":[
 {"path":"/dev/sdb1","type":"part","size":1000000000000,"fstype":"ntfs","label":"Photos","uuid":"AA","mountpoints":[null],"ro":false}]}`

const prepared = `{"path":"/dev/sdc","type":"disk","size":1000204886016,"fstype":"ext4","label":"hearthkeep","uuid":"0f8fad5b-d9cb-469f-a165-70867728950e","mountpoints":[null],"model":"Old friend","tran":"usb","ro":false}`

type machine struct {
	disks []string // answers of lsblk; the last one stays
	calls []string
	fail  string
}

func (m *machine) run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := name + " " + strings.Join(args, " ")
	if name == "lsblk" {
		d := m.disks[0]
		if len(m.disks) > 1 {
			m.disks = m.disks[1:]
		}
		return []byte(`{"blockdevices":[` + d + `]}`), nil
	}
	m.calls = append(m.calls, call)
	if m.fail != "" && strings.Contains(call, m.fail) {
		return nil, errors.New("no")
	}
	return nil, nil
}

func (m *machine) setup(t *testing.T, typed string) (*Setup, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	var out bytes.Buffer
	s := New(strings.NewReader(typed), &out)
	s.run, s.unitDir, s.mount = m.run, dir, filepath.Join(dir, "mnt")
	s.makeDir = func() error { m.calls = append(m.calls, "makeDir"); return nil }
	s.inUse = func(p string) error {
		if p == "/dev/sdf" {
			return errors.New("busy")
		}
		return nil
	}
	return s, &out
}

func TestPrepareErasesOnlyAfterTheWord(t *testing.T) {
	list := strings.Join([]string{system, others, usb}, ",")
	for _, typed := range []string{"", "\n", "2\n", "0\n", "x\n", "1\n", "1\n\n", "1\nyes\n", "1\nerase\n", "1\nerase sda\n"} {
		m := &machine{disks: []string{list}}
		s, _ := m.setup(t, typed)
		if err := s.Prepare(context.Background()); err == nil || len(m.calls) != 0 {
			t.Errorf("typed %q: %v, ran %v", typed, err, m.calls)
		}
	}
	m := &machine{disks: []string{list}}
	s, out := m.setup(t, "1\nerase sdb\n")
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	shown := out.String()
	if !strings.Contains(shown, "Elements[2J 25A3 (USB), 1.0 TB, sdb") || !strings.Contains(shown, "ntfs “Photos”") || strings.Contains(shown, "\x1b") {
		t.Fatalf("shown:\n%s", shown)
	}
	for _, d := range []string{"sda", "sdd", "sde", "sdf", "sr0"} {
		if strings.Contains(shown, d) {
			t.Errorf("%s is offered:\n%s", d, shown)
		}
	}
	calls := strings.Join(m.calls, "\n")
	for _, want := range []string{"wipefs --all --quiet /dev/sdb\nmkfs.ext4 -q -F -m 0 -L hearthkeep -U ", "systemctl enable --quiet mnt-hearthkeep.mount\nsystemctl start mnt-hearthkeep.mount\nmakeDir"} {
		if !strings.Contains(calls, want) {
			t.Errorf("missing %q in\n%s", want, calls)
		}
	}
	unit, err := os.ReadFile(filepath.Join(s.unitDir, unitName))
	if err != nil || !strings.Contains(string(unit), "noexec,nosuid,nodev") || strings.Contains(string(unit), "multi-user") {
		t.Fatalf("unit: %s %v", unit, err)
	}
}

func TestPrepareNoticesSwappedDisks(t *testing.T) {
	other := strings.Replace(usb, "1000204886016", "2000204886016", 1)
	m := &machine{disks: []string{usb, other}}
	s, _ := m.setup(t, "1\nerase sdb\n")
	if err := s.Prepare(context.Background()); err == nil || len(m.calls) != 0 {
		t.Fatalf("%v, ran %v", err, m.calls)
	}
}

func TestPrepareKeepsAPreparedDisk(t *testing.T) {
	m := &machine{disks: []string{prepared}}
	s, out := m.setup(t, "1\n")
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := strings.Join(m.calls, "\n")
	if strings.Contains(calls, "mkfs") || strings.Contains(calls, "wipefs") || !strings.Contains(out.String(), "They stay as they are") {
		t.Fatalf("ran\n%s\nshown\n%s", calls, out)
	}
	unit, _ := os.ReadFile(filepath.Join(s.unitDir, unitName))
	if !strings.Contains(string(unit), "What=/dev/disk/by-uuid/0f8fad5b-d9cb-469f-a165-70867728950e\n") ||
		!strings.Contains(string(unit), `WantedBy=dev-disk-by\x2duuid-0f8fad5b\x2dd9cb\x2d469f\x2da165\x2d70867728950e.device`) {
		t.Fatalf("unit:\n%s", unit)
	}

	m.fail = "disable --now"
	if err := s.Remove(context.Background()); err == nil {
		t.Fatal("removed a busy disk")
	}
	m.fail = ""
	if err := s.Remove(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.unitDir, unitName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestPrepareWithoutADisk(t *testing.T) {
	m := &machine{disks: []string{system}}
	s, _ := m.setup(t, "1\n")
	if err := s.Prepare(context.Background()); err == nil || len(m.calls) != 0 {
		t.Fatalf("%v, ran %v", err, m.calls)
	}
}

// The panel's user can write in the folder, so a link there must not make
// root give away other files.
func TestOwnCopiesFollowsNoLinks(t *testing.T) {
	disk, out := t.TempDir(), t.TempDir()
	root, err := os.OpenRoot(disk)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	uid, gid := os.Getuid(), os.Getgid()
	if err := ownCopies(root, uid, gid); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(disk, "copies", "link")); err != nil {
		t.Fatal(err)
	}
	if err := ownCopies(root, uid, gid); err != nil {
		t.Fatalf("again, with a link inside: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(disk, "copies")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(disk, "copies")); err != nil {
		t.Fatal(err)
	}
	if err := ownCopies(root, uid, gid); err == nil {
		t.Fatal("followed a link")
	}
}
