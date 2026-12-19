// SPDX-License-Identifier: AGPL-3.0-or-later

// Package minecraft resolves and installs Minecraft: Java Edition servers:
// Vanilla, Paper, Purpur, Fabric, Forge and NeoForge.
//
// API sources (checked December 2026 against the clients in
// https://github.com/itzg/mc-image-helper, which the widely used
// itzg/minecraft-server image runs):
//
//   - Mojang version manifest:
//     https://launchermeta.mojang.com/mc/game/version_manifest_v2.json
//     -> versions[].{id,type,url}; each version JSON has
//     downloads.server.{url,sha1} and javaVersion.majorVersion.
//   - PaperMC "Fill" API v3 (https://fill.papermc.io/swagger-ui/):
//     /v3/projects/paper/versions -> versions[].{version.{id,java.version.minimum},builds[]}
//     /v3/projects/paper/versions/{v}/builds/latest -> {id,channel,downloads["server:default"].{url,checksums.sha256}}
//   - Purpur API v2: /v2/purpur -> {versions[]}; /v2/purpur/{v} -> {builds.latest};
//     /v2/purpur/{v}/{build}/download.
//   - Fabric meta v2: /v2/versions/game, /v2/versions/loader/{game},
//     /v2/versions/installer, and the server launcher at
//     /v2/versions/loader/{game}/{loader}/{installer}/server/jar.
//   - Forge: https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json
//     -> promos{"<mc>-recommended"|"<mc>-latest": "<forge>"}; installers at
//     https://maven.minecraftforge.net/net/minecraftforge/forge/<mc>-<forge>/forge-<mc>-<forge>-installer.jar
//   - NeoForge: https://maven.neoforged.net/releases/net/neoforged/neoforge/maven-metadata.xml;
//     version X.Y.B is for Minecraft 1.X.Y (1.X when Y is 0); from 2026 the
//     year-based A.B.C.D is for Minecraft A.B.C (A.B when C is 0).
//     Minecraft 1.20.1 uses the artifact net.neoforged:forge instead.
package minecraft

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/free-amp/internal/version"
)

// Endpoints are the API base URLs; tests point them at fakes.
type Endpoints struct {
	MojangManifest string
	Paper          string
	Purpur         string
	Fabric         string
	ForgePromos    string
	ForgeMaven     string
	NeoForgeMaven  string
}

// DefaultEndpoints are the real services.
var DefaultEndpoints = Endpoints{
	MojangManifest: "https://launchermeta.mojang.com/mc/game/version_manifest_v2.json",
	Paper:          "https://fill.papermc.io",
	Purpur:         "https://api.purpurmc.org",
	Fabric:         "https://meta.fabricmc.net",
	ForgePromos:    "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json",
	ForgeMaven:     "https://maven.minecraftforge.net",
	NeoForgeMaven:  "https://maven.neoforged.net/releases",
}

// Flavors are the supported server types.
var Flavors = []string{"vanilla", "paper", "purpur", "fabric", "forge", "neoforge"}

// Resolver looks up versions and download URLs. It caches API responses
// for a few minutes.
type Resolver struct {
	EP     Endpoints
	Client *http.Client

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	body []byte
	at   time.Time
}

// NewResolver returns a resolver for the real services.
func NewResolver() *Resolver {
	return &Resolver{EP: DefaultEndpoints, Client: &http.Client{Timeout: 30 * time.Second}}
}

// ErrNotFound means a version does not exist for the server type.
var ErrNotFound = errors.New("not found")

const cacheTTL = 10 * time.Minute

func (r *Resolver) get(ctx context.Context, url string) ([]byte, error) {
	r.mu.Lock()
	if r.cache == nil {
		r.cache = map[string]cached{}
	}
	if c, ok := r.cache[url]; ok && time.Since(c.at) < cacheTTL {
		r.mu.Unlock()
		return c.body, nil
	}
	r.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Hearthkeep/"+version.Version+" (+https://github.com/azzzooiho/free-amp)")
	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%s: %w", url, ErrNotFound)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %s", url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.cache[url] = cached{body: body, at: time.Now()}
	r.mu.Unlock()
	return body, nil
}

func (r *Resolver) getJSON(ctx context.Context, url string, v any) error {
	body, err := r.get(ctx, url)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("%s: %w", url, err)
	}
	return nil
}

