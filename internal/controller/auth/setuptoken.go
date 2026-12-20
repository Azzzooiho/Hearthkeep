// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SetupToken is the one-time secret required to create the first admin.
// It lives in a 0600 file in the data directory while no admin exists, so
// only someone with shell access to the host can complete first-run setup.
type SetupToken struct {
	Path string
}

// Ensure returns the current token, creating it if missing.
func (s SetupToken) Ensure() (string, error) {
	if tok, err := s.Read(); err == nil {
		return tok, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o750); err != nil {
		return "", err
	}
	// Group the token in fives so it is easy to type from a terminal.
	// 15 random bytes = 24 base32 characters; 20 of them carry 100 bits.
	buf := make([]byte, 15)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	raw := base32.StdEncoding.EncodeToString(buf)[:20]
	tok := fmt.Sprintf("%s-%s-%s-%s", raw[0:5], raw[5:10], raw[10:15], raw[15:20])
	f, err := os.OpenFile(s.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return s.Read()
	}
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(tok + "\n"); err != nil {
		_ = f.Close()
		return "", err
	}
	return tok, f.Close()
}

// Read returns the token from disk.
func (s SetupToken) Read() (string, error) {
	b, err := os.ReadFile(s.Path)
	if err != nil {
		return "", err
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", os.ErrNotExist
	}
	return tok, nil
}

// Check compares a user-supplied token with the stored one, ignoring case,
// spaces and dashes.
func (s SetupToken) Check(given string) bool {
	want, err := s.Read()
	if err != nil {
		return false
	}
	norm := func(v string) []byte {
		return []byte(strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(v))))
	}
	return subtle.ConstantTimeCompare(norm(given), norm(want)) == 1
}

// Remove deletes the token once setup is complete.
func (s SetupToken) Remove() error {
	err := os.Remove(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
