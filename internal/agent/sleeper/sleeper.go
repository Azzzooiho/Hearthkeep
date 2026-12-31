// SPDX-License-Identifier: AGPL-3.0-or-later

// Package sleeper answers on the port of a Minecraft Java server that is
// stopped: it shows up in players' server lists, and those who join get a
// message. It speaks only the first few packets of the protocol
// (https://minecraft.wiki/w/Java_Edition_protocol, checked 2026-12-22),
// which have been the same since Minecraft 1.7.
//
// Anyone on the internet can connect, so everything is bounded: the number
// of connections, how long each lasts and how much it may send.
package sleeper

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"regexp"
	"sync"
	"time"
)

const (
	maxConns      = 64
	maxConnsPerIP = 8
	// connTime is the longest a connection may last, without the wait for
	// the answer to a join.
	connTime = 10 * time.Second
	// maxPacket is far more than any packet read here needs.
	maxPacket = 1024
	// Joins are limited per address and in total, as each one is looked up.
	joinWindow     = 10 * time.Second
	maxJoinsPerIP  = 4
	maxJoinsWindow = 30
)

// Info is what the server list shows.
type Info struct {
	MOTD       string
	MaxPlayers int
}

// JoinFunc returns what to tell a player who joins. The name is only what
// their game claims.
type JoinFunc func(ctx context.Context, name string, addr netip.Addr) string

// Server answers on one port.
type Server struct {
	// Join is called for each player who joins.
	Join JoinFunc
	// ProxyProtocol lets connections start with the player's real address.
	ProxyProtocol bool
	// SharedAddress lifts the limits for one address: a tunnel brings all
	// players from one. The limits for everyone together still count.
	SharedAddress bool

	mu     sync.Mutex
	info   Info
	perIP  map[netip.Addr]int
	conns  map[net.Conn]struct{}
	joins  map[netip.Addr]int
	total  int
	window time.Time
	closed bool
	wg     sync.WaitGroup
}

// SetInfo changes what the server list shows.
func (s *Server) SetInfo(i Info) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.info = i
}

// closeGrace is how long players may still read their message after the
// port was closed.
const closeGrace = time.Second

// Serve answers connections until ctx ends. When it returns, l and every
// connection are closed.
func (s *Server) Serve(ctx context.Context, l net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { s.shut(l) })
	defer func() {
		stop()
		cancel()
		s.shut(l)
		t := time.AfterFunc(closeGrace, s.dropConns)
		s.wg.Wait()
		t.Stop()
	}()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && !errors.Is(err, net.ErrClosed) {
				// Such as too many open files: try again soon.
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(100 * time.Millisecond):
				}
				continue
			}
			return err
		}
		ip := addrOf(c)
		if !s.admit(c, ip) {
			_ = c.Close()
			continue
		}
		go func() {
			defer s.leave(c, ip)
			s.handle(ctx, c, ip)
		}()
	}
}

func (s *Server) shut(l net.Listener) {
	_ = l.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}

func (s *Server) dropConns() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.Close()
	}
}

func addrOf(c net.Conn) netip.Addr {
	if a, ok := c.RemoteAddr().(*net.TCPAddr); ok {
		return a.AddrPort().Addr().Unmap()
	}
	return netip.Addr{}
}

// source groups addresses that belong to one user: an IPv6 user has at
// least a /64.
func source(ip netip.Addr) netip.Addr {
	if ip.Is6() {
		if p, err := ip.Prefix(64); err == nil {
			return p.Addr()
		}
	}
	return ip
}

func (s *Server) admit(c net.Conn, ip netip.Addr) bool {
	ip = source(ip)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || len(s.conns) >= maxConns || !s.SharedAddress && !s.ProxyProtocol && s.perIP[ip] >= maxConnsPerIP {
		return false
	}
	if s.perIP == nil {
		s.perIP, s.conns = map[netip.Addr]int{}, map[net.Conn]struct{}{}
	}
	s.perIP[ip]++
	s.conns[c] = struct{}{}
	s.wg.Add(1)
	return true
}

func (s *Server) leave(c net.Conn, ip netip.Addr) {
	_ = c.Close()
	ip = source(ip)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.conns, c)
	if s.perIP[ip]--; s.perIP[ip] <= 0 {
		delete(s.perIP, ip)
	}
	s.wg.Done()
}

// mayJoin limits how often joins are looked up.
func (s *Server) mayJoin(ip netip.Addr) bool {
	ip = source(ip)
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := time.Now(); now.Sub(s.window) > joinWindow {
		s.window, s.total, s.joins = now, 0, map[netip.Addr]int{}
	}
	if s.total >= maxJoinsWindow || !s.SharedAddress && s.joins[ip] >= maxJoinsPerIP {
		return false
	}
	s.total++
	s.joins[ip]++
	return true
}

// nameRe is what Minecraft accepts as a player name.
var nameRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

// What a client can ask for in its handshake.
const (
	intentStatus   = 1
	intentLogin    = 2
	intentTransfer = 3
)

