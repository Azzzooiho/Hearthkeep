// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// ErrNoBroadcast is returned when a game has no way to message players.
var ErrNoBroadcast = say.New("this game has no command to message players")

// ErrNoUpdateCheck is returned when the panel cannot tell whether a newer
// version exists for this game.
var ErrNoUpdateCheck = say.New("the panel cannot check this game for updates")

// Broadcast shows a message to the players on a running server, using the
// template's broadcast command.
func (m *Manager) Broadcast(ctx context.Context, id, message string) error {
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	t, err := m.Template(in)
	if err != nil {
		return err
	}
	if t.Lifecycle.Broadcast == "" {
		return ErrNoBroadcast
	}
	message = strings.Join(strings.Fields(message), " ")
	rc := renderContext(in, t.WithDefaults(in.Settings), nil)
	rc.Message = message
	line, err := templates.Render(t.Lifecycle.Broadcast, rc)
	if err != nil {
		return fmt.Errorf("broadcast command: %w", err)
	}
	return m.SendCommand(ctx, id, line)
}

// CanBroadcast says whether the instance's game can message players.
func (m *Manager) CanBroadcast(in store.Instance) bool {
	t, err := m.Template(in)
	return err == nil && t.Lifecycle.Broadcast != ""
}

// UpdateInfo says whether a newer version is available.
type UpdateInfo struct {
	Current   string
	Latest    string
	Available bool
	// Held is a newer version, or another one the settings ask for, that
	// is only installed after someone confirms what it does to plugins
	// and worlds. Latest is then the newest build of the current version.
	Held string
}

// CheckUpdate compares the installed version with the newest one the
// instance's settings allow.
func (m *Manager) CheckUpdate(ctx context.Context, id string) (UpdateInfo, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return UpdateInfo{}, err
	}
	t, err := m.Template(in)
	if err != nil {
		return UpdateInfo{}, err
	}
	if in.InstallState != store.InstallInstalled && HasVersions(t) {
		return UpdateInfo{}, say.Errorf("%w: the server is not installed", ErrState)
	}
	vals := t.WithDefaults(in.Settings)
	str := func(k string) string { s, _ := vals[k].(string); return s }
	simple := func(latest string, err error) (UpdateInfo, error) {
		if err != nil {
			return UpdateInfo{}, fmt.Errorf("%w: %w", ErrAgent, err)
		}
		info := UpdateInfo{Current: in.Install["version"], Latest: latest}
		info.Available = info.Current != info.Latest
		return info, nil
	}
	switch {
	case t.Installer == "minecraft-bedrock" && m.d.Bedrock != nil:
		v, _, err := m.d.Bedrock.Resolve(ctx, str("version"))
		info, err := simple(v, err)
		if err == nil && m.olderVersion(ctx, t, info.Latest, info.Current) {
			// Going back can lock players out of their worlds.
			info = UpdateInfo{Current: info.Current, Latest: info.Current, Held: v}
		}
		return info, err
	case t.Installer == "assettoserver" && m.d.AssettoServer != nil:
		return simple(m.d.AssettoServer.Resolve(ctx, str("version")))
	case t.Installer == "download" && m.d.Downloads != nil:
		f, err := m.d.Downloads.Resolve(ctx, t.Download, str("version"))
		return simple(f.Version, err)
	case t.Installer != "minecraft-java" || m.d.Minecraft == nil:
		return UpdateInfo{}, ErrNoUpdateCheck
	}
	want, err := m.d.Minecraft.Resolve(ctx, str("flavor"), str("version"), str("loader_version"))
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("%w: %w", ErrAgent, err)
	}
	info := UpdateInfo{Current: buildLabel(in.Install["version"], in.Install["build"])}
	if want.Flavor != in.Install["flavor"] || want.MCVersion != in.Install["version"] {
		info.Held = want.MCVersion
		if want.Flavor != in.Install["flavor"] {
			info.Held = minecraft.FlavorName(want.Flavor) + " " + want.MCVersion
		}
		pin := pinned(in, t)
		if want, err = m.d.Minecraft.Resolve(ctx, pin.Flavor, pin.Version, pin.LoaderVersion); err != nil {
			return UpdateInfo{}, fmt.Errorf("%w: %w", ErrAgent, err)
		}
	}
	info.Latest = buildLabel(want.MCVersion, want.Build)
	info.Available = info.Current != info.Latest
	return info, nil
}

// buildLabel names a version with its build: "1.21.4 (232)".
func buildLabel(v, build string) string {
	if build == "" {
		return v
	}
	return v + " (" + build + ")"
}

// WaitIdle waits until no operation runs on the instance.
func (m *Manager) WaitIdle(ctx context.Context, id string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		l := m.get(id)
		m.mu.Lock()
		busy := l.busy
		m.mu.Unlock()
		if busy == "" {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: still %s after %s", ErrBusy, busy, humanDuration(timeout))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// IsRunning says whether the instance's container runs and the game is
// ready.
func (m *Manager) IsRunning(id string) bool {
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	return running(l.rt) && l.ready
}

// LastError returns the message of the last failed operation, if any.
func (m *Manager) LastError(id string) string {
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	return l.lastError
}

// StartedAt returns when the running container started, or the zero time.
func (m *Manager) StartedAt(id string) time.Time {
	l := m.get(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	if !running(l.rt) {
		return time.Time{}
	}
	return time.Unix(l.rt.GetStartedAtUnix(), 0)
}
