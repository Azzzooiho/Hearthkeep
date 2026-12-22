// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/nbt"
)

// Imported worlds are unpacked in this folder first and moved in once the
// user has seen what they are. It is emptied at every server start.
const (
	worldsWork    = ".hearthkeep/worlds"
	worldsStage   = worldsWork + "/unpacked"
	worldUpload   = worldsWork + "/upload"
	opImportWorld = "importing a world"
	opExportWorld = "packing a world"
)

// World errors.
var (
	ErrNoWorlds   = say.New("this game's worlds cannot be managed here")
	ErrNewerWorld = say.New("this world was last played in a newer version of the game than the server runs, which can damage it")
)

// The Nether and the End of a world, which Paper and Spigot keep in folders
// of their own beside it, and where the game itself keeps them.
var sideFolders = []struct{ suffix, dir string }{{"_nether", "DIM-1"}, {"_the_end", "DIM1"}}

// World is a world on a server or in an upload.
type World struct {
	// Folder is its folder: a name on the server, a path in an upload.
	Folder string
	Name   string
	// Version is the game version that last saved it, or "".
	Version string
	Active  bool
	// Newer means the server's version is older than the world's.
	Newer bool
	// SavedAt is when the game last saved it.
	SavedAt time.Time
}

func (m *Manager) worldsOf(ctx context.Context, id string) (store.Instance, *templates.Template, *templates.Worlds, error) {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return in, t, nil, err
	}
	if t.Worlds == nil {
		return in, t, nil, fmt.Errorf("%w: %w", ErrInvalid, ErrNoWorlds)
	}
	return in, t, t.Worlds, nil
}

// readWorld describes the world in a folder; ok is false when there is none.
func (m *Manager) readWorld(ctx context.Context, in store.Instance, t *templates.Template, dir string) (w World, java, ok bool, err error) {
	data, info, err := m.readFile(ctx, in.ID, path.Join(dir, "level.dat"))
	if err != nil {
		return w, false, false, fileErr(err)
	}
	if info == nil || info.GetIsDir() {
		return w, false, false, nil
	}
	w.Folder, w.SavedAt = path.Base(dir), time.Unix(info.GetModTimeUnix(), 0)
	if lv, err := nbt.Level(data); err == nil {
		w.Name, w.Version = strings.TrimSpace(colourRe.ReplaceAllString(lv.Name, "")), lv.Version
	}
	if w.Name == "" {
		w.Name = w.Folder
	}
	if v := in.Install["version"]; v != "" && w.Version != "" {
		w.Newer = m.olderVersion(ctx, t, v, w.Version)
	}
	return w, nbt.IsJava(data), true, nil
}

var colourRe = regexp.MustCompile(`§.?`)

