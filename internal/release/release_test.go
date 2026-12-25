// SPDX-License-Identifier: AGPL-3.0-or-later

package release_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/azzzooiho/hearthkeep/internal/release"
	"github.com/azzzooiho/hearthkeep/internal/release/releasetest"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The files in testdata were made with minisign 0.11.
func TestRealMinisign(t *testing.T) {
	key, err := release.ParsePublicKey(string(read(t, "test.pub")))
	if err != nil {
		t.Fatal(err)
	}
	sums, sig := read(t, "checksums.txt"), read(t, "checksums.txt.minisig")
	want, err := release.VerifySums(release.Keys{key}, "1.2.3", release.PackageFile("1.2.3"), sums, sig)
	if err != nil {
		t.Fatal(err)
	}
	if err := release.CheckSHA256(strings.NewReader("deb"), want); err != nil {
		t.Fatal(err)
	}
	if err := release.CheckSHA256(strings.NewReader("changed"), want); err == nil {
		t.Fatal("changed package accepted")
	}
	// The same signature must not work for another version.
	if _, err := release.VerifySums(release.Keys{key}, "1.2.4", release.PackageFile("1.2.4"), sums, sig); err == nil {
		t.Fatal("signature of 1.2.3 accepted for 1.2.4")
	}
}

func TestVerifyRefuses(t *testing.T) {
	k, other := releasetest.NewKey(t), releasetest.NewKey(t)
	f := k.Files("2.0.0", []byte("deb"))
	sums, sig := f[release.SumsFile], f[release.SignatureFile]
	if _, err := release.VerifySums(k.Pub, "2.0.0", release.PackageFile("2.0.0"), sums, sig); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		key  release.Keys
		sums []byte
		sig  []byte
	}{
		"other key":        {other.Pub, sums, sig},
		"zero key":         {release.Keys{{}}, sums, sig},
		"no keys":          {nil, sums, sig},
		"two other keys":   {append(release.Keys{}, other.Pub[0], releasetest.NewKey(t).Pub[0]), sums, sig},
		"changed sums":     {k.Pub, append(bytes.Clone(sums), '\n'), sig},
		"no signature":     {k.Pub, sums, nil},
		"changed comment":  {k.Pub, sums, bytes.Replace(sig, []byte("hearthkeep 2.0.0"), []byte("hearthkeep 2.0.1"), 1)},
		"legacy algorithm": {k.Pub, sums, bytes.Replace(sig, []byte("\nRU"), []byte("\nRW"), 1)},
		"other comment":    {k.Pub, sums, k.Sign(sums, "hearthkeep 1.9.0")},
		"package missing":  {k.Pub, []byte("x  y\n"), k.Sign([]byte("x  y\n"), "hearthkeep 2.0.0")},
	} {
		if _, err := release.VerifySums(c.key, "2.0.0", release.PackageFile("2.0.0"), c.sums, c.sig); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// While the signing key is being replaced, both keys count, in any order.
func TestVerifyWithTwoKeys(t *testing.T) {
	old, next := releasetest.NewKey(t), releasetest.NewKey(t)
	for _, by := range []releasetest.Key{old, next} {
		f := by.Files("2.0.1", []byte("deb"))
		for _, ks := range []release.Keys{{old.Pub[0], next.Pub[0]}, {next.Pub[0], old.Pub[0]}} {
			if _, err := release.VerifySums(ks, "2.0.1", release.PackageFile("2.0.1"), f[release.SumsFile], f[release.SignatureFile]); err != nil {
				t.Error(err)
			}
		}
	}
}

func TestParsePublicKeys(t *testing.T) {
	one := strings.TrimSpace(string(read(t, "test.pub")))
	if ks, err := release.ParsePublicKeys(one + "\n" + one + "\n"); err != nil || len(ks) != 2 {
		t.Errorf("two keys: %d, %v", len(ks), err)
	}
	for _, bad := range []string{"", "untrusted comment: x\n", one + "\nnonsense\n"} {
		if _, err := release.ParsePublicKeys(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestValidVersion(t *testing.T) {
	for v, want := range map[string]bool{
		"1.2.3": true, "0.10.0-rc.1": true, "1.2": false, "": false, "v1.2.3": false, "1.2.3/../x": false,
		"1.2.3-": false, "1.2.3 ": false, "1.2.3\n": false, "01.2.3": false, "-1.2.3": false, "1.2.3+b": false,
	} {
		if release.ValidVersion(v) != want {
			t.Errorf("ValidVersion(%q) = %v", v, !want)
		}
	}
	if release.DebVersion("1.0.0-rc.1") != "1.0.0~rc.1" {
		t.Error("DebVersion")
	}
}

func FuzzVerify(f *testing.F) {
	f.Add([]byte("a"), []byte("untrusted comment: x\nAAAA\ntrusted comment: y\nAAAA\n"))
	key, err := release.ParsePublicKey("RWTx5Zr1tiHQLwG9keckT0c45M3AGeHD6IvimQHpyRywVWGbP1aVSGav")
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, msg, sig []byte) {
		if _, err := key.Verify(msg, sig); err == nil {
			t.Fatal("random signature accepted")
		}
	})
}
