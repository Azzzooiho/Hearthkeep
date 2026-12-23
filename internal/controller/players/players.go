// SPDX-License-Identifier: AGPL-3.0-or-later

// Package players looks player names up: Minecraft Java names with Mojang,
// Xbox gamertags with GeyserMC.
package players

import (
	"context"
	"crypto/md5" //nolint:gosec // Minecraft's own scheme for offline player IDs
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/version"
)

// Lookup errors.
var (
	// ErrUnknown means the site does not know the name.
	ErrUnknown = say.New("no player with that name was found")
	// ErrUnavailable means the site could not be asked.
	ErrUnavailable = say.New("the player lookup is not reachable right now")
	// ErrBadName means it cannot be a player name.
	ErrBadName = say.New("that is not a possible player name")
)

// Account is a player account.
type Account struct {
	// Name is spelled as the account has it.
	Name string
	// ID is a Java UUID with dashes, or an Xbox account's XUID.
	ID string
}

var (
	javaName = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)
	// Gamertags: letters, digits and spaces, with an optional #1234.
	gamertag = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ]{0,14}[\p{L}\p{N}]?(#[0-9]{1,5})?$`)
	hexID    = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

const (
	cacheFor = 10 * time.Minute
	cacheMax = 1000
)

type cached struct {
	acc Account
	err error
	at  time.Time
}

// Lookup asks the sites. Answers are remembered for a few minutes.
type Lookup struct {
	Java string // https://api.minecraftservices.com
	Xbox string // https://api.geysermc.org
	// Session knows an account's skin, Textures has the pictures.
	Session  string // https://sessionserver.mojang.com
	Textures string // https://textures.minecraft.net
	HTTP     *http.Client

	mu    sync.Mutex
	cache map[string]cached
	faces map[string]cachedFace
}

// New returns a Lookup using the public sites.
func New() *Lookup {
	return &Lookup{
		Java: "https://api.minecraftservices.com", Xbox: "https://api.geysermc.org",
		Session: "https://sessionserver.mojang.com", Textures: "https://textures.minecraft.net",
		HTTP: &http.Client{Timeout: 10 * time.Second},
	}
}

// JavaAccount finds a Minecraft Java account by name.
func (l *Lookup) JavaAccount(ctx context.Context, name string) (Account, error) {
	if !javaName.MatchString(name) {
		return Account{}, ErrBadName
	}
	return l.remember("java:"+strings.ToLower(name), func() (Account, error) {
		var out struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := l.get(ctx, l.Java+"/minecraft/profile/lookup/name/"+url.PathEscape(name), &out); err != nil {
			return Account{}, err
		}
		id := strings.ToLower(strings.ReplaceAll(out.ID, "-", ""))
		if !hexID.MatchString(id) || !javaName.MatchString(out.Name) {
			return Account{}, ErrUnknown
		}
		return Account{Name: out.Name, ID: dashed(id)}, nil
	})
}

// XboxAccount finds an Xbox account by gamertag. GeyserMC only knows
// accounts it has seen, so ErrUnknown does not prove a typo.
func (l *Lookup) XboxAccount(ctx context.Context, tag string) (Account, error) {
	if !gamertag.MatchString(tag) {
		return Account{}, ErrBadName
	}
	return l.remember("xbox:"+strings.ToLower(tag), func() (Account, error) {
		var out struct {
			XUID json.Number `json:"xuid"`
		}
		if err := l.get(ctx, l.Xbox+"/v2/xbox/xuid/"+url.PathEscape(tag), &out); err != nil {
			return Account{}, err
		}
		if n, err := strconv.ParseUint(out.XUID.String(), 10, 64); err != nil || n == 0 {
			return Account{}, ErrUnknown
		}
		return Account{Name: tag, ID: out.XUID.String()}, nil
	})
}

func (l *Lookup) remember(key string, ask func() (Account, error)) (Account, error) {
	l.mu.Lock()
	c, ok := l.cache[key]
	l.mu.Unlock()
	if ok && time.Since(c.at) < cacheFor {
		return c.acc, c.err
	}
	acc, err := ask()
	if err != nil && !errors.Is(err, ErrUnknown) {
		return acc, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cache == nil || len(l.cache) >= cacheMax {
		l.cache = map[string]cached{}
	}
	l.cache[key] = cached{acc, err, time.Now()}
	return acc, err
}

func (l *Lookup) get(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", version.UserAgent())
	req.Header.Set("Accept", "application/json")
	res, err := l.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	switch {
	case err != nil:
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusNoContent:
		return ErrUnknown
	case res.StatusCode == http.StatusServiceUnavailable && strings.Contains(string(body), "find user in our cache"):
		return ErrUnknown // GeyserMC's answer for a gamertag it has not seen
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("%w: HTTP %d", ErrUnavailable, res.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return say.Errorf("%w: unexpected answer", ErrUnavailable)
	}
	return nil
}

func dashed(h string) string {
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// OfflineID is the UUID a Java server gives a player while it does not
// check accounts: a version 3 UUID of "OfflinePlayer:" and the name.
func OfflineID(name string) string {
	h := md5.Sum([]byte("OfflinePlayer:" + name)) //nolint:gosec // see the import
	h[6] = h[6]&0x0f | 0x30
	h[8] = h[8]&0x3f | 0x80
	return dashed(fmt.Sprintf("%x", h))
}

// FloodgateID is the UUID Floodgate gives a Bedrock player on a Java
// server: the XUID in the lower half.
func FloodgateID(xuid string) (string, error) {
	n, err := strconv.ParseUint(xuid, 10, 64)
	if err != nil {
		return "", fmt.Errorf("invalid XUID %q", xuid)
	}
	return dashed(fmt.Sprintf("%032x", n)), nil
}

// FloodgateName is the name Floodgate gives a Bedrock player by default:
// a dot, spaces as underscores, at most 16 characters.
func FloodgateName(tag string) string {
	r := []rune("." + strings.ReplaceAll(tag, " ", "_"))
	return string(r[:min(len(r), 16)])
}
