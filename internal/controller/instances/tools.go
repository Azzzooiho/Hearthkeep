// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Helper plugins the panel works with: spark finds the cause of lag, Chunky
// makes the world in advance and BlueMap draws the live map. They come from
// Modrinth when they are first needed; Paper has spark built in.

import (
	"bytes"
	"context"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// Tool is one of the helper plugins.
type Tool struct {
	ID, Name string
	// Project is its Modrinth project.
	Project string
	// BuiltIn are the server types that already have it.
	BuiltIn []string
	// Flavors are the server types it works on.
	Flavors []string
}

// Checked on Modrinth, 2026-12-23. Licences: spark GPL-3.0, Chunky GPL-3.0,
// BlueMap MIT. The panel does not ship them, it downloads them.
var (
	toolSpark = Tool{
		ID: "spark", Name: "spark", Project: "l6YH9Als", // https://modrinth.com/plugin/spark
		BuiltIn: []string{"paper", "purpur"}, Flavors: []string{"paper", "purpur", "fabric", "forge", "neoforge"},
	}
	toolChunky = Tool{
		ID: "chunky", Name: "Chunky", Project: "fALzjamp", // https://modrinth.com/plugin/chunky
		Flavors: []string{"paper", "purpur", "fabric", "forge", "neoforge"},
	}
	toolMap = Tool{
		ID: "bluemap", Name: "BlueMap", Project: "swbUV1cr", // https://modrinth.com/plugin/bluemap
		Flavors: []string{"paper", "purpur", "fabric", "forge", "neoforge"},
	}
)

// builtInSince is the Minecraft version from which on Paper comes with
// spark. For older ones spark has no plugin on Modrinth.
const builtInSince = "1.21"

// Tools can be added to a server with AddTool. The map has its own switch.
var Tools = []Tool{toolSpark, toolChunky}

// ToolStatus says whether a server can use a helper plugin right now.
type ToolStatus struct {
	Tool Tool
	// Supported is false for server types that cannot have it.
	Supported bool
	Installed bool
	// TooOld is why it is not supported: the Minecraft version.
	TooOld bool
	// Restart means that it was added after the server started.
	Restart bool
}

func (m *Manager) toolStatus(ctx context.Context, in store.Instance, tool Tool) (ToolStatus, error) {
	st := ToolStatus{Tool: tool}
	flavor := in.Install["flavor"]
	st.Supported = slices.Contains(tool.Flavors, flavor)
	if !st.Supported {
		return st, nil
	}
	if slices.Contains(tool.BuiltIn, flavor) {
		st.TooOld = minecraft.CompareVersions(in.Install["version"], builtInSince) < 0
		st.Supported, st.Installed = !st.TooOld, !st.TooOld
		return st, nil
	}
	_, have, err := m.Mods(ctx, in.ID)
	if err != nil {
		return st, err
	}
	// Some people already have it, installed by hand.
	i := slices.IndexFunc(have, func(e InstalledMod) bool {
		return e.Enabled && !e.Missing && (e.Source == mods.Modrinth && e.ProjectID == tool.Project ||
			e.Source == "" && strings.HasPrefix(strings.ToLower(e.File), tool.ID))
	})
	if i < 0 {
		return st, nil
	}
	st.Installed = true
	m.mu.Lock()
	if l := m.live[in.ID]; l != nil && running(l.rt) {
		// The start is only known to the second.
		st.Restart = have[i].InstalledAt.After(time.Unix(l.rt.GetStartedAtUnix()+1, 0))
	}
	m.mu.Unlock()
	return st, nil
}

// AddTool installs a helper plugin. A running server has to restart first.
func (m *Manager) AddTool(ctx context.Context, id, tool, by string) (ToolStatus, error) {
	i := slices.IndexFunc(Tools, func(t Tool) bool { return t.ID == tool })
	if i < 0 {
		return ToolStatus{}, say.Errorf("%w: unknown helper plugin", ErrInvalid)
	}
	return m.addTool(ctx, id, Tools[i], by)
}

func (m *Manager) addTool(ctx context.Context, id string, tool Tool, by string) (ToolStatus, error) {
	in, _, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return ToolStatus{}, err
	}
	st, err := m.toolStatus(ctx, in, tool)
	if err != nil {
		return st, err
	}
	if !st.Supported {
		return st, errNoTool(st)
	}
	if st.Installed {
		return st, nil
	}
	mc, err := m.modContext(ctx, id)
	if err != nil {
		return st, err
	}
	src, err := m.modSource(mc, mods.Modrinth)
	if err != nil {
		return st, err
	}
	vs, err := src.Versions(ctx, tool.Project, mc.target)
	if err != nil {
		return st, say.Errorf("%w: could not look up %s: %w", ErrSite, tool.Name, err)
	}
	if _, ok := mods.Latest(vs); !ok {
		return st, say.Errorf("%w: %s has no version for Minecraft %s yet. New Minecraft versions often take a few days; an older version works now", ErrInvalid, tool.Name, mc.target.GameVersion)
	}
	if _, err := m.InstallMod(ctx, id, mods.Modrinth, tool.Project, "", by); err != nil {
		return st, err
	}
	return m.toolStatus(ctx, in, tool)
}

