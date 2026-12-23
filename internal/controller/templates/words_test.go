// SPDX-License-Identifier: AGPL-3.0-or-later

package templates_test

import (
	"encoding/json"
	"flag"
	"os"
	"slices"
	"testing"

	builtinbundles "github.com/azzzooiho/hearthkeep/bundles"
	"github.com/azzzooiho/hearthkeep/internal/controller/bundles"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	builtin "github.com/azzzooiho/hearthkeep/templates"
)

var update = flag.Bool("update", false, "write the list of texts again")

// TestWordList keeps the list of the built-in games' texts, which
// translators work from, up to date. Rewrite it with -update.
func TestWordList(t *testing.T) {
	const file = "../../../web/src/locales/templates.json"
	reg, err := templates.Load(builtin.FS(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	add := func(texts ...string) {
		for _, s := range texts {
			if s != "" {
				set[s] = true
			}
		}
	}
	for _, p := range templates.CommonProblems {
		add(p.Title, p.Fix)
	}
	for _, tpl := range reg.All() {
		add(tpl.Summary, tpl.Description)
		if tpl.Upload != nil {
			add(tpl.Upload.Instructions)
		}
		for _, p := range tpl.Ports {
			add(p.Label, p.Description)
		}
		for i := range tpl.Settings {
			s := &tpl.Settings[i]
			add(s.Label, s.Group, s.Help)
			for _, o := range slices.Concat(s.Options, s.Suggestions) {
				add(o.Label, o.Description)
			}
		}
		for _, s := range tpl.Lifecycle.Stages {
			add(s.Label)
		}
		for _, p := range tpl.Problems {
			add(p.Title, p.Fix)
		}
	}
	sets, err := bundles.Load(builtinbundles.FS())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range sets {
		add(b.Name, b.Summary)
		for _, p := range b.Plugins {
			add(p.Help)
		}
	}
	list := make([]string, 0, len(set))
	for s := range set {
		list = append(list, s)
	}
	slices.Sort(list)
	want, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if *update {
		if err := os.WriteFile(file, want, 0o644); err != nil { //nolint:gosec // a source file
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != string(want) {
		t.Errorf("%s is out of date (%v); run: go test ./internal/controller/templates -run TestWordList -update", file, err)
	}
}
