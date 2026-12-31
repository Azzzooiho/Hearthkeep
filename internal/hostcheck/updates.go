// SPDX-License-Identifier: AGPL-3.0-or-later

package hostcheck

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Update is a newer version of a program that waits to be installed.
type Update struct {
	Package, From, To string
	// Security is set for fixes from Debian's security team.
	Security bool
	// Docker is set for the parts of Docker.
	Docker bool
}

// ErrNoApt means that this machine does not get its programs through apt.
var ErrNoApt = errors.New("this machine does not use apt")

// aptConf makes apt keep everything in its own folder, so it needs no
// rights and changes nothing for the machine's own apt. The machine's
// hooks after an update are for root and would fail.
const aptConf = `Dir::State "%[1]s/state";
Dir::State::lists "%[1]s/state/lists";
Dir::State::status "/var/lib/dpkg/status";
Dir::Cache "%[1]s/cache";
Dir::Log "%[1]s";
Acquire::Languages "none";
Acquire::GzipIndexes "true";
Acquire::IndexTargets::deb::Contents-deb::DefaultEnabled "false";
Acquire::Retries "2";
Acquire::http::Timeout "20";
Acquire::https::Timeout "20";
APT::Update::Error-Mode "any";
#clear APT::Update::Pre-Invoke;
#clear APT::Update::Post-Invoke;
#clear APT::Update::Post-Invoke-Success;
`

// Updates asks the machine's own software sources which updates wait. dir
// keeps apt's lists between calls (about 20 MB).
func Updates(ctx context.Context, dir string) ([]Update, error) {
	apt, err := exec.LookPath("apt-get")
	if err != nil {
		return nil, ErrNoApt
	}
	if _, err := os.Stat("/var/lib/dpkg/status"); err != nil {
		return nil, ErrNoApt
	}
	for _, d := range []string{"state/lists/partial", "cache/archives/partial"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o750); err != nil {
			return nil, err
		}
	}
	conf := filepath.Join(dir, "apt.conf")
	if err := os.WriteFile(conf, []byte(fmt.Sprintf(aptConf, dir)), 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	run := func(args ...string) ([]byte, error) {
		c := exec.CommandContext(ctx, apt, append([]string{"-c", conf, "-q"}, args...)...) //nolint:gosec // fixed arguments
		c.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive")
		var out, errs bytes.Buffer
		c.Stdout, c.Stderr = &out, &errs
		if err := c.Run(); err != nil {
			line, _, _ := strings.Cut(strings.TrimSpace(errs.String()), "\n")
			return nil, fmt.Errorf("apt-get %s: %w: %s", args[len(args)-1], err, line)
		}
		return out.Bytes(), nil
	}
	if _, err := run("update"); err != nil {
		return nil, err
	}
	out, err := run("-s", "dist-upgrade")
	if err != nil {
		return nil, err
	}
	return parseUpdates(out), nil
}

// "Inst openssl [3.0.15-1] (3.0.16-1 Debian-Security:12/stable-security [amd64])"
var instLine = regexp.MustCompile(`^Inst (\S+) \[([^\]]+)\] \((\S+) (.*)\)`)

func parseUpdates(b []byte) []Update {
	out := []Update{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		m := instLine.FindStringSubmatch(sc.Text())
		if m == nil {
			continue // also what would be installed anew
		}
		u := Update{Package: m[1], From: m[2], To: m[3], Security: strings.Contains(m[4], "Security:") || strings.Contains(m[4], "-security")}
		switch {
		case strings.HasPrefix(u.Package, "docker"), u.Package == "containerd", u.Package == "containerd.io", u.Package == "runc":
			u.Docker = true
		}
		out = append(out, u)
	}
	return out
}
