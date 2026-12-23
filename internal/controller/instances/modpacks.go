// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Modpacks. A pack always makes a new server. What is installed is written
// to a file in the server's folder, with a checksum of every file the pack
// brought: backups, restores and copies then always carry it along, and an
// update can tell edited files from untouched ones.

import (
	"context"
	"crypto/sha1" //nolint:gosec // the checksum modpacks use; SHA-512 is checked too when a pack has it
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/defaults"
	"github.com/azzzooiho/hearthkeep/internal/controller/modpacks"
	"github.com/azzzooiho/hearthkeep/internal/controller/mods"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/say"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

const (
	modpackState = ".hearthkeep/modpack.json"
	// modpackFile is an uploaded pack, kept for retries and for players.
	modpackFile = ".hearthkeep/modpack.mrpack"
	// ModpackTemplate is the game modpacks are for.
	ModpackTemplate = "minecraft-java"

	installKeyModpack = "modpack"
	// SourceUpload marks a pack that was uploaded.
	SourceUpload = "upload"

	packCacheAge = 24 * time.Hour
	// diskReserve stays free when a pack is installed.
	diskReserve = 2 << 30
)

// Modpack errors.
var (
	ErrNoModpack = say.New("this server does not run a modpack")
	// ErrModpackVersion means the version was asked to change by hand.
	ErrModpackVersion = say.New("this server runs a modpack, which decides the Minecraft version. Update the modpack instead, or make a new server")
	// ErrLowMemory means the pack needs more memory than it would get.
	ErrLowMemory = say.New("this modpack needs more memory than it would get here, so confirm that you want it anyway")
)

// ModpackRef names a modpack version on a site, or an upload.
type ModpackRef struct {
	Source    string `json:"source"`
	ProjectID string `json:"projectId,omitempty"`
	VersionID string `json:"versionId,omitempty"`
	// Upload is the ID of an uploaded file.
	Upload string `json:"-"`
	// inServer means the uploaded file is in this server's folder.
	inServer string
}

func (r ModpackRef) key() string { return r.Source + "/" + r.ProjectID + "/" + r.VersionID }

// packFile is a file a pack put on the server.
type packFile struct {
	Path    string `json:"p"`
	SHA1    string `json:"h"`
	Size    int64  `json:"s"`
	Project string `json:"id,omitempty"`
}

// Modpack is the pack a server runs.
type Modpack struct {
	ModpackRef
	// Pending means it is not installed yet.
	Pending   bool            `json:"pending,omitempty"`
	Name      string          `json:"name"`
	Version   string          `json:"version"`
	PageURL   string          `json:"pageUrl,omitempty"`
	IconURL   string          `json:"iconUrl,omitempty"`
	Minecraft string          `json:"minecraft"`
	Flavor    string          `json:"flavor"`
	Loader    string          `json:"loader,omitempty"`
	Files     []packFile      `json:"files,omitempty"`
	Left      []modpacks.Left `json:"left,omitempty"`
	At        time.Time       `json:"at"`
	By        string          `json:"by,omitempty"`
}

// packLookup is what the panel asks Modrinth about a pack's files.
type packLookup interface {
	Infos(ctx context.Context, ids []string) (map[string]mods.Info, error)
	VersionInfos(ctx context.Context, ids []string) (map[string]mods.VersionInfo, error)
	ByHash(ctx context.Context, sha1s []string) (map[string]mods.FileInfo, error)
}

type curseLookup interface {
	PackFiles(ctx context.Context, fileIDs []int64) ([]mods.PackFile, error)
}

// openPack is a pack file that has been read and trimmed for a server.
type openPack struct {
	*modpacks.Pack
	meta  Modpack
	file  *os.File
	sums  map[string]string // SHA-1 of overrides, by path
	names map[string]ModEntry
}

func (o *openPack) Close() { _ = o.file.Close() }

// packSource returns a site that has modpacks.
func (m *Manager) packSource(name string) (mods.PackSource, error) {
	src, ok := m.d.Mods[name].(mods.PackSource)
	if !ok {
		return nil, ErrNoSource
	}
	return src, nil
}

func siteErr(err error) error {
	if errors.Is(err, mods.ErrNoKey) || errors.Is(err, mods.ErrNotFound) {
		return errors.Join(ErrInvalid, err)
	}
	return fmt.Errorf("%w: %w", ErrSite, err)
}

// FoundModpack is a pack in the search, with a guess of the memory it needs.
type FoundModpack struct {
	mods.PackProject
	// MemoryMiB is 0 when unknown.
	MemoryMiB int
}

// SearchModpacks searches a site.
func (m *Manager) SearchModpacks(ctx context.Context, source, query, gameVersion, loader string, offset, limit int) ([]FoundModpack, int, error) {
	src, err := m.packSource(source)
	if err != nil {
		return nil, 0, err
	}
	ps, total, err := src.SearchPacks(ctx, query, gameVersion, loader, offset, limit)
	if err != nil {
		return nil, 0, siteErr(err)
	}
	out := make([]FoundModpack, len(ps))
	for i, p := range ps {
		out[i] = FoundModpack{PackProject: p}
		if p.Mods > 0 {
			out[i].MemoryMiB = modpacks.MemoryMiB(p.Mods)
		}
	}
	return out, total, nil
}

// ModpackVersions lists a pack's versions, newest first.
func (m *Manager) ModpackVersions(ctx context.Context, source, projectID string) ([]mods.PackVersion, error) {
	src, err := m.packSource(source)
	if err != nil {
		return nil, err
	}
	vs, err := src.PackVersions(ctx, projectID)
	if err != nil {
		return nil, siteErr(err)
	}
	return vs, nil
}

// ---- pack files on the panel's disk ----

var uploadIDRe = regexp.MustCompile(`^[a-z0-9]{8,40}$`)

func (m *Manager) packPath(name string) string { return filepath.Join(m.d.PackDir, name) }

// tidyPacks removes pack files nobody needs any more.
func (m *Manager) tidyPacks(age time.Duration) {
	entries, err := os.ReadDir(m.d.PackDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && !e.IsDir() && time.Since(fi.ModTime()) >= age {
			_ = os.Remove(m.packPath(e.Name()))
		}
	}
}

// UploadModpack receives a pack file in chunks. The first chunk has no ID
// and gets one.
func (m *Manager) UploadModpack(id string, offset int64, data []byte) (upload string, size int64, err error) {
	if m.d.PackDir == "" {
		return "", 0, ErrNoSource
	}
	if offset < 0 || len(data) > MaxUploadChunk || (id == "") != (offset == 0) || id != "" && !uploadIDRe.MatchString(id) {
		return "", 0, say.Errorf("%w: bad chunk", ErrInvalid)
	}
	if offset+int64(len(data)) > modpacks.MaxPackSize {
		return "", 0, say.Errorf("%w: the file is too large for a modpack", ErrInvalid)
	}
	m.tidyPacks(packCacheAge)
	flags := os.O_WRONLY
	if id == "" {
		if err := os.MkdirAll(m.d.PackDir, 0o700); err != nil {
			return "", 0, err
		}
		id, flags = newID()+newID(), os.O_WRONLY|os.O_CREATE|os.O_EXCL
	}
	f, err := os.OpenFile(m.packPath("up-"+id), flags, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", 0, say.Errorf("%w: the uploaded file is gone. Choose the file again", ErrState)
		}
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	if fi, err := f.Stat(); err != nil || fi.Size() < offset {
		return "", 0, say.Errorf("%w: bad chunk", ErrInvalid)
	}
	if _, err := f.WriteAt(data, offset); err != nil {
		return "", 0, err
	}
	return id, offset + int64(len(data)), f.Close()
}

// packFetch lets one pack download at a time.
var packFetch sync.Mutex

func packClient(c *http.Client) *http.Client {
	out := &http.Client{Timeout: 30 * time.Minute}
	if c != nil {
		*out = *c
	}
	out.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return checkModURL(req.URL.String())
	}
	return out
}

