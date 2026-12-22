// SPDX-License-Identifier: AGPL-3.0-or-later

// Package auth implements password hashing, sessions and login throttling.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"golang.org/x/crypto/argon2"
)

// Argon2Params are the argon2id cost parameters.
type Argon2Params struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
	SaltLen     uint32
	KeyLen      uint32
}

// DefaultParams follow the OWASP recommendation for argon2id
// (m=64 MiB, t=3, p=2 is above the 19 MiB/t=2 minimum) while staying
// cheap enough for a small VM.
var DefaultParams = Argon2Params{MemoryKiB: 64 * 1024, Iterations: 3, Parallelism: 2, SaltLen: 16, KeyLen: 32}

// Password length limits. The maximum bounds hashing cost for huge inputs.
const (
	MinPasswordLen = 10
	MaxPasswordLen = 512
)

// ErrMismatch is returned when a password does not match its hash.
var ErrMismatch = say.New("password does not match")

// Hasher hashes and verifies passwords. It limits how many hashes run at
// once, because each one allocates MemoryKiB of RAM; without a limit, a
// burst of login attempts could exhaust memory on a small VM.
type Hasher struct {
	Params Argon2Params
	sem    chan struct{}

	dummyOnce sync.Once
	dummyHash string
}

// NewHasher returns a Hasher allowing maxConcurrent simultaneous hashes.
func NewHasher(p Argon2Params, maxConcurrent int) *Hasher {
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	return &Hasher{Params: p, sem: make(chan struct{}, maxConcurrent)}
}

func (h *Hasher) acquire(ctx context.Context) error {
	select {
	case h.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hasher) release() { <-h.sem }

// ValidatePassword checks a new password against the policy.
func ValidatePassword(pw string) error {
	n := utf8.RuneCountInString(pw)
	if n < MinPasswordLen {
		return say.Errorf("password must be at least %d characters", MinPasswordLen)
	}
	if len(pw) > MaxPasswordLen {
		return say.Errorf("password must be at most %d bytes", MaxPasswordLen)
	}
	return nil
}

// Hash returns a PHC-format argon2id hash:
// $argon2id$v=19$m=65536,t=3,p=2$<salt>$<key>
func (h *Hasher) Hash(ctx context.Context, pw string) (string, error) {
	if len(pw) > MaxPasswordLen {
		return "", say.New("password too long")
	}
	salt := make([]byte, h.Params.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.release()
	p := h.Params
	key := argon2.IDKey([]byte(pw), salt, p.Iterations, p.MemoryKiB, p.Parallelism, p.KeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.MemoryKiB, p.Iterations, p.Parallelism, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// Verify checks pw against encoded. needsRehash reports whether the hash
// uses parameters other than the current ones.
func (h *Hasher) Verify(ctx context.Context, pw, encoded string) (needsRehash bool, err error) {
	if len(pw) > MaxPasswordLen {
		return false, ErrMismatch
	}
	p, salt, want, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}
	if err := h.acquire(ctx); err != nil {
		return false, err
	}
	defer h.release()
	got := argon2.IDKey([]byte(pw), salt, p.Iterations, p.MemoryKiB, p.Parallelism, uint32(len(want))) //nolint:gosec // key length is small
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return false, ErrMismatch
	}
	cur := h.Params
	return p.MemoryKiB != cur.MemoryKiB || p.Iterations != cur.Iterations || p.Parallelism != cur.Parallelism, nil
}

// DummyVerify spends the same time as a real verification. Call it when a
// username does not exist so response timing does not reveal which
// usernames are valid.
func (h *Hasher) DummyVerify(ctx context.Context, pw string) {
	_, _ = h.Verify(ctx, pw, h.dummy())
}

// dummy returns a valid hash with the hasher's parameters, computed once.
func (h *Hasher) dummy() string {
	h.dummyOnce.Do(func() {
		salt := make([]byte, h.Params.SaltLen)
		_, _ = rand.Read(salt)
		p := h.Params
		key := argon2.IDKey(salt, salt, p.Iterations, p.MemoryKiB, p.Parallelism, p.KeyLen)
		b64 := base64.RawStdEncoding
		h.dummyHash = fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
			argon2.Version, p.MemoryKiB, p.Iterations, p.Parallelism, b64.EncodeToString(salt), b64.EncodeToString(key))
	})
	return h.dummyHash
}

func decodeHash(s string) (Argon2Params, []byte, []byte, error) {
	var p Argon2Params
	parts := strings.Split(s, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return p, nil, nil, say.New("unsupported password hash format")
	}
	var v int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return p, nil, nil, errors.New("unsupported argon2 version")
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.MemoryKiB, &p.Iterations, &p.Parallelism); err != nil {
		return p, nil, nil, errors.New("malformed argon2 parameters")
	}
	// Refuse absurd parameters from a tampered database.
	if p.MemoryKiB == 0 || p.MemoryKiB > 1<<20 || p.Iterations == 0 || p.Iterations > 20 || p.Parallelism == 0 {
		return p, nil, nil, say.New("argon2 parameters out of range")
	}
	b64 := base64.RawStdEncoding
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return p, nil, nil, errors.New("malformed salt")
	}
	key, err := b64.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return p, nil, nil, errors.New("malformed key")
	}
	return p, salt, key, nil
}
