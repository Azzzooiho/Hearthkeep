// SPDX-License-Identifier: AGPL-3.0-or-later

package httpx

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeConn struct {
	net.Conn
	from   string
	closed atomic.Bool
}

func (c *fakeConn) RemoteAddr() net.Addr { a, _ := net.ResolveTCPAddr("tcp", c.from); return a }
func (c *fakeConn) Close() error         { c.closed.Store(true); return nil }

type fakeListener struct{ conns []*fakeConn }

func (l *fakeListener) Accept() (net.Conn, error) {
	if len(l.conns) == 0 {
		return nil, io.EOF
	}
	c := l.conns[0]
	l.conns = l.conns[1:]
	return c, nil
}
func (*fakeListener) Close() error   { return nil }
func (*fakeListener) Addr() net.Addr { return nil }

func TestDoorCountsVisitors(t *testing.T) {
	proxy := netip.MustParsePrefix("10.0.0.9/32")
	fl := &fakeListener{}
	for _, a := range []string{
		"8.8.8.8:1", "10.0.0.2:1", "10.0.0.2:2", "10.0.0.2:3",
		"[2001:db8::1]:1", "[2001:db8::2]:1", "[2001:db8::3]:1", // one home connection
		"10.0.0.9:1", "10.0.0.9:2", "10.0.0.9:3", "127.0.0.1:1", "127.0.0.1:2", "127.0.0.1:3",
	} {
		fl.conns = append(fl.conns, &fakeConn{from: a})
	}
	all := fl.conns
	l := Door{
		Refuses: func(a netip.Addr) bool { return a.String() == "8.8.8.8" }, Trusted: []netip.Prefix{proxy}, PerVisitor: 2, Total: 100,
	}.Listen(fl)
	var in []net.Conn
	for {
		c, err := l.Accept()
		if err != nil {
			break
		}
		in = append(in, c)
	}
	var refused []string
	for _, c := range all {
		if c.closed.Load() {
			refused = append(refused, c.from)
		}
	}
	if got := strings.Join(refused, " "); got != "8.8.8.8:1 10.0.0.2:3 [2001:db8::3]:1" {
		t.Fatalf("refused %s", got)
	}
	// Closing twice frees one place, not two.
	_ = in[0].Close()
	_ = in[0].Close()
	fl.conns = []*fakeConn{{from: "10.0.0.2:4"}, {from: "10.0.0.2:5"}}
	last := fl.conns[1]
	for {
		if _, err := l.Accept(); err != nil {
			break
		}
	}
	if !last.closed.Load() {
		t.Error("closing twice made room for two")
	}
}

func TestDoorSeesBehindTheProxy(t *testing.T) {
	rv := Resolver{Trusted: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}
	h := rv.Middleware(Door{Refuses: func(a netip.Addr) bool { return !a.IsPrivate() && !a.IsLoopback() }}.Middleware(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "panel") })))
	for xff, want := range map[string]int{"": 200, "192.168.1.5": 200, "8.8.8.8": 403, "192.168.1.5, 8.8.8.8": 403} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "127.0.0.1:5"
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Code == 403 && strings.Contains(w.Body.String(), "Hearthkeep") {
			t.Errorf("%q: %d %s", xff, w.Code, w.Body)
		}
	}
}

func TestPatientBody(t *testing.T) {
	got := make(chan error, 2)
	srv := httptest.NewServer(PatientBody(300 * time.Millisecond)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		if err == nil {
			// The work after the body may take longer.
			select {
			case <-r.Context().Done():
				err = r.Context().Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
		got <- err
	})))
	defer srv.Close()
	send := func(pause time.Duration) {
		c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_, _ = io.WriteString(c, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 5\r\n\r\n")
		for range 5 {
			time.Sleep(pause)
			_, _ = io.WriteString(c, "a")
		}
	}
	send(150 * time.Millisecond) // slow, but moving
	if err := <-got; err != nil {
		t.Errorf("a slow upload was cut off: %v", err)
	}
	send(500 * time.Millisecond)
	if err := <-got; err == nil {
		t.Error("a stuck upload was waited for")
	}
}
