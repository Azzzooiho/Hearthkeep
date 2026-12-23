// SPDX-License-Identifier: AGPL-3.0-or-later

// Package modpacks reads modpack files: Modrinth's .mrpack and CurseForge's
// .zip. It decides which files belong on a server and refuses packs that
// try to write outside the server's folder. The instances package installs
// what it returns.
package modpacks

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Limits on what a pack may contain. The largest popular packs have a few
// hundred mods and about 5,000 settings files.
const (
	// MaxPackSize bounds a pack file.
	MaxPackSize = 1 << 30
	maxIndex    = 32 << 20
	maxEntries  = 100_000
	maxFiles    = 5_000
	// maxOverrides bounds the unpacked size of the files in the pack.
	maxOverrides = 4 << 30
)

// ErrBadPack means the file is not a modpack the panel can use.
var ErrBadPack = say.New("this modpack cannot be used")

// Hosts are where an .mrpack may download files from. Modrinth's format
// allows these four and refuses packs that name others.
var Hosts = []string{"cdn.modrinth.com", "github.com", "raw.githubusercontent.com", "gitlab.com"}

// File is a file a pack downloads.
type File struct {
	// Path is where it goes, relative to the server's folder.
	Path   string
	URL    string
	SHA1   string
	SHA512 string
	Size   int64
	// Optional files work without being installed; they are installed.
	Optional bool
	// ProjectID and VersionID name it on Source, when known.
	Source    string
	ProjectID string
	VersionID string
}

// Override is a file inside the pack, usually settings.
type Override struct {
	Path string
	Size int64
	f    *zip.File
}

// Open reads the file.
func (o Override) Open() (io.ReadCloser, error) { return o.f.Open() }

// Why a file is left out.
const (
	// LeftClient: the pack says it is only for the players' computers.
	LeftClient = "client"
	// LeftLooks: shaders, resource packs and other things a server never uses.
	LeftLooks = "looks"
	// LeftSite: its page says it does not run on servers.
	LeftSite = "site"
	// LeftBlocked: the author does not allow other programs to download it.
	LeftBlocked = "blocked"
)

// Left is a file that is not installed on the server.
type Left struct {
	Path string
	Why  string
	// Page is where people can get it, for blocked files.
	Page string
}

// Pack is a modpack, reduced to what a server needs.
type Pack struct {
	Name      string
	Version   string
	Summary   string
	Minecraft string
	// Flavor is the panel's server type: fabric, forge, neoforge, vanilla.
	Flavor        string
	LoaderVersion string
	Files         []File
	Overrides     []Override
	Left          []Left
	// Marked means the pack tells client files and server files apart.
	Marked bool

	// CurseForge packs name their files by number; see curseforge.go.
	Refs []Ref
}

// Mods counts the mods for the server, downloaded or in the pack.
func (p *Pack) Mods() int {
	n := 0
	for _, f := range p.Files {
		if IsMod(f.Path) {
			n++
		}
	}
	for _, o := range p.Overrides {
		if IsMod(o.Path) {
			n++
		}
	}
	return n
}

// Size is how much the server's files take up.
func (p *Pack) Size() int64 {
	var n int64
	for _, f := range p.Files {
		n += f.Size
	}
	for _, o := range p.Overrides {
		n += o.Size
	}
	return n
}

// IsMod reports whether a path is a mod the server loads.
func IsMod(p string) bool {
	return path.Dir(p) == "mods" && strings.HasSuffix(strings.ToLower(p), ".jar")
}

// Read reads a modpack of either kind.
func Read(r io.ReaderAt, size int64) (*Pack, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, say.Errorf("%w: it is not a modpack file (.mrpack, or a CurseForge .zip)", ErrBadPack)
	}
	if len(z.File) > maxEntries {
		return nil, say.Errorf("%w: it has more than %d files", ErrBadPack, maxEntries)
	}
	for _, f := range z.File {
		switch f.Name {
		case "modrinth.index.json":
			return readModrinth(z, f)
		case "manifest.json":
			return readCurseForge(z, f)
		}
	}
	return nil, say.Errorf("%w: it has no list of mods inside. Choose the file made for launchers (.mrpack), not a server pack", ErrBadPack)
}

func readJSON(f *zip.File, v any) error {
	rc, err := f.Open()
	if err != nil {
		return say.Errorf("%w: %s cannot be read", ErrBadPack, f.Name)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, maxIndex+1))
	if err != nil {
		return say.Errorf("%w: %s cannot be read", ErrBadPack, f.Name)
	}
	if len(data) > maxIndex {
		return say.Errorf("%w: %s is too large", ErrBadPack, f.Name)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return errors.Join(say.Errorf("%w: %s cannot be read", ErrBadPack, f.Name), err)
	}
	return nil
}

