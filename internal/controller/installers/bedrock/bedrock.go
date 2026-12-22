// SPDX-License-Identifier: AGPL-3.0-or-later

// Package bedrock finds and installs Mojang's Bedrock Dedicated Server.
//
// Sources (checked December 2026):
//   - Download links: Mojang's links API,
//     https://net.web.minecraft-services.net/api/v1.0/download/links (and the
//     net-secondary host), which lists "serverBedrockLinux" and
//     "serverBedrockPreviewLinux" with URLs such as
//     https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-1.26.71.1.zip.
//     The same API is used by itzg/docker-minecraft-bedrock-server
//     (bedrock-entry.sh, lookupDownloadUrlFromMinecraftServices).
//   - Older versions: the API lists only the newest. A specific version is
//     fetched by putting its number into the newest URL, as itzg's image does
//     (replaceVersionInUrl). UNVERIFIED: Mojang does not document that old
//     versions stay downloadable; a missing one fails with a clear error.
//   - Files to keep on update: the zip ships default server.properties,
//     allowlist.json, permissions.json, packetlimitconfig.json and
//     profanity_filter.wlist; worlds, keys and user packs are not in it.
//   - Server identity key: bedrock_server_how_to.html ("Server Identity") in
//     the 1.26.71 zip: an unencrypted P-384 private key in PEM at
//     keys/server_identity_key.pem, otherwise a new identity every start and
//     players must trust the server again.
//   - Mojang publishes no checksum: downloads rely on HTTPS alone.
package bedrock

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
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

// DefaultLinksURLs are Mojang's download link endpoints, tried in order.
var DefaultLinksURLs = []string{
	"https://net.web.minecraft-services.net/api/v1.0/download/links",
	"https://net-secondary.web.minecraft-services.net/api/v1.0/download/links",
}

const (
	typeRelease = "serverBedrockLinux"
	typePreview = "serverBedrockPreviewLinux"
	cacheTTL    = 10 * time.Minute
	// IdentityKey is where the server loads its identity from.
	IdentityKey = "keys/server_identity_key.pem"
	// Binary is the server executable in the data folder.
	Binary = "bedrock_server"
)

// Keep are files from the zip that a user may have changed: an update does
// not overwrite them.
var Keep = []string{"server.properties", "allowlist.json", "permissions.json", "packetlimitconfig.json", "profanity_filter.wlist"}

// ErrNotFound means a version cannot be downloaded.
var ErrNotFound = say.New("not found")

// Resolver looks up download URLs.
type Resolver struct {
	LinksURLs []string
	Client    *http.Client

	mu    sync.Mutex
	links map[string]string
	at    time.Time
}

// NewResolver returns a resolver for Mojang's real service.
func NewResolver() *Resolver {
	return &Resolver{LinksURLs: DefaultLinksURLs, Client: &http.Client{Timeout: 30 * time.Second}}
}

type linksResponse struct {
	Result struct {
		Links []struct {
			DownloadType string `json:"downloadType"`
			DownloadURL  string `json:"downloadUrl"`
		} `json:"links"`
	} `json:"result"`
}

func (r *Resolver) fetchLinks(ctx context.Context) (map[string]string, error) {
	r.mu.Lock()
	if r.links != nil && time.Since(r.at) < cacheTTL {
		l := r.links
		r.mu.Unlock()
		return l, nil
	}
	r.mu.Unlock()
	var errs []error
	for _, u := range r.LinksURLs {
		links, err := r.fetch(ctx, u)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		r.mu.Lock()
		r.links, r.at = links, time.Now()
		r.mu.Unlock()
		return links, nil
	}
	return nil, say.Errorf("could not read Mojang's download links: %w", errors.Join(errs...))
}

func (r *Resolver) fetch(ctx context.Context, u string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", version.UserAgent())
	res, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %s", u, res.Status)
	}
	var lr linksResponse
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&lr); err != nil {
		return nil, fmt.Errorf("%s: %w", u, err)
	}
	out := map[string]string{}
	for _, l := range lr.Result.Links {
		if strings.HasPrefix(l.DownloadURL, "https://") {
			out[l.DownloadType] = l.DownloadURL
		}
	}
	if out[typeRelease] == "" {
		return nil, fmt.Errorf("%s: no %s link", u, typeRelease)
	}
	return out, nil
}

