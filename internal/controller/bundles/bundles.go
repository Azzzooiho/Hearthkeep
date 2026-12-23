// SPDX-License-Identifier: AGPL-3.0-or-later

// Package bundles reads plugin bundles: sets of plugins that go together.
package bundles

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Bundle is a set of plugins.
type Bundle struct {
	ID      string   `yaml:"id"`
	Name    string   `yaml:"name"`
	Order   int      `yaml:"order"`
	Summary string   `yaml:"summary"`
	Flavors []string `yaml:"flavors"`
	Plugins []Plugin `yaml:"plugins"`
}

// Plugin is one plugin of a bundle.
type Plugin struct {
	Source  string `yaml:"source"`
	Project string `yaml:"project"`
	Name    string `yaml:"name"`
	// Help says in a sentence or two what it does.
	Help string `yaml:"help"`
	// Similar are names of other plugins that do the same job.
	Similar []string `yaml:"similar"`
	// Data are the folders, next to the plugins, where it keeps its data.
	Data   []string `yaml:"data"`
	Config *Config  `yaml:"config"`
}

// Config is a settings file written before a plugin runs for the first
// time. The plugin must add the settings that are left out by itself.
type Config struct {
	File string `yaml:"file"`
	Text string `yaml:"text"`
}

var idRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`)

// Load reads all bundles, in display order.
func Load(fsys fs.FS) ([]Bundle, error) {
	names, err := fs.Glob(fsys, "*.yaml")
	if err != nil {
		return nil, err
	}
	var out []Bundle
	for _, n := range names {
		f, err := fsys.Open(n)
		if err != nil {
			return nil, err
		}
		dec := yaml.NewDecoder(f)
		dec.KnownFields(true)
		var b Bundle
		err = dec.Decode(&b)
		_ = f.Close()
		if err == nil {
			err = b.check(strings.TrimSuffix(n, ".yaml"))
		}
		if err != nil {
			return nil, fmt.Errorf("bundle %s: %w", n, err)
		}
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b Bundle) int { return cmp.Or(a.Order-b.Order, strings.Compare(a.ID, b.ID)) })
	return out, nil
}

func (b Bundle) check(file string) error {
	switch {
	case !idRe.MatchString(b.ID) || b.ID != file:
		return errors.New("the id must be the file's name")
	case b.Name == "" || b.Summary == "" || len(b.Flavors) == 0 || len(b.Plugins) == 0:
		return errors.New("name, summary, flavors and plugins are needed")
	}
	for _, p := range b.Plugins {
		if p.Source == "" || p.Project == "" || p.Name == "" || p.Help == "" {
			return fmt.Errorf("plugin %q: source, project, name and help are needed", p.Name)
		}
		for _, d := range p.Data {
			if d == "" || d != path.Base(d) || strings.HasPrefix(d, ".") || strings.Contains(d, `\`) {
				return fmt.Errorf("plugin %s: %q is not a folder name", p.Name, d)
			}
		}
		if c := p.Config; c != nil {
			dir, _, ok := strings.Cut(c.File, "/")
			if !ok || !slices.Contains(p.Data, dir) || !fs.ValidPath(c.File) || c.Text == "" {
				return fmt.Errorf("plugin %s: the settings file must be in one of its data folders", p.Name)
			}
		}
	}
	return nil
}
