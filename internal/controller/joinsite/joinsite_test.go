// SPDX-License-Identifier: AGPL-3.0-or-later

package joinsite

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type memory struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memory) GetSetting(_ context.Context, k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[k], nil
}

func (s *memory) SetSetting(_ context.Context, k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[k] = v
	return nil
}

// duck is DuckDNS: a name and the text on it.
type duck struct {
	mu   sync.Mutex
	name string
	text string
	sets int
}

func (d *duck) DuckName(context.Context) string { return d.name }
func (d *duck) Changed()                        {}
func (d *duck) SetDuckText(_ context.Context, text string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.text = text
	d.sets++
	return nil
}

// authority is a pretend Let's Encrypt. It gives out a certificate only
// after it saw the right kind of text on the name.
type authority struct {
	*httptest.Server
	t       *testing.T
	d       *duck
	ca      *x509.Certificate
	caKey   *ecdsa.PrivateKey
	life    time.Duration
	broken  bool
	mu      sync.Mutex
	proven  bool
	chain   []byte
	orders  int
	refusal bool
}

func newAuthority(t *testing.T, d *duck) *authority {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(1000 * time.Hour), KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(der)
	a := &authority{t: t, d: d, ca: ca, caKey: key, life: 90 * 24 * time.Hour}
	a.Server = httptest.NewServer(a)
	t.Cleanup(a.Close)
	return a
}

func (a *authority) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	w.Header().Set("Replay-Nonce", "nonce")
	w.Header().Set("Content-Type", "application/json")
	say := func(code int, v any) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	if a.broken {
		say(403, map[string]string{"type": "urn:ietf:params:acme:error:unauthorized"})
		return
	}
	var jws struct {
		Payload string `json:"payload"`
	}
	_ = json.NewDecoder(r.Body).Decode(&jws)
	payload, _ := base64.RawURLEncoding.DecodeString(jws.Payload)
	order := func() map[string]any {
		st := "pending"
		if a.proven {
			st = "ready"
		}
		if a.chain != nil {
			st = "valid"
		}
		return map[string]any{"status": st, "authorizations": []string{a.URL + "/authz"}, "finalize": a.URL + "/finalize", "certificate": a.URL + "/cert",
			"identifiers": []any{map[string]string{"type": "dns", "value": "home.duckdns.org"}}}
	}
	status := func() string {
		if a.refusal {
			return "invalid"
		}
		if a.proven {
			return "valid"
		}
		return "pending"
	}
	challenge := func() map[string]string {
		return map[string]string{"type": "dns-01", "url": a.URL + "/challenge", "token": "tok", "status": status()}
	}
	switch r.URL.Path {
	case "/directory":
		say(200, map[string]any{"newNonce": a.URL + "/nonce", "newAccount": a.URL + "/account", "newOrder": a.URL + "/order", "revokeCert": a.URL + "/revoke", "keyChange": a.URL + "/key"})
	case "/nonce":
	case "/account":
		w.Header().Set("Location", a.URL+"/account/1")
		say(201, map[string]string{"status": "valid"})
	case "/order":
		a.orders++
		a.proven, a.chain = false, nil
		w.Header().Set("Location", a.URL+"/order/1")
		say(201, order())
	case "/order/1":
		say(200, order())
	case "/authz":
		say(200, map[string]any{"status": status(), "identifier": map[string]string{"type": "dns", "value": "home.duckdns.org"}, "challenges": []any{
			map[string]string{"type": "http-01", "url": a.URL + "/other", "token": "x", "status": "pending"}, challenge()}})
	case "/challenge":
		a.d.mu.Lock()
		a.proven = len(a.d.text) == 43 // a SHA-256 in base64
		a.d.mu.Unlock()
		say(200, challenge())
	case "/finalize":
		var in struct {
			CSR string `json:"csr"`
		}
		_ = json.Unmarshal(payload, &in)
		der, _ := base64.RawURLEncoding.DecodeString(in.CSR)
		csr, err := x509.ParseCertificateRequest(der)
		if err != nil || !a.proven {
			say(403, map[string]string{"type": "urn:ietf:params:acme:error:unauthorized"})
			return
		}
		leaf := &x509.Certificate{SerialNumber: big.NewInt(int64(a.orders + 1)), DNSNames: csr.DNSNames, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(a.life)}
		der, err = x509.CreateCertificate(rand.Reader, leaf, a.ca, csr.PublicKey, a.caKey)
		if err != nil {
			a.t.Error(err)
		}
		a.chain = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
		w.Header().Set("Location", a.URL+"/order/1")
		say(200, order())
	case "/cert":
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		_, _ = w.Write(a.chain)
	default:
		a.t.Errorf("unexpected request %s", r.URL.Path)
		say(404, nil)
	}
}

