// SPDX-License-Identifier: AGPL-3.0-or-later

// Package releasetest signs fake releases for tests.
package releasetest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"testing"

	"golang.org/x/crypto/blake2b"

	"github.com/azzzooiho/hearthkeep/internal/release"
)

// Key is a throwaway signing key.
type Key struct {
	id   []byte
	priv ed25519.PrivateKey
	Pub  release.PublicKey
}

// NewKey makes a key.
func NewKey(t testing.TB) Key {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k := Key{id: []byte("testkey1"), priv: priv}
	k.Pub, err = release.ParsePublicKey(base64.StdEncoding.EncodeToString(append(append([]byte("Ed"), k.id...), pub...)))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Sign returns a minisign signature file over msg.
func (k Key) Sign(msg []byte, comment string) []byte {
	h := blake2b.Sum512(msg)
	sig := ed25519.Sign(k.priv, h[:])
	global := ed25519.Sign(k.priv, append(bytes.Clone(sig), comment...))
	b64 := base64.StdEncoding.EncodeToString
	return []byte("untrusted comment: test\n" + b64(append(append([]byte("ED"), k.id...), sig...)) +
		"\ntrusted comment: " + comment + "\n" + b64(global) + "\n")
}

// Files returns a signed release of version v whose package holds deb.
func (k Key) Files(v string, deb []byte) map[string][]byte {
	sum := sha256.Sum256(deb)
	sums := []byte(hex.EncodeToString(sum[:]) + "  " + release.PackageFile(v) + "\n")
	return map[string][]byte{
		release.PackageFile(v): deb,
		release.SumsFile:       sums,
		release.SignatureFile:  k.Sign(sums, release.Comment(v)),
	}
}
