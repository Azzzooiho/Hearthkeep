// SPDX-License-Identifier: AGPL-3.0-or-later

package joinsite

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"

	"github.com/azzzooiho/hearthkeep/internal/version"
)

// certs gets the certificate from Let's Encrypt and keeps it fresh.
//
// The proof that the name is ours is a text on the DuckDNS name (DNS-01).
// That works before any port is open, and needs neither port 80 nor 443.
type certs struct {
	d *Deps

	mu    sync.Mutex
	name  string
	cert  *tls.Certificate
	leaf  *x509.Certificate
	tried time.Time // the last try that failed
	fails int
	last  error
}

// firstWait is the pause after a failure; it doubles up to a day. Let's
// Encrypt allows five failures an hour.
const firstWait = 15 * time.Minute

func (c *certs) until() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.leaf == nil {
		return time.Time{}
	}
	return c.leaf.NotAfter
}

func (c *certs) valid(name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.leaf != nil && c.name == name && c.d.Now().Before(c.leaf.NotAfter)
}

// get returns the certificate to a visitor who asked for the page by name.
// Others, such as robots trying addresses, do not even learn the name.
func (c *certs) get(name, asked string) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !strings.EqualFold(asked, name) || c.name != name || c.cert == nil {
		return nil, errors.New("unknown name")
	}
	return c.cert, nil
}

// retryNow forgets earlier failures: something was changed.
func (c *certs) retryNow() {
	c.mu.Lock()
	c.tried, c.fails = time.Time{}, 0
	c.mu.Unlock()
}

// due reports whether two thirds of a certificate's life are over.
func due(leaf *x509.Certificate, now time.Time) bool {
	return now.After(leaf.NotAfter.Add(-leaf.NotAfter.Sub(leaf.NotBefore) / 3))
}

// ensure makes sure there is a certificate for name, and renews it in time.
func (c *certs) ensure(ctx context.Context, name string) error {
	c.mu.Lock()
	if c.name != name {
		c.name, c.cert, c.leaf, c.tried, c.fails, c.last = name, nil, nil, time.Time{}, 0, nil
		if cert, leaf, err := load(c.certFile()); err == nil && leaf.VerifyHostname(name) == nil {
			c.cert, c.leaf = cert, leaf
		}
	}
	now := c.d.Now()
	fresh := c.leaf != nil && !due(c.leaf, now)
	wait := time.Duration(0)
	if c.fails > 0 {
		wait = min(firstWait<<min(c.fails-1, 10), 24*time.Hour)
	}
	waiting, last := now.Sub(c.tried) < wait, c.last
	c.mu.Unlock()
	if fresh {
		return nil
	}
	if waiting {
		return last
	}
	cctx, cancel := context.WithTimeout(ctx, c.d.TextWait+3*time.Minute)
	defer cancel()
	cert, leaf, err := c.issue(cctx, name)
	if ctx.Err() != nil {
		return ctx.Err() // the panel stops; that is not a failure
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.tried, c.last = c.d.Now(), err
		c.fails++
		c.d.Log.Warn("join page: no certificate", "err", err, "cause", errors.Unwrap(err))
		return err
	}
	c.cert, c.leaf, c.fails, c.last = cert, leaf, 0, nil
	c.d.Log.Info("join page: new certificate", "until", leaf.NotAfter)
	return nil
}

func (c *certs) certFile() string { return filepath.Join(c.d.Dir, "certificate.pem") }

// certErr is a failure in plain words, with the technical cause for the log.
type certErr struct {
	error
	cause error
}

func (e certErr) Unwrap() error { return e.cause }