type world struct {
	s    *Service
	a    *authority
	d    *duck
	mu   sync.Mutex
	addr string
	port int
	now  time.Time
}

func newWorld(t *testing.T) *world {
	w := &world{d: &duck{name: "home"}, port: 8443, now: time.Now()}
	w.a = newAuthority(t, w.d)
	w.s = New(Deps{
		Store: &memory{m: map[string]string{}}, Names: w.d, Dir: filepath.Join(t.TempDir(), "join"), OwnPorts: []int{8420},
		Handler:   http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "the page") }),
		Directory: w.a.URL + "/directory", HTTP: w.a.Client(), TextWait: 50 * time.Millisecond,
		LookupText: func(_ context.Context, name string) ([]string, error) {
			w.d.mu.Lock()
			defer w.d.mu.Unlock()
			if name != "_acme-challenge.home.duckdns.org" {
				return nil, fmt.Errorf("asked for %s", name)
			}
			return []string{w.d.text}, nil
		},
		Listen: func(ctx context.Context, port int) (net.Listener, error) {
			if port == 9999 {
				return nil, fmt.Errorf("in use")
			}
			l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
			if err == nil {
				w.mu.Lock()
				w.addr = l.Addr().String()
				w.mu.Unlock()
			}
			return l, err
		},
		Now: func() time.Time { w.mu.Lock(); defer w.mu.Unlock(); return w.now },
	})
	return w
}

func (w *world) later(d time.Duration) {
	w.mu.Lock()
	w.now = w.now.Add(d)
	w.mu.Unlock()
}

func (w *world) waitFor(t *testing.T, state string) Status {
	t.Helper()
	for range 200 {
		if st := w.s.Status(context.Background()); st.State == state {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("still %+v, want %s", w.s.Status(context.Background()), state)
	return Status{}
}

func (w *world) visit(name, host string) (string, error) {
	pool := x509.NewCertPool()
	pool.AddCert(w.a.ca)
	c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: name, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			w.mu.Lock()
			defer w.mu.Unlock()
			return (&net.Dialer{}).DialContext(ctx, "tcp", w.addr)
		}}}
	req, _ := http.NewRequest("GET", "https://"+host+"/join/x", nil)
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.Status + " " + string(b), nil
}

