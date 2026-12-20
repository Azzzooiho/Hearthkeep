// SPDX-License-Identifier: AGPL-3.0-or-later

// Package httpx holds HTTP middleware shared by the controller's API and UI.
package httpx

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// RequestInfo describes who is calling, after reverse-proxy headers from
// trusted proxies have been applied.
type RequestInfo struct {
	IP        string
	Secure    bool // the browser reached us over HTTPS
	UserAgent string
	Host      string // host the browser used (for origin checks)
}

type ctxKey struct{}

// Info returns the request info stored by the RequestInfo middleware.
func Info(ctx context.Context) RequestInfo {
	ri, _ := ctx.Value(ctxKey{}).(RequestInfo)
	return ri
}

// WithInfo stores ri in ctx (for tests).
func WithInfo(ctx context.Context, ri RequestInfo) context.Context {
	return context.WithValue(ctx, ctxKey{}, ri)
}

// Resolver works out RequestInfo from a request.
type Resolver struct {
	Trusted []netip.Prefix
	// PublicHTTPS marks every request as secure (public_url is https).
	PublicHTTPS bool
}

// Middleware stores RequestInfo in the request context.
func (rv Resolver) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(WithInfo(r.Context(), rv.Resolve(r))))
	})
}

func (rv Resolver) trusted(a netip.Addr) bool {
	a = a.Unmap()
	for _, p := range rv.Trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Resolve computes RequestInfo. Forwarded headers are only believed when the
// direct peer is a trusted proxy. For X-Forwarded-For the client is the
// right-most address that is not itself a trusted proxy, so a client cannot
// spoof its IP by sending its own X-Forwarded-For.
func (rv Resolver) Resolve(r *http.Request) RequestInfo {
	ri := RequestInfo{UserAgent: r.UserAgent(), Secure: r.TLS != nil || rv.PublicHTTPS, Host: r.Host}
	peer := remoteAddr(r.RemoteAddr)
	ri.IP = addrString(peer)
	if !peer.IsValid() || !rv.trusted(peer) {
		return ri
	}
	if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
		hops := strings.Split(strings.Join(xff, ","), ",")
		for i := len(hops) - 1; i >= 0; i-- {
			a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
			if err != nil {
				break
			}
			ri.IP = addrString(a)
			if !rv.trusted(a) {
				break
			}
		}
	}
	if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
		ri.Secure = strings.EqualFold(strings.TrimSpace(strings.Split(p, ",")[0]), "https") || rv.PublicHTTPS
	}
	if h := r.Header.Get("X-Forwarded-Host"); h != "" {
		ri.Host = strings.TrimSpace(strings.Split(h, ",")[0])
	}
	return ri
}

func remoteAddr(s string) netip.Addr {
	host, _, err := net.SplitHostPort(s)
	if err != nil {
		host = s
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return a
}

func addrString(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.Unmap().String()
}

// SameOrigin reports whether the Origin (or, failing that, Referer) header
// of r matches the host the browser used, or the configured public URL.
// Requests with neither header (non-browser clients) return true; CSRF for
// browsers is additionally enforced with the session's CSRF token.
func SameOrigin(r *http.Request, ri RequestInfo, publicURL string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || origin == "null" {
		ref := r.Header.Get("Referer")
		if ref == "" {
			return origin == ""
		}
		origin = ref
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, ri.Host) {
		return true
	}
	if publicURL != "" {
		if pu, err := url.Parse(publicURL); err == nil && strings.EqualFold(pu.Host, u.Host) {
			return true
		}
	}
	return false
}
