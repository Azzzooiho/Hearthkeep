// SPDX-License-Identifier: AGPL-3.0-or-later

package httpx

import (
	"io"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// Door watches who comes in at a listener.
type Door struct {
	// Refuses reports whether a visitor must not get an answer. Nil lets
	// everyone in.
	Refuses func(netip.Addr) bool
	// Trusted are reverse proxies: many visitors share their address.
	Trusted []netip.Prefix
	// PerVisitor and Total limit open connections. Zero means no limit.
	PerVisitor, Total int
}

// Listen watches a listener. Whoever may not come in is hung up on without
// a word, so there is nothing to see from outside.
func (d Door) Listen(l net.Listener) net.Listener {
	return &doorListener{Listener: l, d: d, open: map[string]int{}}
}

type doorListener struct {
	net.Listener
	d     Door
	mu    sync.Mutex
	open  map[string]int
	total int
}

// Accept implements net.Listener.
func (l *doorListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		a := remoteAddr(c.RemoteAddr().String())
		if l.d.Refuses != nil && l.d.Refuses(a) {
			_ = c.Close()
			continue
		}
		who := ""
		if !(Resolver{Trusted: l.d.Trusted}).trusted(a) && !a.Unmap().IsLoopback() {
			who = Visitor(a.Unmap().String())
		}
		l.mu.Lock()
		if l.d.Total > 0 && l.total >= l.d.Total || who != "" && l.d.PerVisitor > 0 && l.open[who] >= l.d.PerVisitor {
			l.mu.Unlock()
			_ = c.Close()
			continue
		}
		l.total++
		if who != "" {
			l.open[who]++
		}
		l.mu.Unlock()
		return &doorConn{Conn: c, l: l, who: who}, nil
	}
}

type doorConn struct {
	net.Conn
	l    *doorListener
	who  string
	once sync.Once
}

// Close implements net.Conn.
func (c *doorConn) Close() error {
	c.once.Do(func() {
		c.l.mu.Lock()
		defer c.l.mu.Unlock()
		c.l.total--
		if c.who == "" {
			return
		}
		if c.l.open[c.who]--; c.l.open[c.who] <= 0 {
			delete(c.l.open, c.who)
		}
	})
	return c.Conn.Close()
}

// Middleware refuses strangers that a reverse proxy brings in, and those on
// a connection from before the door was closed. It needs Resolver first.
func (d Door) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d.Refuses != nil && (d.Refuses(remoteAddr(Info(r.Context()).IP)) || d.Refuses(remoteAddr(r.RemoteAddr))) {
			w.Header().Set("Connection", "close")
			http.Error(w, "This panel only answers its own home network.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// PatientBody ends a request whose body stops coming for longer than wait.
// Big uploads may take as long as they need, as long as they move.
func PatientBody(wait time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body == nil || r.Body == http.NoBody {
				next.ServeHTTP(w, r)
				return
			}
			b := &patientBody{ReadCloser: r.Body, rc: http.NewResponseController(w), wait: wait}
			r.Body = b
			defer b.done()
			next.ServeHTTP(w, r)
		})
	}
}

type patientBody struct {
	io.ReadCloser
	rc    *http.ResponseController
	wait  time.Duration
	ended bool
}

// Read implements io.Reader.
func (b *patientBody) Read(p []byte) (int, error) {
	if !b.ended {
		_ = b.rc.SetReadDeadline(time.Now().Add(b.wait))
	}
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.done()
	}
	return n, err
}

// done takes the deadline away: the work after the body has its own time.
func (b *patientBody) done() {
	if !b.ended {
		b.ended = true
		_ = b.rc.SetReadDeadline(time.Time{})
	}
}
