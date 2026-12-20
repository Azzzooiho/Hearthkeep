// SPDX-License-Identifier: AGPL-3.0-or-later

package httpx

import (
	"crypto/tls"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestResolveUntrustedPeerIgnoresHeaders(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "203.0.113.9:5555"
	r.Header.Set("X-Forwarded-For", "1.1.1.1")
	r.Header.Set("X-Forwarded-Proto", "https")
	ri := Resolver{}.Resolve(r)
	if ri.IP != "203.0.113.9" || ri.Secure {
		t.Fatalf("got %+v", ri)
	}
}

func TestResolveTrustedProxy(t *testing.T) {
	rv := Resolver{Trusted: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.2:5555"
	// spoofed first hop, real client, then an inner trusted proxy
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.7, 10.0.0.3")
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "panel.example.com")
	ri := rv.Resolve(r)
	if ri.IP != "198.51.100.7" || !ri.Secure || ri.Host != "panel.example.com" {
		t.Fatalf("got %+v", ri)
	}
}

func TestResolveTLSAndIPv4Mapped(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "[::ffff:192.0.2.1]:443"
	r.TLS = &tls.ConnectionState{}
	ri := Resolver{}.Resolve(r)
	if ri.IP != "192.0.2.1" || !ri.Secure {
		t.Fatalf("got %+v", ri)
	}
}

func TestSameOrigin(t *testing.T) {
	ri := RequestInfo{Host: "192.168.1.10:8420"}
	cases := []struct {
		origin, referer, public string
		want                    bool
	}{
		{"", "", "", true},
		{"http://192.168.1.10:8420", "", "", true},
		{"http://evil.example", "", "", false},
		{"", "http://192.168.1.10:8420/login", "", true},
		{"", "http://evil.example/x", "", false},
		{"https://panel.example.com", "", "https://panel.example.com", true},
		{"null", "", "", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/", nil)
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.referer != "" {
			r.Header.Set("Referer", c.referer)
		}
		if got := SameOrigin(r, ri, c.public); got != c.want {
			t.Errorf("origin=%q referer=%q public=%q: got %v want %v", c.origin, c.referer, c.public, got, c.want)
		}
	}
}
