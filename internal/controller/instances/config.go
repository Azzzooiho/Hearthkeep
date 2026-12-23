// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/images"
	"github.com/azzzooiho/hearthkeep/internal/configfmt/ini"
	"github.com/azzzooiho/hearthkeep/internal/configfmt/jsonkv"
	"github.com/azzzooiho/hearthkeep/internal/configfmt/properties"
	"github.com/azzzooiho/hearthkeep/internal/configfmt/yamlkv"
	"github.com/azzzooiho/hearthkeep/internal/controller/racing"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// maxConfigSize bounds config files the panel parses.
const maxConfigSize = 4 << 20

// renderContext builds what template expressions can use.
func renderContext(in store.Instance, vals templates.Values, sec map[string]string) *templates.Context {
	ports := map[string]int{}
	for _, p := range in.Ports {
		ports[p.Name] = p.Port
	}
	install := map[string]string{}
	maps.Copy(install, in.Install)
	if sec == nil {
		sec = map[string]string{}
	}
	return &templates.Context{
		Instance: templates.InstanceInfo{ID: in.ID, Name: in.Name},
		Settings: vals,
		Ports:    ports,
		Secrets:  sec,
		Install:  install,
	}
}

// renderImage renders the template's container image, resolving
// Hearthkeep's own images ("hearthkeep/wine") to their current build.
func renderImage(t *templates.Template, rc *templates.Context) (string, error) {
	ref, err := templates.Render(t.Runtime.Image, rc)
	if err != nil {
		return "", err
	}
	return images.Resolve(ref), nil
}

// configDoc is a parsed config file that keeps what it does not change.
type configDoc interface {
	Get(key string) (string, bool)
	Set(key, value string)
	Bytes() []byte
}

// typedDoc is a config file whose values have types (JSON): a setting's
// type decides how a value missing from the file is written.
type typedDoc interface {
	SetKind(key, value string, kind jsonkv.Kind) error
}

// setValue writes a setting's value, typed when the format has types.
func setValue(doc configDoc, key, value, settingType string) error {
	td, ok := doc.(typedDoc)
	if !ok {
		doc.Set(key, value)
		return nil
	}
	kind := jsonkv.Auto
	switch settingType {
	case "int", "float":
		kind = jsonkv.Number
	case "bool":
		kind = jsonkv.Bool
	case "string", "text", "enum", "multiselect", "steamAccount":
		kind = jsonkv.String
	}
	return td.SetKind(key, value, kind)
}

// configEdit is a pending change to one config file.
type configEdit struct {
	file configDoc
	orig []byte
}

// parseConfig parses a config file in one of templates.ConfigFormats.
// newEnc is the encoding a file that does not exist yet is created in.
func parseConfig(format, newEnc string, data []byte) (configDoc, error) {
	switch format {
	case "json":
		f := jsonkv.Parse(data, jsonkv.Encoding(newEnc))
		if err := f.Err(); err != nil {
			return nil, err
		}
		return f, nil
	case "properties":
		return properties.Parse(data), nil
	case "ini":
		return ini.Parse(data), nil
	case "yaml":
		return yamlkv.Parse(data), nil
	}
	return nil, say.Errorf("config format %q is not supported", format)
}

func (m *Manager) loadConfig(ctx context.Context, id string, cf *templates.ConfigFile) (*configEdit, error) {
	data, _, err := m.readFile(ctx, id, cf.Path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", cf.Path, err)
	}
	doc, err := parseConfig(cf.Format, cf.Encoding, data)
	if err != nil {
		return nil, err
	}
	return &configEdit{file: doc, orig: data}, nil
}

func (m *Manager) saveConfig(ctx context.Context, id, path string, e *configEdit) error {
	out := e.file.Bytes()
	changed := !bytes.Equal(out, e.orig)
	m.noticeOutside(ctx, id, path, e.orig, changed)
	if !changed {
		return nil
	}
	if err := m.writeFile(ctx, id, path, out); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	m.recordEdit(ctx, id, path, out)
	return nil
}

// writeConfig writes the template's config files: managed keys always, and
// the values of file-backed settings when withSettings is set (at install,
// and when the user saves the settings form). Settings hidden by their
// "when" conditions are left alone.
func (m *Manager) writeConfig(ctx context.Context, in store.Instance, t *templates.Template, vals templates.Values, sec map[string]string, withSettings bool) error {
	rc := renderContext(in, vals, sec)
	l := m.get(in.ID)
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	for i := range t.ConfigFiles {
		cf := &t.ConfigFiles[i]
		if cf.LockedWhileRunning && isRunning {
			// The game owns the file while it runs (see LockedWhileRunning).
			continue
		}
		e, err := m.loadConfig(ctx, in.ID, cf)
		if err != nil {
			return err
		}
		if withSettings {
			for j := range t.Settings {
				s := &t.Settings[j]
				if s.Target == nil || s.Target.File != cf.Path || !s.Visible(vals) {
					continue
				}
				if t.Racing != "" && racing.SetSession(t.Racing, cf.Path, s.Target.Key, templates.Format(vals[s.Key]), e.file) {
					continue
				}
				if err := setValue(e.file, s.Target.Key, templates.Format(vals[s.Key]), s.Type); err != nil {
					return fmt.Errorf("%s: %w", cf.Path, err)
				}
			}
		}
		for key, expr := range cf.Managed {
			v, err := templates.Render(expr, rc)
			if err != nil {
				return fmt.Errorf("%s: managed key %s: %w", cf.Path, key, err)
			}
			e.file.Set(key, v)
		}
		if m.bridgeOn(in, t) {
			for _, c := range t.Bridge.Config {
				if c.File == cf.Path {
					e.file.Set(c.Key, c.On)
				}
			}
		}
		if err := m.saveConfig(ctx, in.ID, cf.Path, e); err != nil {
			return err
		}
	}
	return m.writeEULA(ctx, in, t)
}

