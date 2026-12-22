// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// Preset errors.
var (
	ErrPresetExists   = say.New("there is already a preset with this name")
	ErrPresetNotFound = say.New("preset not found")
)

// presetValues keeps the settings a preset may hold and that are valid now.
func presetValues(t *templates.Template, vals map[string]any) map[string]any {
	out := map[string]any{}
	for i := range t.Settings {
		s := &t.Settings[i]
		v, ok := vals[s.Key]
		if !ok || s.PerServer {
			continue
		}
		if v, err := s.Normalize(v); err == nil {
			out[s.Key] = v
		}
	}
	return out
}

// SavePreset stores a server's settings under a name, without what belongs
// to that one server: names, passwords, accounts, its world and its ports.
func (m *Manager) SavePreset(ctx context.Context, id, name, by string, replace bool) (store.Preset, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > 60 || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
		return store.Preset{}, say.Errorf("%w: give the preset a name of up to 60 characters", ErrInvalid)
	}
	_, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return store.Preset{}, err
	}
	view, err := m.Settings(ctx, id)
	if err != nil {
		return store.Preset{}, err
	}
	p, err := m.d.Store.SavePreset(ctx, store.Preset{
		TemplateID: t.ID, Name: name, Settings: presetValues(t, view.Values), CreatedAt: time.Now(), CreatedBy: by,
	}, replace)
	if errors.Is(err, store.ErrConflict) {
		return p, ErrPresetExists
	}
	return p, err
}

// Presets lists presets of the games the panel has. Settings a template no
// longer has are left out.
func (m *Manager) Presets(ctx context.Context) ([]store.Preset, error) {
	list, err := m.d.Store.Presets(ctx)
	if err != nil {
		return nil, err
	}
	out := []store.Preset{}
	for _, p := range list {
		if t, ok := m.d.Templates.Get(p.TemplateID); ok {
			p.Settings = presetValues(t, p.Settings)
			out = append(out, p)
		}
	}
	return out, nil
}

// DeletePreset removes a preset. Servers made with it keep their settings.
func (m *Manager) DeletePreset(ctx context.Context, preset int64) error {
	err := m.d.Store.DeletePreset(ctx, preset)
	if errors.Is(err, store.ErrNotFound) {
		return ErrPresetNotFound
	}
	return err
}
