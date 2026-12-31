// SPDX-License-Identifier: AGPL-3.0-or-later

// Package rbac defines the panel's permissions and works out what a user
// may do. A role is a set of permissions; a grant gives a user a role on
// one server or on all servers. Administrators may do everything.
package rbac

import (
	"slices"
	"sort"
)

// Perm is a permission name.
type Perm string

// Server permissions. A grant on one server gives them for that server; a
// grant on all servers gives them everywhere.
const (
	View           Perm = "instance.view"
	ConsoleRead    Perm = "console.read"
	ConsoleWrite   Perm = "console.write"
	Power          Perm = "power"
	FilesRead      Perm = "files.read"
	FilesWrite     Perm = "files.write"
	Backups        Perm = "backups"
	Schedule       Perm = "schedule"
	Settings       Perm = "settings"
	Gamerules      Perm = "gamerules"
	Friends        Perm = "friends"
	Performance    Perm = "performance"
	Racing         Perm = "racing"
	Seasons        Perm = "seasons"
	Memories       Perm = "memories"
	Tunnels        Perm = "tunnels"
	Memory         Perm = "memory"
	InstanceManage Perm = "instance.manage"
)

// CreateInstances lets a user create servers. It only counts in a grant
// on all servers. The creator is made Manager of the new server.
const CreateInstances Perm = "instances.create"

// Info describes a permission for the UI.
type Info struct {
	Name        Perm   `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	// GlobalOnly permissions only count in grants on all servers.
	GlobalOnly bool `json:"globalOnly"`
}

// All lists every permission in display order.
var All = []Info{
	{View, "See the server", "Status, players, graphs and network details.", false},
	{ConsoleRead, "Read the console", "Live console output and history.", false},
	{ConsoleWrite, "Send console commands", "Includes commands that give players operator rights.", false},
	{Power, "Start and stop", "Start, stop, restart and kill.", false},
	{FilesRead, "Read files", "Browse and download files, also over SFTP.", false},
	{FilesWrite, "Change files", "Edit, upload and delete files, also over SFTP. Mods and plugins can run any code inside the server's container.", false},
	{Backups, "Backups", "Create, download and restore backups.", false},
	{Schedule, "Schedule", "Create and change scheduled tasks.", false},
	{Settings, "Settings", "Change settings and ports.", false},
	{Gamerules, "Game rules", "Change Minecraft's game rules, such as keeping items after a death.", false},
	{Friends, "Friends", "Answer people who ask to join, and hide players from the leaderboards.", false},
	{Performance, "Performance", "Look for the cause of lag, make the world in advance, and turn the live map on or off.", false},
	{Racing, "Racing", "Plan race weekends, correct results and run championships.", false},
	{Seasons, "Seasons", "End a season and start a fresh world, and download or delete old worlds.", false},
	{Memories, "Add memories", "Add photos and stories to the timeline, and change their own.", false},
	{Tunnels, "Friends from anywhere", "Let people join over the internet through playit.gg, or stop it.", false},
	{Memory, "Memory advice", "Follow or undo the panel's suggestions for how much memory a server gets.", false},
	{InstanceManage, "Manage the server", "Install, update, rename, clone and delete.", false},
	{CreateInstances, "Create servers", "Create new servers; the creator can manage them.", true},
}

// Known reports whether p is a permission.
func Known(p Perm) bool {
	return slices.ContainsFunc(All, func(i Info) bool { return i.Name == p })
}

// InstancePerms are the permissions that apply to a server.
func InstancePerms() []Perm {
	var out []Perm
	for _, i := range All {
		if !i.GlobalOnly {
			out = append(out, i.Name)
		}
	}
	return out
}

// Grant is one role given to a user, flattened to its permissions.
type Grant struct {
	// InstanceID is empty for a grant on all servers.
	InstanceID string
	Perms      []Perm
}

// ManagerRole is the built-in role given to a non-admin on a server they
// create. Built-in roles cannot be renamed.
const ManagerRole = "Manager"

// Set is what a user may do.
type Set struct {
	Admin bool
	// Global permissions apply to every server.
	Global map[Perm]bool
	// PerInstance holds permissions on single servers.
	PerInstance map[string]map[Perm]bool
}

// Resolve combines a user's grants.
func Resolve(admin bool, grants []Grant) *Set {
	s := &Set{Admin: admin, Global: map[Perm]bool{}, PerInstance: map[string]map[Perm]bool{}}
	for _, g := range grants {
		for _, p := range g.Perms {
			if g.InstanceID == "" {
				s.Global[p] = true
				continue
			}
			if Known(p) && !IsGlobalOnly(p) {
				if s.PerInstance[g.InstanceID] == nil {
					s.PerInstance[g.InstanceID] = map[Perm]bool{}
				}
				s.PerInstance[g.InstanceID][p] = true
			}
		}
	}
	return s
}

// IsGlobalOnly reports whether p only counts in grants on all servers.
func IsGlobalOnly(p Perm) bool {
	for _, i := range All {
		if i.Name == p {
			return i.GlobalOnly
		}
	}
	return false
}

// Can reports whether the user has p on a server ("" for panel-wide).
// Every server permission implies seeing the server.
func (s *Set) Can(instanceID string, p Perm) bool {
	if s == nil {
		return false
	}
	if s.Admin || s.Global[p] {
		return true
	}
	if instanceID == "" {
		return false
	}
	m := s.PerInstance[instanceID]
	if m[p] {
		return true
	}
	if p == View {
		for q := range m {
			if q != View {
				return true
			}
		}
		for q := range s.Global {
			if !IsGlobalOnly(q) {
				return true
			}
		}
	}
	return false
}

// On lists the user's permissions on a server, sorted.
func (s *Set) On(instanceID string) []Perm {
	var out []Perm
	for _, p := range InstancePerms() {
		if s.Can(instanceID, p) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// SeesAllInstances reports whether the user can see every server.
func (s *Set) SeesAllInstances() bool {
	if s == nil {
		return false
	}
	if s.Admin {
		return true
	}
	for q := range s.Global {
		if !IsGlobalOnly(q) {
			return true
		}
	}
	return false
}

// Panel lists the permissions the user holds on every server, plus
// panel-wide ones, sorted. Admins hold all of them.
func (s *Set) Panel() []Perm {
	var out []Perm
	if s == nil {
		return out
	}
	for _, i := range All {
		if s.Admin || s.Global[i.Name] {
			out = append(out, i.Name)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
