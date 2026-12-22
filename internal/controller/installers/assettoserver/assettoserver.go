// SPDX-License-Identifier: AGPL-3.0-or-later

// Package assettoserver resolves AssettoServer versions. AssettoServer is
// a community server for Assetto Corsa (https://github.com/compujuckel/AssettoServer,
// AGPL-3.0) that runs natively on Linux; the panel runs the project's own
// container image, so installing means choosing the image tag.
//
// Sources (checked December 2026):
//   - Releases: GitHub releases of compujuckel/AssettoServer, tags "vX.Y.Z"
//     (and "vX.Y.Z-preN" pre-releases).
//   - Image: Docker Hub compujuckel/assettoserver, tagged with the release
//     version without the "v" (.github/workflows/docker.yaml, metadata-action
//     type=semver,pattern={{version}}). Entry point /app/AssettoServer
//     --plugins-from-workdir, working directory /data (docker/Dockerfile).
//     Tried by hand: 0.0.54 runs as an unprivileged user with a read-only
//     root file system.
package assettoserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/gameversion"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// DefaultReleasesURL lists the project's GitHub releases.
const DefaultReleasesURL = "https://api.github.com/repos/compujuckel/AssettoServer/releases?per_page=30"

const cacheTTL = 30 * time.Minute

var versionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-pre[0-9]+)?$`)

// Resolver reads releases.
type Resolver struct {
	URL    string
	Client *http.Client

	mu       sync.Mutex
	releases []release
	at       time.Time
}

type release struct {
	Tag        string `json:"tag_name"`
	Prerelease bool   `json:"prerelease"`
	Draft      bool   `json:"draft"`
}

// NewResolver returns a resolver for GitHub.
func NewResolver() *Resolver {
	return &Resolver{URL: DefaultReleasesURL, Client: &http.Client{Timeout: 30 * time.Second}}
}

func (r *Resolver) list(ctx context.Context) ([]release, error) {
	r.mu.Lock()
	if r.releases != nil && time.Since(r.at) < cacheTTL {
		out := r.releases
		r.mu.Unlock()
		return out, nil
	}
	r.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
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
		return nil, fmt.Errorf("GitHub releases: HTTP %s", res.Status)
	}
	var rel []release
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("GitHub releases: %w", err)
	}
	r.mu.Lock()
	r.releases, r.at = rel, time.Now()
	r.mu.Unlock()
	return rel, nil
}

// List describes the releases on GitHub, newest first. Pre-releases are
// experimental.
func (r *Resolver) List(ctx context.Context) (*gameversion.VersionList, error) {
	rel, err := r.list(ctx)
	if err != nil {
		return nil, err
	}
	out := &gameversion.VersionList{Versions: []gameversion.GameVersion{}}
	for _, x := range rel {
		v := strings.TrimPrefix(x.Tag, "v")
		if x.Draft || !versionRe.MatchString(v) {
			continue
		}
		if !x.Prerelease && out.Latest == "" {
			out.Latest = v
		}
		out.Versions = append(out.Versions, gameversion.GameVersion{ID: v, Experimental: x.Prerelease})
	}
	return out, nil
}

// ErrNoRelease means GitHub listed no usable release.
var ErrNoRelease = say.New("no AssettoServer release found")

// Resolve turns "latest" into the newest stable version and checks the
// form of any other version.
func (r *Resolver) Resolve(ctx context.Context, v string) (string, error) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v != "" && v != "latest" {
		if !versionRe.MatchString(v) {
			return "", say.Errorf("%q is not an AssettoServer version (use latest or a number like 0.0.54)", v)
		}
		return v, nil
	}
	l, err := r.List(ctx)
	if err != nil {
		return "", err
	}
	if l.Latest == "" {
		return "", ErrNoRelease
	}
	return l.Latest, nil
}
