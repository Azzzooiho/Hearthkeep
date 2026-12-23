// SPDX-License-Identifier: AGPL-3.0-or-later

package release

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"

	"golang.org/x/crypto/blake2b"
)

// PublicKey is a minisign public key. The format is described at
// https://jedisct1.github.io/minisign/#signature-format
type PublicKey struct {
	id  [8]byte
	key ed25519.PublicKey
}

// ErrSignature means a signature is missing, malformed or wrong.
var ErrSignature = errors.New("the release signature is not valid")

// ParsePublicKey reads a minisign public key: the whole file, or only its
// base64 line.
func ParsePublicKey(s string) (PublicKey, error) {
	var line string
	for l := range strings.Lines(s) {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "untrusted comment:") {
			line = l
			break
		}
	}
	b, err := base64.StdEncoding.DecodeString(line)
	if err != nil || len(b) != 2+8+ed25519.PublicKeySize || string(b[:2]) != "Ed" {
		return PublicKey{}, errors.New("not a minisign public key")
	}
	k := PublicKey{key: ed25519.PublicKey(bytes.Clone(b[10:]))}
	copy(k.id[:], b[2:10])
	return k, nil
}

// Keys are the public keys a release may be signed with. There is more than
// one only while the signing key is being replaced.
type Keys []PublicKey

// ParsePublicKeys reads minisign public keys, one after the other. A line
// that is no key makes the whole text invalid.
func ParsePublicKeys(s string) (Keys, error) {
	var out Keys
	for l := range strings.Lines(s) {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "untrusted comment:") {
			continue
		}
		k, err := ParsePublicKey(l)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	if len(out) == 0 {
		return nil, errors.New("not a minisign public key")
	}
	return out, nil
}

// Verify checks a signature file against each key, see [PublicKey.Verify].
func (ks Keys) Verify(msg, sigFile []byte) (string, error) {
	err := ErrSignature
	for _, k := range ks {
		var comment string
		if comment, err = k.Verify(msg, sigFile); err == nil {
			return comment, nil
		}
	}
	return "", err
}

// Verify checks a minisign signature file over msg and returns its trusted
// comment. Only the current pre-hashed format ("ED") is accepted.
func (k PublicKey) Verify(msg, sigFile []byte) (string, error) {
	lines := strings.Split(strings.ReplaceAll(strings.TrimRight(string(sigFile), "\r\n"), "\r\n", "\n"), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "untrusted comment:") {
		return "", ErrSignature
	}
	comment, ok := strings.CutPrefix(lines[2], "trusted comment: ")
	if !ok {
		return "", ErrSignature
	}
	sig, err := base64.StdEncoding.DecodeString(lines[1])
	if err != nil || len(sig) != 2+8+ed25519.SignatureSize || string(sig[:2]) != "ED" {
		return "", ErrSignature
	}
	if len(k.key) != ed25519.PublicKeySize || !bytes.Equal(sig[2:10], k.id[:]) {
		return "", errors.New("the release was signed with a different key")
	}
	global, err := base64.StdEncoding.DecodeString(lines[3])
	if err != nil || len(global) != ed25519.SignatureSize {
		return "", ErrSignature
	}
	hash := blake2b.Sum512(msg)
	if !ed25519.Verify(k.key, hash[:], sig[10:]) {
		return "", ErrSignature
	}
	if !ed25519.Verify(k.key, append(bytes.Clone(sig[10:]), comment...), global) {
		return "", ErrSignature
	}
	return comment, nil
}
