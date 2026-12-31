// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"time"
)

// Tunnel is a tunnel the panel made at a provider.
type Tunnel struct {
	Provider   string
	InstanceID string
	PortName   string
	RemoteID   string
	Address    string // what players type
	Host       string
	Port       int
	CreatedAt  time.Time
}

// SetTunnel changes how a server uses the tunnel.
func (s *Store) SetTunnel(ctx context.Context, id string, on, realAddresses, geyser bool) error {
	return s.update(ctx, id, `tunnel = ?, tunnel_real = ?, tunnel_geyser = ?`, b2i(on), b2i(realAddresses), b2i(geyser))
}

// Tunnels lists what the panel made at a provider.
func (s *Store) Tunnels(ctx context.Context, provider string) ([]Tunnel, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT provider, instance_id, port_name, remote_id, address, host, port, created_at FROM tunnels WHERE provider = ? ORDER BY instance_id, port_name`, provider)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Tunnel
	for rows.Next() {
		var t Tunnel
		var at int64
		if err := rows.Scan(&t.Provider, &t.InstanceID, &t.PortName, &t.RemoteID, &t.Address, &t.Host, &t.Port, &at); err != nil {
			return nil, err
		}
		t.CreatedAt = time.Unix(at, 0)
		out = append(out, t)
	}
	return out, rows.Err()
}

// SaveTunnel records a tunnel or what changed about it.
func (s *Store) SaveTunnel(ctx context.Context, t Tunnel) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO tunnels (provider, instance_id, port_name, remote_id, address, host, port, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (provider, instance_id, port_name) DO UPDATE SET remote_id = excluded.remote_id, address = excluded.address, host = excluded.host, port = excluded.port`,
		t.Provider, t.InstanceID, t.PortName, t.RemoteID, t.Address, t.Host, t.Port, s.now())
	return err
}

// ForgetTunnel removes the record of a tunnel that is gone.
func (s *Store) ForgetTunnel(ctx context.Context, t Tunnel) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM tunnels WHERE provider = ? AND instance_id = ? AND port_name = ?`, t.Provider, t.InstanceID, t.PortName)
	return err
}

// ForgetTunnels removes all records of a provider and switches the tunnel
// off everywhere.
func (s *Store) ForgetTunnels(ctx context.Context, provider string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM tunnels WHERE provider = ?`, provider); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE instances SET tunnel = 0`); err != nil {
		return err
	}
	return tx.Commit()
}
