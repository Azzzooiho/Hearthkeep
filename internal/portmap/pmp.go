// SPDX-License-Identifier: AGPL-3.0-or-later

package portmap

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"
)

// ask sends req to the router's NAT-PMP/PCP port, repeating it, until
// accept takes an answer. The socket is connected, so only the router's
// answers arrive.
func (f Finder) ask(ctx context.Context, req []byte, accept func([]byte) bool) ([]byte, error) {
	c, err := (&net.Dialer{}).DialContext(ctx, "udp4", netip.AddrPortFrom(f.Gateway, f.PMPPort).String())
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	end := time.Now().Add(f.Wait)
	buf := make([]byte, 1100)
	for wait := 250 * time.Millisecond; time.Now().Before(end) && ctx.Err() == nil; wait *= 2 {
		if _, err := c.Write(req); err != nil {
			return nil, err
		}
		_ = c.SetReadDeadline(time.Now().Add(min(wait, time.Until(end))))
		for {
			n, err := c.Read(buf)
			if err != nil {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					break
				}
				return nil, err // "connection refused": nothing listens there
			}
			if accept(buf[:n]) {
				return bytes.Clone(buf[:n]), nil
			}
		}
	}
	return nil, ErrNoRouter
}

// ---- NAT-PMP (RFC 6886) ----

type pmp struct{ f Finder }

func (f Finder) findPMP(ctx context.Context) method {
	m := pmp{f}
	if _, err := m.externalIP(ctx); err != nil {
		return nil
	}
	return m
}

func (pmp) name() string { return "NAT-PMP" }

func (m pmp) call(ctx context.Context, req []byte, size int) ([]byte, error) {
	b, err := m.f.ask(ctx, req, func(b []byte) bool { return len(b) >= 4 && b[0] == 0 && b[1] == req[1]|0x80 })
	if err != nil {
		return nil, err
	}
	switch code := binary.BigEndian.Uint16(b[2:]); {
	case code != 0:
		return nil, fmt.Errorf("%w (code %d)", ErrRefused, code)
	case len(b) < size:
		return nil, errors.New("short answer")
	}
	return b, nil
}

func (m pmp) externalIP(ctx context.Context) (netip.Addr, error) {
	b, err := m.call(ctx, []byte{0, 0}, 12)
	if err != nil {
		return netip.Addr{}, err
	}
	return netip.AddrFrom4([4]byte(b[8:12])), nil
}

func (m pmp) mapping(ctx context.Context, p Port, ext int, lease time.Duration) (gotPort int, got time.Duration, err error) {
	req := make([]byte, 12)
	req[1] = 1
	if p.Protocol == "tcp" {
		req[1] = 2
	}
	binary.BigEndian.PutUint16(req[4:], uint16(p.Port))          //nolint:gosec // a valid port
	binary.BigEndian.PutUint16(req[6:], uint16(ext))             //nolint:gosec // a valid port or 0
	binary.BigEndian.PutUint32(req[8:], uint32(lease.Seconds())) //nolint:gosec // at most hours
	b, err := m.call(ctx, req, 16)
	if err != nil {
		return 0, 0, err
	}
	if int(binary.BigEndian.Uint16(b[8:])) != p.Port {
		return 0, 0, errors.New("answer for another port")
	}
	return int(binary.BigEndian.Uint16(b[10:])), time.Duration(binary.BigEndian.Uint32(b[12:])) * time.Second, nil
}

func (m pmp) add(ctx context.Context, p Port, lease time.Duration) (time.Duration, error) {
	ext, got, err := m.mapping(ctx, p, p.Port, lease)
	if err != nil {
		return 0, err
	}
	if ext != p.Port {
		// The router offered another number, because this one is in use.
		_ = m.remove(ctx, p)
		return 0, ErrTaken
	}
	if got == 0 {
		return 0, ErrRefused
	}
	return got, nil
}

func (m pmp) remove(ctx context.Context, p Port) error {
	_, _, err := m.mapping(ctx, p, 0, 0)
	return err
}

// ---- PCP (RFC 6887) ----

type pcp struct{ f Finder }

const (
	pcpAnnounce, pcpMap = 0, 1
	pcpHeader, pcpMapIn = 24, 36
	pcpCannotProvide    = 11
)

func (f Finder) findPCP(ctx context.Context) method {
	m := pcp{f}
	if _, _, err := m.call(ctx, pcpAnnounce, 0, nil); err != nil {
		return nil
	}
	return m
}

func (pcp) name() string { return "PCP" }

func (m pcp) call(ctx context.Context, op byte, lease time.Duration, body []byte) ([]byte, time.Duration, error) {
	req := make([]byte, pcpHeader, pcpHeader+len(body))
	req[0], req[1] = 2, op
	binary.BigEndian.PutUint32(req[4:], uint32(lease.Seconds())) //nolint:gosec // at most hours
	local := m.f.Local.As16()
	copy(req[8:], local[:])
	req = append(req, body...)
	b, err := m.f.ask(ctx, req, func(b []byte) bool {
		return len(b) >= pcpHeader+len(body) && b[0] == 2 && b[1] == op|0x80 &&
			(op != pcpMap || bytes.Equal(b[pcpHeader:pcpHeader+12], body[:12])) // our nonce
	})
	if err != nil {
		return nil, 0, err
	}
	switch b[3] {
	case 0:
	case pcpCannotProvide:
		return nil, 0, ErrTaken
	default:
		return nil, 0, fmt.Errorf("%w (code %d)", ErrRefused, b[3])
	}
	return b[pcpHeader:], time.Duration(binary.BigEndian.Uint32(b[4:])) * time.Second, nil
}

// externalIP: PCP only tells it together with a mapping.
func (pcp) externalIP(context.Context) (netip.Addr, error) {
	return netip.Addr{}, errors.New("this protocol does not tell the address")
}

// nonce ties renewals and removals to the mapping they are about. It is
// the same after a restart, or the router would refuse to remove it.
func (m pcp) nonce(p Port) []byte {
	h := sha256.Sum256(fmt.Appendf(nil, "hearthkeep %s %s %d", m.f.Local, p.Protocol, p.Port))
	return h[:12]
}

func (m pcp) mapping(ctx context.Context, p Port, lease time.Duration) ([]byte, time.Duration, error) {
	body := make([]byte, pcpMapIn)
	copy(body, m.nonce(p))
	body[12] = 17
	if p.Protocol == "tcp" {
		body[12] = 6
	}
	binary.BigEndian.PutUint16(body[16:], uint16(p.Port)) //nolint:gosec // a valid port
	if lease > 0 {
		binary.BigEndian.PutUint16(body[18:], uint16(p.Port)) //nolint:gosec // a valid port
	}
	any4 := netip.MustParseAddr("::ffff:0.0.0.0").As16()
	copy(body[20:], any4[:])
	return m.call(ctx, pcpMap, lease, body)
}

func (m pcp) add(ctx context.Context, p Port, lease time.Duration) (time.Duration, error) {
	b, got, err := m.mapping(ctx, p, lease)
	if err != nil {
		return 0, err
	}
	if int(binary.BigEndian.Uint16(b[18:])) != p.Port {
		_ = m.remove(ctx, p)
		return 0, ErrTaken
	}
	if got == 0 {
		return 0, ErrRefused
	}
	return got, nil
}

func (m pcp) remove(ctx context.Context, p Port) error {
	_, _, err := m.mapping(ctx, p, 0)
	return err
}
