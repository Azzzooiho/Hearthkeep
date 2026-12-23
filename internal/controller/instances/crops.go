// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Offline crop growth: the panel's own plugin, which lets fields catch up on
// what they missed while nobody was there. See docs/crop-growth.md. The
// settings are only kept in the plugin's own file, so that backups, copies
// and changes made by hand all work.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/say"
	cropgrowth "github.com/azzzooiho/hearthkeep/plugins/crop-growth"
)

const (
	// CropsSince is the oldest Minecraft version the plugin works on.
	CropsSince  = "1.21.5"
	cropsJar    = "plugins/" + cropgrowth.File
	cropsConfig = "plugins/HearthkeepCrops/config.yml"
	cropsName   = "Hearthkeep crops"
)

// Limits of the crop settings, the same as in the plugin or tighter.
const (
	MaxCropHours   = 168
	MinCropPercent = 10
	MaxCropPercent = 500
)

// CropKinds are the plants that can catch up, as the plugin names them.
var CropKinds = []string{"wheat", "carrots", "potatoes", "beetroot", "nether-wart", "sugar-cane", "cactus", "cocoa", "sweet-berries", "melon", "pumpkin"}

// cropFlavors are the server types that load the plugin.
var cropFlavors = []string{"paper", "purpur"}

// CropSettings are the owner's choices.
type CropSettings struct {
	Enabled bool
	// MaxHours is how much missed time is caught up at most.
	MaxHours int
	// Percent is how fast plants grow in the time they missed.
	Percent int
	// Off are the plants that do not catch up.
	Off []string
}

// CropStatus is the state of offline crop growth on a server.
type CropStatus struct {
	CropSettings
	Supported bool
	// TooOld is why it is not supported: the Minecraft version.
	TooOld bool
	// Restart means that the running server does not have the plugin yet.
	Restart bool
}

// cropConfig is the plugin's settings file.
type cropConfig struct {
	MaxHours *int            `yaml:"max-hours"`
	Percent  *int            `yaml:"speed-percent"`
	Crops    map[string]bool `yaml:"crops"`
}

func cropSupport(in store.Instance) (supported, tooOld bool) {
	if !slices.Contains(cropFlavors, in.Install["flavor"]) {
		return false, false
	}
	tooOld = minecraft.CompareVersions(in.Install["version"], CropsSince) < 0
	return !tooOld, tooOld
}

// Crops returns a server's offline crop growth.
func (m *Manager) Crops(ctx context.Context, id string) (CropStatus, error) {
	st := CropStatus{CropSettings: CropSettings{MaxHours: 24, Percent: 100}}
	in, err := m.Get(ctx, id)
	if err != nil {
		return st, err
	}
	if st.Supported, st.TooOld = cropSupport(in); !st.Supported {
		return st, nil
	}
	switch jar, err := m.StatFile(ctx, id, cropsJar); {
	case err == nil:
		st.Enabled = true
		m.mu.Lock()
		if l := m.live[id]; l != nil && running(l.rt) {
			// The start is only known to the second.
			st.Restart = jar.ModTime.After(time.Unix(l.rt.GetStartedAtUnix()+1, 0))
		}
		m.mu.Unlock()
	case !errors.Is(err, ErrFileMissing):
		return st, err
	}
	b, _, err := m.readFile(ctx, id, cropsConfig)
	if err != nil {
		return st, fileErr(err)
	}
	var c cropConfig
	if err := yaml.Unmarshal(b, &c); err != nil {
		// Changed by hand and broken: the plugin uses its own values, too.
		m.d.Log.Warn("ignoring unreadable crop settings", "instance", id, "err", err)
		return st, nil
	}
	if c.MaxHours != nil {
		st.MaxHours = min(max(*c.MaxHours, 1), MaxCropHours)
	}
	if c.Percent != nil {
		st.Percent = min(max(*c.Percent, MinCropPercent), MaxCropPercent)
	}
	for _, k := range CropKinds {
		if on, ok := c.Crops[k]; ok && !on {
			st.Off = append(st.Off, k)
		}
	}
	return st, nil
}