// fetchPack downloads a pack file, or uses the copy from a moment ago.
func (m *Manager) fetchPack(ctx context.Context, f mods.File) (*os.File, error) {
	if m.d.PackDir == "" {
		return nil, ErrNoSource
	}
	if err := checkModURL(f.URL); err != nil {
		return nil, err
	}
	want, h := strings.ToLower(f.SHA512), sha512.New()
	if want == "" {
		want, h = strings.ToLower(f.SHA1), sha1.New() //nolint:gosec // all the site gives
	}
	if want == "" {
		return nil, say.Errorf("%w: the site gives no checksum for this file", ErrInvalid)
	}
	packFetch.Lock()
	defer packFetch.Unlock()
	m.tidyPacks(packCacheAge)
	dest := m.packPath("get-" + want)
	if file, err := os.Open(dest); err == nil { //nolint:gosec // a checksum in the panel's own folder
		return file, nil
	}
	if err := os.MkdirAll(m.d.PackDir, 0o700); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", version.UserAgent())
	resp, err := packClient(m.d.PackHTTP).Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSite, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s answered HTTP %d", ErrSite, req.URL.Host, resp.StatusCode)
	}
	tmp, err := os.CreateTemp(m.d.PackDir, "tmp-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, modpacks.MaxPackSize+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrSite, err)
	case n > modpacks.MaxPackSize:
		return nil, say.Errorf("%w: the file is too large for a modpack", ErrInvalid)
	case hex.EncodeToString(h.Sum(nil)) != want:
		return nil, say.Errorf("%w: the download is damaged or not the right file. Try again later", ErrSite)
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return nil, err
	}
	return os.Open(dest) //nolint:gosec // a checksum in the panel's own folder
}

