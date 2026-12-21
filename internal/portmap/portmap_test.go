// SPDX-License-Identifier: AGPL-3.0-or-later

package portmap

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	gateway = netip.MustParseAddr("127.0.0.1")
	local   = netip.MustParseAddr("127.0.0.2")
)

// fakeRouter speaks the chosen protocols on 127.0.0.1.
type fakeRouter struct {
	pmp, pcp, upnp bool
	external       netip.Addr
	refuse         bool // says no to every mapping
	permanentOnly  bool // UPnP without leases
	location       string

	mu     sync.Mutex
	owners map[Port]string // forwarded ports and the device they go to
	leases map[Port]uint32
}

func (r *fakeRouter) start(t *testing.T) Finder {
	t.Helper()
	r.owners, r.leases = map[Port]string{}, map[Port]uint32{}
	if !r.external.IsValid() {
		r.external = netip.MustParseAddr("81.2.3.4")
	}
	udp := func(handle func(b []byte, from netip.Addr) []byte) uint16 {
		c, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		go func() {
			buf := make([]byte, 2048)
			for {
				n, from, err := c.ReadFrom(buf)
				if err != nil {
					return
				}
				if out := handle(buf[:n], from.(*net.UDPAddr).AddrPort().Addr()); out != nil {
					_, _ = c.WriteTo(out, from)
				}
			}
		}()
		return c.LocalAddr().(*net.UDPAddr).AddrPort().Port()
	}
	f := Finder{Gateway: gateway, Local: local, Wait: 400 * time.Millisecond}
	f.PMPPort = udp(func(b []byte, _ netip.Addr) []byte {
		switch {
		case b[0] == 0 && r.pmp:
			return r.servePMP(b)
		case b[0] == 2 && r.pcp:
			return r.servePCP(b)
		}
		return nil
	})
	if r.upnp {
		srv := httptest.NewServer(http.HandlerFunc(r.serveHTTP))
		t.Cleanup(srv.Close)
		if r.location == "" {
			r.location = srv.URL + "/desc.xml"
		}
	}
	f.SSDPPort = udp(func([]byte, netip.Addr) []byte {
		if !r.upnp {
			return nil
		}
		return []byte("HTTP/1.1 200 OK\r\nST: x\r\nLocation: " + r.location + "\r\n\r\n")
	})
	return f
}

func (r *fakeRouter) set(p Port, lease uint32, who string) (granted bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if o := r.owners[p]; o != "" && o != who {
		return false
	}
	r.owners[p], r.leases[p] = who, lease
	return true
}

func (r *fakeRouter) del(p Port) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.owners[p] == local.String() {
		delete(r.owners, p)
	}
}

func (r *fakeRouter) owner(p Port) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.owners[p]
}

func (r *fakeRouter) lease(p Port) uint32 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.leases[p]
}

func (r *fakeRouter) servePMP(b []byte) []byte {
	if b[1] == 0 {
		a := r.external.As4()
		return append([]byte{0, 128, 0, 0, 0, 0, 0, 1}, a[:]...)
	}
	p := Port{"udp", int(binary.BigEndian.Uint16(b[4:]))}
	if b[1] == 2 {
		p.Protocol = "tcp"
	}
	out := make([]byte, 16)
	out[1] = b[1] | 0x80
	copy(out[8:12], b[4:8])
	lease := binary.BigEndian.Uint32(b[8:])
	switch {
	case r.refuse:
		out[3] = 2
	case lease == 0:
		r.del(p)
	case !r.set(p, lease, local.String()):
		binary.BigEndian.PutUint16(out[10:], 40000) // another number instead
	}
	copy(out[12:], b[8:12])
	return out
}

func (r *fakeRouter) servePCP(b []byte) []byte {
	out := append([]byte(nil), b...)
	out[1] |= 0x80
	copy(out[8:24], make([]byte, 16))
	if r.refuse && b[1] == 1 {
		out[3] = 2
		return out
	}
	if b[1] == 0 {
		return out
	}
	p := Port{"udp", int(binary.BigEndian.Uint16(b[40:]))}
	if b[36] == 6 {
		p.Protocol = "tcp"
	}
	if lease := binary.BigEndian.Uint32(b[4:]); lease == 0 {
		r.del(p)
	} else if !r.set(p, lease, local.String()) {
		out[3] = 11
	}
	return out
}