// Modrinth's pack format 1, read from its documentation and checked against
// eight popular packs in December 2026:
//
//	modrinth.index.json {formatVersion: 1, game: "minecraft", versionId, name,
//	  summary?, files: [{path, hashes: {sha1, sha512}, env?: {client, server},
//	  downloads: [url], fileSize}], dependencies: {minecraft, forge,
//	  neoforge, "fabric-loader", "quilt-loader"}}
//
// env values are required, optional and unsupported. overrides/ goes to
// both sides, server-overrides/ only to servers (after overrides/, so it
// wins), client-overrides/ only to players.
type modrinthIndex struct {
	FormatVersion int    `json:"formatVersion"`
	Game          string `json:"game"`
	VersionID     string `json:"versionId"`
	Name          string `json:"name"`
	Summary       string `json:"summary"`
	Files         []struct {
		Path   string `json:"path"`
		Hashes struct {
			SHA1   string `json:"sha1"`
			SHA512 string `json:"sha512"`
		} `json:"hashes"`
		Env *struct {
			Server string `json:"server"`
		} `json:"env"`
		Downloads []string `json:"downloads"`
		FileSize  int64    `json:"fileSize"`
	} `json:"files"`
	Dependencies map[string]string `json:"dependencies"`
}

func readModrinth(z *zip.Reader, f *zip.File) (*Pack, error) {
	var ix modrinthIndex
	if err := readJSON(f, &ix); err != nil {
		return nil, err
	}
	if ix.FormatVersion != 1 || ix.Game != "" && ix.Game != "minecraft" {
		return nil, say.Errorf("%w: it uses a format this panel does not know yet", ErrBadPack)
	}
	if len(ix.Files) > maxFiles {
		return nil, say.Errorf("%w: it has more than %d files", ErrBadPack, maxFiles)
	}
	p := &Pack{Name: oneLine(ix.Name), Version: oneLine(ix.VersionID), Summary: oneLine(ix.Summary), Minecraft: ix.Dependencies["minecraft"]}
	if err := p.setLoader(ix.Dependencies); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, xf := range ix.Files {
		clean, err := SafePath(xf.Path)
		if err != nil {
			return nil, err
		}
		if xf.Env != nil && xf.Env.Server == "unsupported" {
			p.Marked = true
			p.Left = append(p.Left, Left{Path: clean, Why: LeftClient})
			continue
		}
		if looksOnly(clean) {
			p.Left = append(p.Left, Left{Path: clean, Why: LeftLooks})
			continue
		}
		if reserved(clean) {
			continue
		}
		if seen[strings.ToLower(clean)] {
			return nil, say.Errorf("%w: it lists %q twice", ErrBadPack, clean)
		}
		seen[strings.ToLower(clean)] = true
		if !sha1Re.MatchString(xf.Hashes.SHA1) || xf.Hashes.SHA512 != "" && !sha512Re.MatchString(xf.Hashes.SHA512) {
			return nil, say.Errorf("%w: %q has no checksum, so a wrong file could not be noticed", ErrBadPack, clean)
		}
		u, err := pickURL(clean, xf.Downloads)
		if err != nil {
			return nil, err
		}
		file := File{
			Path: clean, URL: u, SHA1: strings.ToLower(xf.Hashes.SHA1), SHA512: strings.ToLower(xf.Hashes.SHA512),
			Size: max(xf.FileSize, 0), Optional: xf.Env != nil && xf.Env.Server == "optional",
		}
		// https://cdn.modrinth.com/data/<project>/versions/<version>/<file>
		if m := modrinthURLRe.FindStringSubmatch(u); m != nil {
			file.Source, file.ProjectID, file.VersionID = "modrinth", m[1], m[2]
		}
		p.Files = append(p.Files, file)
	}
	return p, p.readOverrides(z, "overrides", "server-overrides")
}

