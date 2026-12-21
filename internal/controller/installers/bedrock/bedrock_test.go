// SPDX-License-Identifier: AGPL-3.0-or-later

package bedrock

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
)

const links = `{"result":{"links":[
 {"downloadType":"serverBedrockWindows","downloadUrl":"https://www.minecraft.net/bedrockdedicatedserver/bin-win/bedrock-server-1.26.71.1.zip"},
 {"downloadType":"serverBedrockLinux","downloadUrl":"https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-1.26.71.1.zip"},
 {"downloadType":"serverBedrockPreviewLinux","downloadUrl":"https://www.minecraft.net/bedrockdedicatedserver/bin-linux-preview/bedrock-server-1.27.0.22.zip"}]}}`

func fakeResolver(t *testing.T, primaryFails bool) *Resolver {
	t.Helper()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "down", http.StatusServiceUnavailable) }))
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(links)) }))
	t.Cleanup(bad.Close)
	t.Cleanup(good.Close)
	urls := []string{good.URL}
	if primaryFails {
		urls = []string{bad.URL, good.URL}
	}
	return &Resolver{LinksURLs: urls, Client: http.DefaultClient}
}

func TestResolve(t *testing.T) {
	r := fakeResolver(t, true)
	ctx := context.Background()
	for in, want := range map[string][2]string{
		"latest":    {"1.26.71.1", "https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-1.26.71.1.zip"},
		"preview":   {"1.27.0.22", "https://www.minecraft.net/bedrockdedicatedserver/bin-linux-preview/bedrock-server-1.27.0.22.zip"},
		"1.26.30.5": {"1.26.30.5", "https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-1.26.30.5.zip"},
	} {
		v, u, err := r.Resolve(ctx, in)
		if err != nil || v != want[0] || u != want[1] {
			t.Errorf("%s: %s %s %v", in, v, u, err)
		}
	}
	if _, _, err := r.Resolve(ctx, "1.26; rm"); err == nil {
		t.Error("a bad version was accepted")
	}
	l, err := r.List(ctx)
	if err != nil || l.Latest != "1.26.71.1" || len(l.Versions) != 2 || l.Versions[0].ID != "1.26.71.1" || l.Versions[0].Experimental ||
		l.Versions[1].ID != "preview" || !l.Versions[1].Experimental {
		t.Fatalf("versions %+v %v", l, err)
	}
}

type fakeOps struct {
	files    map[string][]byte
	keep     []string
	download string
	failGet  error
}

func (f *fakeOps) Download(_ context.Context, url, path, _, _ string) error {
	if f.failGet != nil {
		return f.failGet
	}
	f.download = url
	f.files[path] = []byte("zip")
	return nil
}
func (f *fakeOps) Extract(_ context.Context, archive, _ string, keep []string) error {
	if _, ok := f.files[archive]; !ok {
		return os.ErrNotExist
	}
	f.keep = keep
	f.files[Binary] = []byte("elf")
	return nil
}
func (f *fakeOps) Exists(_ context.Context, p string) (bool, error) {
	_, ok := f.files[p]
	return ok, nil
}
func (f *fakeOps) WriteFile(_ context.Context, p string, b []byte) error {
	f.files[p] = b
	return nil
}
func (f *fakeOps) Delete(_ context.Context, ps ...string) error {
	for _, p := range ps {
		delete(f.files, p)
	}
	return nil
}
func (f *fakeOps) Log(string) {}

func TestInstall(t *testing.T) {
	ops := &fakeOps{files: map[string][]byte{}}
	res, err := Install(context.Background(), fakeResolver(t, false), ops, "latest")
	if err != nil {
		t.Fatal(err)
	}
	if res["version"] != "1.26.71.1" || res["launch"] != "./bedrock_server" {
		t.Fatalf("result %v", res)
	}
	if !slices.Contains(ops.keep, "server.properties") || !slices.Contains(ops.keep, "permissions.json") {
		t.Errorf("keep %v", ops.keep)
	}
	if _, ok := ops.files[".hearthkeep/bedrock-server-1.26.71.1.zip"]; ok {
		t.Error("zip left behind")
	}
	block, _ := pem.Decode(ops.files[IdentityKey])
	if block == nil || block.Type != "EC PRIVATE KEY" {
		t.Fatalf("identity key: %q", ops.files[IdentityKey])
	}
	k, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil || k.Curve.Params().Name != "P-384" {
		t.Fatalf("key: %v %v", k, err)
	}

	// An update keeps the existing key.
	key := ops.files[IdentityKey]
	if _, err := Install(context.Background(), fakeResolver(t, false), ops, "latest"); err != nil {
		t.Fatal(err)
	}
	if string(ops.files[IdentityKey]) != string(key) {
		t.Error("the identity key changed on update")
	}

	ops.failGet = errors.New("HTTP 404 Not Found")
	if _, err := Install(context.Background(), fakeResolver(t, false), ops, "1.2.3"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing version: %v", err)
	}
}