// ---- Mojang ----

type mojangManifest struct {
	Latest struct {
		Release string `json:"release"`
	} `json:"latest"`
	Versions []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"versions"`
}

type mojangVersion struct {
	Downloads struct {
		Server *struct {
			URL  string `json:"url"`
			SHA1 string `json:"sha1"`
		} `json:"server"`
	} `json:"downloads"`
	JavaVersion struct {
		MajorVersion int `json:"majorVersion"`
	} `json:"javaVersion"`
}

func (r *Resolver) mojang(ctx context.Context) (*mojangManifest, error) {
	var m mojangManifest
	if err := r.getJSON(ctx, r.EP.MojangManifest, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Resolver) mojangVersion(ctx context.Context, id string) (*mojangVersion, error) {
	m, err := r.mojang(ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range m.Versions {
		if v.ID == id {
			var mv mojangVersion
			if err := r.getJSON(ctx, v.URL, &mv); err != nil {
				return nil, err
			}
			return &mv, nil
		}
	}
	return nil, fmt.Errorf("Minecraft %s: %w", id, ErrNotFound)
}

// javaFor returns the Java major version Mojang says a Minecraft version
// needs. Very old versions have no entry and run on Java 8.
// javaFor returns the Java major version Mojang's metadata asks for.
// Versions from before the field existed (1.16 and older) need Java 8.
func (r *Resolver) javaFor(ctx context.Context, mc string) (int, error) {
	mv, err := r.mojangVersion(ctx, mc)
	if err != nil {
		return 0, err
	}
	if mv.JavaVersion.MajorVersion == 0 {
		return 8, nil
	}
	return mv.JavaVersion.MajorVersion, nil
}

// JavaImageVersion picks the Java runtime image for a required version:
// the smallest long-term-support release that is new enough.
func JavaImageVersion(required int) int {
	for _, lts := range []int{8, 11, 17, 21, 25} {
		if lts >= required {
			return lts
		}
	}
	return required
}

// ---- version ordering ----

// CompareVersions orders version strings such as 1.21.4, 1.21, 26.1,
// 0.16.10 and 47.3.0. Numeric parts compare as numbers; a release sorts
// after its pre-releases (1.21 > 1.21-rc1).
func CompareVersions(a, b string) int {
	ma, pa, _ := strings.Cut(a, "-")
	mb, pb, _ := strings.Cut(b, "-")
	as, bs := strings.Split(ma, "."), strings.Split(mb, ".")
	for i := 0; i < max(len(as), len(bs)); i++ {
		var x, y string
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		xi, xerr := strconv.Atoi(x)
		yi, yerr := strconv.Atoi(y)
		switch {
		case x == y:
			continue
		case x == "":
			return -1
		case y == "":
			return 1
		case xerr == nil && yerr == nil:
			return cmpInt(xi, yi)
		default:
			return strings.Compare(x, y)
		}
	}
	switch {
	case pa == pb:
		return 0
	case pa == "":
		return 1
	case pb == "":
		return -1
	default:
		return strings.Compare(pa, pb)
	}
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func newest(vs []string) string {
	if len(vs) == 0 {
		return ""
	}
	return slices.MaxFunc(vs, CompareVersions)
}

// ---- resolution ----

// Resolution is what to install.
type Resolution struct {
	Flavor    string
	MCVersion string
	// Build is the Paper/Purpur build, or the loader version for Fabric,
	// Forge and NeoForge.
	Build string
	Java  int
	// Download is the server jar or, for Forge and NeoForge, the installer.
	DownloadURLs []string
	SHA1         string
	SHA256       string
	// Note is shown to the user (e.g. "experimental build").
	Note string
}

// Resolve finds what to install for a flavor, Minecraft version ("latest"
// or e.g. "1.21.4") and optional loader version.
func (r *Resolver) Resolve(ctx context.Context, flavor, mc, loader string) (*Resolution, error) {
	if mc == "" {
		mc = "latest"
	}
	var (
		res *Resolution
		err error
	)
	switch flavor {
	case "vanilla":
		res, err = r.resolveVanilla(ctx, mc)
	case "paper":
		res, err = r.resolvePaper(ctx, mc)
	case "purpur":
		res, err = r.resolvePurpur(ctx, mc)
	case "fabric":
		res, err = r.resolveFabric(ctx, mc, loader)
	case "forge":
		res, err = r.resolveForge(ctx, mc, loader)
	case "neoforge":
		res, err = r.resolveNeoForge(ctx, mc, loader)
	default:
		return nil, fmt.Errorf("unknown server type %q", flavor)
	}
	if err != nil {
		return nil, err
	}
	res.Flavor = flavor
	j, err := r.javaFor(ctx, res.MCVersion)
	switch {
	case err != nil && res.Java == 0:
		// Do not guess: the wrong Java fails at start with a confusing error.
		return nil, fmt.Errorf("find the Java version Minecraft %s needs: %w", res.MCVersion, err)
	case err == nil && j > res.Java:
		res.Java = j
	}
	return res, nil
}

func (r *Resolver) resolveVanilla(ctx context.Context, mc string) (*Resolution, error) {
	if mc == "latest" {
		m, err := r.mojang(ctx)
		if err != nil {
			return nil, err
		}
		mc = m.Latest.Release
	}
	mv, err := r.mojangVersion(ctx, mc)
	if err != nil {
		return nil, err
	}
	if mv.Downloads.Server == nil {
		return nil, fmt.Errorf("Mojang offers no server download for Minecraft %s", mc)
	}
	return &Resolution{MCVersion: mc, DownloadURLs: []string{mv.Downloads.Server.URL}, SHA1: mv.Downloads.Server.SHA1}, nil
}

type paperVersions struct {
	Versions []struct {
		Version struct {
			ID   string `json:"id"`
			Java struct {
				Version struct {
					Minimum int `json:"minimum"`
				} `json:"version"`
			} `json:"java"`
		} `json:"version"`
		Builds []int `json:"builds"`
	} `json:"versions"`
}

type paperBuild struct {
	ID        int    `json:"id"`
	Channel   string `json:"channel"`
	Downloads map[string]struct {
		Name      string `json:"name"`
		URL       string `json:"url"`
		Checksums struct {
			SHA256 string `json:"sha256"`
		} `json:"checksums"`
	} `json:"downloads"`
}

func (r *Resolver) paperBuild(ctx context.Context, v string) (*paperBuild, error) {
	var b paperBuild
	if err := r.getJSON(ctx, fmt.Sprintf("%s/v3/projects/paper/versions/%s/builds/latest", r.EP.Paper, v), &b); err != nil {
		return nil, err
	}
	return &b, nil
}

func stableChannel(c string) bool { return c == "STABLE" || c == "RECOMMENDED" }

func (r *Resolver) resolvePaper(ctx context.Context, mc string) (*Resolution, error) {
	var pv paperVersions
	if err := r.getJSON(ctx, r.EP.Paper+"/v3/projects/paper/versions", &pv); err != nil {
		return nil, err
	}
	javaMin := map[string]int{}
	var candidates []string
	for _, v := range pv.Versions {
		if len(v.Builds) == 0 {
			continue
		}
		javaMin[v.Version.ID] = v.Version.Java.Version.Minimum
		candidates = append(candidates, v.Version.ID)
	}
	slices.SortFunc(candidates, func(a, b string) int { return CompareVersions(b, a) })
	pick := func(v string, b *paperBuild) (*Resolution, error) {
		d, ok := b.Downloads["server:default"]
		if !ok || d.URL == "" {
			return nil, fmt.Errorf("Paper %s build %d has no server download", v, b.ID)
		}
		res := &Resolution{MCVersion: v, Build: strconv.Itoa(b.ID), Java: javaMin[v], DownloadURLs: []string{d.URL}, SHA256: d.Checksums.SHA256}
		if !stableChannel(b.Channel) {
			res.Note = fmt.Sprintf("Paper marks build %d for %s as %s (experimental).", b.ID, v, strings.ToLower(b.Channel))
		}
		return res, nil
	}
	if mc != "latest" {
		if !slices.Contains(candidates, mc) {
			return nil, fmt.Errorf("Paper has no builds for Minecraft %s: %w", mc, ErrNotFound)
		}
		b, err := r.paperBuild(ctx, mc)
		if err != nil {
			return nil, err
		}
		return pick(mc, b)
	}
	// Newest version whose latest build is stable; look at a few at most.
	for i, v := range candidates {
		if i >= 6 {
			break
		}
		b, err := r.paperBuild(ctx, v)
		if err != nil {
			return nil, err
		}
		if stableChannel(b.Channel) {
			return pick(v, b)
		}
	}
	return nil, fmt.Errorf("no stable Paper build found: %w", ErrNotFound)
}

func (r *Resolver) resolvePurpur(ctx context.Context, mc string) (*Resolution, error) {
	var p struct {
		Versions []string `json:"versions"`
	}
	if err := r.getJSON(ctx, r.EP.Purpur+"/v2/purpur", &p); err != nil {
		return nil, err
	}
	if mc == "latest" {
		mc = newest(p.Versions)
	} else if !slices.Contains(p.Versions, mc) {
		return nil, fmt.Errorf("Purpur has no builds for Minecraft %s: %w", mc, ErrNotFound)
	}
	var v struct {
		Builds struct {
			Latest string `json:"latest"`
		} `json:"builds"`
	}
	if err := r.getJSON(ctx, fmt.Sprintf("%s/v2/purpur/%s", r.EP.Purpur, mc), &v); err != nil {
		return nil, err
	}
	if v.Builds.Latest == "" {
		return nil, fmt.Errorf("Purpur has no builds for Minecraft %s: %w", mc, ErrNotFound)
	}
	// UNVERIFIED: Purpur's API also reports an MD5 per build; we rely on TLS
	// only, as itzg's client does.
	return &Resolution{
		MCVersion:    mc,
		Build:        v.Builds.Latest,
		DownloadURLs: []string{fmt.Sprintf("%s/v2/purpur/%s/%s/download", r.EP.Purpur, mc, v.Builds.Latest)},
	}, nil
}

type fabricVersion struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

func newestStable(vs []fabricVersion) string {
	var s []string
	for _, v := range vs {
		if v.Stable {
			s = append(s, v.Version)
		}
	}
	return newest(s)
}

func (r *Resolver) resolveFabric(ctx context.Context, mc, loader string) (*Resolution, error) {
	var games []fabricVersion
	if err := r.getJSON(ctx, r.EP.Fabric+"/v2/versions/game", &games); err != nil {
		return nil, err
	}
	if mc == "latest" {
		mc = newestStable(games)
	} else if !slices.ContainsFunc(games, func(g fabricVersion) bool { return g.Version == mc }) {
		return nil, fmt.Errorf("Fabric does not support Minecraft %s: %w", mc, ErrNotFound)
	}
	var loaders []struct {
		Loader fabricVersion `json:"loader"`
	}
	if err := r.getJSON(ctx, fmt.Sprintf("%s/v2/versions/loader/%s", r.EP.Fabric, mc), &loaders); err != nil {
		return nil, err
	}
	var lv []fabricVersion
	for _, l := range loaders {
		lv = append(lv, l.Loader)
	}
	if loader == "" {
		loader = newestStable(lv)
	} else if !slices.ContainsFunc(lv, func(l fabricVersion) bool { return l.Version == loader }) {
		return nil, fmt.Errorf("Fabric loader %s does not exist for Minecraft %s: %w", loader, mc, ErrNotFound)
	}
	var installers []fabricVersion
	if err := r.getJSON(ctx, r.EP.Fabric+"/v2/versions/installer", &installers); err != nil {
		return nil, err
	}
	inst := newestStable(installers)
	if loader == "" || inst == "" {
		return nil, fmt.Errorf("no stable Fabric loader or installer found: %w", ErrNotFound)
	}
	return &Resolution{
		MCVersion:    mc,
		Build:        loader,
		DownloadURLs: []string{fmt.Sprintf("%s/v2/versions/loader/%s/%s/%s/server/jar", r.EP.Fabric, mc, loader, inst)},
	}, nil
}

func (r *Resolver) resolveForge(ctx context.Context, mc, loader string) (*Resolution, error) {
	var p struct {
		Promos map[string]string `json:"promos"`
	}
	if err := r.getJSON(ctx, r.EP.ForgePromos, &p); err != nil {
		return nil, err
	}
	if mc == "latest" {
		var mcs []string
		for k := range p.Promos {
			if v, ok := strings.CutSuffix(k, "-latest"); ok {
				mcs = append(mcs, v)
			}
		}
		mc = newest(mcs)
	}
	if loader == "" {
		loader = p.Promos[mc+"-recommended"]
		if loader == "" {
			loader = p.Promos[mc+"-latest"]
		}
		if loader == "" {
			return nil, fmt.Errorf("Forge has no builds for Minecraft %s: %w", mc, ErrNotFound)
		}
	}
	// Forge changed its version naming a few times; try each scheme.
	var urls []string
	for _, v := range []string{mc + "-" + loader, mc + "-" + loader + "-" + mc, mc + "-" + loader + "-mc172"} {
		urls = append(urls, fmt.Sprintf("%s/net/minecraftforge/forge/%s/forge-%s-installer.jar", r.EP.ForgeMaven, v, v))
	}
	return &Resolution{MCVersion: mc, Build: loader, DownloadURLs: urls}, nil
}

type mavenMetadata struct {
	Versioning struct {
		Versions []string `xml:"versions>version"`
	} `xml:"versioning"`
}

func (r *Resolver) mavenVersions(ctx context.Context, url string) ([]string, error) {
	body, err := r.get(ctx, url)
	if err != nil {
		return nil, err
	}
	var m mavenMetadata
	if err := xml.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	return m.Versioning.Versions, nil
}

// NeoForgeMinecraft maps a NeoForge version to its Minecraft version and
// reports whether it is a release (not beta or alpha).
func NeoForgeMinecraft(v string) (mc string, release, beta bool, ok bool) {
	num, qual, hasQual := strings.Cut(v, "-")
	// "1.20.1-47.1.3" is a Forge-style version, not a NeoForge one.
	if hasQual && qual != "" && qual[0] >= '0' && qual[0] <= '9' {
		return "", false, false, false
	}
	parts := strings.Split(num, ".")
	for _, p := range parts {
		if _, err := strconv.Atoi(p); err != nil {
			return "", false, false, false
		}
	}
	release = !hasQual
	beta = hasQual && strings.EqualFold(qual, "beta")
	switch len(parts) {
	case 3: // X.Y.B -> 1.X.Y
		mc = "1." + parts[0]
		if parts[1] != "0" {
			mc += "." + parts[1]
		}
	case 4: // A.B.C.D -> A.B.C (year-based)
		mc = parts[0] + "." + parts[1]
		if parts[2] != "0" {
			mc += "." + parts[2]
		}
	default:
		return "", false, false, false
	}
	return mc, release, beta, true
}

func (r *Resolver) resolveNeoForge(ctx context.Context, mc, loader string) (*Resolution, error) {
	if mc == "1.20.1" {
		vs, err := r.mavenVersions(ctx, r.EP.NeoForgeMaven+"/net/neoforged/forge/maven-metadata.xml")
		if err != nil {
			return nil, err
		}
		if loader == "" {
			var c []string
			for _, v := range vs {
				if strings.HasPrefix(v, "1.20.1-") {
					c = append(c, strings.TrimPrefix(v, "1.20.1-"))
				}
			}
			if loader = newest(c); loader == "" {
				return nil, fmt.Errorf("NeoForge has no builds for Minecraft 1.20.1: %w", ErrNotFound)
			}
		}
		full := "1.20.1-" + strings.TrimPrefix(loader, "1.20.1-")
		return &Resolution{
			MCVersion: mc, Build: full,
			DownloadURLs: []string{fmt.Sprintf("%s/net/neoforged/forge/%s/forge-%s-installer.jar", r.EP.NeoForgeMaven, full, full)},
		}, nil
	}
	vs, err := r.mavenVersions(ctx, r.EP.NeoForgeMaven+"/net/neoforged/neoforge/maven-metadata.xml")
	if err != nil {
		return nil, err
	}
	note := ""
	if loader == "" {
		var releases, betas []string
		var mcs []string
		for _, v := range vs {
			vmc, rel, beta, ok := NeoForgeMinecraft(v)
			if !ok {
				continue
			}
			if rel {
				mcs = append(mcs, vmc)
			}
			if mc != "latest" && vmc != mc {
				continue
			}
			switch {
			case rel:
				releases = append(releases, v)
			case beta:
				betas = append(betas, v)
			}
		}
		if mc == "latest" {
			mc = newest(mcs)
			releases = slices.DeleteFunc(releases, func(v string) bool { m, _, _, _ := NeoForgeMinecraft(v); return m != mc })
		}
		loader = newest(releases)
		if loader == "" {
			loader = newest(betas)
			note = "Only beta NeoForge builds exist for this Minecraft version."
		}
		if loader == "" {
			return nil, fmt.Errorf("NeoForge has no builds for Minecraft %s: %w", mc, ErrNotFound)
		}
	} else {
		if !slices.Contains(vs, loader) {
			return nil, fmt.Errorf("NeoForge %s does not exist: %w", loader, ErrNotFound)
		}
		vmc, _, _, _ := NeoForgeMinecraft(loader)
		if mc != "latest" && vmc != mc {
			return nil, fmt.Errorf("NeoForge %s is for Minecraft %s, not %s", loader, vmc, mc)
		}
		mc = vmc
	}
	return &Resolution{
		MCVersion: mc, Build: loader, Note: note,
		DownloadURLs: []string{fmt.Sprintf("%s/net/neoforged/neoforge/%s/neoforge-%s-installer.jar", r.EP.NeoForgeMaven, loader, loader)},
	}, nil
}

// Versions lists the Minecraft versions a server type supports, newest
// first, for the creation wizard.
func (r *Resolver) Versions(ctx context.Context, flavor string) ([]string, error) {
	var out []string
	switch flavor {
	case "vanilla":
		m, err := r.mojang(ctx)
		if err != nil {
			return nil, err
		}
		for _, v := range m.Versions {
			if v.Type == "release" {
				out = append(out, v.ID)
			}
		}
	case "paper":
		var pv paperVersions
		if err := r.getJSON(ctx, r.EP.Paper+"/v3/projects/paper/versions", &pv); err != nil {
			return nil, err
		}
		for _, v := range pv.Versions {
			if len(v.Builds) > 0 {
				out = append(out, v.Version.ID)
			}
		}
	case "purpur":
		var p struct {
			Versions []string `json:"versions"`
		}
		if err := r.getJSON(ctx, r.EP.Purpur+"/v2/purpur", &p); err != nil {
			return nil, err
		}
		out = p.Versions
	case "fabric":
		var games []fabricVersion
		if err := r.getJSON(ctx, r.EP.Fabric+"/v2/versions/game", &games); err != nil {
			return nil, err
		}
		for _, g := range games {
			if g.Stable {
				out = append(out, g.Version)
			}
		}
	case "forge":
		var p struct {
			Promos map[string]string `json:"promos"`
		}
		if err := r.getJSON(ctx, r.EP.ForgePromos, &p); err != nil {
			return nil, err
		}
		for k := range p.Promos {
			if v, ok := strings.CutSuffix(k, "-latest"); ok {
				out = append(out, v)
			}
		}
	case "neoforge":
		vs, err := r.mavenVersions(ctx, r.EP.NeoForgeMaven+"/net/neoforged/neoforge/maven-metadata.xml")
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{"1.20.1": true}
		out = append(out, "1.20.1")
		for _, v := range vs {
			if mc, rel, _, ok := NeoForgeMinecraft(v); ok && rel && !seen[mc] {
				seen[mc] = true
				out = append(out, mc)
			}
		}
	default:
		return nil, fmt.Errorf("unknown server type %q", flavor)
	}
	out = slices.Compact(slices.SortedFunc(slices.Values(out), func(a, b string) int { return CompareVersions(b, a) }))
	return out, nil
}