// packFromServer copies an uploaded pack from a server's folder to the
// panel's disk to read it.
func (m *Manager) packFromServer(ctx context.Context, id string) (*os.File, error) {
	if err := os.MkdirAll(m.d.PackDir, 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(m.d.PackDir, "srv-")
	if err != nil {
		return nil, err
	}
	// Only the open file is needed.
	_ = os.Remove(tmp.Name())
	if err := m.copyOut(ctx, id, modpackFile, tmp); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	return tmp, nil
}

// copyOut writes a server's file to w.
func (m *Manager) copyOut(ctx context.Context, id, p string, w io.Writer) error {
	stream, err := m.d.Agent.ReadFile(ctx, connect.NewRequest(&agentv1.ReadFileRequest{InstanceId: id, Path: p}))
	if err != nil {
		return fileErr(err)
	}
	defer func() { _ = stream.Close() }()
	for stream.Receive() {
		if _, err := w.Write(stream.Msg().GetData()); err != nil {
			return err
		}
	}
	return fileErr(stream.Err())
}

// openModpack gets a pack, reads it and leaves out what a server does not
// need. The caller closes it.
func (m *Manager) openModpack(ctx context.Context, ref ModpackRef) (_ *openPack, err error) {
	o := &openPack{meta: Modpack{ModpackRef: ref}, sums: map[string]string{}, names: map[string]ModEntry{}}
	defer func() {
		if err != nil && o.file != nil {
			o.Close()
		}
	}()
	if ref.Source == SourceUpload {
		if ref.inServer != "" {
			o.file, err = m.packFromServer(ctx, ref.inServer)
		} else {
			if !uploadIDRe.MatchString(ref.Upload) || m.d.PackDir == "" {
				return nil, say.Errorf("%w: the uploaded file is gone. Choose the file again", ErrState)
			}
			if o.file, err = os.Open(m.packPath("up-" + ref.Upload)); errors.Is(err, os.ErrNotExist) {
				err = say.Errorf("%w: the uploaded file is gone. Choose the file again", ErrState)
			}
		}
		if err != nil {
			return nil, err
		}
	} else {
		src, err := m.packSource(ref.Source)
		if err != nil {
			return nil, err
		}
		vs, err := src.PackVersions(ctx, ref.ProjectID)
		if err != nil {
			return nil, siteErr(err)
		}
		i := slices.IndexFunc(vs, func(v mods.PackVersion) bool { return v.ID == ref.VersionID })
		if i < 0 {
			return nil, say.Errorf("%w: the site no longer has this version of the modpack", ErrInvalid)
		}
		if vs[i].Unavailable != "" {
			return nil, fmt.Errorf("%w: %s", ErrInvalid, vs[i].Unavailable)
		}
		p, err := src.Project(ctx, ref.ProjectID)
		if err != nil {
			return nil, siteErr(err)
		}
		if o.file, err = m.fetchPack(ctx, vs[i].File); err != nil {
			return nil, err
		}
		o.meta.Name, o.meta.Version, o.meta.PageURL, o.meta.IconURL = p.Name, vs[i].Name, p.PageURL, p.IconURL
	}
	fi, err := o.file.Stat()
	if err != nil {
		return nil, err
	}
	if o.Pack, err = modpacks.Read(o.file, fi.Size()); err != nil {
		return nil, errors.Join(ErrInvalid, err)
	}
	if ref.Source == SourceUpload {
		h := sha1.New() //nolint:gosec // names the file, nothing more
		if _, err := io.Copy(h, io.NewSectionReader(o.file, 0, fi.Size())); err != nil {
			return nil, err
		}
		o.meta.VersionID = hex.EncodeToString(h.Sum(nil))
		o.meta.Name, o.meta.Version = o.Name, o.Version
	}
	o.meta.Minecraft, o.meta.Flavor, o.meta.Loader = o.Minecraft, o.Flavor, o.LoaderVersion
	if len(o.Refs) > 0 {
		if err := m.resolveCurse(ctx, o.Pack); err != nil {
			return nil, err
		}
	}
	if err := m.trimPack(ctx, o); err != nil {
		return nil, err
	}
	if o.Left == nil {
		o.Left = []modpacks.Left{}
	}
	return o, nil
}

// resolveCurse looks up the files a CurseForge pack names by number.
func (m *Manager) resolveCurse(ctx context.Context, p *modpacks.Pack) error {
	src, ok := m.d.Mods[mods.CurseForge].(curseLookup)
	if !ok {
		return ErrNoSource
	}
	ids := make([]int64, len(p.Refs))
	for i, r := range p.Refs {
		ids[i] = r.FileID
	}
	files, err := src.PackFiles(ctx, ids)
	if err != nil {
		return siteErr(err)
	}
	for _, f := range files {
		dest := path.Join(f.Dir, f.Name)
		switch {
		case f.Dir != "mods":
			p.Left = append(p.Left, modpacks.Left{Path: dest, Why: modpacks.LeftLooks})
			continue
		case f.URL == "" || f.SHA1 == "":
			p.Left = append(p.Left, modpacks.Left{Path: dest, Why: modpacks.LeftBlocked, Page: f.PageURL})
			continue
		}
		if err := safeModFile(f.Name); err != nil {
			return err
		}
		if err := checkModURL(f.URL); err != nil {
			return err
		}
		p.Files = append(p.Files, modpacks.File{
			Path: dest, URL: f.URL, SHA1: f.SHA1, Size: f.Size, Source: mods.CurseForge,
			ProjectID: strconv.FormatInt(f.ProjectID, 10), VersionID: strconv.FormatInt(f.FileID, 10),
		})
	}
	return nil
}

// trimPack names the pack's mods and, when the pack does not tell client
// mods from server mods, leaves out those whose page says they do not run
// on a server: with Forge such a mod can stop the server from starting. A
// mod that a remaining one needs always stays.
func (m *Manager) trimPack(ctx context.Context, o *openPack) error {
	for _, ov := range o.Overrides {
		if modpacks.IsMod(ov.Path) {
			if _, err := o.sum(ov); err != nil {
				return err
			}
		}
	}
	look, ok := m.d.Mods[mods.Modrinth].(packLookup)
	if !ok {
		return nil
	}
	on := map[string]mods.FileInfo{} // mods found on Modrinth, by path
	var hashes []string
	bySum := map[string]string{}
	for _, f := range o.Files {
		if !modpacks.IsMod(f.Path) {
			continue
		}
		if f.Source == mods.Modrinth {
			on[f.Path] = mods.FileInfo{ProjectID: f.ProjectID, VersionID: f.VersionID}
		} else {
			hashes, bySum[f.SHA1] = append(hashes, f.SHA1), f.Path
		}
	}
	for p, sum := range o.sums {
		hashes, bySum[sum] = append(hashes, sum), p
	}
	if len(hashes) > 0 {
		found, err := look.ByHash(ctx, hashes)
		if err != nil {
			return siteErr(err)
		}
		for sum, fi := range found {
			if p := bySum[sum]; p != "" {
				on[p] = fi
			}
		}
	}
	var projects, versions []string
	for _, fi := range on {
		projects, versions = append(projects, fi.ProjectID), append(versions, fi.VersionID)
	}
	slices.Sort(projects)
	slices.Sort(versions)
	infos, err := look.Infos(ctx, slices.Compact(projects))
	if err != nil {
		return siteErr(err)
	}
	vinfos, err := look.VersionInfos(ctx, slices.Compact(versions))
	if err != nil {
		return siteErr(err)
	}
	drop := map[string]bool{}
	if !o.Marked {
		for p, fi := range on {
			if infos[fi.ProjectID].ServerSide == "unsupported" {
				drop[p] = true
			}
		}
		for changed := true; changed; {
			changed = false
			need := map[string]bool{}
			for p, fi := range on {
				if !drop[p] {
					for _, r := range vinfos[fi.VersionID].Requires {
						need[r] = true
					}
				}
			}
			for p := range drop {
				if need[on[p].ProjectID] {
					delete(drop, p)
					changed = true
				}
			}
		}
		o.LeaveOut(modpacks.LeftSite, func(p string) bool { return drop[p] })
	}
	for p, fi := range on {
		if in := infos[fi.ProjectID]; in.Name != "" {
			o.names[p] = ModEntry{
				Source: mods.Modrinth, ProjectID: fi.ProjectID, Name: in.Name, PageURL: in.PageURL,
				VersionID: fi.VersionID, Version: vinfos[fi.VersionID].Name, File: path.Base(p), Pack: true,
			}
		}
	}
	for _, f := range o.Files {
		if _, ok := o.names[f.Path]; !ok && f.Source != "" && modpacks.IsMod(f.Path) {
			o.names[f.Path] = ModEntry{
				Source: f.Source, ProjectID: f.ProjectID, Name: modName(f.Path), VersionID: f.VersionID, File: path.Base(f.Path), Pack: true,
			}
		}
	}
	return nil
}

func modName(p string) string {
	return strings.TrimSuffix(strings.TrimSuffix(path.Base(p), disabledSuffix), ".jar")
}

// sum is the SHA-1 of a file inside the pack.
func (o *openPack) sum(ov modpacks.Override) (string, error) {
	if s, ok := o.sums[ov.Path]; ok {
		return s, nil
	}
	rc, err := ov.Open()
	if err != nil {
		return "", say.Errorf("%w: %s cannot be read", modpacks.ErrBadPack, ov.Path)
	}
	defer func() { _ = rc.Close() }()
	h := sha1.New() //nolint:gosec // compares files, nothing more
	// The size in the listing may lie; what is read must match it.
	n, err := io.Copy(h, io.LimitReader(rc, ov.Size+1))
	if err != nil || n != ov.Size {
		return "", errors.Join(ErrInvalid, say.Errorf("%w: %s cannot be read", modpacks.ErrBadPack, ov.Path))
	}
	s := hex.EncodeToString(h.Sum(nil))
	o.sums[ov.Path] = s
	return s, nil
}

// contents lists every file the pack puts on a server.
func (o *openPack) contents() ([]packFile, error) {
	out := make([]packFile, 0, len(o.Files)+len(o.Overrides))
	for _, f := range o.Files {
		out = append(out, packFile{Path: f.Path, SHA1: f.SHA1, Size: f.Size, Project: projectKey(f.Source, f.ProjectID)})
	}
	for _, ov := range o.Overrides {
		s, err := o.sum(ov)
		if err != nil {
			return nil, err
		}
		pf := packFile{Path: ov.Path, SHA1: s, Size: ov.Size}
		if e, ok := o.names[ov.Path]; ok {
			pf.Project = projectKey(e.Source, e.ProjectID)
		}
		out = append(out, pf)
	}
	return out, nil
}

func projectKey(source, id string) string {
	if source == "" || id == "" {
		return ""
	}
	return source + ":" + id
}

// ModpackPreview is what a pack would put on a new server.
type ModpackPreview struct {
	Modpack
	Mods int
	Size int64
	// Memory is what the server would get, and why.
	Memory defaults.Memory
	// DiskFree is what the machine has left, 0 when unknown.
	DiskFree int64
	// DiskShort means it does not fit.
	DiskShort bool
}

// PreviewModpack reads a pack without installing anything.
func (m *Manager) PreviewModpack(ctx context.Context, ref ModpackRef) (ModpackPreview, error) {
	o, err := m.openModpack(ctx, ref)
	if err != nil {
		return ModpackPreview{}, err
	}
	defer o.Close()
	return m.previewOf(ctx, o)
}

func (m *Manager) previewOf(ctx context.Context, o *openPack) (ModpackPreview, error) {
	p := ModpackPreview{Modpack: o.meta, Mods: o.Mods(), Size: o.Size()}
	p.Left = o.Left
	var err error
	if p.Memory, _, err = m.SuggestMemory(ctx, ModpackTemplate, modpacks.MemoryMiB(p.Mods)); err != nil {
		return p, err
	}
	if res, err := m.d.Agent.GetHostInfo(ctx, connect.NewRequest(&agentv1.GetHostInfoRequest{})); err == nil {
		p.DiskFree = int64(res.Msg.GetHost().GetDataDiskFreeBytes()) //nolint:gosec // fits int64
		p.DiskShort = p.DiskFree > 0 && p.DiskFree < p.Size+diskReserve
	}
	return p, nil
}

// guardModpack refuses to make a server the machine has no room for.
func (m *Manager) guardModpack(ctx context.Context, o *openPack, accept bool) (ModpackPreview, error) {
	p, err := m.previewOf(ctx, o)
	if err != nil {
		return p, err
	}
	if p.DiskShort {
		return p, say.Errorf("%w: the disk is too full for this modpack. It needs about %s, and %s is free", ErrState, gb(p.Size+diskReserve), gb(p.DiskFree))
	}
	if !accept && (p.Memory.Reason == defaults.Less || p.Memory.Reason == defaults.Tight) {
		return p, ErrLowMemory
	}
	return p, nil
}

// ---- what a server has ----

// Modpack returns the pack a server runs, or ErrNoModpack.
func (m *Manager) Modpack(ctx context.Context, id string) (*Modpack, error) {
	data, info, err := m.readFile(ctx, id, modpackState)
	if err != nil {
		return nil, fileErr(err)
	}
	if info == nil {
		return nil, ErrNoModpack
	}
	var p Modpack
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, say.Errorf("the file %s is damaged; restore it from a backup: %w", modpackState, err)
	}
	return &p, nil
}

