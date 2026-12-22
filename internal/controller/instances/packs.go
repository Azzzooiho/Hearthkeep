// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// Pack kinds.
const (
	PackBehavior = "behavior"
	PackResource = "resource"
)

// Pack is an add-on pack installed on a Bedrock server.
type Pack struct {
	ID          string
	Name        string
	Description string
	// Version is the manifest's version: [1, 0, 0] or "1.0.0".
	Version json.RawMessage
	Kind    string
	Folder  string
	// Attached says whether the server's world uses the pack.
	Attached bool
}

type packManifest struct {
	Header struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		UUID        string          `json:"uuid"`
		Version     json.RawMessage `json:"version"`
	} `json:"header"`
	Modules []struct {
		Type string `json:"type"`
	} `json:"modules"`
}

type worldPackRef struct {
	PackID  string          `json:"pack_id"`
	Version json.RawMessage `json:"version"`
}

var (
	uuidRe       = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	unsafeNameRe = regexp.MustCompile(`[^A-Za-z0-9_\-]+`)
)

// parseManifest reads a pack's manifest.json and says which kind it is.
func parseManifest(data []byte) (packManifest, string, error) {
	var mf packManifest
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if err := json.Unmarshal(data, &mf); err != nil {
		return mf, "", say.Errorf("manifest.json is not valid JSON: %w", err)
	}
	if !uuidRe.MatchString(mf.Header.UUID) {
		return mf, "", say.Errorf("manifest.json has no valid header.uuid")
	}
	if len(mf.Header.Version) == 0 {
		return mf, "", say.Errorf("manifest.json has no header.version")
	}
	kind := ""
	for _, md := range mf.Modules {
		switch md.Type {
		case "resources":
			if kind == "" {
				kind = PackResource
			}
		case "data", "script", "javascript", "client_data":
			kind = PackBehavior
		case "skin_pack", "world_template":
			return mf, "", say.Errorf("%q is a %s, which a server does not use", mf.Header.Name, strings.ReplaceAll(md.Type, "_", " "))
		}
	}
	if kind == "" {
		return mf, "", say.Errorf("%q has no behaviour or resource module", mf.Header.Name)
	}
	return mf, kind, nil
}

func (m *Manager) packsTemplate(ctx context.Context, id string) (*templates.Template, *templates.Packs, string, error) {
	in, err := m.Get(ctx, id)
	if err != nil {
		return nil, nil, "", err
	}
	t, err := m.Template(in)
	if err != nil {
		return nil, nil, "", err
	}
	if t.Packs == nil {
		return nil, nil, "", say.Errorf("%w: this game has no add-on packs", ErrInvalid)
	}
	world := templates.Format(t.WithDefaults(in.Settings)[t.Packs.WorldSetting])
	if world == "" || strings.ContainsAny(world, "/\\") || world == "." || world == ".." {
		return nil, nil, "", say.Errorf("%w: the world folder name is not set", ErrInvalid)
	}
	return t, t.Packs, path.Join(t.Packs.WorldsDir, world), nil
}

func packDir(pk *templates.Packs, kind string) string {
	if kind == PackResource {
		return pk.ResourceDir
	}
	return pk.BehaviorDir
}

func worldListFile(world, kind string) string {
	return path.Join(world, "world_"+kind+"_packs.json")
}

// isProgramPath reports whether p is one of the game's own files.
func isProgramPath(t *templates.Template, p string) bool {
	for _, pat := range t.Backup.Program {
		if ok, _ := path.Match(strings.TrimSuffix(pat, "/"), p); ok {
			return true
		}
	}
	return false
}

