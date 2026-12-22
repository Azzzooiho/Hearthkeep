// SPDX-License-Identifier: AGPL-3.0-or-later

package rcon

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeServer behaves like Minecraft's RCON server: it answers type-0
// packets with "Unknown request", splits long output into 4096-byte
// packets and drops the connection when packets arrive together.
func fakeServer(t *testing.T, password string, source bool) string {
	return fakeServerStyle(t, password, source, false)
}

// fakeServerStyle with silent set behaves like AssettoServer: Source
// framing, but type-0 packets get no answer at all.
func fakeServerStyle(t *testing.T, password string, source, silent bool) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(conn, password, source, silent)
		}
	}()
	return ln.Addr().String()
}

func send(w io.Writer, id, typ int32, body string) {
	buf := make([]byte, 14+len(body))
	binary.LittleEndian.PutUint32(buf[0:], uint32(10+len(body)))
	binary.LittleEndian.PutUint32(buf[4:], uint32(id))
	binary.LittleEndian.PutUint32(buf[8:], uint32(typ))
	copy(buf[12:], body)
	_, _ = w.Write(buf)
}

func serve(conn net.Conn, password string, source, silent bool) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	authed := false
	for {
		var pkt []byte
		if source {
			var hdr [4]byte
			if _, err := io.ReadFull(r, hdr[:]); err != nil {
				return
			}
			pkt = make([]byte, binary.LittleEndian.Uint32(hdr[:]))
			if _, err := io.ReadFull(r, pkt); err != nil {
				return
			}
		} else {
			// Like vanilla Minecraft: one read() must return exactly one
			// packet, or the connection is dropped.
			buf := make([]byte, 1460)
			n, err := conn.Read(buf)
			if err != nil || n < 14 || int(binary.LittleEndian.Uint32(buf)) != n-4 {
				return
			}
			pkt = buf[4:n]
		}
		id := int32(binary.LittleEndian.Uint32(pkt[0:]))
		typ := int32(binary.LittleEndian.Uint32(pkt[4:]))
		body := strings.TrimRight(string(pkt[8:]), "\x00")
		switch {
		case typ == typeAuth:
			if source {
				send(conn, id, typeResponseValue, "")
			}
			if body == password {
				authed = true
				send(conn, id, typeAuthResponse, "")
			} else {
				send(conn, -1, typeAuthResponse, "")
			}
		case !authed:
			return
		case typ == typeExecCommand:
			out := "There are 2 of a max of 20 players online: Alex, Steve"
			if body == "long" {
				out = strings.Repeat("x", 9000)
			}
			for len(out) > 4096 {
				send(conn, id, typeResponseValue, out[:4096])
				out = out[4096:]
			}
			send(conn, id, typeResponseValue, out)
		case typ == typeResponseValue && silent:
		case typ == typeResponseValue:
			if source {
				send(conn, id, typeResponseValue, "")
				send(conn, id, typeResponseValue, "\x00\x01\x00\x00")
			} else {
				send(conn, id, typeResponseValue, "Unknown request 0")
			}
		}
	}
}

func TestMinecraftStyle(t *testing.T) {
	addr := fakeServer(t, "pw", false)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, addr, "pw")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	out, err := c.Exec(ctx, "list")
	if err != nil || !strings.HasSuffix(out, "Alex, Steve") {
		t.Fatalf("list: %q %v", out, err)
	}
	out, err = c.Exec(ctx, "long")
	if err != nil || len(out) != 9000 {
		t.Fatalf("long: %d bytes, %v", len(out), err)
	}
	// The connection is still usable after a multi-packet response.
	if out, err := c.Exec(ctx, "list"); err != nil || !strings.Contains(out, "players online") {
		t.Fatalf("list again: %q %v", out, err)
	}
}

func TestSourceStyle(t *testing.T) {
	addr := fakeServer(t, "pw", true)
	ctx := context.Background()
	out, err := Run(ctx, addr, "pw", "list")
	if err != nil || !strings.Contains(out, "Steve") {
		t.Fatalf("%q %v", out, err)
	}
}

func TestWrongPassword(t *testing.T) {
	addr := fakeServer(t, "pw", false)
	if _, err := Dial(context.Background(), addr, "nope"); !errors.Is(err, ErrAuth) {
		t.Fatalf("got %v, want ErrAuth", err)
	}
}

func TestServerThatIgnoresTheEndMarker(t *testing.T) {
	addr := fakeServerStyle(t, "pw", true, true)
	start := time.Now()
	out, err := Run(context.Background(), addr, "pw", "say hi")
	if err != nil || !strings.Contains(out, "Alex") {
		t.Fatalf("got %q, %v", out, err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %s", d)
	}
}

// Palworld (v1.1.1) answers each command with one packet with ID 0, and
// does not answer the end marker.
func TestReplyWithoutID(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		for {
			var hdr [4]byte
			if _, err := io.ReadFull(conn, hdr[:]); err != nil {
				return
			}
			pkt := make([]byte, binary.LittleEndian.Uint32(hdr[:]))
			if _, err := io.ReadFull(conn, pkt); err != nil {
				return
			}
			if binary.LittleEndian.Uint32(pkt[4:]) == typeAuth {
				send(conn, int32(binary.LittleEndian.Uint32(pkt)), typeAuthResponse, "")
				continue
			}
			send(conn, 0, typeResponseValue, "reply to "+string(pkt[8:len(pkt)-2]))
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, ln.Addr().String(), "pw")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	for _, cmd := range []string{"Info", "ShowPlayers"} {
		if out, err := c.Exec(ctx, cmd); err != nil || out != "reply to "+cmd {
			t.Fatalf("%s: %q %v", cmd, out, err)
		}
	}
}
