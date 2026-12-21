// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"time"
)

// Places a port can be opened.
const (
	PlaceRouter   = "router"
	PlaceFirewall = "firewall"
)

// OpenedPort is a port the panel opened somewhere and has to close again.
type OpenedPort struct {
	Place      string
	Protocol   string
	Port       int
	InstanceID string
	// ExpiresAt is when the router forgets it by itself; nil means never.
	ExpiresAt *time.Time
}

// SetAutoForward turns automatic port forwarding on or off.
func (s *Store) SetAutoForward(ctx context.Context, id string, on bool) error {
	return s.update(ctx, id, `auto_forward = ?`, b2i(on))
}

// OpenedPorts lists what the panel opened in a place.
func (s *Store) OpenedPorts(ctx context.Context, place string) ([]OpenedPort, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT place, protocol, port, instance_id, expires_at FROM opened_ports WHERE place = ? ORDER BY protocol, port`, place)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []OpenedPort
	for rows.Next() {
		var p OpenedPort
		var exp sql.NullInt64
		if err := rows.Scan(&p.Place, &p.Protocol, &p.Port, &p.InstanceID, &exp); err != nil {
			return nil, err
		}
		p.ExpiresAt = unixPtr(exp)
		out = append(out, p)
	}
	return out, rows.Err()
}

// SaveOpenedPort records or renews an opened port.
func (s *Store) SaveOpenedPort(ctx context.Context, p OpenedPort) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO opened_ports (place, protocol, port, instance_id, expires_at) VALUES (?, ?, ?, ?, ?)`,
		p.Place, p.Protocol, p.Port, p.InstanceID, timePtr(p.ExpiresAt))
	return err
}

// ForgetOpenedPort removes the record of a closed port.
func (s *Store) ForgetOpenedPort(ctx context.Context, p OpenedPort) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM opened_ports WHERE place = ? AND protocol = ? AND port = ?`, p.Place, p.Protocol, p.Port)
	return err
}
