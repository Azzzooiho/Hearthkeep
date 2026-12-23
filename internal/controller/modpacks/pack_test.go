// SPDX-License-Identifier: AGPL-3.0-or-later

package modpacks

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
)

const sum1, sum512 = "0123456789012345678901234567890123456789", "00000000001111111111222222222233333333334444444444555555555566666666667777777777888888888899999999990000000000111111111122222222"

func build(t *testing.T, files map[string]string) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for n, c := range files {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(c))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(buf.Bytes())
}

func entry(path, url, env string) string {
	if env != "" {
		env = fmt.Sprintf(`"env":{"client":"required","server":%q},`, env)
	}
	return fmt.Sprintf(`{"path":%q,%s"hashes":{"sha1":%q,"sha512":%q},"downloads":[%q],"fileSize":10}`, path, env, sum1, sum512, url)
}

func index(deps string, files ...string) string {
	return fmt.Sprintf(`{"formatVersion":1,"game":"minecraft","versionId":"1.2","name":"Cosy\n Pack","files":[%s],"dependencies":{%s}}`, strings.Join(files, ","), deps)
}

const fabric = `"minecraft":"1.21.1","fabric-loader":"0.16.0"`

func read(t *testing.T, files map[string]string) (*Pack, error) {
	t.Helper()
	r := build(t, files)
	return Read(r, r.Size())
}

