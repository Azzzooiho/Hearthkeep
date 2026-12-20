// SPDX-License-Identifier: AGPL-3.0-or-later

package rbac

import (
	"slices"
	"testing"
)

func TestResolve(t *testing.T) {
	s := Resolve(false, []Grant{
		{InstanceID: "a", Perms: []Perm{ConsoleRead, Power}},
		{InstanceID: "b", Perms: []Perm{View}},
		// instances.create only counts on all servers.
		{InstanceID: "b", Perms: []Perm{CreateInstances}},
		{InstanceID: "", Perms: []Perm{Backups}},
	})
	cases := []struct {
		inst string
		p    Perm
		want bool
	}{
		{"a", Power, true},
		{"a", View, true}, // implied by any server permission
		{"a", FilesWrite, false},
		{"b", View, true},
		{"b", Power, false},
		{"c", Backups, true}, // global grant
		{"c", View, true},    // implied by the global grant
		{"c", Power, false},
		{"", CreateInstances, false},
		{"b", CreateInstances, false},
	}
	for _, c := range cases {
		if got := s.Can(c.inst, c.p); got != c.want {
			t.Errorf("Can(%q, %s) = %v, want %v", c.inst, c.p, got, c.want)
		}
	}
	if !s.SeesAllInstances() {
		t.Error("a global server permission should show all servers")
	}
	if got := s.On("a"); !slices.Equal(got, []Perm{Backups, ConsoleRead, View, Power}) {
		t.Errorf("On(a) = %v", got)
	}
}

func TestAdminAndNobody(t *testing.T) {
	a := Resolve(true, nil)
	for _, i := range All {
		if !a.Can("x", i.Name) || !a.Can("", i.Name) {
			t.Errorf("admin lacks %s", i.Name)
		}
	}
	n := Resolve(false, nil)
	if n.Can("x", View) || n.SeesAllInstances() || len(n.On("x")) != 0 {
		t.Error("a user without grants can do something")
	}
	var nilSet *Set
	if nilSet.Can("x", View) {
		t.Error("nil set allows")
	}
	c := Resolve(false, []Grant{{Perms: []Perm{CreateInstances}}})
	if !c.Can("", CreateInstances) || c.SeesAllInstances() {
		t.Error("server creators create but do not see other servers")
	}
}
