// SPDX-License-Identifier: AGPL-3.0-or-later

package portmap

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// upnp talks to a router's "Internet Gateway Device" service.
type upnp struct {
	f       Finder
	control string // where commands go
	service string // which version of the service
	hc      *http.Client
}

var searchTargets = []string{
	"urn:schemas-upnp-org:device:InternetGatewayDevice:1",
	"urn:schemas-upnp-org:device:InternetGatewayDevice:2",
}

// client only connects to the router itself, whatever address a device on
// the network announces, so nobody can point the panel somewhere else.
func (f Finder) client() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				ap, err := netip.ParseAddrPort(addr)
				if err != nil || ap.Addr() != f.Gateway {
					return nil, errors.New("not the router's address")
				}
				return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, addr)
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (f Finder) findUPnP(ctx context.Context) method {
	hc := f.client()
	for _, loc := range f.search(ctx) {
		if m, err := f.describe(ctx, hc, loc); err == nil {
			return m
		}
	}
	return nil
}

// search looks for the router's description pages. It asks the router
// directly as well as everyone, because a firewall on this machine lets
// the answer to a direct question through.
func (f Finder) search(ctx context.Context) []string {
	c, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp4", netip.AddrPortFrom(f.Local, 0).String())
	if err != nil {
		return nil
	}
	defer func() { _ = c.Close() }()
	send := func() {
		for _, to := range []netip.Addr{f.Gateway, netip.MustParseAddr("239.255.255.250")} {
			for _, st := range searchTargets {
				msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: " + st + "\r\n\r\n"
				_, _ = c.WriteTo([]byte(msg), net.UDPAddrFromAddrPort(netip.AddrPortFrom(to, f.SSDPPort)))
			}
		}
	}
	var out []string
	buf := make([]byte, 4096)
	start := time.Now()
	send()
	resent := false
	for time.Since(start) < f.Wait && ctx.Err() == nil {
		_ = c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			if len(out) > 0 {
				return out
			}
			if !resent && time.Since(start) > f.Wait/3 {
				resent = true
				send()
			}
			continue
		}
		ua, ok := from.(*net.UDPAddr)
		if !ok || ua.AddrPort().Addr().Unmap() != f.Gateway {
			continue
		}
		if loc := location(string(buf[:n])); loc != "" && !slices.Contains(out, loc) {
			out = append(out, loc)
		}
	}
	return out
}

