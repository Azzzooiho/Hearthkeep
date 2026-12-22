// SPDX-License-Identifier: AGPL-3.0-or-later

// Package rcon is a client for the Source RCON protocol, which Minecraft,
// ARK and many other games speak.
//
// Protocol: https://developer.valvesoftware.com/wiki/Source_RCON_Protocol
// Each packet is a little-endian int32 length, int32 request ID, int32 type,
// a NUL-terminated ASCII/UTF-8 body and one more NUL byte.
//
// Long responses can be split over several packets. To find the end, the
// client sends an empty SERVERDATA_RESPONSE_VALUE packet after the command;
// Source servers echo it back and Minecraft answers it with "Unknown request",
// and both arrive after the command's own output.
package rcon

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	typeResponseValue = 0
	typeExecCommand   = 2
	typeAuthResponse  = 2
	typeAuth          = 3

	// maxPacket is the largest packet we accept; servers send at most
	// 4096 bytes of body per packet.
	maxPacket = 64 * 1024
	// maxResponse bounds a whole command response.
	maxResponse = 4 << 20
)

// ErrAuth is returned when the server rejects the password.
var ErrAuth = errors.New("rcon: wrong password")

// Client is a connection to an RCON server. It is safe for concurrent use;
// commands are serialised.
type Client struct {
	mu     sync.Mutex
	conn   net.Conn
	r      *bufio.Reader
	nextID int32
}

// Dial connects and authenticates.
func Dial(ctx context.Context, addr, password string) (*Client, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn, r: bufio.NewReader(conn), nextID: 1}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	}
	id := c.id()
	if err := c.write(id, typeAuth, password); err != nil {
		_ = conn.Close()
		return nil, err
	}
	// Source servers send an empty RESPONSE_VALUE before the AUTH_RESPONSE;
	// Minecraft sends only the AUTH_RESPONSE. A failed login has ID -1.
	for {
		pid, typ, _, err := c.read()
		if err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("rcon auth: %w", err)
		}
		if typ != typeAuthResponse {
			continue
		}
		if pid == -1 || pid != id {
			_ = conn.Close()
			return nil, ErrAuth
		}
		break
	}
	_ = conn.SetDeadline(time.Time{})
	return c, nil
}

func (c *Client) id() int32 {
	id := c.nextID
	c.nextID++
	if c.nextID <= 0 {
		c.nextID = 1
	}
	return id
}

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }

// Exec runs a command and returns its output.
func (c *Client) Exec(ctx context.Context, command string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(dl)
	} else {
		_ = c.conn.SetDeadline(time.Now().Add(15 * time.Second))
	}
	defer func() { _ = c.conn.SetDeadline(time.Time{}) }()

	// The end marker is sent only after the first reply arrives. Minecraft
	// reads each packet with a single read() and drops the connection when
	// one read returns two packets, so the two must never be sent together.
	// It answers packets in order, so the marker's reply comes after every
	// part of the command's reply.
	cmdID, endID := c.id(), c.id()
	if err := c.write(cmdID, typeExecCommand, command); err != nil {
		return "", err
	}
	markerSent := false
	var out strings.Builder
	for {
		pid, _, body, err := c.read()
		if err != nil {
			// Some servers (AssettoServer) answer the command but never
			// echo the end marker: after the grace period the reply is
			// complete.
			var ne net.Error
			if markerSent && errors.As(err, &ne) && ne.Timeout() && !graceOver(ctx) {
				return out.String(), nil
			}
			return out.String(), err
		}
		switch pid {
		case cmdID:
			if out.Len()+len(body) > maxResponse {
				return out.String(), errors.New("rcon: response too large")
			}
			out.WriteString(body)
			if !markerSent {
				if err := c.write(endID, typeResponseValue, ""); err != nil {
					return out.String(), err
				}
				markerSent = true
				grace := time.Now().Add(markerGrace)
				if dl, ok := ctx.Deadline(); !ok || grace.Before(dl) {
					_ = c.conn.SetDeadline(grace)
				}
			}
		case endID:
			// Source servers echo the end marker and then send one more
			// packet ("\x00\x01\x00\x00"); Minecraft does not. Nothing after
			// the marker belongs to the command, so stop here.
			return out.String(), nil
		case 0:
			// Palworld answers every command with one packet whose ID is 0
			// (seen on v1.1.1), an ID this client never uses. It is the whole
			// reply, and there is no end marker to wait for.
			if !markerSent {
				return body, nil
			}
		default:
			// Stale packet from an earlier, abandoned command.
		}
	}
}

// markerGrace is how long to wait for the end marker's echo once the
// command's first reply has arrived.
const markerGrace = time.Second

// graceOver reports whether the caller's own deadline has passed, which
// makes a timeout a real failure rather than a missing marker echo.
func graceOver(ctx context.Context) bool { return ctx.Err() != nil }

func (c *Client) write(id, typ int32, body string) error {
	if len(body) > maxPacket-10 {
		return errors.New("rcon: command too long")
	}
	buf := make([]byte, 14+len(body))
	binary.LittleEndian.PutUint32(buf[0:], uint32(10+len(body))) //nolint:gosec // bounded above
	binary.LittleEndian.PutUint32(buf[4:], uint32(id))           //nolint:gosec // IDs are positive
	binary.LittleEndian.PutUint32(buf[8:], uint32(typ))          //nolint:gosec // small constants
	copy(buf[12:], body)
	_, err := c.conn.Write(buf)
	return err
}

func (c *Client) read() (id, typ int32, body string, err error) {
	var hdr [4]byte
	if _, err = io.ReadFull(c.r, hdr[:]); err != nil {
		return 0, 0, "", err
	}
	n := int32(binary.LittleEndian.Uint32(hdr[:])) //nolint:gosec // checked below
	if n < 10 || n > maxPacket {
		return 0, 0, "", fmt.Errorf("rcon: bad packet length %d", n)
	}
	pkt := make([]byte, n)
	if _, err = io.ReadFull(c.r, pkt); err != nil {
		return 0, 0, "", err
	}
	id = int32(binary.LittleEndian.Uint32(pkt[0:]))  //nolint:gosec // wire format
	typ = int32(binary.LittleEndian.Uint32(pkt[4:])) //nolint:gosec // wire format
	b := pkt[8:]
	if i := strings.IndexByte(string(b), 0); i >= 0 {
		b = b[:i]
	}
	return id, typ, string(b), nil
}

// Run dials, runs one command and closes the connection.
func Run(ctx context.Context, addr, password, command string) (string, error) {
	c, err := Dial(ctx, addr, password)
	if err != nil {
		return "", err
	}
	defer func() { _ = c.Close() }()
	return c.Exec(ctx, command)
}
