// SPDX-License-Identifier: AGPL-3.0-or-later

package helper

import (
	"context"
	"log/slog"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var testHome = Neighbourhood{
	Prefixes: []netip.Prefix{netip.MustParsePrefix("192.168.1.20/24"), netip.MustParsePrefix("2001:db8:1::20/64")},
	Routers:  []netip.Addr{netip.MustParseAddr("192.168.1.1"), netip.MustParseAddr("fe80::1")},
}

// gateSys keeps what would be loaded into the firewall.
type gateSys struct {
	fakeSys
	loaded string
	fail   error
}

func (s *gateSys) Command(_ context.Context, name string, args ...string) (string, error) {
	if name != "nft" {
		return "", exec.ErrNotFound
	}
	if args[0] == "-f" {
		if s.fail != nil {
			return "", s.fail
		}
		b, err := os.ReadFile(args[1])
		s.loaded = string(b)
		return "", err
	}
	if strings.Contains(s.loaded, "table inet hearthkeep {") {
		return `{"nftables":[{"metainfo":{}},{"table":{"family":"inet","name":"hearthkeep","handle":3}}]}`, nil
	}
	return `{"nftables":[{"table":{"family":"ip","name":"nat","handle":1}}]}`, nil
}

func newGate(t *testing.T) (*Helper, *gateSys) {
	t.Helper()
	s := &gateSys{}
	h := New(t.TempDir(), t.TempDir(), s, slog.New(slog.DiscardHandler))
	h.OwnPorts = []int{8420, 2022}
	s.runGate = func() error { return h.ApplyGate(t.Context(), testHome) }
	return h, s
}

func TestGateRefusesAnythingButGameNetworks(t *testing.T) {
	h, s := newGate(t)
	for _, n := range []string{"eth0", "docker0", "br-", "br-0123456789ab; flush ruleset", "hkg-\"", "hkg-abcdefghijkl", "hkg-*", "tailscale0"} {
		if _, err := h.Gate(t.Context(), GateRequest{Action: GateSet, GateRules: GateRules{Fence: true, Bridges: []string{n}}}); err == nil {
			t.Errorf("bridge %q accepted", n)
		}
		if _, err := h.Gate(t.Context(), GateRequest{Action: GateSet, GateRules: GateRules{Fence: true, Exempt: []string{n}}}); err == nil {
			t.Errorf("exempt %q accepted", n)
		}
	}
	if s.loaded != "" {
		t.Fatalf("a refused request changed the firewall: %s", s.loaded)
	}
}

func TestGateSavesAndRestores(t *testing.T) {
	h, s := newGate(t)
	want := GateRules{Fence: true, Bridges: []string{"br-0123456789ab"}, Exempt: []string{"hkg-abcdefgh"}, PanelLocal: true}
	st, err := h.Gate(t.Context(), GateRequest{Action: GateSet, GateRules: want})
	if err != nil || !st.Active || st.Trial || !st.PanelLocal {
		t.Fatalf("set: %+v, %v", st, err)
	}
	before := s.loaded
	s.loaded = "" // another program empties the firewall
	if st, err = h.Gate(t.Context(), GateRequest{Action: GateRead}); err != nil || st.Active {
		t.Fatalf("missing rules not noticed: %+v, %v", st, err)
	}
	if err := h.ApplyGate(t.Context(), Neighbourhood{}); err != nil { // the machine starts, before its network
		t.Fatal(err)
	}
	if s.loaded != before {
		t.Fatalf("after a restart:\n%s\nwant:\n%s", s.loaded, before)
	}
	if err := h.OpenGate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := h.ApplyGate(t.Context(), testHome); err != nil || strings.Contains(s.loaded, "drop") {
		t.Fatalf("rules left after opening: %v\n%s", err, s.loaded)
	}
}

func TestGateTrialIsNeverSaved(t *testing.T) {
	h, s := newGate(t)
	try := GateRequest{Action: GateSet, GateRules: GateRules{Fence: true, PanelLocal: true}, Trial: true}
	st, err := h.Gate(t.Context(), try)
	if err != nil || !st.Trial || st.PanelLocal {
		t.Fatalf("trial: %+v, %v", st, err)
	}
	if !strings.Contains(s.loaded, "8420 timeout 60s") || !strings.Contains(s.loaded, "2022 timeout 60s") {
		t.Fatalf("a trial must end by itself:\n%s", s.loaded)
	}
	if err := h.ApplyGate(t.Context(), testHome); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.loaded, "@panel") || !strings.Contains(s.loaded, "fence_out") {
		t.Fatalf("a restart must keep the fence and end the trial:\n%s", s.loaded)
	}
	// Confirmed, and then tried again: that must not open it after a minute.
	try.Trial = false
	if _, err := h.Gate(t.Context(), try); err != nil {
		t.Fatal(err)
	}
	try.Trial = true
	if st, err = h.Gate(t.Context(), try); err != nil || st.Trial || !st.PanelLocal || strings.Contains(s.loaded, "timeout") {
		t.Fatalf("trying again reopened it: %+v, %v\n%s", st, err, s.loaded)
	}
}

func TestGateFailureKeepsWhatWasSaved(t *testing.T) {
	h, s := newGate(t)
	s.fail = os.ErrPermission
	if _, err := h.Gate(t.Context(), GateRequest{Action: GateSet, GateRules: GateRules{Fence: true}}); err == nil {
		t.Fatal("no error")
	}
	if g, err := h.savedGate(); err != nil || g.Fence {
		t.Fatalf("saved rules that were not loaded: %+v, %v", g, err)
	}
}

func TestReadsRouters(t *testing.T) {
	v4 := routersV4("Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"eth0\t0001A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n")
	if !slices.Equal(v4, []netip.Addr{netip.MustParseAddr("192.168.1.1")}) {
		t.Errorf("v4: %v", v4)
	}
	zero := strings.Repeat("0", 32)
	v6 := routersV6(zero + " 00 " + zero + " 00 fe800000000000000000000000000001 00000400 00000001 00000000 00000003 eth0\n" +
		zero + " 00 " + zero + " 00 " + zero + " ffffffff 00000001 00000000 00200200 lo\n")
	if !slices.Equal(v6, []netip.Addr{netip.MustParseAddr("fe80::1")}) {
		t.Errorf("v6: %v", v6)
	}
}

// The real nft reads every kind of script the gate can make.
func TestGateScriptIsValid(t *testing.T) {
	nft, err := exec.LookPath("nft")
	if err != nil || os.Geteuid() != 0 {
		t.Skip("needs nft and root")
	}
	for name, c := range map[string]struct {
		g     GateRules
		trial bool
		n     Neighbourhood
	}{
		"nothing":    {},
		"fence":      {g: GateRules{Fence: true}},
		"everything": {g: GateRules{Fence: true, PanelLocal: true, Bridges: []string{"br-0123456789ab"}, Exempt: []string{"hkg-abcdefgh"}}, n: testHome},
		"trial":      {g: GateRules{PanelLocal: true}, trial: true, n: testHome},
	} {
		f := filepath.Join(t.TempDir(), "gate.nft")
		if err := os.WriteFile(f, []byte(gateScript(c.g, c.trial, []int{8420, 2022, 2022}, c.n)), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.CommandContext(t.Context(), nft, "-c", "-f", f).CombinedOutput(); err != nil { //nolint:gosec // a fixed program
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}