func location(msg string) string {
	for line := range strings.SplitSeq(msg, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "location") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

type xmlDevice struct {
	Services []struct {
		Type    string `xml:"serviceType"`
		Control string `xml:"controlURL"`
	} `xml:"serviceList>service"`
	Devices []xmlDevice `xml:"deviceList>device"`
}

// wanService finds the service that forwards ports in the device tree.
func (d xmlDevice) wanService(depth int) (typ, control string) {
	for _, s := range d.Services {
		if strings.HasPrefix(s.Type, "urn:schemas-upnp-org:service:WANIPConnection:") ||
			strings.HasPrefix(s.Type, "urn:schemas-upnp-org:service:WANPPPConnection:") {
			return strings.TrimSpace(s.Type), strings.TrimSpace(s.Control)
		}
	}
	if depth > 0 {
		for _, c := range d.Devices {
			if t, u := c.wanService(depth - 1); t != "" {
				return t, u
			}
		}
	}
	return "", ""
}

func (f Finder) describe(ctx context.Context, hc *http.Client, loc string) (*upnp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, loc, nil)
	if err != nil {
		return nil, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("description: %s", resp.Status)
	}
	var root struct {
		Base   string    `xml:"URLBase"`
		Device xmlDevice `xml:"device"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&root); err != nil {
		return nil, err
	}
	typ, control := root.Device.wanService(4)
	if typ == "" || strings.ContainsAny(typ, "\"<>\r\n") {
		return nil, errors.New("no port forwarding service")
	}
	base := req.URL
	if b, err := url.Parse(strings.TrimSpace(root.Base)); err == nil && b.IsAbs() {
		base = b
	}
	u, err := base.Parse(control)
	if err != nil || u.Scheme != "http" {
		return nil, errors.New("bad control address")
	}
	return &upnp{f: f, control: u.String(), service: typ, hc: hc}, nil
}

func (*upnp) name() string { return "UPnP" }

type upnpError struct {
	code int
	text string
}

func (e upnpError) Error() string { return fmt.Sprintf("error %d %s", e.code, e.text) }

// UPnP error codes.
const (
	upnpNotFound       = 714
	upnpConflict       = 718
	upnpOnlyPermanent  = 725
	upnpConflictOther  = 729
	upnpInvalidArgs    = 402
	permanentLease     = "0"
	mappingDescription = "Hearthkeep"
)

type arg struct{ k, v string }

func (m *upnp) call(ctx context.Context, action string, args ...arg) (map[string]string, error) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body>`)
	fmt.Fprintf(&b, `<u:%s xmlns:u="%s">`, action, m.service)
	for _, a := range args {
		fmt.Fprintf(&b, "<%s>%s</%s>", a.k, html.EscapeString(a.v), a.k)
	}
	fmt.Fprintf(&b, `</u:%s></s:Body></s:Envelope>`, action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.control, strings.NewReader(b.String()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header["SOAPAction"] = []string{`"` + m.service + "#" + action + `"`} // some routers want this spelling
	resp, err := m.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	vals := leaves(body)
	if resp.StatusCode != http.StatusOK {
		code, _ := strconv.Atoi(vals["errorCode"])
		if code == 0 {
			return nil, fmt.Errorf("the router answered %s", resp.Status)
		}
		return nil, upnpError{code, vals["errorDescription"]}
	}
	return vals, nil
}

// leaves collects the text of every element by name.
func leaves(b []byte) map[string]string {
	out := map[string]string{}
	d := xml.NewDecoder(bytes.NewReader(b))
	name := ""
	for {
		t, err := d.Token()
		if err != nil {
			return out
		}
		switch t := t.(type) {
		case xml.StartElement:
			name = t.Name.Local
		case xml.CharData:
			if name != "" {
				out[name] += strings.TrimSpace(string(t))
			}
		case xml.EndElement:
			name = ""
		}
	}
}

func (m *upnp) externalIP(ctx context.Context) (netip.Addr, error) {
	v, err := m.call(ctx, "GetExternalIPAddress")
	if err != nil {
		return netip.Addr{}, err
	}
	return netip.ParseAddr(v["NewExternalIPAddress"])
}

func portArgs(p Port) []arg {
	return []arg{{"NewRemoteHost", ""}, {"NewExternalPort", strconv.Itoa(p.Port)}, {"NewProtocol", strings.ToUpper(p.Protocol)}}
}

// owner returns which device the port is forwarded to, if any.
func (m *upnp) owner(ctx context.Context, p Port) (string, error) {
	v, err := m.call(ctx, "GetSpecificPortMappingEntry", portArgs(p)...)
	var ue upnpError
	if errors.As(err, &ue) && (ue.code == upnpNotFound || ue.code == upnpInvalidArgs) {
		return "", nil
	}
	return v["NewInternalClient"], err
}

func (m *upnp) add(ctx context.Context, p Port, lease time.Duration) (time.Duration, error) {
	// Many routers silently replace another device's rule, so look first.
	if o, err := m.owner(ctx, p); err == nil && o != "" && o != m.f.Local.String() {
		return 0, ErrTaken
	}
	secs := strconv.Itoa(int(lease.Seconds()))
	send := func(secs string) error {
		_, err := m.call(ctx, "AddPortMapping", append(portArgs(p),
			arg{"NewInternalPort", strconv.Itoa(p.Port)}, arg{"NewInternalClient", m.f.Local.String()}, arg{"NewEnabled", "1"},
			arg{"NewPortMappingDescription", mappingDescription}, arg{"NewLeaseDuration", secs})...)
		return err
	}
	err := send(secs)
	var ue upnpError
	if errors.As(err, &ue) && (ue.code == upnpOnlyPermanent || ue.code == upnpInvalidArgs) {
		if err = send(permanentLease); err == nil {
			return 0, nil
		}
	}
	if err == nil {
		return lease, nil
	}
	if errors.As(err, &ue) {
		if ue.code == upnpConflict || ue.code == upnpConflictOther {
			return 0, ErrTaken
		}
		return 0, fmt.Errorf("%w (%w)", ErrRefused, ue)
	}
	return 0, err
}

func (m *upnp) remove(ctx context.Context, p Port) error {
	o, err := m.owner(ctx, p)
	if err == nil && o != m.f.Local.String() {
		return nil // gone, or another device's: not ours to remove
	}
	_, err = m.call(ctx, "DeletePortMapping", portArgs(p)...)
	var ue upnpError
	if errors.As(err, &ue) && ue.code == upnpNotFound {
		return nil
	}
	return err
}