func (m *Manager) writeModpack(ctx context.Context, id, dest string, p Modpack) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return fileErr(m.writeFile(ctx, id, dest, data))
}

// ModpackDownload copies an uploaded pack file to w, for players.
func (m *Manager) ModpackDownload(ctx context.Context, id string, w io.Writer) error {
	return m.copyOut(ctx, id, modpackFile, w)
}

// keepUpload copies an uploaded pack into a server's folder.
func (m *Manager) keepUpload(ctx context.Context, id, dest string, o *openPack) error {
	if o.meta.Source != SourceUpload {
		return nil
	}
	fi, err := o.file.Stat()
	if err != nil {
		return err
	}
	return fileErr(m.writeFrom(ctx, id, dest, io.NewSectionReader(o.file, 0, fi.Size())))
}

// ---- installing ----

// packDownloads is how many mods are downloaded at once.
const packDownloads = 5

// place downloads and writes files of the pack below a folder of the
// server ("" for the server itself). want picks which, by path.
func (m *Manager) place(ctx context.Context, id, dir string, o *openPack, want func(p string) (dest string, ok bool), have map[string]int64) error {
	type job struct {
		dest string
		f    modpacks.File
	}
	var jobs []job
	for _, f := range o.Files {
		dest, ok := want(f.Path)
		// A finished download from an interrupted install; the agent only
		// puts files in place after checking them.
		if ok && (f.Size == 0 || have[dest] != f.Size) {
			jobs = append(jobs, job{path.Join(dir, dest), f})
		}
	}
	m.panel(ctx, id, fmt.Sprintf("Downloading %d files of the modpack…", len(jobs)))
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer m.setProgress(id, nil)
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		done int
		next = make(chan job)
	)
	for range packDownloads {
		wg.Go(func() {
			for j := range next {
				if err := m.downloadMod(ctx, id, j.dest, mods.File{URL: j.f.URL, SHA1: j.f.SHA1, SHA512: j.f.SHA512}); err != nil {
					cancel(fmt.Errorf("%s: %w", path.Base(j.f.Path), err))
					continue
				}
				mu.Lock()
				done++
				m.setProgress(id, &Progress{Label: "Downloading mods", Done: done, Total: len(jobs), Percent: done * 100 / len(jobs)})
				if done%50 == 0 {
					m.panel(ctx, id, fmt.Sprintf("  %d of %d", done, len(jobs)))
				}
				mu.Unlock()
			}
		})
	}
