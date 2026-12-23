// SPDX-License-Identifier: AGPL-3.0-or-later

// Package gamerules knows Minecraft's game rules: their groups and standard
// values. Which rules a server has is never taken from here but from its
// own world, because names and rules change between versions.
package gamerules

import (
	_ "embed"
	"encoding/json"
)

// Groups of rules, in display order.
const (
	Players = "players"
	Mobs    = "mobs"
	World   = "world"
	Drops   = "drops"
	Chat    = "chat"
	// Other holds rules the panel does not know yet.
	Other = "other"
)

// Rule is what the panel knows about a rule.
type Rule struct {
	Name  string `json:"name"`
	Group string `json:"group"`
	// Default is the value in a fresh world: a bool or a whole number.
	Default any `json:"default"`
	// Words names the rule whose description fits this one, when it is
	// an older name of the same rule.
	Words string `json:"words"`
	// Order is its place in the list.
	Order int `json:"-"`
}

// rules.json was made from fresh worlds of the official servers 1.19.4,
// 1.21.4, 1.21.11 and 26.4.1, run on 2026-12-22. Up to 1.21.10 names are
// like keepInventory, from 1.21.11 on like keep_inventory. No name had two
// standard values.
//
//go:embed rules.json
var data []byte

var known = func() map[string]Rule {
	var list []Rule
	if err := json.Unmarshal(data, &list); err != nil {
		panic("gamerules: " + err.Error())
	}
	m := make(map[string]Rule, len(list))
	for i, r := range list {
		r.Order = i
		if f, ok := r.Default.(float64); ok {
			r.Default = int64(f)
		}
		if r.Words == "" {
			r.Words = r.Name
		}
		m[r.Name] = r
	}
	return m
}()

// Lookup returns what is known about a rule.
func Lookup(name string) (Rule, bool) {
	r, ok := known[name]
	return r, ok
}

// All returns every known rule by name.
func All() map[string]Rule { return known }
