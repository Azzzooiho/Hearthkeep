// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config loads and validates the panel configuration file
// (/etc/hearthkeep/config.yaml by default).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultPath is where the packaged install keeps its configuration.
const DefaultPath = "/etc/hearthkeep/config.yaml"

// TLS modes.
const (
	TLSNone       = "none"
	TLSSelfSigned = "self-signed"
	TLSACME       = "acme"
)

// Config is the root of config.yaml.
type Config struct {
	// DataDir holds the database, instances, backups and Steam cache.
	DataDir string `yaml:"data_dir"`
	// SecretKeyFile holds the 32-byte key that encrypts secrets at rest.
	SecretKeyFile string    `yaml:"secret_key_file"`
	HTTP          HTTP      `yaml:"http"`
	SFTP          SFTP      `yaml:"sftp"`
	TLS           TLS       `yaml:"tls"`
	Log           Log       `yaml:"log"`
	Docker        Docker    `yaml:"docker"`
	Templates     Templates `yaml:"templates"`
	Updates       Updates   `yaml:"updates"`
}

// Updates configures the daily new-release check.
type Updates struct {
	// Check asks GitHub once a day whether a newer release exists and tells
	// admins in the panel. Nothing is installed automatically.
	Check bool `yaml:"check"`
}

// HTTP configures the web listener.
type HTTP struct {
	// Listen is host:port. Use 0.0.0.0:8420 for all interfaces or a specific
	// address such as 192.168.1.10:8420 or 100.x.y.z:8420 (Tailscale).
	Listen string `yaml:"listen"`
	// Interface, when set, binds to the first IPv4 address of this network
	// interface (e.g. "eth0", "tailscale0") with the port from Listen.
	Interface string `yaml:"interface"`
	// TrustedProxies lists reverse proxy addresses (CIDRs or IPs) whose
	// X-Forwarded-For / X-Forwarded-Proto headers are believed.
	TrustedProxies []string `yaml:"trusted_proxies"`
	// PublicURL is the URL people use to reach the panel, e.g.
	// https://panel.example.com. Used for origin checks and links. Optional.
	PublicURL string `yaml:"public_url"`

	trusted []netip.Prefix
}

// SFTP configures the built-in SFTP server for game server files.
type SFTP struct {
	// Enabled turns the SFTP server on (default true).
	Enabled bool `yaml:"enabled"`
	// Listen is host:port. With no host (the default ":2022") it listens
	// on the same address as the web panel.
	Listen string `yaml:"listen"`
}

// TLS configures HTTPS on the panel's own listener.
type TLS struct {
	// Mode is none, self-signed or acme.
	Mode string `yaml:"mode"`
	// Domains for ACME certificates.
	Domains []string `yaml:"domains"`
	// Email for the ACME account (optional, recommended).
	Email string `yaml:"email"`
}

// Log configures structured logging.
type Log struct {
	Format string `yaml:"format"` // json or text
	Level  string `yaml:"level"`  // debug, info, warn, error
}

// Docker configures the Docker engine connection.
type Docker struct {
	// Host overrides DOCKER_HOST, e.g. unix:///var/run/docker.sock.
	Host string `yaml:"host"`
}

// Templates configures where game templates are loaded from.
type Templates struct {
	// UserDir holds user-provided templates that extend or override the
	// built-in ones. Defaults to <data_dir>/templates.
	UserDir string `yaml:"user_dir"`
}

// Default returns the configuration used when no file exists.
func Default() Config {
	return Config{ //nolint:gosec // G101 false positive: a key file path, not a credential
		DataDir:       "/var/lib/hearthkeep",
		SecretKeyFile: "/etc/hearthkeep/secret.key",
		HTTP:          HTTP{Listen: "0.0.0.0:8420"},
		SFTP:          SFTP{Enabled: true, Listen: ":2022"},
		TLS:           TLS{Mode: TLSNone},
		Log:           Log{Format: "json", Level: "info"},
		Updates:       Updates{Check: true},
	}
}

