// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestCrops(t *testing.T) {
	h, id := onPaper(t)
	h.m.d.CropsJar = []byte("the plugin")
	ctx := context.Background()
	read := func(p string) string {
		t.Helper()
		b, _, err := h.m.readFile(ctx, id, p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	version := func(v, flavor string) {
		t.Helper()
		if _, err := h.store.DB.Exec(`UPDATE instances SET install = json_set(install, '$.version', ?, '$.flavor', ?) WHERE id = ?`, v, flavor, id); err != nil {
			t.Fatal(err)
		}
	}
	on := CropSettings{Enabled: true, MaxHours: 12, Percent: 50, Off: []string{"cactus"}}
	version("1.21.4", "paper")
	if st, err := h.m.Crops(ctx, id); err != nil || st.Supported || !st.TooOld {
		t.Fatalf("an old version: %+v, %v", st, err)
	}
	if err := h.m.SetCrops(ctx, id, on); !errors.Is(err, ErrInvalid) {
		t.Fatalf("turned on for an old version: %v", err)
	}
	version("26.4.1", "fabric")
	if err := h.m.SetCrops(ctx, id, on); !errors.Is(err, ErrInvalid) {
		t.Fatalf("turned on for Fabric: %v", err)
	}
	version("26.4.1", "paper")
	if st, err := h.m.Crops(ctx, id); err != nil || !st.Supported || st.Enabled || st.MaxHours != 24 || st.Percent != 100 {
		t.Fatalf("before: %+v, %v", st, err)
	}
	for _, bad := range []CropSettings{{MaxHours: 0, Percent: 100}, {MaxHours: 169, Percent: 100}, {MaxHours: 1, Percent: 9}, {MaxHours: 1, Percent: 501}, {MaxHours: 1, Percent: 100, Off: []string{"trees"}}} {
		if err := h.m.SetCrops(ctx, id, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v was accepted: %v", bad, err)
		}
	}
	h.writeFile(t, id, cropsJar+disabledSuffix, "turned off on the plugins page")
	if err := h.m.SetCrops(ctx, id, on); err != nil {
		t.Fatal(err)
	}
	st, err := h.m.Crops(ctx, id)
	if err != nil || !st.Enabled || st.MaxHours != 12 || st.Percent != 50 || !slices.Equal(st.Off, on.Off) {
		t.Fatalf("after: %+v, %v", st, err)
	}
	_, list, err := h.m.Mods(ctx, id)
	if err != nil || len(list) != 1 || list[0].Name != cropsName || !list[0].Enabled {
		t.Fatalf("on the plugins page: %+v, %v", list, err)
	}
	if status, _ := checkCrops("1.20.1"); status != ModMissing {
		t.Error("the plugin would stay on for an old version")
	}
	if status, _ := checkCrops("26.5"); status != ModWorks {
		t.Error("the plugin would be turned off for a new version")
	}

	// A new panel brings a new plugin, with the next start.
	h.m.d.CropsJar = []byte("a newer plugin")
	if err := h.m.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	h.waitState(t, id, StateRunning)
	if got := read(cropsJar); got != "a newer plugin" {
		t.Errorf("after an update: %q", got)
	}

	// Broken by hand: the panel shows the plugin's own values.
	h.writeFile(t, id, cropsConfig, "crops: [")
	if st, err := h.m.Crops(ctx, id); err != nil || st.MaxHours != 24 {
		t.Errorf("a broken file: %+v, %v", st, err)
	}
	if err := h.m.SetCrops(ctx, id, CropSettings{MaxHours: 24, Percent: 100}); err != nil {
		t.Fatal(err)
	}
	if st, err := h.m.Crops(ctx, id); err != nil || st.Enabled || len(st.Off) != 0 {
		t.Errorf("turned off: %+v, %v", st, err)
	}
	h.m.d.CropsJar = nil
	if err := h.m.SetCrops(ctx, id, on); err != nil && !errors.Is(err, ErrState) {
		t.Errorf("without a built plugin: %v", err)
	}
}

// The panel and the plugin have to agree on names and starting values.
func TestCropConfigMatchesThePlugin(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "plugins", "crop-growth", "src", "main", "resources", "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var c cropConfig
	if err := yaml.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if *c.MaxHours != 24 || *c.Percent != 100 || len(c.Crops) != len(CropKinds) {
		t.Errorf("the plugin starts with %+v", c)
	}
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "plugins", "crop-growth", "src", "main", "java", "io", "github", "azzzooiho", "hearthkeep", "crops", "Crop.java"))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range CropKinds {
		if !c.Crops[k] || !strings.Contains(string(src), `"`+k+`"`) {
			t.Errorf("the plugin does not know %q", k)
		}
	}
}
