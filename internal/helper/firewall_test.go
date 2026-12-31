// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The .json files are what nft prints for the .nft files next to them;
// iptables.json is from the iptables command.
func TestNftablesRules(t *testing.T) {
	for _, tc := range []struct {
		file, proto string
		port        int
		direct      bool
		want, fw    string
	}{
		{"debian-default", "udp", 19132, true, PortOpen, ""},
		{"debian-default", "tcp", 25565, false, PortOpen, ""},
		{"workstation", "tcp", 25565, true, PortOpen, ""},
		{"workstation", "tcp", 25570, true, PortOpen, ""},
		{"workstation", "udp", 25565, true, PortBlocked, "nftables"},
		{"workstation", "udp", 19132, true, PortBlocked, "nftables"},
		{"workstation", "tcp", 25565, false, PortBlocked, "nftables"}, // forwarded by Docker, dropped here
		{"jump", "udp", 19132, true, PortOpen, ""},
		{"jump", "tcp", 25565, true, PortOpen, ""},
		{"jump", "tcp", 9600, true, PortBlocked, "nftables"},
		{"interface", "udp", 19132, true, PortUnknown, "nftables"},
		{"interface", "udp", 19133, true, PortBlocked, "nftables"},
		{"hearthkeep", "udp", 19132, true, PortOpen, ""}, // our own rules are not a firewall in the way
		{"hearthkeep", "tcp", 25565, false, PortOpen, ""},
		{"iptables", "tcp", 25565, true, PortOpen, ""},
		{"iptables", "tcp", 25566, true, PortBlocked, "iptables"},
		{"iptables", "udp", 19132, true, PortUnknown, "iptables"}, // nft does not show "multiport" lists
		{"iptables", "tcp", 25566, false, PortOpen, ""},           // Docker adds its own exceptions there
	} {
		b, err := os.ReadFile(filepath.Join("testdata", "nft", tc.file+".json"))
		if err != nil {
			t.Fatal(err)
		}
		rs, err := parseNft(b)
		if err != nil {
			t.Fatal(err)
		}
		got := rs.check(FirewallRequest{Protocol: tc.proto, Port: tc.port, Direct: tc.direct})
		if got.State != tc.want || got.Firewall != tc.fw || (got.State != PortOpen) != (got.Command != "") || got.CanOpen {
			t.Errorf("%s %d/%s direct=%v: %+v", tc.file, tc.port, tc.proto, tc.direct, got)
		}
	}
}

const ufwStatus = `Status: active
Logging: on (low)
Default: deny (incoming), allow (outgoing), deny (routed)
New profiles: skip

To                         Action      From
--                         ------      ----
22/tcp (OpenSSH)           ALLOW IN    Anywhere                  
25565                      DENY IN     Anywhere                  
9600:9610/tcp              ALLOW IN    Anywhere                  
7777/udp                   ALLOW IN    192.168.1.0/24            
19133/udp on tailscale0    ALLOW IN    Anywhere                  
19140,19141/udp            LIMIT IN    Anywhere                  
19132/udp                  ALLOW IN    Anywhere                   # Hearthkeep
2000/tcp                   ALLOW IN    Anywhere                   # mine
2001/tcp                   ALLOW OUT   Anywhere                  
2002/tcp (v6)              ALLOW IN    Anywhere (v6)             
`

func TestUFWRules(t *testing.T) {
	for port, want := range map[string]string{
		"tcp 25565": PortBlocked, "tcp 9605": PortOpen, "udp 9605": PortBlocked, "udp 7777": PortBlocked, "udp 19133": PortBlocked,
		"udp 19141": PortOpen, "udp 19132": PortOpen, "tcp 2000": PortOpen, "tcp 2001": PortBlocked, "tcp 2002": PortBlocked,
	} {
		r := request(port)
		if got := ufwState(ufwStatus, r); got != want {
			t.Errorf("%s: %s", port, got)
		}
		if got := ufwOurs(ufwStatus, r); got != (port == "udp 19132") {
			t.Errorf("%s: ours = %v", port, got)
		}
	}
	open := strings.Replace(ufwStatus, "deny (incoming)", "allow (incoming)", 1)
	if ufwState(open, request("udp 5000")) != PortOpen || ufwState(open, request("tcp 25565")) != PortBlocked {
		t.Error("default allow")
	}
}

func request(s string) FirewallRequest {
	proto, port, _ := strings.Cut(s, " ")
	n := 0
	for _, c := range port {
		n = n*10 + int(c-'0')
	}
	return FirewallRequest{Action: FirewallCheck, Protocol: proto, Port: n, Direct: true}
}

// fakeUFW keeps one list of rules.
type fakeUFW struct {
	err    error // every ufw command fails
	active bool
	rules  []string
	calls  []string
}

func (f *fakeUFW) run(_ context.Context, name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	switch {
	case name == "ufw" && f.err != nil:
		return "", f.err
	case name != "ufw":
		return `{"nftables":[]}`, nil
	case args[0] == "status" && !f.active:
		return "Status: inactive", nil
	case args[0] == "status":
		s := "Status: active\nDefault: deny (incoming), allow (outgoing), disabled (routed)\n"
		if len(f.rules) > 0 {
			s += "\nTo                         Action      From\n--                         ------      ----\n" + strings.Join(f.rules, "\n") + "\n"
		}
		return s, nil
	case args[0] == "delete":
		f.rules = slices.DeleteFunc(f.rules, func(r string) bool { return strings.HasPrefix(r, args[8]+"/"+args[4]) })
	default:
		i := slices.Index(args, "proto")
		f.rules = append([]string{args[i+5] + "/" + args[i+1] + "   ALLOW IN    Anywhere   # Hearthkeep"}, f.rules...)
	}
	return "", nil
}