var versionInURL = regexp.MustCompile(`bedrock-server-([0-9][0-9.]*)\.zip$`)

// VersionOf extracts the version from a download URL.
func VersionOf(url string) string {
	if m := versionInURL.FindStringSubmatch(url); m != nil {
		return m[1]
	}
	return ""
}

var versionRe = regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,4}$`)

// Resolve returns the version and download URL. version is "latest",
// "preview" or a number such as 1.26.71.1.
func (r *Resolver) Resolve(ctx context.Context, v string) (string, string, error) {
	links, err := r.fetchLinks(ctx)
	if err != nil {
		return "", "", err
	}
	switch v {
	case "", "latest":
		u := links[typeRelease]
		return VersionOf(u), u, nil
	case "preview":
		u := links[typePreview]
		if u == "" {
			return "", "", say.Errorf("Mojang lists no preview version right now: %w", ErrNotFound)
		}
		return VersionOf(u), u, nil
	}
	if !versionRe.MatchString(v) {
		return "", "", say.Errorf("%q is not a Bedrock version (use latest, preview or a number like 1.26.71.1)", v)
	}
	base := links[typeRelease]
	if VersionOf(base) == "" {
		return "", "", fmt.Errorf("unexpected download URL %s", base)
	}
	return v, versionInURL.ReplaceAllString(base, "bedrock-server-"+v+".zip"), nil
}

// List describes the versions Mojang links to: the current one and, for
// testers, the preview.
func (r *Resolver) List(ctx context.Context) (*gameversion.VersionList, error) {
	links, err := r.fetchLinks(ctx)
	if err != nil {
		return nil, err
	}
	out := &gameversion.VersionList{Versions: []gameversion.GameVersion{}}
	if v := VersionOf(links[typeRelease]); v != "" {
		out.Latest = v
		out.Versions = append(out.Versions, gameversion.GameVersion{ID: v})
	}
	if links[typePreview] != "" {
		out.Versions = append(out.Versions, gameversion.GameVersion{ID: "preview", Label: "Preview (only for players with the preview game)", Experimental: true})
	}
	return out, nil
}

// Ops are the agent operations an install needs.
type Ops interface {
	Download(ctx context.Context, url, path, sha1, sha256 string) error
	Extract(ctx context.Context, archive, dest string, keep []string) error
	Exists(ctx context.Context, path string) (bool, error)
	WriteFile(ctx context.Context, path string, data []byte) error
	Delete(ctx context.Context, paths ...string) error
	Log(msg string)
}

// Install downloads and unpacks the server, keeping the user's config
// files, and makes sure the server has a lasting identity key.
func Install(ctx context.Context, r *Resolver, ops Ops, version string) (map[string]string, error) {
	v, url, err := r.Resolve(ctx, version)
	if err != nil {
		return nil, err
	}
	ops.Log(fmt.Sprintf("Installing Bedrock Dedicated Server %s.", v))
	zip := ".hearthkeep/bedrock-server-" + v + ".zip"
	if err := ops.Download(ctx, url, zip, "", ""); err != nil {
		if strings.Contains(err.Error(), "HTTP 404") || strings.Contains(err.Error(), "HTTP 403") {
			return nil, say.Errorf("Mojang does not offer version %s for download: %w", v, ErrNotFound)
		}
		return nil, err
	}
	ops.Log("Unpacking (your server.properties, allowlist and permissions are kept)…")
	if err := ops.Extract(ctx, zip, ".", Keep); err != nil {
		return nil, fmt.Errorf("unpack: %w", err)
	}
	if err := ops.Delete(ctx, zip); err != nil {
		return nil, err
	}
	ok, err := ops.Exists(ctx, IdentityKey)
	if err != nil {
		return nil, err
	}
	if !ok {
		key, err := NewIdentityKey()
		if err != nil {
			return nil, err
		}
		if err := ops.WriteFile(ctx, IdentityKey, key); err != nil {
			return nil, err
		}
		ops.Log("Created a server identity key, so players trust the server once and not after every restart.")
	}
	return map[string]string{"version": v, "launch": "./" + Binary}, nil
}

// NewIdentityKey returns a new P-384 private key in PEM, as
// "openssl ecparam -name secp384r1 -genkey -noout" writes it.
func NewIdentityKey() ([]byte, error) {
	k, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), nil
}