// Packs lists the add-on packs installed on a server; the game's own packs
// are left out.
func (m *Manager) Packs(ctx context.Context, id string) ([]Pack, error) {
	t, pk, world, err := m.packsTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []Pack{}
	for _, kind := range []string{PackBehavior, PackResource} {
		attached, err := m.worldPacks(ctx, id, world, kind)
		if err != nil {
			return nil, err
		}
		dir := packDir(pk, kind)
		entries, err := m.ListFiles(ctx, id, dir)
		if err != nil {
			if isMissing(err) {
				continue
			}
			return nil, err
		}
		for _, e := range entries {
			folder := path.Join(dir, e.Name)
			if !e.IsDir || isProgramPath(t, folder) {
				continue
			}
			data, _, err := m.readFile(ctx, id, path.Join(folder, "manifest.json"))
			if err != nil || data == nil {
				continue
			}
			mf, _, err := parseManifest(data)
			if err != nil {
				continue
			}
			out = append(out, Pack{
				ID: strings.ToLower(mf.Header.UUID), Name: mf.Header.Name, Description: mf.Header.Description,
				Version: mf.Header.Version, Kind: kind, Folder: folder,
				Attached: slices.ContainsFunc(attached, func(r worldPackRef) bool { return strings.EqualFold(r.PackID, mf.Header.UUID) }),
			})
		}
	}
	return out, nil
}

func isMissing(err error) bool { return errors.Is(err, ErrFileMissing) }

func (m *Manager) worldPacks(ctx context.Context, id, world, kind string) ([]worldPackRef, error) {
	var refs []worldPackRef
	if err := m.readJSONList(ctx, id, worldListFile(world, kind), &refs); err != nil {
		return nil, err
	}
	return refs, nil
}

func (m *Manager) setWorldPacks(ctx context.Context, id, world, kind string, refs []worldPackRef) error {
	if refs == nil {
		refs = []worldPackRef{}
	}
	data, err := json.MarshalIndent(refs, "", "  ")
	if err != nil {
		return err
	}
	if err := m.writeFile(ctx, id, worldListFile(world, kind), append(data, '\n')); err != nil {
		return fileErr(err)
	}
	return nil
}

// InstallPacks installs the packs in an uploaded .mcpack, .mcaddon or .zip
// file and, when attach is set, turns them on for the server's world. A
// pack already installed (same ID) is replaced. The uploaded file is
// removed afterwards.
func (m *Manager) InstallPacks(ctx context.Context, id, upload string, attach bool) ([]Pack, error) {
	t, pk, world, err := m.packsTemplate(ctx, id)
	if err != nil {
		return nil, err
	}
	lower := strings.ToLower(upload)
	if !strings.HasSuffix(lower, ".mcpack") && !strings.HasSuffix(lower, ".mcaddon") && !strings.HasSuffix(lower, ".zip") {
		return nil, say.Errorf("%w: upload a .mcpack, .mcaddon or .zip file", ErrInvalid)
	}
	staging := ".hearthkeep/packs-" + newID()
	defer func() { _ = m.DeleteFiles(context.WithoutCancel(ctx), id, []string{staging, upload}) }()
	if _, _, err := m.Extract(ctx, id, upload, staging); err != nil {
		return nil, err
	}
	// An .mcaddon may hold .mcpack files: unpack those too.
	dirs, err := m.findManifests(ctx, id, staging, 0, true)
	if err != nil {
		return nil, err
	}
	if len(dirs) == 0 {
		return nil, say.Errorf("%w: no pack found (no manifest.json inside)", ErrInvalid)
	}
	installed := []Pack{}
	for _, dir := range dirs {
		data, _, err := m.readFile(ctx, id, path.Join(dir, "manifest.json"))
		if err != nil {
			return installed, fileErr(err)
		}
		mf, kind, err := parseManifest(data)
		if err != nil {
			return installed, fmt.Errorf("%w: %s: %w", ErrInvalid, path.Base(dir), err)
		}
		uuid := strings.ToLower(mf.Header.UUID)
		name := strings.Trim(unsafeNameRe.ReplaceAllString(mf.Header.Name, "_"), "_")
		if len(name) > 40 {
			name = name[:40]
		}
		if name == "" {
			name = "pack"
		}
		dest := path.Join(packDir(pk, kind), name+"-"+uuid[:8])
		if isProgramPath(t, dest) {
			dest = path.Join(packDir(pk, kind), "addon-"+name+"-"+uuid[:8])
		}
		// Replace an installed copy of the same pack, wherever it is.
		current, err := m.Packs(ctx, id)
		if err != nil {
			return installed, err
		}
		for _, p := range current {
			if p.ID == uuid && p.Kind == kind {
				if err := m.DeleteFiles(ctx, id, []string{p.Folder}); err != nil {
					return installed, err
				}
			}
		}
		if err := m.MakeDir(ctx, id, packDir(pk, kind)); err != nil {
			return installed, err
		}
		if err := m.Move(ctx, id, dir, dest); err != nil {
			return installed, err
		}
		p := Pack{ID: uuid, Name: mf.Header.Name, Description: mf.Header.Description, Version: mf.Header.Version, Kind: kind, Folder: dest}
		if attach {
			if err := m.attach(ctx, id, world, p, true); err != nil {
				return installed, err
			}
			p.Attached = true
		}
		installed = append(installed, p)
	}
	return installed, nil
}