func TestUFWOpenAndClose(t *testing.T) {
	f := &fakeUFW{active: true, rules: []string{"25565   DENY IN    Anywhere", "2000/tcp   ALLOW IN    Anywhere   # mine"}}
	do := func(action, proto string, port int, direct bool) (FirewallResult, error) {
		f.calls = nil
		return firewall(t.Context(), f.run, FirewallRequest{Action: action, Protocol: proto, Port: port, Direct: direct})
	}
	if r, err := do(FirewallCheck, "tcp", 25565, true); err != nil || r.State != PortBlocked || !r.CanOpen || r.Firewall != "ufw" {
		t.Fatalf("check: %+v %v", r, err)
	}
	if r, err := do(FirewallOpen, "tcp", 25565, true); err != nil || r.State != PortOpen ||
		!slices.Contains(f.calls, "ufw prepend allow in proto tcp to any port 25565 comment Hearthkeep") {
		t.Fatalf("open: %+v %v %v", r, err, f.calls)
	}
	if r, err := do(FirewallOpen, "tcp", 25565, true); err != nil || r.State != PortOpen || len(f.calls) != 1 {
		t.Fatalf("open twice: %+v %v %v", r, err, f.calls)
	}
	if r, err := do(FirewallClose, "tcp", 25565, true); err != nil || r.State != PortBlocked {
		t.Fatalf("close: %+v %v", r, err)
	}
	// Someone else's rule is left alone.
	if r, err := do(FirewallClose, "tcp", 2000, true); err != nil || r.State != PortOpen || len(f.calls) != 1 {
		t.Fatalf("close another's: %+v %v %v", r, err, f.calls)
	}
	// Docker's ports do not pass ufw.
	if r, err := do(FirewallOpen, "tcp", 9600, false); err != nil || r.State != PortOpen || len(f.calls) != 1 {
		t.Fatalf("docker: %+v %v %v", r, err, f.calls)
	}
	f.active = false
	if r, err := do(FirewallCheck, "udp", 19132, true); err != nil || r.State != PortOpen || r.Firewall != "" {
		t.Fatalf("no firewall: %+v %v", r, err)
	}
	f.err = fmt.Errorf("ufw: %w", exec.ErrNotFound)
	if r, err := do(FirewallCheck, "udp", 19132, true); err != nil || r.State != PortOpen {
		t.Fatalf("not installed: %+v %v", r, err)
	}
	f.err = errors.New("ERROR: problem running sysctl")
	if r, err := do(FirewallCheck, "udp", 19132, true); err == nil {
		t.Fatalf("a broken ufw passes for none: %+v", r)
	}
	f.err = nil
	if _, err := do(FirewallOpen, "udp", 19132, true); err == nil {
		t.Fatal("changed a firewall that is not ufw")
	}
}

func TestFirewallRequestIsChecked(t *testing.T) {
	ok := FirewallRequest{Action: FirewallOpen, Protocol: "tcp", Port: 25565}
	if err := checkFirewallRequest(ok, []int{8420}); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*FirewallRequest){
		"action": func(r *FirewallRequest) { r.Action = "reset" }, "protocol": func(r *FirewallRequest) { r.Protocol = "tcp; reboot" },
		"ssh": func(r *FirewallRequest) { r.Port = 22 }, "too high": func(r *FirewallRequest) { r.Port = 65536 },
		"panel": func(r *FirewallRequest) { r.Port = 8420 }, "none": func(r *FirewallRequest) { r.Port = 0 },
	} {
		r := ok
		change(&r)
		var ue userError
		if err := checkFirewallRequest(r, []int{8420}); !errors.As(err, &ue) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The panel, the helper and the firewall unit together.
func TestFirewallThroughTheSocket(t *testing.T) {
	r := newRig(t)
	r.h.OwnPorts = []int{8420}
	f := &fakeUFW{active: true}
	r.sys.ufw = f
	r.sys.runFirewall = func() error { return r.h.ApplyFirewall(t.Context()) }
	c := serveRig(t, r)
	res, err := c.Firewall(t.Context(), FirewallRequest{Action: FirewallOpen, Protocol: "udp", Port: 19132, Direct: true})
	if err != nil || res.State != PortOpen || len(f.rules) != 1 {
		t.Fatalf("open: %+v %v %v", res, err, f.rules)
	}
	if _, err := c.Firewall(t.Context(), FirewallRequest{Action: FirewallOpen, Protocol: "tcp", Port: 8420, Direct: true}); err == nil || !strings.Contains(err.Error(), "belongs to the panel") {
		t.Fatalf("panel port: %v", err)
	}
	f.active = false
	if _, err := c.Firewall(t.Context(), FirewallRequest{Action: FirewallClose, Protocol: "udp", Port: 19132, Direct: true}); err == nil || !strings.Contains(err.Error(), "by hand") {
		t.Fatalf("no ufw: %v", err)
	}
	if _, err := os.Stat(r.h.firewallRequestPath()); !os.IsNotExist(err) {
		t.Fatal("the request was left behind")
	}
}
