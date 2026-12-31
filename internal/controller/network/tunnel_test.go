// SPDX-License-Identifier: AGPL-3.0-or-later

package network

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
)

func listen(t *testing.T) (net.Listener, int) {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, l.Addr().(*net.TCPAddr).Port
}

// "Closed" must be earned: everything else is open or unknown.
func TestOldPorts(t *testing.T) {
	f := newFixture(t)
	_, n := listen(t)
	dead, gone := listen(t)
	_ = dead.Close()
	f.add(t, "java", "x", port("game", "tcp", n, true), port("voice", "udp", n+1, true), port("rcon", "tcp", n+2, false))
	f.add(t, "deaf", "x", port("game", "tcp", gone, true))
	results := func(id string) string {
		t.Helper()
		l, err := f.OldPorts(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range l {
			out = append(out, p.Protocol+"="+p.Result)
		}
		return strings.Join(out, " ")
	}
	if got := results("java"); got != "tcp=open udp=unknown" {
		t.Errorf("open: %s", got)
	}
	f.outside.open = false
	if got := results("java"); got != "tcp=closed udp=unknown" {
		t.Errorf("closed: %s", got)
	}
	f.outside.err = errors.New("the website is down")
	if got := results("java"); got != "tcp=unknown udp=unknown" {
		t.Errorf("website down: %s", got)
	}
	f.outside.err = nil
	asked := f.outside.n
	if got := results("deaf"); got != "tcp=unknown" || f.outside.n != asked {
		t.Errorf("nothing answers here: %s", got)
	}
	f.inst.running = false
	if _, err := f.OldPorts(t.Context(), "java"); !errors.Is(err, ErrCannotTell) || !errors.Is(err, ErrInvalid) {
		t.Errorf("stopped: %v", err)
	}
	f.inst.running = true
	f.d.Closed = func() bool { return true }
	if _, err := f.OldPorts(t.Context(), "java"); !errors.Is(err, ErrInvalid) {
		t.Errorf("gates closed: %v", err)
	}
}

func TestPingJava(t *testing.T) {
	answer := ""
	l, n := listen(t)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			r := bufio.NewReader(c)
			size, _ := binary.ReadUvarint(r)
			_, _ = io.CopyN(io.Discard, r, int64(size)+2) //nolint:gosec // a test
			_, _ = io.WriteString(c, answer)
			_ = c.Close()
		}
	}()
	say := func(kind byte, text string) string {
		b := append([]byte{kind}, binary.AppendUvarint(nil, uint64(len(text)))...)
		b = append(b, text...)
		return string(append(binary.AppendUvarint(nil, uint64(len(b))), b...))
	}
	for _, x := range []struct {
		name, answer string
		ok           bool
	}{
		{"a server", say(0, `{"version":{"name":"1.21"}}`), true},
		{"a website", "HTTP/1.1 400 Bad Request\r\n\r\n", false},
		{"not JSON", say(0, "hello"), false},
		{"another kind", say(3, "{}"), false},
		{"nothing", "", false},
		{"cut off", say(0, `{"a":1}`)[:5], false},
		{"huge", "\xff\xff\xff\xff\x0f\x00\xff\xff\xff\x7f", false},
	} {
		answer = x.answer
		if err := PingJava(t.Context(), "127.0.0.1", n); (err == nil) != x.ok {
			t.Errorf("%s: %v", x.name, err)
		}
	}
	_ = l.Close()
	if err := PingJava(t.Context(), "127.0.0.1", n); err == nil {
		t.Error("nobody listens")
	}
}