// Worlds lists the worlds on a server.
func (m *Manager) Worlds(ctx context.Context, id string) ([]World, error) {
	in, t, tw, err := m.worldsOf(ctx, id)
	if err != nil {
		return nil, err
	}
	view, err := m.Settings(ctx, id)
	if err != nil {
		return nil, err
	}
	active := templates.Format(view.Values[tw.Setting])
	entries, err := m.ListFiles(ctx, id, tw.Dir)
	if errors.Is(err, ErrFileMissing) {
		return []World{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []World{}
	for _, e := range entries {
		if !e.IsDir || strings.HasPrefix(e.Name, ".") {
			continue
		}
		w, _, ok, err := m.readWorld(ctx, in, t, path.Join(tw.Dir, e.Name))
		if err != nil || !ok {
			continue // one unreadable folder does not hide the others
		}
		w.Active = w.Folder == active
		out = append(out, w)
	}
	if tw.Edition == "java" {
		out = foldSides(out)
	}
	return out, nil
}

// foldSides joins the Nether and End folders to the world they belong to.
func foldSides(ws []World) []World {
	return slices.DeleteFunc(slices.Clone(ws), func(w World) bool {
		for _, s := range sideFolders {
			main, ok := strings.CutSuffix(w.Folder, s.suffix)
			if ok && slices.ContainsFunc(ws, func(o World) bool { return o.Folder == main }) {
				return true
			}
		}
		return false
	})
}

// UploadWorld receives part of a world archive (see UploadChunk).
func (m *Manager) UploadWorld(ctx context.Context, id, name string, offset int64, data []byte, final bool) (int64, error) {
	if _, _, _, err := m.worldsOf(ctx, id); err != nil {
		return 0, err
	}
	ext, err := archiveExt(name)
	if err != nil {
		return 0, err
	}
	return m.UploadChunk(ctx, id, worldUpload+ext, offset, data, final)
}

func archiveExt(name string) (string, error) {
	lower := strings.ToLower(name)
	for _, ext := range []string{".zip", ".mcworld", ".tar.gz", ".tgz", ".tar"} {
		if strings.HasSuffix(lower, ext) {
			return ext, nil
		}
	}
	return "", say.Errorf("%w: send the world as a .zip or .mcworld file", ErrInvalid)
}

// CheckWorld unpacks the uploaded archive and says which worlds are in it.
// name is the name of the uploaded file. Nothing on the server changes.
func (m *Manager) CheckWorld(ctx context.Context, id, name string) ([]World, error) {
	in, t, tw, err := m.worldsOf(ctx, id)
	if err != nil {
		return nil, err
	}
	ext, err := archiveExt(name)
	if err != nil {
		return nil, err
	}
	l, err := m.claim(id, opImportWorld)
	if err != nil {
		return nil, err
	}
	defer m.release(l, "")
	upload := worldUpload + ext
	if err := m.removeIfThere(ctx, id, worldsStage); err != nil {
		return nil, err
	}
	_, _, err = m.Extract(ctx, id, upload, worldsStage)
	_ = m.removeIfThere(context.WithoutCancel(ctx), id, upload)
	var found []World
	if err == nil {
		found, err = m.findWorlds(ctx, in, t, tw, worldsStage, 0)
	}
	if err == nil && len(found) == 0 {
		err = say.Errorf("%w: no world found in %s. A world is a folder with a file named level.dat inside", ErrInvalid, name)
	}
	if err != nil {
		_ = m.removeIfThere(context.WithoutCancel(ctx), id, worldsStage)
		return nil, err
	}
	return found, nil
}

func (m *Manager) findWorlds(ctx context.Context, in store.Instance, t *templates.Template, tw *templates.Worlds, dir string, depth int) ([]World, error) {
	w, java, ok, err := m.readWorld(ctx, in, t, dir)
	if err != nil {
		return nil, err
	}
	if ok {
		if java != (tw.Edition == "java") {
			if java {
				return nil, say.Errorf("%w: %q is a world from Minecraft Java Edition. This server runs Bedrock Edition, which cannot open it", ErrInvalid, w.Name)
			}
			return nil, say.Errorf("%w: %q is a world from Minecraft Bedrock Edition (phone, console or Windows). This server runs Java Edition, which cannot open it", ErrInvalid, w.Name)
		}
		w.Folder = strings.TrimPrefix(strings.TrimPrefix(dir, worldsStage), "/")
		return []World{w}, nil
	}
	if depth >= 5 {
		return nil, nil
	}
	entries, err := m.ListFiles(ctx, in.ID, dir)
	if err != nil {
		return nil, err
	}
	var out []World
	for _, e := range entries {
		if !e.IsDir || e.Name == "__MACOSX" {
			continue
		}
		ws, err := m.findWorlds(ctx, in, t, tw, path.Join(dir, e.Name), depth+1)
		if err != nil {
			return nil, err
		}
		if out = append(out, ws...); len(out) > 100 {
			return nil, say.Errorf("%w: there are more than 100 worlds in this file. Send one world at a time", ErrInvalid)
		}
	}
	return foldSides(out), nil
}

// ImportRequest picks a world that CheckWorld found.
type ImportRequest struct {
	Folder string
	// AcceptNewer imports a world from a newer game version anyway.
	AcceptNewer bool
}

// ImportWorld adds an unpacked world to a stopped server under a free
// folder name and makes it the server's world. The old world stays.
func (m *Manager) ImportWorld(ctx context.Context, id string, req ImportRequest) (World, error) {
	in, t, tw, err := m.worldsOf(ctx, id)
	if err != nil {
		return World{}, err
	}
	if in.InstallState != store.InstallInstalled {
		return World{}, say.Errorf("%w: install the server first", ErrState)
	}
	l, err := m.claim(id, opImportWorld)
	if err != nil {
		return World{}, err
	}
	defer m.release(l, "")
	if m.isRunning(id) {
		return World{}, say.Errorf("%w: stop the server before importing a world", ErrState)
	}
	src := worldsStage
	if f := cleanPath(req.Folder); f != "" {
		src = path.Join(worldsStage, f)
	}
	w, _, ok, err := m.readWorld(ctx, in, t, src)
	if err != nil {
		return World{}, err
	}
	if !ok {
		return World{}, say.Errorf("%w: the uploaded world is gone. Choose the file again", ErrState)
	}
	if w.Newer && !req.AcceptNewer {
		return World{}, say.Errorf("%w (%s; the server runs %s)", ErrNewerWorld, w.Version, in.Install["version"])
	}
	name, err := m.freeWorldName(ctx, id, t, tw, w.Name)
	if err != nil {
		return World{}, err
	}
	if tw.Edition == "java" && src != worldsStage {
		if err := m.joinSides(ctx, id, src); err != nil {
			return World{}, err
		}
	}
	if tw.Dir != "" {
		if err := m.MakeDir(ctx, id, tw.Dir); err != nil {
			return World{}, err
		}
	}
	// From here on finish even if the browser goes away.
	ctx = context.WithoutCancel(ctx)
	if err := m.Move(ctx, id, src, path.Join(tw.Dir, name)); err != nil {
		return World{}, err
	}
	if _, err := m.SaveSettings(ctx, id, map[string]any{tw.Setting: name}); err != nil {
		return World{}, say.Errorf("the world is in the folder %q, but choosing it failed: %w", name, err)
	}
	if err := m.removeIfThere(ctx, id, worldsWork); err != nil {
		m.d.Log.Warn("remove an import's files", "instance", id, "err", err)
	}
	m.panel(ctx, id, fmt.Sprintf("Imported the world %q. It is used from the next start; the old world is still there.", name))
	w.Folder, w.Active = name, true
	return w, nil
}

// joinSides moves Paper's separate Nether and End folders into the world,
// where the game keeps them. Paper moves them out again by itself.
func (m *Manager) joinSides(ctx context.Context, id, src string) error {
	for _, s := range sideFolders {
		from, to := path.Join(src+s.suffix, s.dir), path.Join(src, s.dir)
		for _, taken := range []string{to, path.Join(src, "dimensions")} {
			ok, err := m.exists(ctx, id, taken)
			if err != nil {
				return err
			}
			if ok {
				from = ""
			}
		}
		if from == "" {
			continue
		}
		ok, err := m.exists(ctx, id, from)
		if err != nil {
			return err
		}
		if ok {
			if err := m.Move(ctx, id, from, to); err != nil {
				return err
			}
		}
	}
	return nil
}

// notWorldNames are folders a Minecraft server makes for itself.
var notWorldNames = []string{
	"plugins", "mods", "config", "logs", "libraries", "versions", "cache", "crash-reports", "defaultconfigs", "bundler", "debug", "datapacks", "world_resource_packs",
}

var unsafeWorldRe = regexp.MustCompile(`[^A-Za-z0-9_\- ]+`)

// freeWorldName turns a world's name into a folder name not in use yet.
func (m *Manager) freeWorldName(ctx context.Context, id string, t *templates.Template, tw *templates.Worlds, name string) (string, error) {
	base := strings.Join(strings.Fields(unsafeWorldRe.ReplaceAllString(name, " ")), " ")
	if len(base) > 40 {
		base = strings.TrimSpace(base[:40])
	}
	if base == "" {
		base = "world"
	}
	entries, err := m.ListFiles(ctx, id, tw.Dir)
	if err != nil && !errors.Is(err, ErrFileMissing) {
		return "", err
	}
	taken := func(n string) bool {
		if tw.Dir == "" && slices.Contains(notWorldNames, strings.ToLower(n)) {
			return true
		}
		return slices.ContainsFunc(entries, func(e FileInfo) bool {
			return strings.EqualFold(e.Name, n) || slices.ContainsFunc(sideFolders, func(s struct{ suffix, dir string }) bool { return strings.EqualFold(e.Name, n+s.suffix) })
		})
	}
	for i := 1; i <= 1000; i++ {
		n := base
		if i > 1 {
			n = fmt.Sprintf("%s %d", base, i)
		}
		if taken(n) {
			continue
		}
		if _, err := t.SettingByKey(tw.Setting).Normalize(n); err != nil {
			return "", say.Errorf("%w: the world's name does not work as a folder name: %w", ErrInvalid, err)
		}
		return n, nil
	}
	return "", say.Errorf("%w: there are too many worlds named %q", ErrInvalid, base)
}

// DiscardWorld removes an uploaded world that was not imported.
func (m *Manager) DiscardWorld(ctx context.Context, id string) error {
	if _, _, _, err := m.worldsOf(ctx, id); err != nil {
		return err
	}
	l, err := m.claim(id, opImportWorld)
	if err != nil {
		return err
	}
	defer m.release(l, "")
	return m.removeIfThere(ctx, id, worldsWork)
}

// PackWorld makes a file to download from one of a server's worlds. fetch
// writes it once and removes it; it must be called.
func (m *Manager) PackWorld(ctx context.Context, id, folder string) (filename string, fetch func(ctx context.Context, w io.Writer) error, err error) {
	ws, err := m.Worlds(ctx, id)
	if err != nil {
		return "", nil, err
	}
	i := slices.IndexFunc(ws, func(w World) bool { return w.Folder == folder })
	if i < 0 {
		return "", nil, ErrFileMissing
	}
	_, _, tw, err := m.worldsOf(ctx, id)
	if err != nil {
		return "", nil, err
	}
	l, err := m.claim(id, opExportWorld)
	if err != nil {
		return "", nil, err
	}
	defer m.release(l, "")
	if ws[i].Active && m.isRunning(id) {
		return "", nil, say.Errorf("%w: stop the server before downloading the world it is using, so the copy is complete", ErrState)
	}
	dir := path.Join(tw.Dir, folder)
	entries, err := m.ListFiles(ctx, id, tw.Dir)
	if err != nil {
		return "", nil, err
	}
	paths, ext := []string{dir}, ".zip"
	if tw.Edition == "bedrock" {
		// The game opens .mcworld files, which hold the world's files
		// without a folder around them.
		ext, paths = ".mcworld", nil
		inside, err := m.ListFiles(ctx, id, dir)
		if err != nil {
			return "", nil, err
		}
		for _, e := range inside {
			paths = append(paths, path.Join(dir, e.Name))
		}
	} else {
		for _, s := range sideFolders {
			if slices.ContainsFunc(entries, func(e FileInfo) bool { return e.IsDir && e.Name == folder+s.suffix }) {
				paths = append(paths, dir+s.suffix)
			}
		}
	}
	if err := m.MakeDir(ctx, id, worldsWork); err != nil {
		return "", nil, err
	}
	tmp := path.Join(worldsWork, "download-"+newID()+".zip")
	remove := func() { _ = m.removeIfThere(context.WithoutCancel(ctx), id, tmp) }
	if _, _, err := m.Compress(ctx, id, paths, tmp); err != nil {
		remove()
		return "", nil, err
	}
	return folder + ext, func(ctx context.Context, w io.Writer) error {
		defer remove()
		return m.Download(ctx, id, tmp, w)
	}, nil
}

func (m *Manager) removeIfThere(ctx context.Context, id, p string) error {
	ok, err := m.exists(ctx, id, p)
	if err != nil {
		return fileErr(err)
	}
	if !ok {
		return nil
	}
	return m.DeleteFiles(ctx, id, []string{p})
}
