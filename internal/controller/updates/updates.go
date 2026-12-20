// SPDX-License-Identifier: AGPL-3.0-or-later

// Package updates asks GitHub once a day whether a newer Hearthkeep
// release exists. It only reads public release data: the request carries
// the panel's version in the User-Agent and nothing else.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/version"
)

// DefaultBaseURL is GitHub's REST API.
const DefaultBaseURL = "https://api.github.com"

// Info is the result of the last check.
type Info struct {
	Current   string
	Latest    string
	URL       string
	Available bool
	CheckedAt time.Time
	Err       string
}

// Checker polls the latest release.
type Checker struct {
	Repo     string // owner/name
	Current  string
	BaseURL  string
	Client   *http.Client
	Interval time.Duration
	Log      *slog.Logger

	mu   sync.Mutex
	info Info
}

// New returns a checker for the running build.
func New(log *slog.Logger) *Checker {
	return &Checker{
		Repo:     version.Repo,
		Current:  version.Version,
		BaseURL:  DefaultBaseURL,
		Client:   &http.Client{Timeout: 30 * time.Second},
		Interval: 24 * time.Hour,
		Log:      log,
	}
}

// Info returns the last result.
func (c *Checker) Info() Info {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := c.info
	i.Current = c.Current
	return i
}

// Run checks shortly after start and then every Interval until ctx ends.
// Development builds ("dev") are never checked.
func (c *Checker) Run(ctx context.Context) {
	if _, ok := parse(c.Current); !ok {
		return
	}
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err := c.Check(ctx); err != nil && ctx.Err() == nil {
			c.Log.Warn("update check failed", "err", err)
		}
		wait = c.Interval
	}
}

// Check asks GitHub for the latest release now.
func (c *Checker) Check(ctx context.Context) error {
	latest, url, err := c.fetch(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.info.CheckedAt = time.Now()
	if err != nil {
		c.info.Err = err.Error()
		return err
	}
	c.info.Err = ""
	c.info.Latest = latest
	c.info.URL = url
	c.info.Available = Newer(latest, c.Current)
	if c.info.Available {
		c.Log.Info("a newer Hearthkeep release is available", "current", c.Current, "latest", latest)
	}
	return nil
}

func (c *Checker) fetch(ctx context.Context) (tag, url string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimSuffix(c.BaseURL, "/")+"/repos/"+c.Repo+"/releases/latest", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", version.UserAgent())
	resp, err := c.Client.Do(req) //nolint:gosec // fixed GitHub API URL
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return "", "", errors.New("no release published yet")
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var body struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", "", fmt.Errorf("read release: %w", err)
	}
	v := strings.TrimPrefix(body.TagName, "v")
	if _, ok := parse(v); !ok {
		return "", "", fmt.Errorf("unexpected release tag %q", body.TagName)
	}
	if !strings.HasPrefix(body.HTMLURL, "https://github.com/") {
		body.HTMLURL = "https://github.com/" + c.Repo + "/releases"
	}
	return v, body.HTMLURL, nil
}

// Newer reports whether version a is newer than b. Both are X.Y.Z with an
// optional -prerelease suffix; a release is newer than its prereleases.
// Anything unparseable is never newer.
func Newer(a, b string) bool {
	va, ok1 := parse(a)
	vb, ok2 := parse(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range 3 {
		if va.n[i] != vb.n[i] {
			return va.n[i] > vb.n[i]
		}
	}
	switch {
	case va.pre == vb.pre:
		return false
	case va.pre == "":
		return true
	case vb.pre == "":
		return false
	default:
		return va.pre > vb.pre
	}
}

type semver struct {
	n   [3]int
	pre string
}

func parse(s string) (semver, bool) {
	var v semver
	s = strings.TrimPrefix(s, "v")
	s, v.pre, _ = strings.Cut(s, "-")
	s, _, _ = strings.Cut(s, "+")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v.n[i] = n
	}
	return v, true
}