func (s *Server) handle(ctx context.Context, c net.Conn, ip netip.Addr) {
	_ = c.SetDeadline(time.Now().Add(connTime))
	r := bufio.NewReaderSize(c, maxPacket)
	if s.ProxyProtocol {
		real, err := readProxy(r)
		if err != nil {
			return
		}
		if real.IsValid() {
			ip = real
		}
	}
	// Handshake: protocol version, address, port, intent.
	id, p, err := readPacket(r)
	if err != nil || id != 0 {
		return // also the server list ping of versions before 1.7
	}
	version, err := p.varint()
	if err != nil {
		return
	}
	if _, err := p.str(255); err != nil {
		return
	}
	if _, err := p.take(2); err != nil {
		return
	}
	intent, err := p.varint()
	if err != nil {
		return
	}
	switch intent {
	case intentStatus:
		s.status(c, r, version)
	case intentLogin, intentTransfer:
		id, p, err := readPacket(r)
		if err != nil || id != 0 {
			return
		}
		name, err := p.str(16)
		if err != nil || !nameRe.MatchString(name) {
			return
		}
		msg := "Too many tries. Wait a few seconds and join again."
		if s.mayJoin(ip) {
			msg = s.Join(ctx, name, ip)
			_ = c.SetDeadline(time.Now().Add(connTime))
		}
		reason, err := json.Marshal(map[string]string{"text": msg})
		if err != nil {
			return
		}
		if writePacket(c, 0, appendStr(nil, string(reason))) != nil {
			return
		}
		// Let the player's game read the message: closing with unread data
		// would discard it.
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = io.CopyN(io.Discard, r, 16<<10)
	}
}

// status answers the server list: one status request, then one ping.
func (s *Server) status(c net.Conn, r *bufio.Reader, version int32) {
	for range 2 {
		id, p, err := readPacket(r)
		if err != nil {
			return
		}
		switch id {
		case 0:
			s.mu.Lock()
			info := s.info
			s.mu.Unlock()
			// The client's own version, so that it does not call the server
			// outdated.
			b, err := json.Marshal(map[string]any{
				"version":     map[string]any{"name": "Asleep", "protocol": version},
				"players":     map[string]any{"max": info.MaxPlayers, "online": 0},
				"description": map[string]string{"text": info.MOTD},
			})
			if err != nil || writePacket(c, 0, appendStr(nil, string(b))) != nil {
				return
			}
		case 1:
			b, err := p.take(8)
			if err != nil {
				return
			}
			_ = writePacket(c, 1, b)
			return
		default:
			return
		}
	}
}

// ---- packets ----

var errPacket = errors.New("malformed packet")

type packet struct{ b []byte }

func (p *packet) take(n int) ([]byte, error) {
	if n < 0 || n > len(p.b) {
		return nil, errPacket
	}
	b := p.b[:n]
	p.b = p.b[n:]
	return b, nil
}

func (p *packet) varint() (int32, error) {
	var v uint32
	for i := range 5 {
		b, err := p.take(1)
		if err != nil {
			return 0, err
		}
		v |= uint32(b[0]&0x7f) << (7 * i)
		if b[0]&0x80 == 0 {
			return int32(v), nil //nolint:gosec // two's complement, as the protocol has it
		}
	}
	return 0, errPacket
}

// str reads a string of at most limit characters (up to 3 bytes each).
func (p *packet) str(limit int) (string, error) {
	n, err := p.varint()
	if err != nil || int(n) > limit*3 {
		return "", errPacket
	}
	b, err := p.take(int(n))
	return string(b), err
}

func readPacket(r *bufio.Reader) (id int32, p *packet, err error) {
	var n uint32
	for i := 0; ; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		n |= uint32(b&0x7f) << (7 * i)
		if b&0x80 == 0 {
			break
		}
		if i == 2 { // packet lengths have at most 3 bytes
			return 0, nil, errPacket
		}
	}
	if n == 0 || n > maxPacket {
		return 0, nil, errPacket
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return 0, nil, err
	}
	p = &packet{b}
	id, err = p.varint()
	return id, p, err
}

func appendStr(b []byte, s string) []byte {
	return append(binary.AppendUvarint(b, uint64(len(s))), s...)
}

func writePacket(w io.Writer, id byte, body []byte) error {
	b := binary.AppendUvarint(nil, uint64(len(body)+1))
	_, err := w.Write(append(append(b, id), body...))
	return err
}

// proxySignature starts a PROXY protocol header of version 2
// (https://www.haproxy.org/download/3.0/doc/proxy-protocol.txt, 2.2).
var proxySignature = []byte("\r\n\r\n\x00\r\nQUIT\n")

// readProxy reads the player's real address, if the connection starts with
// one. What it says is only used for limits and messages: anyone could make
// it up.
func readProxy(r *bufio.Reader) (netip.Addr, error) {
	// A game's first byte is a length, which is never this one's 0x0d with
	// the rest of the signature behind it.
	b, err := r.Peek(len(proxySignature))
	if err != nil || !bytes.Equal(b, proxySignature) {
		return netip.Addr{}, nil //nolint:nilerr // a short first packet; its reader decides
	}
	var h [16]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return netip.Addr{}, err
	}
	n := int(binary.BigEndian.Uint16(h[14:]))
	if h[12]>>4 != 2 || n > maxPacket {
		return netip.Addr{}, errPacket
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return netip.Addr{}, err
	}
	switch {
	case h[12]&0xf != 1: // made by the tunnel itself, for a health check
	case h[13] == 0x11 && n >= 12:
		return netip.AddrFrom4([4]byte(body[:4])), nil
	case h[13] == 0x21 && n >= 36:
		return netip.AddrFrom16([16]byte(body[:16])).Unmap(), nil
	}
	return netip.Addr{}, nil
}