func errNoTool(st ToolStatus) error {
	if st.TooOld {
		return say.Errorf("%w: on this server type, %s needs Minecraft %s or newer", ErrInvalid, st.Tool.Name, builtInSince)
	}
	return say.Errorf("%w: %s does not work on this server type. Paper, Purpur, Fabric, Forge and NeoForge can use it", ErrInvalid, st.Tool.Name)
}

func errToolRestart(tool Tool) error {
	return say.Errorf("%w: restart the server first, so that it loads %s", ErrState, tool.Name)
}

// pluginDir is where a plugin keeps its files: Paper has them next to
// the plugins, the mod loaders in "config".
func pluginDir(in store.Instance, paper, modded string) string {
	if f := in.Install["flavor"]; f == "paper" || f == "purpur" {
		return path.Join("plugins", paper)
	}
	return path.Join("config", modded)
}

// activeWorld is the folder of the world in use.
func (m *Manager) activeWorld(ctx context.Context, id string, t *templates.Template) (string, error) {
	if t.Worlds == nil {
		return "", nil
	}
	view, err := m.Settings(ctx, id)
	if err != nil {
		return "", err
	}
	return path.Join(t.Worlds.Dir, templates.Format(view.Values[t.Worlds.Setting])), nil
}

// size measures folders in a server's files. Missing ones count as empty.
func (m *Manager) size(ctx context.Context, id string, dirs ...string) (int64, error) {
	var sum int64
	for _, d := range dirs {
		res, err := m.d.Agent.GetDiskUsage(ctx, connect.NewRequest(&agentv1.GetDiskUsageRequest{InstanceId: id, Path: d}))
		if err != nil {
			return 0, fileErr(err)
		}
		sum += int64(res.Msg.GetBytes()) //nolint:gosec // disk sizes fit int64
	}
	return sum, nil
}

// readUpTo reads a file of up to limit bytes.
func (m *Manager) readUpTo(ctx context.Context, id, file string, limit int64) ([]byte, error) {
	f, err := m.StatFile(ctx, id, file)
	if err != nil {
		return nil, err
	}
	if f.IsDir || f.Size > limit {
		return nil, say.Errorf("%w: the file is too large", ErrInvalid)
	}
	var buf bytes.Buffer
	if err := m.Download(ctx, id, file, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sleepFor waits, and reports false when ctx ended first.
func sleepFor(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// setKeys changes "key: value" lines in one of BlueMap's or Chunky's
// settings files, keeping everything else. Missing keys are added.
func setKeys(text string, vals map[string]string) string {
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		re := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(k) + `[ \t]*:.*$`)
		line := k + ": " + vals[k]
		if re.MatchString(text) {
			text = re.ReplaceAllLiteralString(text, line)
			continue
		}
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += line + "\n"
	}
	return text
}

// editKeys applies setKeys to a file, making it when it is missing. It
// reports whether anything changed.
func (m *Manager) editKeys(ctx context.Context, id, file string, vals map[string]string) (bool, error) {
	b, _, err := m.readFile(ctx, id, file)
	if err != nil {
		return false, fileErr(err)
	}
	text := setKeys(string(b), vals)
	if text == string(b) {
		return false, nil
	}
	return true, fileErr(m.writeFile(ctx, id, file, []byte(text)))
}
