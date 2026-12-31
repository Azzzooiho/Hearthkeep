// SPDX-License-Identifier: AGPL-3.0-or-later

package sleeper

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func start(t *testing.T, join JoinFunc) (addr string, stop func()) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{Join: join}
	s.SetInfo(Info{MOTD: "zzz", MaxPlayers: 20})
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, l) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
	}
	t.Cleanup(stop)
	return l.Addr().String(), stop
}

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	return c
}

func handshake(t *testing.T, c net.Conn, version uint64, intent byte) {
	t.Helper()
	b := appendStr(binary.AppendUvarint(nil, version), "play.example.com")
	if err := writePacket(c, 0, append(b, 0x63, 0xdd, intent)); err != nil {
		t.Fatal(err)
	}
}

// reply reads one packet of any size and its first string.
func reply(t *testing.T, r *bufio.Reader) (byte, []byte) {
	t.Helper()
	n, err := binary.ReadUvarint(r)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		t.Fatal(err)
	}
	return b[0], b[1:]
}

func TestStatus(t *testing.T) {
	addr, _ := start(t, nil)
	c := dial(t, addr)
	handshake(t, c, 777, 1)
	_ = writePacket(c, 0, nil)
	r := bufio.NewReader(c)
	id, b := reply(t, r)
	n, k := binary.Uvarint(b)
	if id != 0 || int(n) != len(b)-k {
		t.Fatalf("id %d, string %d of %d", id, n, len(b)-k)
	}
	var st struct {
		Version     struct{ Protocol int }
		Players     struct{ Max, Online int }
		Description struct{ Text string }
	}
	if err := json.Unmarshal(b[k:], &st); err != nil {
		t.Fatal(err)
	}
	if st.Version.Protocol != 777 || st.Players.Max != 20 || st.Players.Online != 0 || st.Description.Text != "zzz" {
		t.Errorf("status %+v", st)
	}
	_ = writePacket(c, 1, []byte("12345678"))
	if id, b := reply(t, r); id != 1 || string(b) != "12345678" {
		t.Errorf("pong %d %q", id, b)
	}
}

func join(t *testing.T, addr, name string, intent byte) string {
	t.Helper()
	c := dial(t, addr)
	handshake(t, c, 777, intent)
	_ = writePacket(c, 0, append(appendStr(nil, name), make([]byte, 16)...))
	r := bufio.NewReader(c)
	if _, err := r.Peek(1); err != nil {
		return ""
	}
	id, b := reply(t, r)
	_, k := binary.Uvarint(b)
	var msg struct{ Text string }
	if err := json.Unmarshal(b[k:], &msg); id != 0 || err != nil {
		t.Fatalf("disconnect %d %q: %v", id, b, err)
	}
	return msg.Text
}

func TestJoin(t *testing.T) {
	addr, _ := start(t, func(_ context.Context, name string, ip netip.Addr) string { return name + "@" + ip.String() })
	if got := join(t, addr, "Alex_1", 2); got != "Alex_1@127.0.0.1" {
		t.Errorf("message %q", got)
	}
	if got := join(t, addr, "Steve", 3); got != "Steve@127.0.0.1" {
		t.Errorf("transfer: %q", got)
	}
	for _, bad := range []string{"", "a b", "../../x", "Ünïcode", strings.Repeat("a", 17), "a\nb"} {
		if got := join(t, addr, bad, 2); got != "" {
			t.Errorf("name %q was asked about: %q", bad, got)
		}
	}
	// Two joins were counted, so two are left.
	for range 2 {
		join(t, addr, "Alex", 2)
	}
	if got := join(t, addr, "Alex", 2); !strings.HasPrefix(got, "Too many tries") {
		t.Errorf("fifth join: %q", got)
	}
}

