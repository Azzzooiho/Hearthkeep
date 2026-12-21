// SPDX-License-Identifier: AGPL-3.0-or-later

package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// errNoTest means no website can test this kind of port.
var errNoTest = errors.New("cannot be tested")

// Outside tries to connect from somewhere else on the internet.
type Outside interface {
	Reachable(ctx context.Context, ip netip.Addr, port int, protocol, probe string) (bool, error)
}

// websites asks mcstatus.io about Minecraft, because it really speaks the
// game's language, and check-host.net about other TCP ports. A UDP port
// that does not answer looks the same as a blocked one, so other games'
// UDP ports cannot be tested by a website that does not know the game.
type websites struct {
	hc                  *http.Client
	mcstatus, checkHost string
	poll                time.Duration

	mu sync.Mutex
	// remembered is until when mcstatus.io repeats a "no" it gave before.
	remembered map[string]time.Time
}

func newOutside(hc *http.Client) *websites {
	return &websites{hc: hc, mcstatus: "https://api.mcstatus.io/v2", checkHost: "https://check-host.net", poll: time.Second, remembered: map[string]time.Time{}}
}

func (w *websites) getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "hearthkeep/"+version.Version)
	resp, err := w.hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

// Reachable implements Outside.
func (w *websites) Reachable(ctx context.Context, ip netip.Addr, port int, protocol, probe string) (bool, error) {
	addr := hostPort(ip, port)
	switch {
	case probe == templates.ProbeMinecraftJava && protocol == "tcp":
		return w.minecraft(ctx, "java", addr)
	case probe == templates.ProbeMinecraftBedrock && protocol == "udp":
		return w.minecraft(ctx, "bedrock", addr)
	case protocol == "tcp":
		return w.tcp(ctx, addr)
	}
	return false, errNoTest
}

func (w *websites) minecraft(ctx context.Context, kind, addr string) (bool, error) {
	// Checked 2026-12-21: at most 5 requests a second, and answers are kept
	// for a minute. After fixing something, a repeated "no" would be wrong,
	// so wait until the site looks again.
	key := kind + " " + addr
	w.mu.Lock()
	wait := time.Until(w.remembered[key])
	w.mu.Unlock()
	if wait > 0 {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(wait):
		}
	}
	var res struct {
		Online    *bool `json:"online"`
		Retrieved int64 `json:"retrieved_at"` // milliseconds
		Expires   int64 `json:"expires_at"`
	}
	if err := w.getJSON(ctx, w.mcstatus+"/status/"+kind+"/"+url.PathEscape(addr)+"?query=false", &res); err != nil {
		return false, err
	}
	if res.Online == nil {
		return false, errors.New("mcstatus.io: unexpected answer")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.remembered, key)
	if keep := time.Duration(res.Expires-res.Retrieved) * time.Millisecond; !*res.Online && keep > 0 {
		w.remembered[key] = time.Now().Add(min(keep, time.Minute) + w.poll)
	}
	return *res.Online, nil
}

// OutsideSite names the website that would test a server's ports, or ""
// when none can.
func OutsideSite(t *templates.Template, ports []store.Port) string {
	site := ""
	for _, p := range ports {
		if !p.Public {
			continue
		}
		if tp := t.PortByName(p.Name); tp != nil && tp.Probe != "" {
			return "mcstatus.io"
		}
		if p.Protocol == "tcp" {
			site = "check-host.net"
		}
	}
	return site
}

// tcp asks a few machines around the world to connect. One success is
// enough; a "no" needs an answer from at least one and success from none.
// check-host.net publishes every test on a page with a permanent link, so
// it is never used when mcstatus.io can answer.
func (w *websites) tcp(ctx context.Context, addr string) (bool, error) {
	var start struct {
		OK int    `json:"ok"`
		ID string `json:"request_id"`
	}
	if err := w.getJSON(ctx, w.checkHost+"/check-tcp?"+url.Values{"host": {addr}, "max_nodes": {"3"}}.Encode(), &start); err != nil {
		return false, err
	}
	if start.OK != 1 || start.ID == "" {
		return false, errors.New("check-host.net did not accept the test")
	}
	failed := 0
	for range 20 {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(w.poll):
		}
		var res map[string][]struct {
			Time  *float64 `json:"time"`
			Error string   `json:"error"`
		}
		if err := w.getJSON(ctx, w.checkHost+"/check-result/"+url.PathEscape(start.ID), &res); err != nil {
			return false, err
		}
		waiting := false
		failed = 0
		for _, r := range res {
			switch {
			case len(r) == 0:
				waiting = true
			case r[0].Time != nil && r[0].Error == "":
				return true, nil
			default:
				failed++
			}
		}
		if !waiting && len(res) > 0 {
			break
		}
	}
	if failed == 0 {
		return false, errors.New("check-host.net gave no result")
	}
	return false, nil
}