// findManifests returns the folders under dir that hold a manifest.json,
// unpacking nested .mcpack files first when unpack is set.
func (m *Manager) findManifests(ctx context.Context, id, dir string, depth int, unpack bool) ([]string, error) {
	if depth > 4 {
		return nil, nil
	}
	entries, err := m.ListFiles(ctx, id, dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir && strings.EqualFold(e.Name, "manifest.json") {
			return []string{dir}, nil
		}
	}
	for _, e := range entries {
		p := path.Join(dir, e.Name)
		switch {
		case e.IsDir:
			sub, err := m.findManifests(ctx, id, p, depth+1, unpack)
			if err != nil {
				return nil, err
			}
			out = append(out, sub...)
		case unpack && strings.HasSuffix(strings.ToLower(e.Name), ".mcpack"):
			into := strings.TrimSuffix(p, path.Ext(p)) + "-unpacked"
			if _, _, err := m.Extract(ctx, id, p, into); err != nil {
				return nil, err
			}
			sub, err := m.findManifests(ctx, id, into, depth+1, false)
			if err != nil {
				return nil, err
			}
			out = append(out, sub...)
		}
	}
	return out, nil
}

// SetPackAttached turns a pack on or off for the server's world.
func (m *Manager) SetPackAttached(ctx context.Context, id, packID string, on bool) (Pack, error) {
	_, _, world, err := m.packsTemplate(ctx, id)
	if err != nil {
		return Pack{}, err
	}
	p, err := m.findPack(ctx, id, packID)
	if err != nil {
		return Pack{}, err
	}
	if err := m.attach(ctx, id, world, p, on); err != nil {
		return Pack{}, err
	}
	p.Attached = on
	return p, nil
}

// DeletePack detaches a pack and removes its folder.
func (m *Manager) DeletePack(ctx context.Context, id, packID string) error {
	_, _, world, err := m.packsTemplate(ctx, id)
	if err != nil {
		return err
	}
	p, err := m.findPack(ctx, id, packID)
	if err != nil {
		return err
	}
	if err := m.attach(ctx, id, world, p, false); err != nil {
		return err
	}
	return m.DeleteFiles(ctx, id, []string{p.Folder})
}

func (m *Manager) findPack(ctx context.Context, id, packID string) (Pack, error) {
	packs, err := m.Packs(ctx, id)
	if err != nil {
		return Pack{}, err
	}
	for _, p := range packs {
		if strings.EqualFold(p.ID, packID) {
			return p, nil
		}
	}
	return Pack{}, say.Errorf("%w: no pack %s", ErrFileMissing, packID)
}

func (m *Manager) attach(ctx context.Context, id, world string, p Pack, on bool) error {
	refs, err := m.worldPacks(ctx, id, world, p.Kind)
	if err != nil {
		return err
	}
	refs = slices.DeleteFunc(refs, func(r worldPackRef) bool { return strings.EqualFold(r.PackID, p.ID) })
	if on {
		refs = append(refs, worldPackRef{PackID: p.ID, Version: p.Version})
	}
	if err := m.MakeDir(ctx, id, world); err != nil {
		return err
	}
	return m.setWorldPacks(ctx, id, world, p.Kind, refs)
}
