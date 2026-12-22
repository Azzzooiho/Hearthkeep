// SPDX-License-Identifier: AGPL-3.0-or-later

package images

import (
	"archive/tar"
	"bytes"
	"io"
	"regexp"
	"testing"
)

func TestBuiltinImages(t *testing.T) {
	names := Names()
	for _, want := range []string{"proton", "steamcmd", "steamlinux", "wine"} {
		img, ok := Get(want)
		if !ok {
			t.Fatalf("%s missing from %v", want, names)
		}
		if !regexp.MustCompile(`^hearthkeep/` + want + `:[0-9a-f]{12}$`).MatchString(img.Ref) {
			t.Fatalf("ref %q", img.Ref)
		}
		again, _ := Get(want)
		if again.Ref != img.Ref || !bytes.Equal(again.Context, img.Context) {
			t.Fatal("build context is not reproducible")
		}
		if Resolve("hearthkeep/"+want) != img.Ref || Resolve("hearthkeep/"+want+":latest") != img.Ref {
			t.Fatalf("resolve %s", want)
		}
		if got, ok := ForRef(img.Ref); !ok || got.Name != want {
			t.Fatalf("ForRef(%s)", img.Ref)
		}
		modes := map[string]int64{}
		tr := tar.NewReader(bytes.NewReader(img.Context))
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			modes[h.Name] = h.Mode
		}
		if _, ok := modes["Dockerfile"]; !ok {
			t.Fatalf("%s: no Dockerfile in %v", want, modes)
		}
	}
	if _, ok := ForRef("hearthkeep/wine:000000000000"); ok {
		t.Fatal("an old tag matched")
	}
	if Resolve("debian:bookworm-slim") != "debian:bookworm-slim" || Resolve("hearthkeep/nope") != "hearthkeep/nope" {
		t.Fatal("resolved a non-built-in image")
	}
}

func TestScriptsAreExecutable(t *testing.T) {
	img, _ := Get("proton")
	tr := tar.NewReader(bytes.NewReader(img.Context))
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		if h.Name == "proton-run" && h.Mode != 0o755 {
			t.Fatalf("proton-run mode %o", h.Mode)
		}
	}
}
