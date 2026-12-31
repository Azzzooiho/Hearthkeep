// SPDX-License-Identifier: AGPL-3.0-or-later

package network

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Tunnel is how a server's way through a tunnel is.
type Tunnel struct {
	// Problem says in plain words what is wrong, or is empty.
	Problem string
	// Waiting means it is still being set up.
	Waiting bool
	Ports   []TunnelPort
}

// TunnelPort is where a port is found on the internet.
type TunnelPort struct {
	Name, Address, Host string
	Port                int
}

// tunnelChecks follow the way through a tunnel instead of the router.
func (s *Service) tunnelChecks() []check {
	return []check{
		{"home", "It answers at its home address", s.checkHome},
		{"firewall", "This machine's firewall lets players in", s.checkFirewall},
		{"tunnel", "The tunnel is up", s.checkTunnel},
		{"internet", "It can be reached through the tunnel", s.checkThrough},
	}
}

func (s *Service) checkTunnel(_ context.Context, t *target) Step {
	switch {
	case t.tunnel.Problem != "":
		return Step{Status: StepFail, Detail: t.tunnel.Problem}
	case t.tunnel.Waiting || len(t.tunnel.Ports) == 0:
		return Step{Status: StepFail, Detail: "The tunnel is still being set up.", Fixes: []string{"Wait a minute, then check again."}}
	}
	return Step{Status: StepOK, Detail: "playit.gg passes " + t.tunnel.Ports[0].Address + " on to this server."}
}

// checkThrough joins the way a friend does: out to the internet and back in
// through the tunnel. No website has to be asked for that.
func (s *Service) checkThrough(ctx context.Context, t *target) Step {
	for _, p := range t.tunnel.Ports {
		tp := t.tpl.PortByName(p.Name)
		if tp == nil || tp.Probe != templates.ProbeMinecraftJava {
			continue
		}
		if err := s.d.Ping(ctx, p.Host, p.Port); err != nil {
			s.d.Log.Info("the server did not answer through the tunnel", "err", err)
			return Step{Status: StepFail, Detail: "Nothing answered at " + p.Address + ".", Fixes: []string{
				"Wait two minutes and check again: a new address takes a moment to work everywhere.",
				"Switch the tunnel off and on again.",
				"Look on playit.gg whether it reports a problem.",
			}}
		}
		return Step{Status: StepOK, Detail: "The server answered at " + p.Address + ", all the way over the internet."}
	}
	return Step{Status: StepUnsure, Detail: "The panel cannot speak this game's language, so it cannot try it. Ask a friend to join at " + t.tunnel.Ports[0].Address + "."}
}

// PingJava asks a Minecraft server for its status, as the game's server
// list does.
func PingJava(ctx context.Context, host string, port int) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if d, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(d)
	}
	body := []byte{0} // handshake
	body = binary.AppendUvarint(body, 0)
	body = binary.AppendUvarint(body, uint64(len(host)))
	body = append(body, host...)
	body = binary.BigEndian.AppendUint16(body, uint16(port)) //nolint:gosec // a valid port
	body = append(body, 1)                                   // next: status
	msg := append(binary.AppendUvarint(nil, uint64(len(body))), body...)
	if _, err := c.Write(append(msg, 1, 0)); err != nil { // and the question itself
		return err
	}
	r := bufio.NewReader(io.LimitReader(c, 1<<20))
	var n uint64
	for i := range 3 { // length, kind, length of the text
		if n, err = binary.ReadUvarint(r); err != nil {
			return err
		}
		if i == 1 && n != 0 {
			return errors.New("not a Minecraft server")
		}
	}
	if n > 1<<18 {
		return errors.New("not a Minecraft server")
	}
	text := make([]byte, n)
	if _, err := io.ReadFull(r, text); err != nil {
		return err
	}
	if !json.Valid(text) {
		return errors.New("not a Minecraft server")
	}
	return nil
}

// Results of looking whether an old port is closed.
const (
	PortOpen    = "open"
	PortClosed  = "closed"
	PortUnknown = "unknown"
)

// OldPort is a port that used to be open on the router.
type OldPort struct {
	Protocol string
	Port     int
	Result   string
}

// ErrCannotTell means that "not reachable" would prove nothing now.
var ErrCannotTell = say.New("the server has to run for this: if nothing answers here, every port looks closed. Start it and try again")

// OldPorts lets a website try a server's own ports at the home's public
// address. A port counts as closed only when the server answers on it here
// and a website that can test it got no answer.
func (s *Service) OldPorts(ctx context.Context, id string) ([]OldPort, error) {
	in, err := s.d.Instances.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	tpl, err := s.d.Instances.Template(in)
	if err != nil {
		return nil, err
	}
	if s.d.Closed() {
		return nil, say.Errorf("%w: the gates are closed, so every port looks closed. Open them first", ErrInvalid)
	}
	t := &target{in: in, tpl: tpl, ports: publicPorts(in), net: s.d.Net()}
	running, ready := s.d.Instances.Running(in)
	if (!running || !ready) && !in.Asleep || !t.net.LAN.IsValid() {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, ErrCannotTell)
	}
	ip, err := s.PublicIP(ctx, 30*time.Second)
	if err != nil {
		return nil, say.Errorf("%w: your public address could not be looked up right now", ErrInvalid)
	}
	out := []OldPort{}
	for _, p := range t.ports {
		o := OldPort{Protocol: p.Protocol, Port: p.Port, Result: PortUnknown}
		if p.Protocol == "tcp" && s.answersHere(ctx, t.net.LAN.String(), p) {
			ok, err := s.d.Outside.Reachable(ctx, ip, p.Port, p.Protocol, t.probe(p))
			switch {
			case err != nil:
				s.d.Log.Warn("outside check", "err", err)
			case ok:
				o.Result = PortOpen
			default:
				o.Result = PortClosed
			}
		}
		out = append(out, o)
	}
	return out, nil
}

func (s *Service) answersHere(ctx context.Context, lan string, p store.Port) bool {
	c, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(lan, strconv.Itoa(p.Port)))
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
