// SPDX-License-Identifier: AGPL-3.0-or-later

package yamlkv

import "testing"

const extra = `# Enable AFK autokick
EnableAntiAfk: true
ServerDescription: ''
RconPort: 0 # 0 disables
ValidateDlcOwnership: []
AiParams:
  MaxAiTargetCount: 300
`

func TestGetSet(t *testing.T) {
	f := Parse([]byte(extra))
	for k, want := range map[string]string{"EnableAntiAfk": "true", "ServerDescription": "", "RconPort": "0"} {
		if v, ok := f.Get(k); !ok || v != want {
			t.Errorf("%s = %q %v", k, v, ok)
		}
	}
	if _, ok := f.Get("AiParams"); ok {
		t.Error("a block is not a scalar")
	}
	if _, ok := f.Get("MaxAiTargetCount"); ok {
		t.Error("nested keys are not top-level")
	}
	f.Set("RconPort", "9700")
	f.Set("ServerDescription", "Fast: laps # and fun")
	f.Set("EnableAi", "false")
	want := `# Enable AFK autokick
EnableAntiAfk: true
ServerDescription: 'Fast: laps # and fun'
RconPort: 9700
ValidateDlcOwnership: []
AiParams:
  MaxAiTargetCount: 300
EnableAi: false
`
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if v, _ := Parse(f.Bytes()).Get("ServerDescription"); v != "Fast: laps # and fun" {
		t.Fatalf("round trip %q", v)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, in := range []string{extra, "", "a: 1", "\n"} {
		if got := string(Parse([]byte(in)).Bytes()); got != in {
			t.Errorf("%q -> %q", in, got)
		}
	}
}

func TestPaths(t *testing.T) {
	for _, x := range []struct{ name, in, want string }{
		{"a value in a block", "settings:\n  allow-end: true\n  connection-throttle: 4000 # ms\nother:\n  connection-throttle: 1\n",
			"settings:\n  allow-end: true\n  connection-throttle: -1\nother:\n  connection-throttle: 1\n"},
		{"a missing key", "settings:\n  allow-end: true\naliases: now-in-commands.yml\n", "settings:\n  connection-throttle: -1\n  allow-end: true\naliases: now-in-commands.yml\n"},
		{"four spaces", "settings:\n    allow-end: true\n", "settings:\n    connection-throttle: -1\n    allow-end: true\n"},
		{"an empty block", "settings: {}\naliases: x\n", "settings:\n  connection-throttle: -1\naliases: x\n"},
		{"an empty file", "", "settings:\n  connection-throttle: -1\n"},
	} {
		f := Parse([]byte(x.in))
		f.SetPath("-1", "settings", "connection-throttle")
		if got := string(f.Bytes()); got != x.want {
			t.Errorf("%s:\n%s", x.name, got)
		}
		if v, ok := Parse(f.Bytes()).GetPath("settings", "connection-throttle"); !ok || v != "-1" {
			t.Errorf("%s: read back %q %v", x.name, v, ok)
		}
	}
	// Paper's file: three levels.
	f := Parse([]byte("_version: 29\nproxies:\n  bungee-cord:\n    online-mode: true\n  proxy-protocol: false\n  velocity:\n    enabled: false\n"))
	f.SetPath("true", "proxies", "proxy-protocol")
	f.SetPath("tok: en", "proxies", "velocity", "secret")
	if v, _ := f.GetPath("proxies", "proxy-protocol"); v != "true" {
		t.Errorf("proxy-protocol %q in\n%s", v, f.Bytes())
	}
	if v, _ := f.GetPath("proxies", "velocity", "secret"); v != "tok: en" {
		t.Errorf("secret %q in\n%s", v, f.Bytes())
	}
	if _, ok := f.GetPath("proxies", "nothing"); ok {
		t.Error("found a key that is not there")
	}
	// A block is never overwritten by a value.
	before := string(f.Bytes())
	f.SetPath("x", "proxies")
	if string(f.Bytes()) != before {
		t.Errorf("a block was lost:\n%s", f.Bytes())
	}
}
