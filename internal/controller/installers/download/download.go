// SPDX-License-Identifier: AGPL-3.0-or-later

// Package download installs servers whose template says where to download
// them: from pinned addresses with checksums, or from the releases of a
// GitHub repository. GitHub publishes a SHA-256 "digest" for every release
// file uploaded since June 2025
// (https://github.blog/changelog/2025-06-03-releases-now-expose-digests-for-release-assets/);
// files without one are not installed.
package download

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/gameversion"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// GitHubAPI is GitHub's API.
const GitHubAPI = "https://api.github.com"

const cacheTTL = 30 * time.Minute

// ErrNotFound means the version does not exist or cannot be installed.
var ErrNotFound = say.New("version not found")

// File is what to download for one version.
type File struct {
	Version, Name, URL, SHA256 string
	Experimental               bool
	// problem says why this version cannot be installed.
	problem string
}

// Resolver finds the versions.
type Resolver struct {
	GitHub string
	Client *http.Client

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	releases []release
	at       time.Time
}

type release struct {
	Tag        string `json:"tag_name"`
	Prerelease bool   `json:"prerelease"`
	Draft      bool   `json:"draft"`
	Assets     []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

// NewResolver returns a resolver for GitHub.
func NewResolver() *Resolver {
	return &Resolver{GitHub: GitHubAPI, Client: &http.Client{Timeout: 30 * time.Second}}
}

func (r *Resolver) releases(ctx context.Context, repo string) ([]release, error) {
	r.mu.Lock()
	c, ok := r.cache[repo]
	r.mu.Unlock()
	if ok && time.Since(c.at) < cacheTTL {
		return c.releases, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.GitHub+"/repos/"+repo+"/releases?per_page=50", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", version.UserAgent())
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, say.Errorf("GitHub releases of %s: HTTP %s", repo, res.Status)
	}
	var rel []release
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&rel); err != nil {
		return nil, say.Errorf("GitHub releases of %s: %w", repo, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache == nil {
		r.cache = map[string]cached{}
	}
	r.cache[repo] = cached{rel, time.Now()}
	return rel, nil
}

// files lists every version, newest first.
func (r *Resolver) files(ctx context.Context, d *templates.Download) ([]File, error) {
	var out []File
	for _, v := range d.Versions {
		out = append(out, File{Version: v.ID, Name: path.Base(strings.SplitN(v.URL, "?", 2)[0]), URL: v.URL, SHA256: v.SHA256, Experimental: v.Experimental})
	}
	if d.GitHub == nil {
		return out, nil
	}
	re, err := regexp.Compile(`^(?:` + d.GitHub.Asset + `)$`)
	if err != nil {
		return nil, err
	}
	rel, err := r.releases(ctx, d.GitHub.Repo)
	if err != nil {
		return nil, err
	}
	for _, x := range rel {
		if x.Draft {
			continue
		}
		f := File{Version: x.Tag, Experimental: x.Prerelease, problem: "has no server for this system"}
		for _, a := range x.Assets {
			if !re.MatchString(a.Name) {
				continue
			}
			sum, ok := strings.CutPrefix(a.Digest, "sha256:")
			switch {
			case f.Name != "":
				f.problem = "has more than one file that fits"
			case !ok || !strings.HasPrefix(a.URL, "https://"):
				f.problem = "is too old: GitHub has no checksum for it"
			default:
				f.problem = ""
			}
			f.Name, f.URL, f.SHA256 = a.Name, a.URL, sum
		}
		out = append(out, f)
	}
	return out, nil
}

func latest(fs []File) (File, bool) {
	for _, f := range fs {
		if f.problem == "" && !f.Experimental {
			return f, true
		}
	}
	return File{}, false
}

// List describes the versions for the picker.
func (r *Resolver) List(ctx context.Context, d *templates.Download) (*gameversion.VersionList, error) {
	fs, err := r.files(ctx, d)
	if err != nil {
		return nil, err
	}
	out := &gameversion.VersionList{Versions: []gameversion.GameVersion{}}
	if f, ok := latest(fs); ok {
		out.Latest = f.Version
	}
	for _, f := range fs {
		v := gameversion.GameVersion{ID: f.Version, Experimental: f.Experimental}
		if f.problem != "" {
			v.Unsupported = "This version " + f.problem + "."
		}
		out.Versions = append(out.Versions, v)
	}
	return out, nil
}

// Resolve finds a version, or the newest stable one for "latest".
func (r *Resolver) Resolve(ctx context.Context, d *templates.Download, v string) (File, error) {
	fs, err := r.files(ctx, d)
	if err != nil {
		return File{}, err
	}
	if v == "" || v == "latest" {
		f, ok := latest(fs)
		if !ok {
			return File{}, say.Errorf("%w: there is no version to install", ErrNotFound)
		}
		return f, nil
	}
	for _, f := range fs {
		if f.Version == v {
			if f.problem != "" {
				return File{}, fmt.Errorf("%w: version %s %s", ErrNotFound, v, f.problem)
			}
			return f, nil
		}
	}
	return File{}, fmt.Errorf("%w: %q", ErrNotFound, v)
}

// Ops are the steps an installation is made of.
type Ops interface {
	Download(ctx context.Context, url, path, sha1, sha256 string) error
	ExtractFrom(ctx context.Context, archive, from, dest string, keep []string) (int, error)
	SetExecutable(ctx context.Context, paths ...string) error
	Delete(ctx context.Context, paths ...string) error
	Log(msg string)
}

// Install downloads and unpacks a version. from is the rendered
// Download.From.
func Install(ctx context.Context, ops Ops, d *templates.Download, f File, from string) error {
	ops.Log("Installing version " + f.Version + ".")
	if !templates.IsArchive(f.Name) {
		if d.Path == "" {
			return say.Errorf("the template does not say where %s goes", f.Name)
		}
		if err := ops.Download(ctx, f.URL, d.Path, "", f.SHA256); err != nil {
			return err
		}
	} else {
		tmp := ".hearthkeep/download-" + f.Name
		if err := ops.Download(ctx, f.URL, tmp, "", f.SHA256); err != nil {
			return err
		}
		ops.Log("Unpacking…")
		n, err := ops.ExtractFrom(ctx, tmp, from, ".", d.Keep)
		if err != nil {
			return fmt.Errorf("unpack: %w", err)
		}
		if n == 0 {
			return say.Errorf("the download has no files in %q; the template does not fit this version", from)
		}
		if err := ops.Delete(ctx, tmp); err != nil {
			return err
		}
	}
	if len(d.Executable) > 0 {
		if err := ops.SetExecutable(ctx, d.Executable...); err != nil {
			return say.Errorf("mark the programs: %w", err)
		}
	}
	return nil
}
