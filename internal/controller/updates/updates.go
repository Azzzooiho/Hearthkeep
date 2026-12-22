// SPDX-License-Identifier: AGPL-3.0-or-later

// Package updates finds newer Hearthkeep releases on GitHub, downloads and
// verifies them, and hands them to the root helper to install. Requests
// carry the panel's version in the User-Agent and nothing else.
package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/release"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// DefaultBaseURL is GitHub's REST API.
const DefaultBaseURL = "https://api.github.com"

// Info is the result of the last check.
type Info struct {
	Current   string
	Latest    string
	URL       string
	Notes     string // Markdown
	Published time.Time
	Beta      bool // Latest is a test release
	Available bool
	CheckedAt time.Time
	Err       string
}

// Checker polls the newest release.
type Checker struct {
	Repo     string // owner/name
	Current  string
	BaseURL  string
	Client   *http.Client
	Interval time.Duration
	Log      *slog.Logger
	// Beta reports whether test releases count too. Nil means no.
	Beta func(ctx context.Context) bool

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

// Check asks GitHub for the newest release now.
func (c *Checker) Check(ctx context.Context) error {
	r, err := c.fetch(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if err != nil {
		c.info.CheckedAt, c.info.Err = now, err.Error()
		return err
	}
	c.info = Info{
		Latest: r.version(), URL: r.HTMLURL, Notes: r.Body, Published: r.PublishedAt, Beta: r.Prerelease,
		Available: Newer(r.version(), c.Current), CheckedAt: now,
	}
	if c.info.Available {
		c.Log.Info("a newer Hearthkeep release is available", "current", c.Current, "latest", c.info.Latest)
	}
	return nil
}

// ghRelease is the part of GitHub's release object the panel uses.
type ghRelease struct {
	TagName     string    `json:"tag_name"`
	HTMLURL     string    `json:"html_url"`
	Body        string    `json:"body"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
}

func (r ghRelease) version() string { return strings.TrimPrefix(r.TagName, "v") }

func (c *Checker) fetch(ctx context.Context) (ghRelease, error) {
	var newest ghRelease
	if c.Beta != nil && c.Beta(ctx) {
		var all []ghRelease
		if err := c.getJSON(ctx, "/releases?per_page=30", &all); err != nil {
			return newest, err
		}
		for _, r := range all {
			if !r.Draft && release.ValidVersion(r.version()) && (newest.TagName == "" || Newer(r.version(), newest.version())) {
				newest = r
			}
		}
		if newest.TagName == "" {
			return newest, errNoRelease
		}
	} else if err := c.getJSON(ctx, "/releases/latest", &newest); err != nil {
		return newest, err
	}
	if !release.ValidVersion(newest.version()) {
		return newest, say.Errorf("unexpected release tag %q", newest.TagName)
	}
	if !strings.HasPrefix(newest.HTMLURL, "https://github.com/") {
		newest.HTMLURL = "https://github.com/" + c.Repo + "/releases"
	}
	return newest, nil
}

var errNoRelease = say.New("no release published yet")

func (c *Checker) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimSuffix(c.BaseURL, "/")+"/repos/"+c.Repo+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", version.UserAgent())
	resp, err := c.Client.Do(req) //nolint:gosec // fixed GitHub API URL
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return errNoRelease
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub answered %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return fmt.Errorf("read release: %w", err)
	}
	return nil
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
		return newerPre(va.pre, vb.pre)
	}
}

// newerPre compares prerelease suffixes part by part, numbers as numbers:
// rc.10 is newer than rc.9.
func newerPre(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(pa), len(pb)) {
		if pa[i] == pb[i] {
			continue
		}
		na, errA := strconv.Atoi(pa[i])
		nb, errB := strconv.Atoi(pb[i])
		switch {
		case errA == nil && errB == nil:
			return na > nb
		case errA == nil: // numbers sort before words
			return false
		case errB == nil:
			return true
		default:
			return pa[i] > pb[i]
		}
	}
	return len(pa) > len(pb)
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