func (c *certs) issue(ctx context.Context, name string) (*tls.Certificate, *x509.Certificate, error) {
	fail := func(msg string, err error) (*tls.Certificate, *x509.Certificate, error) {
		return nil, nil, certErr{errors.New(msg), err}
	}
	const site = "Let's Encrypt, which gives out the certificate, did not answer; the panel tries again by itself"
	if err := os.MkdirAll(c.d.Dir, 0o700); err != nil {
		return nil, nil, err
	}
	key, err := accountKey(filepath.Join(c.d.Dir, "account.pem"))
	if err != nil {
		return nil, nil, err
	}
	dir := c.d.Directory
	if dir == "" {
		dir = acme.LetsEncryptURL
	}
	cl := &acme.Client{Key: key, DirectoryURL: dir, HTTPClient: c.d.HTTP, UserAgent: version.UserAgent()}
	if _, err := cl.Register(ctx, &acme.Account{}, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return fail(site, err)
	}
	order, err := cl.AuthorizeOrder(ctx, acme.DomainIDs(name))
	if err != nil {
		var ae *acme.Error
		if errors.As(err, &ae) && ae.StatusCode == http.StatusTooManyRequests {
			return fail("Let's Encrypt gave out too many certificates for this name lately; the panel tries again by itself", err)
		}
		return fail(site, err)
	}
	for _, u := range order.AuthzURLs {
		z, err := cl.GetAuthorization(ctx, u)
		if err != nil {
			return fail(site, err)
		}
		if z.Status != acme.StatusPending {
			continue
		}
		i := slices.IndexFunc(z.Challenges, func(ch *acme.Challenge) bool { return ch.Type == "dns-01" })
		if i < 0 {
			return fail(site, errors.New("no dns-01 challenge offered"))
		}
		text, err := cl.DNS01ChallengeRecord(z.Challenges[i].Token)
		if err != nil {
			return nil, nil, err
		}
		if err := c.d.Names.SetDuckText(ctx, text); err != nil {
			return nil, nil, err // already in plain words
		}
		defer func() {
			cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			if err := c.d.Names.SetDuckText(cctx, ""); err != nil {
				c.d.Log.Debug("join page: remove the text from DuckDNS", "err", err)
			}
		}()
		c.waitForText(ctx, name, text)
		if _, err := cl.Accept(ctx, z.Challenges[i]); err != nil {
			return fail(site, err)
		}
		if _, err := cl.WaitAuthorization(ctx, u); err != nil {
			return fail("Let's Encrypt could not see that the DuckDNS name is yours; DuckDNS is sometimes slow, so the panel tries again by itself", err)
		}
	}
	if order, err = cl.WaitOrder(ctx, order.URI); err != nil {
		return fail(site, err)
	}
	certKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: []string{name}}, certKey)
	if err != nil {
		return nil, nil, err
	}
	chain, _, err := cl.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return fail(site, err)
	}
	if err := save(c.certFile(), certKey, chain); err != nil {
		return nil, nil, err
	}
	cert, leaf, err := load(c.certFile())
	if err == nil {
		err = leaf.VerifyHostname(name)
	}
	return cert, leaf, err
}

// waitForText waits until the text can be seen from here. When it cannot,
// Let's Encrypt is asked anyway: it looks in other places.
func (c *certs) waitForText(ctx context.Context, name, text string) {
	ctx, cancel := context.WithTimeout(ctx, c.d.TextWait)
	defer cancel()
	for {
		if got, err := c.d.LookupText(ctx, "_acme-challenge."+name); err == nil && slices.Contains(got, text) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(5*time.Second, c.d.TextWait/4)):
		}
	}
}

func accountKey(file string) (crypto.Signer, error) {
	b, err := os.ReadFile(file) //nolint:gosec // our own file
	if errors.Is(err, os.ErrNotExist) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		return key, save(file, key, nil)
	}
	if err != nil {
		return nil, err
	}
	p, _ := pem.Decode(b)
	if p == nil {
		return nil, fmt.Errorf("%s is not a key", file)
	}
	return x509.ParseECPrivateKey(p.Bytes)
}

// save writes a key and certificates in one step, readable only by the panel.
func save(file string, key *ecdsa.PrivateKey, chain [][]byte) error {
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	out := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})
	for _, c := range chain {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c})...)
	}
	if err := os.WriteFile(file+".new", out, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

func load(file string) (*tls.Certificate, *x509.Certificate, error) {
	b, err := os.ReadFile(file) //nolint:gosec // our own file
	if err != nil {
		return nil, nil, err
	}
	cert, err := tls.X509KeyPair(b, b)
	if err != nil {
		return nil, nil, err
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	return &cert, leaf, err
}
