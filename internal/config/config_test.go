// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadMissingFileUsesDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.Listen != "0.0.0.0:8420" || c.TLS.Mode != TLSNone || c.DataDir != "/var/lib/hearthkeep" {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.Templates.UserDir != "/var/lib/hearthkeep/templates" {
		t.Fatalf("user_dir = %q", c.Templates.UserDir)
	}
}

func TestLoadEmptyFile(t *testing.T) {
	if _, err := Load(write(t, "")); err != nil {
		t.Fatal(err)
	}
}

func TestLoadOverridesAndTrustedProxies(t *testing.T) {
	c, err := Load(write(t, `
data_dir: /srv/hk
http:
  listen: 127.0.0.1:9000
  trusted_proxies: [10.0.0.0/8, 192.168.1.5]
  public_url: https://panel.example.com
tls:
  mode: self-signed
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.DataDir != "/srv/hk" || c.HTTP.Listen != "127.0.0.1:9000" || c.TLS.Mode != TLSSelfSigned {
		t.Fatalf("unexpected: %+v", c)
	}
	if got := len(c.HTTP.TrustedProxyPrefixes()); got != 2 {
		t.Fatalf("trusted = %d", got)
	}
	if c.DBPath() != "/srv/hk/db/hearthkeep.db" {
		t.Fatalf("db path %q", c.DBPath())
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	for name, body := range map[string]string{
		"unknown key":    "bogus: 1\n",
		"relative dir":   "data_dir: data\n",
		"bad listen":     "http:\n  listen: 8420\n",
		"bad proxy":      "http:\n  trusted_proxies: [not-an-ip]\n",
		"bad tls":        "tls:\n  mode: maybe\n",
		"acme no domain": "tls:\n  mode: acme\n",
		"acme ip":        "tls:\n  mode: acme\n  domains: [192.168.1.10]\n",
		"acme wildcard":  "tls:\n  mode: acme\n  domains: ['*.example.com']\n",
		"acme port":      "tls:\n  mode: acme\n  domains: [panel.example.com:443]\n",
		"acme bare":      "tls:\n  mode: acme\n  domains: [localhost]\n",
		"acme email":     "tls:\n  mode: acme\n  domains: [panel.example.com]\n  email: nope\n",
		"bad url":        "http:\n  public_url: panel.example.com\n",
		"bad sftp":       "sftp:\n  listen: 2022\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(write(t, body)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestACMEDomains(t *testing.T) {
	c, err := Load(write(t, "tls:\n  mode: acme\n  domains: [' Panel.Example.com ']\n  email: me@example.com\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.TLS.Domains[0] != "panel.example.com" {
		t.Fatalf("domain %q", c.TLS.Domains[0])
	}
}

func TestEnvOverride(t *testing.T) {
	t.Setenv("HEARTHKEEP_DATA_DIR", "/tmp/hk-dev")
	t.Setenv("HEARTHKEEP_LISTEN", "127.0.0.1:18420")
	c, err := Load(write(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	if c.DataDir != "/tmp/hk-dev" || c.HTTP.Listen != "127.0.0.1:18420" {
		t.Fatalf("env not applied: %+v", c)
	}
}

func TestSFTPListen(t *testing.T) {
	c, err := Load(write(t, "http:\n  listen: 100.64.0.5:8420\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !c.SFTP.Enabled || c.SFTPPort() != 2022 {
		t.Fatalf("defaults: %+v", c.SFTP)
	}
	// No host: the same address as the web panel, so a panel limited to a
	// VPN address keeps SFTP there too.
	if got, _ := c.ResolveSFTPListen(); got != "100.64.0.5:2022" {
		t.Fatalf("sftp address %q", got)
	}
	c, err = Load(write(t, "sftp:\n  enabled: false\n  listen: nonsense\n"))
	if err != nil || c.SFTP.Enabled {
		t.Fatalf("disabled sftp: %+v %v", c.SFTP, err)
	}
	c, err = Load(write(t, "sftp:\n  listen: 192.168.1.10:2200\n"))
	if got, _ := c.ResolveSFTPListen(); err != nil || got != "192.168.1.10:2200" || c.SFTPPort() != 2200 {
		t.Fatalf("explicit address %q, %v", got, err)
	}
}

// The config file shipped in the package must load and match the defaults it documents.
func TestShippedConfigLoads(t *testing.T) {
	c, err := Load(filepath.Join("..", "..", "packaging", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	def, err := Load(filepath.Join(t.TempDir(), "none.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.Listen != def.HTTP.Listen || c.SFTP != def.SFTP || c.TLS.Mode != def.TLS.Mode || c.DataDir != def.DataDir {
		t.Fatalf("shipped config differs from defaults:\n%+v\n%+v", c, def)
	}
}

// The config file shipped in the package must load as it is.
func TestShippedConfig(t *testing.T) {
	c, err := Load("../../packaging/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Updates.Check || c.TLS.Mode != TLSNone {
		t.Fatalf("shipped config: %+v", c)
	}
}
