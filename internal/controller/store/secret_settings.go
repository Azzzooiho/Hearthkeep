// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"encoding/base64"
	"errors"
)

// Sealer encrypts and decrypts small secrets (secrets.Box).
type Sealer interface {
	Seal(plaintext, aad []byte) ([]byte, error)
	Open(ciphertext, aad []byte) ([]byte, error)
}

func secretAAD(key string) []byte { return []byte("setting:" + key) }

// SetSecretSetting stores a panel setting encrypted; an empty value
// removes it.
func (s *Store) SetSecretSetting(ctx context.Context, box Sealer, key, value string) error {
	if value == "" {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
		return err
	}
	sealed, err := box.Seal([]byte(value), secretAAD(key))
	if err != nil {
		return err
	}
	return s.SetSetting(ctx, key, base64.StdEncoding.EncodeToString(sealed))
}

// SecretSetting returns a setting stored with SetSecretSetting, or ""
// when it is not set.
func (s *Store) SecretSetting(ctx context.Context, box Sealer, key string) (string, error) {
	v, err := s.GetSetting(ctx, key)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	sealed, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return "", err
	}
	plain, err := box.Open(sealed, secretAAD(key))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// CurseForgeKeySetting is the setting that holds the CurseForge API key.
const CurseForgeKeySetting = "curseforge.api_key"