// SetCrops changes a server's offline crop growth. Settings count at once;
// turning it on or off needs a restart.
func (m *Manager) SetCrops(ctx context.Context, id string, s CropSettings) error {
	in, err := m.Get(ctx, id)
	if err != nil {
		return err
	}
	if ok, tooOld := cropSupport(in); tooOld {
		return say.Errorf("%w: catching up on crops needs Minecraft %s or newer", ErrInvalid, CropsSince)
	} else if !ok {
		return say.Errorf("%w: catching up on crops works on Paper and Purpur servers", ErrInvalid)
	}
	if s.MaxHours < 1 || s.MaxHours > MaxCropHours || s.Percent < MinCropPercent || s.Percent > MaxCropPercent {
		return say.Errorf("%w: choose 1 to %d hours and a speed of %d to %d percent", ErrInvalid, MaxCropHours, MinCropPercent, MaxCropPercent)
	}
	for _, k := range s.Off {
		if !slices.Contains(CropKinds, k) {
			return say.Errorf("%w: %q is not a plant that can catch up", ErrInvalid, k)
		}
	}
	if err := m.notInstalling(id); err != nil {
		return err
	}
	modsMu.Lock()
	defer modsMu.Unlock()
	if s.Enabled {
		if err := m.writeCrops(ctx, id); err != nil {
			return err
		}
	} else if err := m.removeIfThere(ctx, id, cropsJar); err != nil {
		return err
	}
	if err := m.removeIfThere(ctx, id, cropsJar+disabledSuffix); err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Written by Hearthkeep, on the server's \"Game rules\" page.\n# How it works: https://github.com/azzzooiho/hearthkeep/blob/main/docs/crop-growth.md\nmax-hours: %d\nspeed-percent: %d\ncrops:\n", s.MaxHours, s.Percent)
	for _, k := range CropKinds {
		fmt.Fprintf(&b, "  %s: %t\n", k, !slices.Contains(s.Off, k))
	}
	if err := fileErr(m.writeFile(ctx, id, cropsConfig, []byte(b.String()))); err != nil {
		return err
	}
	if s.Enabled && m.isReady(id) {
		if err := m.SendCommand(ctx, id, "hearthkeepcrops reload"); err != nil {
			m.d.Log.Warn("ask the crop plugin to read its settings", "instance", id, "err", err)
		}
	}
	return nil
}

// writeCrops puts this panel's version of the plugin on a server, unless it
// is there already.
func (m *Manager) writeCrops(ctx context.Context, id string) error {
	jar := cropgrowth.Jar()
	if m.d.CropsJar != nil {
		jar = m.d.CropsJar
	}
	if jar == nil {
		return say.Errorf("%w: this build of the panel comes without the crop plugin", ErrState)
	}
	have, _, err := m.readFile(ctx, id, cropsJar)
	if err != nil {
		return fileErr(err)
	}
	if bytes.Equal(have, jar) {
		return nil
	}
	return fileErr(m.writeFile(ctx, id, cropsJar, jar))
}

// updateCrops brings the plugin up to date before a start, after the panel
// was updated.
func (m *Manager) updateCrops(ctx context.Context, in store.Instance) error {
	if ok, _ := cropSupport(in); !ok {
		return nil
	}
	if _, err := m.StatFile(ctx, in.ID, cropsJar); errors.Is(err, ErrFileMissing) {
		return nil
	} else if err != nil {
		return err
	}
	return m.writeCrops(ctx, in.ID)
}

// checkCrops says what a version change means for the panel's own plugin.
func checkCrops(version string) (ModStatus, string) {
	if minecraft.CompareVersions(version, CropsSince) < 0 {
		return ModMissing, "It needs Minecraft " + CropsSince + " or newer."
	}
	return ModWorks, ""
}

func isCropsJar(file string) bool { return file == path.Base(cropsJar) }
