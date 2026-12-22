// SPDX-License-Identifier: AGPL-3.0-or-later

package minecraft

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Ops are the agent operations an install needs. The controller provides
// them over the agent API; tests use fakes.
type Ops interface {
	// Download fetches url into path (relative to the data directory).
	Download(ctx context.Context, url, path, sha1, sha256 string) error
	// RunJava runs java with args in the instance's data directory using
	// the given Java version's image, and returns the exit code.
	RunJava(ctx context.Context, java int, args []string) (int, error)
	// Exists reports whether a path exists.
	Exists(ctx context.Context, path string) (bool, error)
	// List returns the names in a directory.
	List(ctx context.Context, dir string) ([]string, error)
	// Delete removes paths; missing paths are not an error.
	Delete(ctx context.Context, paths ...string) error
	// Log reports progress to the user.
	Log(msg string)
}

// Request is what to install.
type Request struct {
	Flavor        string
	Version       string
	LoaderVersion string
}

// Result is stored with the instance and available to the template as
// .Install: java, launch, version, flavor, build.
type Result map[string]string

const (
	serverJar    = "server.jar"
	fabricJar    = "fabric-server-launch.jar"
	installerJar = ".hearthkeep-installer.jar"
)

var flavorNames = map[string]string{
	"vanilla": "Vanilla", "paper": "Paper", "purpur": "Purpur",
	"fabric": "Fabric", "forge": "Forge", "neoforge": "NeoForge",
}

// FlavorName is a server type's name for people.
func FlavorName(flavor string) string {
	if n, ok := flavorNames[flavor]; ok {
		return n
	}
	return flavor
}

// LaunchFiles are the files an install replaces in place. Forge and
// NeoForge keep each version in a folder of its own.
var LaunchFiles = []string{serverJar, fabricJar}

// isMissing recognises a missing download from the agent's error text.
func isMissing(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "HTTP 404") || errors.Is(err, ErrNotFound))
}

// Install resolves and installs a server into the instance's data
// directory and says how to launch it.
func Install(ctx context.Context, r *Resolver, ops Ops, req Request) (Result, error) {
	name := flavorNames[req.Flavor]
	ops.Log(fmt.Sprintf("Looking up %s %s…", name, req.Version))
	res, err := r.Resolve(ctx, req.Flavor, req.Version, req.LoaderVersion)
	if err != nil {
		return nil, err
	}
	desc := fmt.Sprintf("%s %s", name, res.MCVersion)
	if res.Build != "" {
		desc += " (" + res.Build + ")"
	}
	java := JavaImageVersion(res.Java)
	ops.Log(fmt.Sprintf("Installing %s, which needs Java %d.", desc, res.Java))
	if res.Note != "" {
		ops.Log(res.Note)
	}
	out := Result{
		"flavor":  req.Flavor,
		"version": res.MCVersion,
		"build":   res.Build,
		"java":    strconv.Itoa(java),
	}
	switch req.Flavor {
	case "vanilla", "paper", "purpur":
		if err := download(ctx, ops, res, serverJar); err != nil {
			return nil, err
		}
		out["launch"] = "-jar " + serverJar
	case "fabric":
		// The launcher downloads the vanilla server itself on first start.
		if err := download(ctx, ops, res, fabricJar); err != nil {
			return nil, err
		}
		out["launch"] = "-jar " + fabricJar
	case "forge", "neoforge":
		launch, err := runInstaller(ctx, ops, res, java)
		if err != nil {
			return nil, err
		}
		out["launch"] = launch
	default:
		return nil, say.Errorf("unknown server type %q", req.Flavor)
	}
	ops.Log(fmt.Sprintf("Installed %s.", desc))
	return out, nil
}

func download(ctx context.Context, ops Ops, res *Resolution, dest string) error {
	var last error
	for _, u := range res.DownloadURLs {
		ops.Log("Downloading " + u)
		err := ops.Download(ctx, u, dest, res.SHA1, res.SHA256)
		if err == nil {
			return nil
		}
		last = err
		if !isMissing(err) {
			return err
		}
	}
	return fmt.Errorf("download failed: %w", last)
}

func runInstaller(ctx context.Context, ops Ops, res *Resolution, java int) (string, error) {
	if err := download(ctx, ops, res, installerJar); err != nil {
		return "", err
	}
	defer func() {
		_ = ops.Delete(context.WithoutCancel(ctx), installerJar, installerJar+".log")
	}()
	ops.Log("Running the " + flavorNames[res.Flavor] + " installer. This can take a few minutes.")
	code, err := ops.RunJava(ctx, java, []string{"-jar", installerJar, "--installServer"})
	if err != nil {
		return "", fmt.Errorf("installer: %w", err)
	}
	if code != 0 {
		return "", say.Errorf("the installer failed with exit code %d (see the output above)", code)
	}
	return findLaunch(ctx, ops, res)
}

// findLaunch works out how to start an installed Forge or NeoForge server.
// Modern versions (Minecraft 1.17+) write a JVM argument file; older Forge
// versions produce a runnable jar.
func findLaunch(ctx context.Context, ops Ops, res *Resolution) (string, error) {
	var argFiles []string
	switch {
	case res.Flavor == "forge":
		argFiles = append(argFiles, fmt.Sprintf("libraries/net/minecraftforge/forge/%s-%s/unix_args.txt", res.MCVersion, res.Build))
	case strings.HasPrefix(res.Build, "1.20.1-"):
		argFiles = append(argFiles, fmt.Sprintf("libraries/net/neoforged/forge/%s/unix_args.txt", res.Build))
	default:
		argFiles = append(argFiles, fmt.Sprintf("libraries/net/neoforged/neoforge/%s/unix_args.txt", res.Build))
	}
	for _, f := range argFiles {
		ok, err := ops.Exists(ctx, f)
		if err != nil {
			return "", err
		}
		if ok {
			return "@" + f, nil
		}
	}
	names, err := ops.List(ctx, ".")
	if err != nil {
		return "", err
	}
	prefix := "forge-" + res.MCVersion + "-" + res.Build
	var shim string
	for _, n := range names {
		if !strings.HasSuffix(n, ".jar") || !strings.HasPrefix(n, prefix) || strings.Contains(n, "installer") {
			continue
		}
		if strings.HasSuffix(n, "-shim.jar") {
			shim = n
			continue
		}
		return "-jar " + path.Clean(n), nil
	}
	if shim != "" {
		return "-jar " + shim, nil
	}
	return "", say.New("the installer finished but no server jar or argument file was found")
}
