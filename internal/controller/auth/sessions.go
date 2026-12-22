// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
)

// CookieName is the session cookie.
const CookieName = "hk_session"

// CSRFHeader carries the session's CSRF token on mutating requests.
const CSRFHeader = "X-CSRF-Token"

// ErrNoSession means the request has no valid session.
var ErrNoSession = say.New("no valid session")

// Sessions manages browser sessions.
type Sessions struct {
	Store *store.Store
	// IdleTimeout ends a session after this long without requests.
	IdleTimeout time.Duration
	// MaxAge ends a session this long after login regardless of activity.
	MaxAge time.Duration
	// TouchInterval limits how often last_seen_at is written.
	TouchInterval time.Duration
}

// NewSessions returns a manager with default lifetimes (7 days idle, 30
// days absolute).
func NewSessions(s *store.Store) *Sessions {
	return &Sessions{Store: s, IdleTimeout: 7 * 24 * time.Hour, MaxAge: 30 * 24 * time.Hour, TouchInterval: time.Minute}
}

// Current is the authenticated session attached to a request.
type Current struct {
	User      store.User
	Session   store.Session
	CSRFToken string
}

// RandomToken returns n random bytes as unpadded base64url.
func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on Linux
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashID(id string) []byte {
	h := sha256.Sum256([]byte(id))
	return h[:]
}

// Create starts a session for userID and returns the cookie value.
func (m *Sessions) Create(ctx context.Context, userID int64, ip, userAgent string) (id string, csrf string, err error) {
	id = RandomToken(32)
	csrf = RandomToken(32)
	now := m.Store.Now()
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}
	err = m.Store.CreateSession(ctx, store.Session{
		IDHash: hashID(id), UserID: userID, CSRFToken: csrf,
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(m.MaxAge),
		IP: ip, UserAgent: userAgent,
	})
	return id, csrf, err
}

// Lookup validates a session ID and returns the session and its user.
func (m *Sessions) Lookup(ctx context.Context, id, ip string) (*Current, error) {
	if id == "" || len(id) > 128 {
		return nil, ErrNoSession
	}
	h := hashID(id)
	se, err := m.Store.SessionByHash(ctx, h)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	now := m.Store.Now()
	if !now.Before(se.ExpiresAt) || now.Sub(se.LastSeenAt) >= m.IdleTimeout {
		_ = m.Store.DeleteSession(ctx, h)
		return nil, ErrNoSession
	}
	u, err := m.Store.UserByID(ctx, se.UserID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && u.Disabled) {
		_ = m.Store.DeleteSession(ctx, h)
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	if now.Sub(se.LastSeenAt) >= m.TouchInterval || se.IP != ip {
		_ = m.Store.TouchSession(ctx, h, now, ip)
	}
	return &Current{User: u, Session: se, CSRFToken: se.CSRFToken}, nil
}

// Destroy ends a session.
func (m *Sessions) Destroy(ctx context.Context, id string) error {
	return m.Store.DeleteSession(ctx, hashID(id))
}

// CheckCSRF compares the request's CSRF header with the session's token.
func CheckCSRF(c *Current, header string) bool {
	return c != nil && header != "" && subtle.ConstantTimeCompare([]byte(header), []byte(c.CSRFToken)) == 1
}

// Cookie builds the session cookie. secure should be true whenever the
// browser reaches the panel over HTTPS.
func (m *Sessions) Cookie(id string, secure bool) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // Secure is set whenever the browser uses HTTPS; plain-HTTP LAN mode must work
		Name:     CookieName,
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(m.MaxAge.Seconds()),
	}
}

// ClearCookie expires the session cookie.
func ClearCookie(secure bool) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // see Cookie
		Name: CookieName, Value: "", Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: -1}
}
