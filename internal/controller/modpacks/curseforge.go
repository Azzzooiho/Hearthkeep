// SPDX-License-Identifier: AGPL-3.0-or-later

package modpacks

import (
	"archive/zip"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Ref is a file of a CurseForge pack before it is looked up.
type Ref struct {
	ProjectID int64
	FileID    int64
	Required  bool
}

// CurseForge's pack format.
// UNVERIFIED: written from descriptions of the format, not checked against
// a pack from CurseForge, because downloading one needs an API key this
// project's developers did not have (December 2026). What the code relies on:
//
//	manifest.json {manifestType: "minecraftModpack", manifestVersion: 1, name,
//	  version, author, overrides: "overrides", minecraft: {version,
//	  modLoaders: [{id: "forge-47.2.0", primary: true}]},
//	  files: [{projectID, fileID, required}]}
//
// It does not say which mods are only for players.
type curseManifest struct {
	Type      string `json:"manifestType"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Overrides string `json:"overrides"`
	Minecraft struct {
		Version    string `json:"version"`
		ModLoaders []struct {
			ID      string `json:"id"`
			Primary bool   `json:"primary"`
		} `json:"modLoaders"`
	} `json:"minecraft"`
	Files []struct {
		ProjectID int64 `json:"projectID"`
		FileID    int64 `json:"fileID"`
		Required  *bool `json:"required"`
	} `json:"files"`
}

func readCurseForge(z *zip.Reader, f *zip.File) (*Pack, error) {
	var m curseManifest
	if err := readJSON(f, &m); err != nil {
		return nil, err
	}
	if m.Type != "minecraftModpack" {
		return nil, say.Errorf("%w: it has no list of mods inside. Choose the file made for launchers (.mrpack), not a server pack", ErrBadPack)
	}
	if len(m.Files) > maxFiles {
		return nil, say.Errorf("%w: it has more than %d files", ErrBadPack, maxFiles)
	}
	p := &Pack{Name: oneLine(m.Name), Version: oneLine(m.Version), Minecraft: m.Minecraft.Version}
	deps := map[string]string{}
	for i, l := range m.Minecraft.ModLoaders {
		if i > 0 && !l.Primary {
			continue
		}
		name, version, _ := strings.Cut(l.ID, "-")
		deps = map[string]string{map[string]string{"fabric": "fabric-loader", "quilt": "quilt-loader", "forge": "forge", "neoforge": "neoforge"}[name]: version}
	}
	if err := p.setLoader(deps); err != nil {
		return nil, err
	}
	for _, x := range m.Files {
		p.Refs = append(p.Refs, Ref{ProjectID: x.ProjectID, FileID: x.FileID, Required: x.Required == nil || *x.Required})
	}
	dir := m.Overrides
	if dir == "" {
		dir = "overrides"
	}
	dir, err := SafePath(dir)
	if err != nil {
		return nil, err
	}
	return p, p.readOverrides(z, dir)
}