send:
	for _, j := range jobs {
		select {
		case next <- j:
		case <-ctx.Done():
			break send
		}
	}
	close(next)
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	for _, ov := range o.Overrides {
		dest, ok := want(ov.Path)
		if !ok {
			continue
		}
		rc, err := ov.Open()
		if err != nil {
			return say.Errorf("%w: %s cannot be read", modpacks.ErrBadPack, ov.Path)
		}
		err = m.writeFrom(ctx, id, path.Join(dir, dest), io.LimitReader(rc, ov.Size))
		_ = rc.Close()
		if err != nil {
			return fmt.Errorf("write %s: %w", ov.Path, fileErr(err))
		}
	}
	return nil
}

// sizes returns the sizes of those files that exist.
func (m *Manager) sizes(ctx context.Context, id string, paths []string) (map[string]int64, error) {
	dirs := map[string]bool{}
	for _, p := range paths {
		dirs[path.Dir(p)] = true
	}
	out := map[string]int64{}
	for d := range dirs {
		if d == "." {
			d = ""
		}
		res, err := m.d.Agent.ListFiles(ctx, connect.NewRequest(&agentv1.ListFilesRequest{InstanceId: id, Path: d}))
		if isNotFound(err) {
			continue
		}
		if err != nil {
			return nil, fileErr(err)
		}
		for _, e := range res.Msg.GetEntries() {
			if !e.GetIsDir() {
				out[path.Join(d, e.GetName())] = int64(e.GetSize()) //nolint:gosec // fits int64
			}
		}
	}
	return out, nil
}