func TestGarbage(t *testing.T) {
	addr, _ := start(t, func(context.Context, string, netip.Addr) string { t.Error("joined"); return "" })
	for _, b := range [][]byte{
		{0xfe, 0x01, 0xfa}, // server list ping before 1.7
		{0x00},
		{0xff, 0xff, 0xff, 0xff, 0x0f},
		{0x05, 0x00, 0xff, 0xff, 0xff, 0xff},
		{0x03, 0x00, 0x05, 0xff},
		[]byte("GET / HTTP/1.1\r\n\r\n"),
	} {
		c := dial(t, addr)
		_, _ = c.Write(b)
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		if out, _ := io.ReadAll(c); len(out) != 0 {
			t.Errorf("%x was answered with %x", b, out)
		}
	}
}

func TestConnectionLimitAndClose(t *testing.T) {
	addr, stop := start(t, nil)
	var open []net.Conn
	for range maxConnsPerIP {
		c := dial(t, addr)
		handshake(t, c, 777, 1)
		_ = writePacket(c, 0, nil)
		reply(t, bufio.NewReader(c))
		open = append(open, c)
	}
	c := dial(t, addr)
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Error("one connection too many was served")
	}
	begin := time.Now()
	stop()
	if d := time.Since(begin); d > 3*time.Second {
		t.Errorf("closing took %s", d)
	}
	for _, c := range open {
		if _, err := c.Read(make([]byte, 1)); err == nil {
			t.Error("connection still open")
		}
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("port not free: %v", err)
	}
	_ = l.Close()
}

func FuzzHandle(f *testing.F) {
	f.Add([]byte{0x10, 0x00, 0x89, 0x06, 0x09, 'l', 'o', 'c', 'a', 'l', 'h', 'o', 's', 't', 0x63, 0xdd, 0x01, 0x01, 0x00})
	f.Fuzz(func(_ *testing.T, b []byte) {
		a, z := net.Pipe()
		s := &Server{Join: func(context.Context, string, netip.Addr) string { return "x" }}
		go func() { _, _ = a.Write(b); _ = a.Close() }()
		go func() { _, _ = io.Copy(io.Discard, a) }()
		s.handle(context.Background(), z, netip.Addr{})
		_ = z.Close()
	})
}

func TestProxyProtocol(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seen := make(chan netip.Addr, 1)
	s := &Server{ProxyProtocol: true, Join: func(_ context.Context, _ string, ip netip.Addr) string { seen <- ip; return "Waking up" }}
	go func() { _ = s.Serve(ctx, l) }()
	join := func(head []byte) netip.Addr {
		t.Helper()
		c := dial(t, l.Addr().String())
		if _, err := c.Write(head); err != nil {
			t.Fatal(err)
		}
		handshake(t, c, 767, intentLogin)
		if err := writePacket(c, 0, append(appendStr(nil, "Steve"), make([]byte, 16)...)); err != nil {
			t.Fatal(err)
		}
		_, _ = reply(t, bufio.NewReader(c))
		select {
		case ip := <-seen:
			return ip
		case <-time.After(3 * time.Second):
			t.Fatal("nobody joined")
		}
		return netip.Addr{}
	}
	four := append(append([]byte{}, proxySignature...), 0x21, 0x11, 0, 12, 203, 0, 113, 9, 10, 0, 0, 1, 0x12, 0x34, 0x63, 0xdd)
	if got := join(four); got != netip.MustParseAddr("203.0.113.9") {
		t.Errorf("through the tunnel: %s", got)
	}
	if got := join(nil); got != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("directly: %s", got)
	}
}

func TestSharedAddress(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &Server{SharedAddress: true, Join: func(context.Context, string, netip.Addr) string { return "Waking up" }}
	go func() { _ = s.Serve(ctx, l) }()
	for i := range 6 { // a whole group of friends at once
		c := dial(t, l.Addr().String())
		handshake(t, c, 767, intentLogin)
		if err := writePacket(c, 0, append(appendStr(nil, "Friend"+string(rune('a'+i))), make([]byte, 16)...)); err != nil {
			t.Fatal(err)
		}
		if _, b := reply(t, bufio.NewReader(c)); !strings.Contains(string(b), "Waking up") {
			t.Errorf("friend %d: %s", i, b)
		}
	}
}