var (
	modrinthURLRe = regexp.MustCompile(`^https://cdn\.modrinth\.com/data/([0-9A-Za-z]{8})/versions/([0-9A-Za-z]{8})/`)
	sha1Re        = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	sha512Re      = regexp.MustCompile(`^[0-9a-fA-F]{128}$`)
	versionRe     = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,63}$`)
)

func (p *Pack) setLoader(deps map[string]string) error {
	for _, l := range [][2]string{{"fabric-loader", "fabric"}, {"neoforge", "neoforge"}, {"forge", "forge"}} {
		if v := deps[l[0]]; v != "" {
			p.Flavor, p.LoaderVersion = l[1], v
			break
		}
	}
	if p.Flavor == "" {
		if deps["quilt-loader"] != "" {
			return say.Errorf("%w: it needs Quilt, which this panel cannot install. Look for a Fabric version of the pack", ErrBadPack)
		}
		p.Flavor = "vanilla"
	}
	if !versionRe.MatchString(p.Minecraft) || p.LoaderVersion != "" && !versionRe.MatchString(p.LoaderVersion) {
		return say.Errorf("%w: it does not say which Minecraft version it needs", ErrBadPack)
	}
	return nil
}

func pickURL(name string, urls []string) (string, error) {
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err == nil && u.Scheme == "https" && u.User == nil && u.Port() == "" && slices.Contains(Hosts, u.Hostname()) {
			return raw, nil
		}
	}
	return "", say.Errorf("%w: it wants to download %q from a website that modpacks may not use", ErrBadPack, name)
}

// SafePath cleans a path from a pack, or refuses the pack: a path that
// leaves the server's folder is never an accident.
func SafePath(name string) (string, error) {
	bad := say.Errorf("%w: it tries to put a file in a place it must not (%q)", ErrBadPack, name)
	if name == "" || len(name) > 1000 || !utf8.ValidString(name) || strings.HasPrefix(name, "/") ||
		strings.ContainsAny(name, "\\:\x00\r\n") {
		return "", bad
	}
	for part := range strings.SplitSeq(strings.TrimSuffix(name, "/"), "/") {
		if part == ".." || len(part) > 255 {
			return "", bad
		}
	}
	clean := path.Clean(name)
	if clean == "." {
		return "", bad
	}
	return clean, nil
}

// reserved are paths the panel looks after itself. A pack's copy is
// ignored.
func reserved(p string) bool {
	p = strings.ToLower(p)
	top, _, _ := strings.Cut(p, "/")
	switch top {
	case ".hearthkeep", ".hearthkeep-installer.jar", "eula.txt", "server.jar", "fabric-server-launch.jar", "user_jvm_args.txt", "run.sh", "run.bat",
		"ops.json", "whitelist.json", "banned-players.json", "banned-ips.json":
		return true
	}
	return p == "mods/.hearthkeep-mods.json"
}

// looksOnly are files only a player's game uses.
func looksOnly(p string) bool {
	p = strings.ToLower(p)
	top, _, sub := strings.Cut(p, "/")
	if sub {
		return top == "shaderpacks" || top == "resourcepacks" || top == "screenshots"
	}
	switch p {
	case "options.txt", "optionsof.txt", "optionsshaders.txt", "servers.dat", "icon.png", "instance.png":
		return true
	}
	return false
}

func (p *Pack) readOverrides(z *zip.Reader, dirs ...string) error {
	at := map[string]int{}
	var total int64
	for _, dir := range dirs {
		for _, f := range z.File {
			rel, ok := strings.CutPrefix(f.Name, dir+"/")
			if !ok || rel == "" || strings.HasSuffix(f.Name, "/") {
				if strings.Contains(f.Name, `\`) || strings.Contains(f.Name, "../") {
					_, err := SafePath(f.Name)
					return err
				}
				continue
			}
			clean, err := SafePath(rel)
			if err != nil {
				return err
			}
			if !f.Mode().IsRegular() {
				return say.Errorf("%w: it tries to put a file in a place it must not (%q)", ErrBadPack, rel)
			}
			if reserved(clean) {
				continue
			}
			if looksOnly(clean) {
				continue // often thousands of files; not worth listing
			}
			total += int64(f.UncompressedSize64) //nolint:gosec // checked below
			if f.UncompressedSize64 > maxOverrides || total > maxOverrides {
				return say.Errorf("%w: the files inside are too large", ErrBadPack)
			}
			o := Override{Path: clean, Size: int64(f.UncompressedSize64), f: f} //nolint:gosec // bounded above
			if i, ok := at[strings.ToLower(clean)]; ok {
				p.Overrides[i] = o
				continue
			}
			at[strings.ToLower(clean)] = len(p.Overrides)
			p.Overrides = append(p.Overrides, o)
		}
	}
	// A file that the pack both contains and downloads: its own copy wins.
	p.Files = slices.DeleteFunc(p.Files, func(f File) bool { _, ok := at[strings.ToLower(f.Path)]; return ok })
	return nil
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return s
}

// LeaveOut moves files the server does not need from Files and Overrides
// to Left.
func (p *Pack) LeaveOut(why string, drop func(path string) bool) {
	p.Files = slices.DeleteFunc(p.Files, func(f File) bool {
		if !drop(f.Path) {
			return false
		}
		p.Left = append(p.Left, Left{Path: f.Path, Why: why})
		return true
	})
	p.Overrides = slices.DeleteFunc(p.Overrides, func(o Override) bool {
		if !drop(o.Path) {
			return false
		}
		p.Left = append(p.Left, Left{Path: o.Path, Why: why})
		return true
	})
}

// MemoryMiB estimates how much memory a server with this many mods needs.
// It is a rule of thumb, not a promise: some mods need far more than others.
func MemoryMiB(modCount int) int {
	switch {
	case modCount <= 20:
		return 3072
	case modCount <= 60:
		return 4096
	case modCount <= 130:
		return 6144
	case modCount <= 250:
		return 8192
	default:
		return 10240
	}
}
