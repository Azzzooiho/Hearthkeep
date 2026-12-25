// SPDX-License-Identifier: AGPL-3.0-or-later

// Package release knows what a Hearthkeep release looks like and checks
// that one is genuine: file names, version rules and the signature over
// checksums.txt. The panel, the root helper and the release workflow all
// rely on the same rules.
package release

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// Files of a release.
const (
	SumsFile      = "checksums.txt"
	SignatureFile = SumsFile + ".minisig"
	// Arch is the only architecture releases are built for.
	Arch = "amd64"
	// MaxPackageBytes bounds a .deb download or copy.
	MaxPackageBytes = 512 << 20
	// MaxSmallBytes bounds checksums.txt and its signature.
	MaxSmallBytes = 64 << 10
)

//go:embed signing.pub
var signingPub string

// testKey replaces the embedded public key in packages built for the
// update tests (make deb-test). It is empty in every real build.
var testKey string

// TestServer is where the update tests serve fake releases from. Only
// packages built with a test key look at it.
func TestServer() string {
	if testKey == "" {
		return ""
	}
	return os.Getenv("HEARTHKEEP_TEST_RELEASES")
}

// ErrNoKey means this build has no public key, so it can trust no release.
var ErrNoKey = errors.New("this build has no release signing key, so it cannot install updates")

// TrustedKeys are the keys a release may be signed with. The first key in
// signing.pub is the one that signs releases now. A second one is there while
// the key is being replaced: panels have to know it before it signs anything.
func TrustedKeys() (Keys, error) {
	if testKey != "" {
		return ParsePublicKeys(testKey)
	}
	k, err := ParsePublicKeys(signingPub)
	if err != nil {
		return nil, ErrNoKey
	}
	return k, nil
}

var versionRE = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})(-[0-9A-Za-z]{1,16}(\.[0-9A-Za-z]{1,16}){0,3})?$`)

// ValidVersion reports whether v is X.Y.Z or X.Y.Z-pre, with nothing that
// could change the meaning of a path or a command.
func ValidVersion(v string) bool { return versionRE.MatchString(v) }

// DebVersion is v as a Debian version: "~" sorts before the release.
func DebVersion(v string) string { return strings.Replace(v, "-", "~", 1) }

// PackageFile is the name of the .deb of version v.
func PackageFile(v string) string { return "hearthkeep_" + v + "_" + Arch + ".deb" }

// ImageFile is the name of the file that says which container image is
// version v: one line, name@sha256:digest.
func ImageFile(v string) string { return "hearthkeep_" + v + "_image.txt" }

// Comment is the signed ("trusted") comment of version v. It ties the
// signature to one version, so an old release cannot be passed off as new.
func Comment(v string) string { return "hearthkeep " + v }

// VerifySums checks the signature over checksums.txt and that it was made
// for version v, and returns the SHA-256 of one of v's files.
func VerifySums(keys Keys, v, file string, sums, sig []byte) (string, error) {
	if !ValidVersion(v) {
		return "", fmt.Errorf("invalid version %q", v)
	}
	comment, err := keys.Verify(sums, sig)
	if err != nil {
		return "", err
	}
	if comment != Comment(v) {
		return "", fmt.Errorf("the signature is for %q, not for version %s", comment, v)
	}
	want := file
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == want {
			if b, err := hex.DecodeString(f[0]); err != nil || len(b) != sha256.Size {
				return "", fmt.Errorf("%s has a malformed entry for %s", SumsFile, want)
			}
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("%s does not list %s", SumsFile, want)
}

// CheckSHA256 reads r to the end and compares its hash with want.
func CheckSHA256(r io.Reader, want string) error {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return errors.New("the package does not match its signed checksum")
	}
	return nil
}
