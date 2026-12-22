// SPDX-License-Identifier: AGPL-3.0-or-later

// Package portmap asks the home router to forward ports, with the three
// protocols routers understand: PCP (RFC 6887), NAT-PMP (RFC 6886) and UPnP
// IGD. It only ever maps a port to this machine, to the same port number.
package portmap

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"time"
)

// Problems a router can report. They are shown to people, so what to do
// about each is decided by the caller.
var (
	// ErrNoRouter means nothing answered: the router does not support
	// automatic forwarding, or it is turned off.
	ErrNoRouter = errors.New("the router did not answer")
	// ErrRefused means the router answered no.
	ErrRefused = errors.New("the router refused")
	// ErrTaken means the port is already forwarded to another device.
	ErrTaken = errors.New("the router already forwards this port to another device")
)

// Port is a port to forward.
type Port struct {
	Protocol string // tcp or udp
	Port     int
}

// method is one protocol a router answered to.
type method interface {
	name() string
	// externalIP is the router's own address on the internet side.
	externalIP(ctx context.Context) (netip.Addr, error)
	// add forwards p and returns how long the router will keep it; 0 means
	// until it is removed.
	add(ctx context.Context, p Port, lease time.Duration) (time.Duration, error)
	remove(ctx context.Context, p Port) error
}

// Router is a home router that answered.
type Router struct{ methods []method }

// Finder looks for the router.
type Finder struct {
	// Gateway is the router's address and Local this machine's.
	Gateway, Local netip.Addr
	// Ports of the router's services; tests change them.
	PMPPort, SSDPPort uint16
	// Wait is how long to wait for answers.
	Wait time.Duration
}

// Find asks the router which protocols it supports, all at once.
func (f Finder) Find(ctx context.Context) (*Router, error) {
	if !f.Gateway.Is4() || !f.Local.Is4() {
		return nil, ErrNoRouter
	}
	if f.PMPPort == 0 {
		f.PMPPort = 5351
	}
	if f.SSDPPort == 0 {
		f.SSDPPort = 1900
	}
	if f.Wait == 0 {
		f.Wait = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, f.Wait+5*time.Second)
	defer cancel()
	found := make([]method, 3) // in order of preference
	var wg sync.WaitGroup
	for i, probe := range []func(context.Context) method{f.findPMP, f.findPCP, f.findUPnP} {
		wg.Go(func() { found[i] = probe(ctx) })
	}
	wg.Wait()
	r := &Router{}
	for _, m := range found {
		if m != nil {
			r.methods = append(r.methods, m)
		}
	}
	if len(r.methods) == 0 {
		return nil, ErrNoRouter
	}
	return r, nil
}

// ExternalIP returns the router's address on the internet side.
func (r *Router) ExternalIP(ctx context.Context) (netip.Addr, error) {
	var errs []error
	for _, m := range r.methods {
		a, err := m.externalIP(ctx)
		if err == nil {
			return a, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", m.name(), err))
	}
	return netip.Addr{}, errors.Join(errs...)
}

// Add forwards p for about lease and returns how long the router keeps it;
// 0 means until it is removed. Adding again renews.
func (r *Router) Add(ctx context.Context, p Port, lease time.Duration) (time.Duration, error) {
	var errs []error
	for _, m := range r.methods {
		d, err := m.add(ctx, p, lease)
		if err == nil {
			return d, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", m.name(), err))
		if errors.Is(err, ErrTaken) {
			break // another protocol could take it over from that device
		}
	}
	return 0, errors.Join(errs...)
}

// Remove stops forwarding p, whichever protocol added it.
func (r *Router) Remove(ctx context.Context, p Port) error {
	var errs []error
	ok := false
	for _, m := range r.methods {
		if err := m.remove(ctx, p); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", m.name(), err))
		} else {
			ok = true
		}
	}
	if ok {
		return nil
	}
	return errors.Join(errs...)
}