func TestSite(t *testing.T) {
	w := newWorld(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.s.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	if st := w.s.Status(ctx); st.State != StateOff || st.Port != DefaultPort {
		t.Fatalf("at first: %+v", st)
	}
	if err := w.s.Set(ctx, Settings{On: true, Port: 8443}); err != nil {
		t.Fatal(err)
	}
	st := w.waitFor(t, StateOn)
	if st.URL != "https://home.duckdns.org:8443" || time.Until(st.CertificateUntil) < 80*24*time.Hour {
		t.Errorf("%+v", st)
	}
	w.d.mu.Lock()
	if w.d.text != "" || w.d.sets != 2 {
		t.Errorf("the text stays on the name: %+v", w.d)
	}
	w.d.mu.Unlock()
	if got, err := w.visit("home.duckdns.org", "home.duckdns.org:8443"); err != nil || got != "200 OK the page" {
		t.Errorf("visit: %q %v", got, err)
	}
	// Robots that try addresses learn nothing, not even the name.
	// (Clients do not send an IP address as the name.)
	for _, name := range []string{"127.0.0.1", "other.example"} {
		got, err := w.visit(name, "home.duckdns.org")
		if err == nil || strings.Contains(err.Error(), "x509") {
			t.Errorf("asking for %s: %q %v", name, got, err)
		}
	}
	if got, err := w.visit("home.duckdns.org", "panel.example"); err != nil || !strings.HasPrefix(got, "404") {
		t.Errorf("another host: %q %v", got, err)
	}
	for _, f := range []string{"certificate.pem", "account.pem"} {
		if fi, err := os.Stat(filepath.Join(w.s.d.Dir, f)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, fi, err)
		}
	}
	if err := w.s.Set(ctx, Settings{Port: 8443}); err != nil {
		t.Fatal(err)
	}
	w.waitFor(t, StateOff)
	for range 100 {
		if _, err := w.visit("home.duckdns.org", "home.duckdns.org"); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the page still answers after turning it off")
}

func TestSettings(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	for _, c := range []Settings{{On: true, Port: 80}, {On: true, Port: 70000}, {On: true, Port: 8420}, {On: true, Port: 9999}} {
		if err := w.s.Set(ctx, c); err == nil {
			t.Errorf("%+v was accepted", c)
		}
	}
	w.d.name = ""
	if err := w.s.Set(ctx, Settings{On: true, Port: 8443}); err == nil {
		t.Error("it was turned on without a name")
	}
	if p, _ := w.s.Port(ctx); p != 0 {
		t.Errorf("port %d is open while the page is off", p)
	}
}

func TestCertificate(t *testing.T) {
	w := newWorld(t)
	ctx, name := context.Background(), "home.duckdns.org"
	c := &w.s.cert
	w.a.broken = true
	if err := c.ensure(ctx, name); err == nil || strings.Contains(err.Error(), "acme") {
		t.Fatalf("broken: %v", err)
	}
	w.a.broken = false
	if err := c.ensure(ctx, name); err == nil || w.a.orders != 0 {
		t.Error("it must wait after a failure, not ask again and again")
	}
	w.later(firstWait + time.Second)
	if err := c.ensure(ctx, name); err != nil || w.a.orders != 1 {
		t.Fatalf("after waiting: %v, %d orders", err, w.a.orders)
	}
	w.later(50 * 24 * time.Hour)
	if err := c.ensure(ctx, name); err != nil || w.a.orders != 1 {
		t.Errorf("too early to renew: %v, %d orders", err, w.a.orders)
	}
	// A restart uses the saved one.
	again := &certs{d: &w.s.d}
	if err := again.ensure(ctx, name); err != nil || w.a.orders != 1 || !again.valid(name) {
		t.Errorf("after a restart: %v, %d orders", err, w.a.orders)
	}
	w.later(15 * 24 * time.Hour)
	w.a.broken = true
	if err := c.ensure(ctx, name); err == nil || !c.valid(name) {
		t.Errorf("a failed renewal keeps the old one: %v", err)
	}
	w.a.broken = false
	c.retryNow()
	if err := c.ensure(ctx, name); err != nil || w.a.orders != 2 {
		t.Errorf("renewal: %v, %d orders", err, w.a.orders)
	}
}

func TestLimitedConnections(t *testing.T) {
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := newLimited(inner, 1000)
	defer func() { _ = l.Close() }()
	got := make(chan net.Conn, 100)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			got <- c
		}
	}()
	for range maxPerVisitor + 5 {
		c, err := net.Dial("tcp", inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
	}
	time.Sleep(200 * time.Millisecond)
	if n := len(got); n != maxPerVisitor {
		t.Errorf("%d connections from one address", n)
	}
	first := <-got
	_ = first.Close()
	_ = first.Close() // twice must not free two places
	for range 2 {
		c, err := net.Dial("tcp", inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
	}
	time.Sleep(200 * time.Millisecond)
	if n := len(got); n != maxPerVisitor {
		t.Errorf("%d connections after one left", n)
	}
}
