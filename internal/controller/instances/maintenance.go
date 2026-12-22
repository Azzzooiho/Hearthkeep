// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// Maintenance mode, for one server or the whole panel: only administrators
// start servers, and the panel starts none on its own (no autostart, crash
// restart, schedule or waking up). Running servers keep running, and
// anyone who may stop them still can.

// ErrMaintenance is returned for a start that maintenance mode blocks.
var ErrMaintenance = say.Errorf("%w: maintenance mode is on, so only an administrator can start this server", ErrState)

const maintenanceKey = "maintenance"

// PanelMaintenance is the maintenance mode of the whole panel.
type PanelMaintenance struct {
	On    bool      `json:"on"`
	By    string    `json:"by,omitempty"`
	Since time.Time `json:"since,omitzero"`
}

type adminKey struct{}

// AsAdmin marks what is done with ctx as an administrator's own action,
// which maintenance mode does not block.
func AsAdmin(ctx context.Context) context.Context {
	return context.WithValue(ctx, adminKey{}, true)
}

// IsAdmin says whether AsAdmin marked ctx.
func IsAdmin(ctx context.Context) bool {
	on, _ := ctx.Value(adminKey{}).(bool)
	return on
}

// PanelMaintenance returns the whole panel's maintenance mode.
func (m *Manager) PanelMaintenance(ctx context.Context) (PanelMaintenance, error) {
	var p PanelMaintenance
	v, err := m.d.Store.GetSetting(ctx, maintenanceKey)
	if errors.Is(err, store.ErrNotFound) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal([]byte(v), &p)
}

// SetPanelMaintenance turns the whole panel's maintenance mode on or off.
func (m *Manager) SetPanelMaintenance(ctx context.Context, on bool, by string) (PanelMaintenance, error) {
	p, err := m.PanelMaintenance(ctx)
	if err == nil && p.On == on {
		return p, nil
	}
	p = PanelMaintenance{}
	if on {
		p = PanelMaintenance{On: true, By: by, Since: time.Now().UTC().Truncate(time.Second)}
	}
	b, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	return p, m.d.Store.SetSetting(ctx, maintenanceKey, string(b))
}

// SetMaintenance turns one server's maintenance mode on or off.
func (m *Manager) SetMaintenance(ctx context.Context, id string, on bool) error {
	if err := m.d.Store.SetMaintenance(ctx, id, on); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// CheckMaintenance returns ErrMaintenance when maintenance mode keeps a
// server from being started with ctx.
func (m *Manager) CheckMaintenance(ctx context.Context, id string) error {
	if IsAdmin(ctx) {
		return nil
	}
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	return m.checkMaintenance(ctx, in)
}

func (m *Manager) checkMaintenance(ctx context.Context, in store.Instance) error {
	if IsAdmin(ctx) {
		return nil
	}
	if in.Maintenance {
		return ErrMaintenance
	}
	p, err := m.PanelMaintenance(ctx)
	if err != nil {
		return err
	}
	if p.On {
		return ErrMaintenance
	}
	return nil
}