// installModpack puts a new server's pack on it, after the server software.
func (m *Manager) installModpack(ctx context.Context, id string, p *Modpack) error {
	ref := p.ModpackRef
	if ref.Source == SourceUpload {
		ref.inServer = id
	}
	m.panel(ctx, id, fmt.Sprintf("Reading the modpack %s %s…", p.Name, p.Version))
	o, err := m.openModpack(ctx, ref)
	if err != nil {
		return err
	}
	defer o.Close()
	files, err := o.contents()
	if err != nil {
		return err
	}
	var paths []string
	for _, f := range o.Files {
		paths = append(paths, f.Path)
	}
	have, err := m.sizes(ctx, id, paths)
	if err != nil {
		return err
	}
	if err := m.place(ctx, id, "", o, func(p string) (string, bool) { return p, true }, have); err != nil {
		return say.Errorf("the modpack's files could not all be downloaded; press Install to go on where it stopped: %w", err)
	}
	mf := modList{}
	for _, e := range o.names {
		if slices.ContainsFunc(files, func(f packFile) bool { return f.Path == path.Join("mods", e.File) }) {
			e.InstalledAt, e.InstalledBy = time.Now().UTC(), p.By
			mf.Mods = append(mf.Mods, e)
		}
	}
	if err := m.writeManifest(ctx, id, "mods", mf); err != nil {
		return err
	}
	done := o.meta
	done.Files, done.Left, done.At, done.By = files, o.Left, time.Now().UTC(), p.By
	if err := m.writeModpack(ctx, id, modpackState, done); err != nil {
		return err
	}
	m.panel(ctx, id, fmt.Sprintf("Installed the modpack with %d mods. %d files are only for players' computers and were left out.", o.Mods(), len(o.Left)))
	return nil
}

// ensureModpack finishes a new server's pack and says which one it runs.
func (m *Manager) ensureModpack(ctx context.Context, in store.Instance) (string, error) {
	p, err := m.Modpack(ctx, in.ID)
	if errors.Is(err, ErrNoModpack) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if p.Pending {
		if err := m.installModpack(ctx, in.ID, p); err != nil {
			return "", err
		}
	}
	return p.key(), nil
}