func TestReadModrinth(t *testing.T) {
	cdn := "https://cdn.modrinth.com/data/AABBCCDD/versions/EEFFGGHH/x.jar"
	p, err := read(t, map[string]string{
		"modrinth.index.json": index(fabric,
			entry("mods/a.jar", cdn, "required"), entry("mods/b.jar", cdn, "optional"), entry("mods/c.jar", cdn, "unsupported"),
			entry("shaderpacks/s.zip", cdn, "required"), entry("mods/noenv.jar", cdn, ""), entry("mods/own.jar", cdn, "required")),
		"overrides/config/a.toml":        "both",
		"overrides/config/b.toml":        "both",
		"server-overrides/config/a.toml": "server",
		"client-overrides/config/c.toml": "client",
		"overrides/options.txt":          "x",
		"overrides/resourcepacks/r.zip":  "x",
		"overrides/server.jar":           "x",
		"overrides/ops.json":             "x",
		"overrides/.hearthkeep/x":        "x",
		"overrides/mods/own.jar":         "x",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Cosy Pack" || p.Version != "1.2" || p.Minecraft != "1.21.1" || p.Flavor != "fabric" || p.LoaderVersion != "0.16.0" || !p.Marked {
		t.Errorf("pack: %+v", p)
	}
	var got []string
	for _, f := range p.Files {
		got = append(got, f.Path)
	}
	if s := strings.Join(got, " "); s != "mods/a.jar mods/b.jar mods/noenv.jar" {
		t.Errorf("files: %s", s)
	}
	if f := p.Files[0]; f.ProjectID != "AABBCCDD" || f.VersionID != "EEFFGGHH" || f.Source != "modrinth" {
		t.Errorf("file: %+v", f)
	}
	if len(p.Left) != 2 || p.Left[0].Why != LeftClient || p.Left[1].Why != LeftLooks {
		t.Errorf("left: %+v", p.Left)
	}
	have := map[string]string{}
	for _, o := range p.Overrides {
		rc, err := o.Open()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		_, _ = b.ReadFrom(rc)
		have[o.Path] = b.String()
	}
	if len(have) != 3 || have["config/a.toml"] != "server" || have["config/b.toml"] != "both" || have["mods/own.jar"] != "x" {
		t.Errorf("overrides: %v", have)
	}
	if p.Mods() != 4 {
		t.Errorf("mods: %d", p.Mods())
	}
}

func TestReadRefuses(t *testing.T) {
	cdn := "https://cdn.modrinth.com/data/AABBCCDD/versions/EEFFGGHH/x.jar"
	ok := index(fabric, entry("mods/a.jar", cdn, "required"))
	for name, files := range map[string]map[string]string{
		"up":           {"modrinth.index.json": index(fabric, entry("../x.jar", cdn, ""))},
		"up inside":    {"modrinth.index.json": index(fabric, entry("mods/../../x.jar", cdn, ""))},
		"up client":    {"modrinth.index.json": index(fabric, entry("../x.jar", cdn, "unsupported"))},
		"absolute":     {"modrinth.index.json": index(fabric, entry("/etc/x", cdn, ""))},
		"backslash":    {"modrinth.index.json": index(fabric, entry(`mods\..\..\x`, cdn, ""))},
		"drive":        {"modrinth.index.json": index(fabric, entry("C:/x", cdn, ""))},
		"override up":  {"modrinth.index.json": ok, "overrides/../../x": "x"},
		"override bs":  {"modrinth.index.json": ok, `overrides\..\x`: "x"},
		"other host":   {"modrinth.index.json": index(fabric, entry("mods/a.jar", "https://example.org/a.jar", ""))},
		"http":         {"modrinth.index.json": index(fabric, entry("mods/a.jar", "http://cdn.modrinth.com/a.jar", ""))},
		"look-alike":   {"modrinth.index.json": index(fabric, entry("mods/a.jar", "https://cdn.modrinth.com@example.org/a.jar", ""))},
		"port":         {"modrinth.index.json": index(fabric, entry("mods/a.jar", "https://github.com:8080/a.jar", ""))},
		"no hash":      {"modrinth.index.json": strings.ReplaceAll(ok, sum1, "")},
		"twice":        {"modrinth.index.json": index(fabric, entry("mods/a.jar", cdn, ""), entry("mods/A.jar", cdn, ""))},
		"quilt":        {"modrinth.index.json": index(`"minecraft":"1.21.1","quilt-loader":"0.26"`)},
		"no minecraft": {"modrinth.index.json": index(`"fabric-loader":"0.16.0"`)},
		"odd version":  {"modrinth.index.json": index(`"minecraft":"1.21/../x"`)},
		"format":       {"modrinth.index.json": `{"formatVersion":2}`},
		"no json":      {"modrinth.index.json": `hello`},
		"server pack":  {"mods/a.jar": "x"},
		"mod manifest": {"manifest.json": `{"name":"x"}`},
	} {
		if p, err := read(t, files); !errors.Is(err, ErrBadPack) {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
	}
	if _, err := Read(strings.NewReader("not a zip"), 9); !errors.Is(err, ErrBadPack) {
		t.Errorf("not a zip: %v", err)
	}
	// A symbolic link.
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("modrinth.index.json")
	_, _ = w.Write([]byte(ok))
	h := &zip.FileHeader{Name: "overrides/config"}
	h.SetMode(fs.ModeSymlink | 0o777)
	w, _ = z.CreateHeader(h)
	_, _ = w.Write([]byte("/etc"))
	_ = z.Close()
	if _, err := Read(bytes.NewReader(buf.Bytes()), int64(buf.Len())); !errors.Is(err, ErrBadPack) {
		t.Errorf("symlink: %v", err)
	}
}

func TestReadCurseForge(t *testing.T) {
	p, err := read(t, map[string]string{
		"manifest.json": `{"manifestType":"minecraftModpack","manifestVersion":1,"name":"C","version":"3","overrides":"stuff",
			"minecraft":{"version":"1.20.1","modLoaders":[{"id":"forge-47.2.0","primary":true}]},
			"files":[{"projectID":1,"fileID":2,"required":true},{"projectID":3,"fileID":4,"required":false}]}`,
		"stuff/config/a.toml": "x",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Flavor != "forge" || p.LoaderVersion != "47.2.0" || len(p.Refs) != 2 || p.Refs[1].Required || len(p.Overrides) != 1 || p.Marked {
		t.Errorf("%+v", p)
	}
}

func TestMemory(t *testing.T) {
	last := 0
	for n := range 400 {
		if m := MemoryMiB(n); m < last {
			t.Fatalf("%d mods: %d", n, m)
		} else {
			last = m
		}
	}
	if last != 10240 {
		t.Error(last)
	}
}
