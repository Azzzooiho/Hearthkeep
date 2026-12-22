// SPDX-License-Identifier: AGPL-3.0-or-later

// Package images holds the container images Hearthkeep builds itself on
// the host, for games no public image fits: SteamCMD, native
// Steam games, Wine and Proton.
// Templates name them "hearthkeep/<name>"; the tag is a hash of the build
// files, so changing a Dockerfile in a new release builds a new image and
// servers keep using the old one until they restart.
package images

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

//go:embed steamcmd steamlinux wine proton
var files embed.FS

// Prefix starts the names of built-in images.
const Prefix = "hearthkeep/"

// Image is one built-in image.
type Image struct {
	Name string
	// Ref is the full reference, "hearthkeep/<name>:<hash>".
	Ref string
	// Context is the build context as a tar archive.
	Context []byte
}

// Names lists the built-in images.
func Names() []string {
	entries, _ := fs.ReadDir(files, ".")
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// Get returns a built-in image by name.
func Get(name string) (Image, bool) {
	if !slices.Contains(Names(), name) {
		return Image{}, false
	}
	ctx, sum, err := buildContext(name)
	if err != nil {
		return Image{}, false
	}
	return Image{Name: name, Ref: Prefix + name + ":" + sum, Context: ctx}, true
}

// Resolve turns "hearthkeep/<name>" (with no tag, or ":latest") into the
// full reference of the current build. Any other reference is returned as
// it is.
func Resolve(ref string) string {
	name, ok := strings.CutPrefix(ref, Prefix)
	if !ok {
		return ref
	}
	name = strings.TrimSuffix(name, ":latest")
	if strings.Contains(name, ":") {
		return ref
	}
	if img, ok := Get(name); ok {
		return img.Ref
	}
	return ref
}

// ForRef returns the built-in image with exactly this reference.
func ForRef(ref string) (Image, bool) {
	name, ok := strings.CutPrefix(ref, Prefix)
	if !ok {
		return Image{}, false
	}
	name, _, _ = strings.Cut(name, ":")
	img, ok := Get(name)
	if !ok || img.Ref != ref {
		return Image{}, false
	}
	return img, true
}

// buildContext packs the image's folder as a tar archive, with fixed times
// and owners so the same files always give the same hash.
func buildContext(name string) ([]byte, string, error) {
	var names []string
	err := fs.WalkDir(files, name, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			names = append(names, p)
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	slices.Sort(names)
	var buf bytes.Buffer
	h := sha256.New()
	tw := tar.NewWriter(&buf)
	for _, p := range names {
		data, err := files.ReadFile(p)
		if err != nil {
			return nil, "", err
		}
		rel := strings.TrimPrefix(p, name+"/")
		mode := int64(0o644)
		if path.Base(rel) != "Dockerfile" && bytes.HasPrefix(data, []byte("#!")) {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{Name: rel, Mode: mode, Size: int64(len(data)), Format: tar.FormatPAX}); err != nil {
			return nil, "", err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, "", err
		}
		fmt.Fprintf(h, "%s %o %d\n", rel, mode, len(data))
		h.Write(data)
	}
	if err := tw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), hex.EncodeToString(h.Sum(nil))[:12], nil
}