func (r *fakeRouter) serveHTTP(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodGet {
		_, _ = io.WriteString(w, `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device>
			<serviceList><service><serviceType>urn:schemas-upnp-org:service:Layer3Forwarding:1</serviceType><controlURL>/no</controlURL></service></serviceList>
			<deviceList><device><deviceList><device><serviceList><service>
			<serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType><controlURL>/ctl</controlURL>
			</service></serviceList></device></deviceList></device></deviceList></device></root>`)
		return
	}
	body, _ := io.ReadAll(req.Body)
	v := leaves(body)
	p := Port{Protocol: strings.ToLower(v["NewProtocol"])}
	_, _ = fmt.Sscan(v["NewExternalPort"], &p.Port)
	fail := func(code int) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprintf(w, "<s:Envelope><s:Body><s:Fault><detail><UPnPError><errorCode>%d</errorCode><errorDescription>no</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>", code)
	}
	switch _, action, _ := strings.Cut(strings.Trim(req.Header.Get("SOAPAction"), `"`), "#"); action {
	case "GetExternalIPAddress":
		_, _ = fmt.Fprintf(w, "<e><NewExternalIPAddress>%s</NewExternalIPAddress></e>", r.external)
	case "GetSpecificPortMappingEntry":
		o := r.owner(p)
		if o == "" {
			fail(714)
			return
		}
		_, _ = fmt.Fprintf(w, "<e><NewInternalClient>%s</NewInternalClient></e>", o)
	case "AddPortMapping":
		var lease uint32
		_, _ = fmt.Sscan(v["NewLeaseDuration"], &lease)
		switch {
		case r.refuse:
			fail(606)
		case r.permanentOnly && lease != 0:
			fail(725)
		default: // like many routers, takes the port over from another device
			r.mu.Lock()
			r.owners[p], r.leases[p] = v["NewInternalClient"], lease
			r.mu.Unlock()
			_, _ = io.WriteString(w, "<e></e>")
		}
	case "DeletePortMapping":
		r.mu.Lock()
		delete(r.owners, p)
		r.mu.Unlock()
		_, _ = io.WriteString(w, "<e></e>")
	default:
		fail(401)
	}
}

func TestEachProtocol(t *testing.T) {
	p := Port{"udp", 19132}
	for name, r := range map[string]*fakeRouter{
		"nat-pmp": {pmp: true}, "pcp": {pcp: true}, "upnp": {upnp: true}, "all": {pmp: true, pcp: true, upnp: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			router, err := r.start(t).Find(ctx)
			if err != nil {
				t.Fatal(err)
			}
			ip, err := router.ExternalIP(ctx)
			if name == "pcp" {
				if err == nil {
					t.Fatal("PCP told an address")
				}
			} else if err != nil || ip != r.external {
				t.Fatalf("external address: %s %v", ip, err)
			}
			for range 2 { // the second one renews
				lease, err := router.Add(ctx, p, time.Hour)
				if err != nil || lease != time.Hour || r.owner(p) != local.String() || r.lease(p) != 3600 {
					t.Fatalf("add: %v %v %q", lease, err, r.owner(p))
				}
			}
			if err := router.Remove(ctx, p); err != nil || r.owner(p) != "" {
				t.Fatalf("remove: %v %q", err, r.owner(p))
			}
			if err := router.Remove(ctx, p); err != nil {
				t.Fatalf("removing twice: %v", err)
			}
		})
	}
}

func TestOtherDeviceKeepsItsPort(t *testing.T) {
	p := Port{"tcp", 25565}
	for name, r := range map[string]*fakeRouter{"nat-pmp": {pmp: true}, "pcp": {pcp: true}, "upnp": {upnp: true}, "all": {pmp: true, pcp: true, upnp: true}} {
		t.Run(name, func(t *testing.T) {
			router, err := r.start(t).Find(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			r.set(p, 0, "192.168.1.9")
			if _, err := router.Add(t.Context(), p, time.Hour); !errors.Is(err, ErrTaken) {
				t.Fatalf("add: %v", err)
			}
			_ = router.Remove(t.Context(), p)
			if r.owner(p) != "192.168.1.9" {
				t.Fatalf("the other device lost its port to %q", r.owner(p))
			}
		})
	}
}

func TestRefusedAndPermanent(t *testing.T) {
	p := Port{"tcp", 25565}
	for name, r := range map[string]*fakeRouter{"nat-pmp": {pmp: true, refuse: true}, "pcp": {pcp: true, refuse: true}, "upnp": {upnp: true, refuse: true}} {
		router, err := r.start(t).Find(t.Context())
		if err != nil {
			t.Fatal(name, err)
		}
		if _, err := router.Add(t.Context(), p, time.Hour); !errors.Is(err, ErrRefused) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	r := &fakeRouter{upnp: true, permanentOnly: true}
	router, err := r.start(t).Find(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if lease, err := router.Add(t.Context(), p, time.Hour); err != nil || lease != 0 {
		t.Fatalf("permanent: %v %v", lease, err)
	}
}

func TestNoRouter(t *testing.T) {
	if _, err := (&fakeRouter{}).start(t).Find(t.Context()); !errors.Is(err, ErrNoRouter) {
		t.Fatalf("silent router: %v", err)
	}
	if _, err := (Finder{}).Find(t.Context()); !errors.Is(err, ErrNoRouter) {
		t.Fatalf("no gateway: %v", err)
	}
}

// An announcement must not make the panel contact any other address.
func TestAnnouncementElsewhereIsIgnored(t *testing.T) {
	hit := make(chan struct{}, 10)
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.3:0")
	if err != nil {
		t.Skip(err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit <- struct{}{} })}
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() { _ = srv.Close() })
	r := &fakeRouter{upnp: true, location: "http://" + lis.Addr().String() + "/desc.xml"}
	if _, err := r.start(t).Find(t.Context()); !errors.Is(err, ErrNoRouter) {
		t.Fatalf("got %v", err)
	}
	select {
	case <-hit:
		t.Fatal("contacted another device")
	default:
	}
}