// Load reads the file at path on top of the defaults. A missing file is not
// an error: the defaults are used. HEARTHKEEP_DATA_DIR and
// HEARTHKEEP_LISTEN override the file, which is handy for development.
func Load(path string) (Config, error) {
	cfg := Default()
	b, err := os.ReadFile(path) //nolint:gosec // admin-chosen config path
	switch {
	case err == nil:
		dec := yaml.NewDecoder(bytes.NewReader(b))
		dec.KnownFields(true)
		if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
			return Config{}, fmt.Errorf("parse %s: %w", path, err)
		}
	case errors.Is(err, os.ErrNotExist):
		// defaults
	default:
		return Config{}, fmt.Errorf("read %s: %w", path, err)
	}
	if v := os.Getenv("HEARTHKEEP_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("HEARTHKEEP_LISTEN"); v != "" {
		cfg.HTTP.Listen = v
	}
	if v := os.Getenv("HEARTHKEEP_SFTP_LISTEN"); v != "" {
		cfg.SFTP.Listen = v
	}
	if v := os.Getenv("HEARTHKEEP_SECRET_KEY_FILE"); v != "" {
		cfg.SecretKeyFile = v
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks the configuration and fills derived fields.
func (c *Config) Validate() error {
	var errs []error
	if c.DataDir == "" || !filepath.IsAbs(c.DataDir) {
		errs = append(errs, fmt.Errorf("data_dir must be an absolute path, got %q", c.DataDir))
	}
	if c.SecretKeyFile == "" || !filepath.IsAbs(c.SecretKeyFile) {
		errs = append(errs, fmt.Errorf("secret_key_file must be an absolute path, got %q", c.SecretKeyFile))
	}
	if _, _, err := net.SplitHostPort(c.HTTP.Listen); err != nil {
		errs = append(errs, fmt.Errorf("http.listen must be host:port: %w", err))
	}
	if c.SFTP.Enabled {
		if _, port, err := net.SplitHostPort(c.SFTP.Listen); err != nil || port == "" {
			errs = append(errs, fmt.Errorf("sftp.listen must be host:port or :port, got %q", c.SFTP.Listen))
		}
	}
	c.HTTP.trusted = nil
	for _, p := range c.HTTP.TrustedProxies {
		pfx, err := parsePrefix(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("http.trusted_proxies: %q: %w", p, err))
			continue
		}
		c.HTTP.trusted = append(c.HTTP.trusted, pfx)
	}
	if c.HTTP.PublicURL != "" {
		u, err := url.Parse(c.HTTP.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("http.public_url must be an absolute http(s) URL, got %q", c.HTTP.PublicURL))
		}
	}
	switch c.TLS.Mode {
	case "", TLSNone:
		c.TLS.Mode = TLSNone
	case TLSSelfSigned:
	case TLSACME:
		if len(c.TLS.Domains) == 0 {
			errs = append(errs, errors.New("tls.mode acme needs at least one entry in tls.domains"))
		}
		for i, d := range c.TLS.Domains {
			d = strings.ToLower(strings.TrimSpace(d))
			c.TLS.Domains[i] = d
			if !validDomain(d) {
				errs = append(errs, fmt.Errorf("tls.domains: %q is not a public domain name (no IP addresses, wildcards or ports)", d))
			}
		}
		if c.TLS.Email != "" && !strings.Contains(c.TLS.Email, "@") {
			errs = append(errs, fmt.Errorf("tls.email: %q is not an email address", c.TLS.Email))
		}
	default:
		errs = append(errs, fmt.Errorf("tls.mode must be none, self-signed or acme, got %q", c.TLS.Mode))
	}
	if c.Templates.UserDir == "" && c.DataDir != "" {
		c.Templates.UserDir = filepath.Join(c.DataDir, "templates")
	}
	return errors.Join(errs...)
}