// writeEULA records the accepted licence in the game's own file.
func (m *Manager) writeEULA(ctx context.Context, in store.Instance, t *templates.Template) error {
	if t.EULA == nil || t.EULA.File == "" || in.EULAAcceptedAt == nil {
		return nil
	}
	data, _, err := m.readFile(ctx, in.ID, t.EULA.File)
	if err != nil {
		return err
	}
	f := properties.Parse(data)
	if v, ok := f.Get(t.EULA.Key); ok && v == t.EULA.Value {
		return nil
	}
	if len(data) == 0 {
		f = properties.Parse([]byte(fmt.Sprintf("# %s (%s)\n# Accepted in Hearthkeep by %s on %s.\n",
			t.EULA.Title, t.EULA.URL, in.EULAAcceptedBy, in.EULAAcceptedAt.UTC().Format(time.RFC3339))))
	}
	f.Set(t.EULA.Key, t.EULA.Value)
	return m.writeFile(ctx, in.ID, t.EULA.File, f.Bytes())
}

// SettingsView is an instance's settings as the form shows them.
type SettingsView struct {
	Values templates.Values
	// FileErrors lists config files that could not be read; their settings
	// show the panel's stored values.
	FileErrors map[string]string
}

// Settings returns current settings. File-backed settings come from the
// files on disk, so edits made over SFTP or in the file editor show up.
func (m *Manager) Settings(ctx context.Context, id string) (SettingsView, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return SettingsView{}, err
	}
	t, err := m.Template(in)
	if err != nil {
		return SettingsView{}, err
	}
	vals := t.WithDefaults(in.Settings)
	view := SettingsView{Values: vals, FileErrors: map[string]string{}}
	if in.InstallState == store.InstallNew {
		return view, nil
	}
	for i := range t.ConfigFiles {
		cf := &t.ConfigFiles[i]
		e, err := m.loadConfig(ctx, id, cf)
		if err != nil {
			view.FileErrors[cf.Path] = err.Error()
			continue
		}
		for j := range t.Settings {
			s := &t.Settings[j]
			if s.Target == nil || s.Target.File != cf.Path {
				continue
			}
			raw, ok := e.file.Get(s.Target.Key)
			if !ok {
				if t.Racing == "" || len(e.orig) == 0 || !racing.IsSession(t.Racing, cf.Path, s.Target.Key) {
					continue
				}
				raw = "0"
			}
			if v, err := s.Normalize(raw); err == nil {
				vals[s.Key] = v
			}
		}
	}
	return view, nil
}

// SettingsResult says what saving settings means for the user.
type SettingsResult struct {
	Values templates.Values
	// RestartRequired is set when the server is running: the game reads
	// its settings at start.
	RestartRequired bool
	// UpdateRequired is set when a setting that needs a reinstall (server
	// type, version) changed.
	UpdateRequired bool
}

// SaveSettings validates and stores settings, writing file-backed ones to
// their files.
func (m *Manager) SaveSettings(ctx context.Context, id string, changes map[string]any) (SettingsResult, error) {
	ctx = editing(ctx, store.VersionForm)
	in, err := m.Get(ctx, id)
	if err != nil {
		return SettingsResult{}, err
	}
	t, err := m.Template(in)
	if err != nil {
		return SettingsResult{}, err
	}
	l := m.get(id)
	m.mu.Lock()
	busy := l.busy
	m.mu.Unlock()
	if busy == "installing" {
		return SettingsResult{}, say.Errorf("%w: wait for the install to finish", ErrBusy)
	}
	cur, err := m.Settings(ctx, id)
	if err != nil {
		return SettingsResult{}, err
	}
	vals, err := t.Apply(cur.Values, changes)
	if err != nil {
		return SettingsResult{}, errors.Join(ErrInvalid, err)
	}
	m.mu.Lock()
	isRunning := running(l.rt)
	m.mu.Unlock()
	if isRunning {
		for k := range changes {
			s := t.SettingByKey(k)
			if s == nil || s.Target == nil || templates.Format(vals[k]) == templates.Format(cur.Values[k]) {
				continue
			}
			if cf := t.ConfigFile(s.Target.File); cf != nil && cf.LockedWhileRunning {
				return SettingsResult{}, say.Errorf("%w: stop the server before changing %q; the game rewrites %s when it stops", ErrState, s.Label, cf.Path)
			}
		}
	}
	res := SettingsResult{Values: vals}
	for k := range changes {
		s := t.SettingByKey(k)
		if s != nil && s.Reinstall && templates.Format(vals[k]) != installedValue(in, k) {
			res.UpdateRequired = in.InstallState == store.InstallInstalled
		}
	}
	if err := m.d.Store.SetSettings(ctx, id, vals); err != nil {
		return res, err
	}
	in.Settings = vals
	if in.InstallState != store.InstallNew && in.InstallState != store.Installing {
		sec, err := m.ensureSecrets(ctx, &in, t)
		if err != nil {
			return res, err
		}
		if err := m.writeConfig(ctx, in, t, vals, sec, true); err != nil {
			return res, err
		}
	}
	m.mu.Lock()
	res.RestartRequired = running(l.rt)
	m.mu.Unlock()
	return res, nil
}

// installedValue is the value a reinstall setting had at the last install.
func installedValue(in store.Instance, key string) string {
	return in.Install[requestedPrefix+key]
}

// requestedPrefix marks the reinstall settings recorded with an install.
const requestedPrefix = "requested."
