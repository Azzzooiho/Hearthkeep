// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"github.com/azzzooiho/hearthkeep/internal/config"
)

// acmeManager returns a Let's Encrypt certificate manager for the
// configured domains. Certificates and the account key are cached under
// the TLS directory, so restarts do not ask for new certificates.
//
// It answers TLS-ALPN-01 challenges on the HTTPS listener itself, so a
// panel listening on port 443 needs nothing else. HTTP-01 challenges are
// answered by acmeHTTP on port 80 when that port is free.
func acmeManager(cfg config.Config) *autocert.Manager {
	return &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		Cache:      autocert.DirCache(filepath.Join(cfg.TLSDir(), "acme")),
		HostPolicy: autocert.HostWhitelist(cfg.TLS.Domains...),
		Email:      cfg.TLS.Email,
	}
}

// acmeTLSConfig is the listener configuration for ACME mode.
func acmeTLSConfig(m *autocert.Manager) *tls.Config {
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: m.GetCertificate,
		NextProtos:     []string{"h2", "http/1.1", acme.ALPNProto},
	}
}

// acmeHTTP serves HTTP-01 challenges on port 80 and redirects every other
// request to HTTPS. Port 80 is optional: when it is taken or not allowed,
// the panel logs a warning and relies on TLS-ALPN-01 alone.
func acmeHTTP(ctx context.Context, m *autocert.Manager, log *slog.Logger) {
	srv := &http.Server{
		Addr:              ":80",
		Handler:           m.HTTPHandler(nil),
		ReadHeaderTimeout: 10 * time.Second,
	}
	lis, err := (&net.ListenConfig{}).Listen(ctx, "tcp", srv.Addr)
	if err != nil {
		log.Warn("port 80 unavailable; certificates can still be issued through port 443", "err", err)
		return
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	go func() {
		if err := srv.Serve(lis); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http challenge listener", "err", err)
		}
	}()
}