// validDomain reports whether d is a fully qualified host name that a
// public certificate authority can issue for.
func validDomain(d string) bool {
	if len(d) > 253 || !strings.Contains(d, ".") || strings.HasSuffix(d, ".") {
		return false
	}
	if _, err := netip.ParseAddr(d); err == nil {
		return false
	}
	for _, label := range strings.Split(d, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	return true
}

// TrustedProxyPrefixes returns the parsed trusted proxy prefixes.
func (h HTTP) TrustedProxyPrefixes() []netip.Prefix { return h.trusted }

func parsePrefix(s string) (netip.Prefix, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "/") {
		return netip.ParsePrefix(s)
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()), nil
}

// Paths derived from DataDir.

// DBPath is the SQLite database file.
func (c Config) DBPath() string { return filepath.Join(c.DataDir, "db", "hearthkeep.db") }

// SetupTokenPath holds the one-time first-run token while no admin exists.
func (c Config) SetupTokenPath() string { return filepath.Join(c.DataDir, "setup-token") }

// InstancesDir holds one directory per game instance.
func (c Config) InstancesDir() string { return filepath.Join(c.DataDir, "instances") }

// BackupsDir holds backup archives.
func (c Config) BackupsDir() string { return filepath.Join(c.DataDir, "backups") }

// CopiesDir holds second copies of backups, on a disk of its own that
// "hearthkeep backup-disk" prepares and mounts at BackupDiskMount.
const CopiesDir = BackupDiskMount + "/copies"

// BackupDiskMount is where the backup disk is mounted. The service unit
// allows the panel to write there.
const BackupDiskMount = "/mnt/hearthkeep"

// TLSDir holds self-signed and ACME certificates.
func (c Config) TLSDir() string { return filepath.Join(c.DataDir, "tls") }

// SFTPHostKeyFile holds the SFTP server's host key.
func (c Config) SFTPHostKeyFile() string {
	return filepath.Join(c.DataDir, "sftp", "ssh_host_ed25519_key")
}

// ResolveSFTPListen returns the SFTP address to bind: sftp.listen, with the
// web panel's address when it names no host.
func (c Config) ResolveSFTPListen() (string, error) {
	host, port, err := net.SplitHostPort(c.SFTP.Listen)
	if err != nil {
		return "", err
	}
	if host == "" {
		web, err := c.ResolveListen()
		if err != nil {
			return "", err
		}
		host, _, _ = net.SplitHostPort(web)
	}
	return net.JoinHostPort(host, port), nil
}

// SFTPPort is the SFTP server's port.
func (c Config) SFTPPort() int {
	_, port, _ := net.SplitHostPort(c.SFTP.Listen)
	n, _ := strconv.Atoi(port)
	return n
}

// OwnPorts are the TCP ports the panel itself listens on. They are never
// opened in a firewall or on a router.
func (c Config) OwnPorts() []int {
	_, port, _ := net.SplitHostPort(c.HTTP.Listen)
	n, _ := strconv.Atoi(port)
	out := []int{n}
	if c.SFTP.Enabled {
		out = append(out, c.SFTPPort())
	}
	if c.TLS.Mode == TLSACME {
		out = append(out, 80)
	}
	return out
}

// ResolveListen returns the address to bind, applying HTTP.Interface.
func (c Config) ResolveListen() (string, error) {
	host, port, err := net.SplitHostPort(c.HTTP.Listen)
	if err != nil {
		return "", err
	}
	if c.HTTP.Interface == "" {
		return net.JoinHostPort(host, port), nil
	}
	ifc, err := net.InterfaceByName(c.HTTP.Interface)
	if err != nil {
		return "", fmt.Errorf("http.interface %q: %w", c.HTTP.Interface, err)
	}
	addrs, err := ifc.Addrs()
	if err != nil {
		return "", fmt.Errorf("http.interface %q: %w", c.HTTP.Interface, err)
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
			return net.JoinHostPort(ipn.IP.String(), port), nil
		}
	}
	return "", fmt.Errorf("http.interface %q has no IPv4 address", c.HTTP.Interface)
}
