// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Install states.
const (
	InstallNew       = "new"
	Installing       = "installing"
	InstallFailed    = "install_failed"
	InstallInstalled = "installed"
)

// Instance is a stored game server instance.
type Instance struct {
	ID           string
	Name         string
	TemplateID   string
	NodeID       string
	Settings     map[string]any
	Install      map[string]string
	SecretsEnc   []byte
	InstallState string
	InstallError string
	WantRunning  bool
	Autostart    bool
	// RestartOnCrash restarts the server after a crash, with a growing delay.
	RestartOnCrash bool
	// CrashLoopAt is set when the server crashed too often to restart it.
	CrashLoopAt *time.Time
	// BackupKeepLast and BackupKeepDaily are the backup retention policy.
	BackupKeepLast  int
	BackupKeepDaily int
	// AutoForward asks the home router to forward the public ports.
	AutoForward bool
	// StopWhenEmpty is how many minutes without players stop the server;
	// 0 is never. WakeOnJoin starts it again when a player joins, and
	// Asleep says that the panel waits for one now.
	StopWhenEmpty int
	WakeOnJoin    bool
	// CompressedMemory lets the system compress memory the game does not use.
	CompressedMemory bool
	// HomeAccess lets the game reach the home network, past the fence.
	HomeAccess bool
	// Tunnel lets players join through the tunnel provider. TunnelReal
	// passes on their real addresses, TunnelGeyser also lets Bedrock players
	// in that way; both stop direct joins of those players.
	Tunnel       bool
	TunnelReal   bool
	TunnelGeyser bool
	// Maintenance lets only administrators start the server.
	Maintenance    bool
	Asleep         bool
	EULAAcceptedAt *time.Time
	EULAAcceptedBy string
	InstalledAt    *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Ports          []Port
}

// Port is an instance port.
type Port struct {
	Name     string
	Protocol string
	Port     int
	Public   bool
	// Note says why it is not the game's standard port, or is empty.
	Note string
}

const instanceCols = `id, name, template_id, node_id, settings, install, secrets_enc, install_state, install_error,
	want_running, autostart, eula_accepted_at, eula_accepted_by, installed_at, created_at, updated_at,
	restart_on_crash, crash_loop_at, backup_keep_last, backup_keep_daily, auto_forward,
	stop_when_empty, wake_on_join, asleep, maintenance, compressed_memory, home_access, tunnel, tunnel_real, tunnel_geyser`

func unixPtr(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.Unix(v.Int64, 0)
	return &t
}

func scanInstance(row interface{ Scan(...any) error }) (Instance, error) {
	var (
		in                  Instance
		settings, install   string
		want, auto, restart int
		eulaAt, installedAt sql.NullInt64
		crashLoop           sql.NullInt64
		created, updated    int64
	)
	err := row.Scan(&in.ID, &in.Name, &in.TemplateID, &in.NodeID, &settings, &install, &in.SecretsEnc,
		&in.InstallState, &in.InstallError, &want, &auto, &eulaAt, &in.EULAAcceptedBy, &installedAt, &created, &updated,
		&restart, &crashLoop, &in.BackupKeepLast, &in.BackupKeepDaily, &in.AutoForward,
		&in.StopWhenEmpty, &in.WakeOnJoin, &in.Asleep, &in.Maintenance, &in.CompressedMemory, &in.HomeAccess, &in.Tunnel, &in.TunnelReal, &in.TunnelGeyser)
	if errors.Is(err, sql.ErrNoRows) {
		return in, ErrNotFound
	}
	if err != nil {
		return in, err
	}
	in.WantRunning, in.Autostart, in.RestartOnCrash = want == 1, auto == 1, restart == 1
	in.CrashLoopAt = unixPtr(crashLoop)
	in.EULAAcceptedAt, in.InstalledAt = unixPtr(eulaAt), unixPtr(installedAt)
	in.CreatedAt, in.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
	if err := json.Unmarshal([]byte(settings), &in.Settings); err != nil {
		return in, fmt.Errorf("instance %s settings: %w", in.ID, err)
	}
	if err := json.Unmarshal([]byte(install), &in.Install); err != nil {
		return in, fmt.Errorf("instance %s install: %w", in.ID, err)
	}
	if in.Settings == nil {
		in.Settings = map[string]any{}
	}
	if in.Install == nil {
		in.Install = map[string]string{}
	}
	return in, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func timePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

// ErrPortInUse is returned when a public port is taken by another instance.
var ErrPortInUse = say.New("port is used by another instance")

// CreateInstance stores a new instance with its ports.
func (s *Store) CreateInstance(ctx context.Context, in Instance) error {
	settings, err := json.Marshal(in.Settings)
	if err != nil {
		return err
	}
	install, err := json.Marshal(in.Install)
	if err != nil {
		return err
	}
	now := s.now()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `INSERT INTO instances (`+instanceCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.ID, in.Name, in.TemplateID, in.NodeID, string(settings), string(install), in.SecretsEnc,
		in.InstallState, in.InstallError, b2i(in.WantRunning), b2i(in.Autostart), timePtr(in.EULAAcceptedAt),
		in.EULAAcceptedBy, timePtr(in.InstalledAt), now, now, b2i(in.RestartOnCrash), timePtr(in.CrashLoopAt),
		max(in.BackupKeepLast, 1), max(in.BackupKeepDaily, 0), b2i(in.AutoForward),
		in.StopWhenEmpty, b2i(in.WakeOnJoin), b2i(in.Asleep), b2i(in.Maintenance), b2i(in.CompressedMemory), b2i(in.HomeAccess), b2i(in.Tunnel), b2i(in.TunnelReal), b2i(in.TunnelGeyser))
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConflict
		}
		return err
	}
	if err := insertPorts(ctx, tx, in.ID, in.Ports); err != nil {
		return err
	}
	return tx.Commit()
}

func insertPorts(ctx context.Context, tx *sql.Tx, id string, ports []Port) error {
	for _, p := range ports {
		_, err := tx.ExecContext(ctx, `INSERT INTO instance_ports (instance_id, name, protocol, port, public, note) VALUES (?, ?, ?, ?, ?, ?)`,
			id, p.Name, p.Protocol, p.Port, b2i(p.Public), p.Note)
		if err != nil {
			if isUniqueViolation(err) {
				return fmt.Errorf("%s port %d/%s: %w", p.Name, p.Port, p.Protocol, ErrPortInUse)
			}
			return err
		}
	}
	return nil
}

// SetPorts replaces an instance's ports.
func (s *Store) SetPorts(ctx context.Context, id string, ports []Port) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM instance_ports WHERE instance_id = ?`, id); err != nil {
		return err
	}
	if err := insertPorts(ctx, tx, id, ports); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE instances SET updated_at = ? WHERE id = ?`, s.now(), id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) loadPorts(ctx context.Context, ins []*Instance) error {
	if len(ins) == 0 {
		return nil
	}
	byID := map[string]*Instance{}
	for _, in := range ins {
		byID[in.ID] = in
		in.Ports = nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT instance_id, name, protocol, port, public, note FROM instance_ports ORDER BY instance_id, rowid`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var p Port
		var pub int
		if err := rows.Scan(&id, &p.Name, &p.Protocol, &p.Port, &pub, &p.Note); err != nil {
			return err
		}
		p.Public = pub == 1
		if in := byID[id]; in != nil {
			in.Ports = append(in.Ports, p)
		}
	}
	return rows.Err()
}

// Instance returns one instance with its ports.
func (s *Store) Instance(ctx context.Context, id string) (Instance, error) {
	in, err := scanInstance(s.DB.QueryRowContext(ctx, `SELECT `+instanceCols+` FROM instances WHERE id = ?`, id))
	if err != nil {
		return in, err
	}
	err = s.loadPorts(ctx, []*Instance{&in})
	return in, err
}

// Instances returns all instances, by name.
func (s *Store) Instances(ctx context.Context) ([]Instance, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+instanceCols+` FROM instances ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Instance
	for rows.Next() {
		in, err := scanInstance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ptrs := make([]*Instance, len(out))
	for i := range out {
		ptrs[i] = &out[i]
	}
	return out, s.loadPorts(ctx, ptrs)
}

// PublicPorts returns every published port, for conflict checks.
func (s *Store) PublicPorts(ctx context.Context) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT instance_id, protocol, port FROM instance_ports WHERE public = 1`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, proto string
		var port int
		if err := rows.Scan(&id, &proto, &port); err != nil {
			return nil, err
		}
		out[fmt.Sprintf("%d/%s", port, proto)] = id
	}
	return out, rows.Err()
}

func (s *Store) update(ctx context.Context, id, set string, args ...any) error {
	args = append(args, s.now(), id)
	res, err := s.DB.ExecContext(ctx, `UPDATE instances SET `+set+`, updated_at = ? WHERE id = ?`, args...) //nolint:gosec // set is a constant from this file
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RenameInstance changes the display name.
func (s *Store) RenameInstance(ctx context.Context, id, name string) error {
	return s.update(ctx, id, `name = ?`, name)
}

// SetAutostart changes whether the instance starts with the panel.
func (s *Store) SetAutostart(ctx context.Context, id string, on bool) error {
	return s.update(ctx, id, `autostart = ?`, b2i(on))
}

// SetRestartOnCrash changes whether a crashed server is restarted.
func (s *Store) SetRestartOnCrash(ctx context.Context, id string, on bool) error {
	return s.update(ctx, id, `restart_on_crash = ?`, b2i(on))
}

// SetBackupRetention changes how many backups are kept.
func (s *Store) SetBackupRetention(ctx context.Context, id string, keepLast, keepDaily int) error {
	return s.update(ctx, id, `backup_keep_last = ?, backup_keep_daily = ?`, keepLast, keepDaily)
}

// SetCrashLoop marks the server as crashing too often (nil clears it).
func (s *Store) SetCrashLoop(ctx context.Context, id string, at *time.Time) error {
	return s.update(ctx, id, `crash_loop_at = ?`, timePtr(at))
}

// SetSettings stores setting values.
func (s *Store) SetSettings(ctx context.Context, id string, settings map[string]any) error {
	b, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	return s.update(ctx, id, `settings = ?`, string(b))
}

// SetInstallState records install progress.
func (s *Store) SetInstallState(ctx context.Context, id, state, errMsg string) error {
	return s.update(ctx, id, `install_state = ?, install_error = ?`, state, errMsg)
}

// SetInstalled records a finished install.
func (s *Store) SetInstalled(ctx context.Context, id string, result map[string]string) error {
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return s.update(ctx, id, `install_state = ?, install_error = '', install = ?, installed_at = ?`, InstallInstalled, string(b), s.now())
}

// SetWantRunning records whether the admin wants the instance running.
func (s *Store) SetWantRunning(ctx context.Context, id string, want bool) error {
	return s.update(ctx, id, `want_running = ?`, b2i(want))
}

// AcceptEULA records who accepted the game's licence.
func (s *Store) AcceptEULA(ctx context.Context, id, username string) error {
	return s.update(ctx, id, `eula_accepted_at = ?, eula_accepted_by = ?`, s.now(), username)
}

// SetSecrets stores the encrypted secrets.
func (s *Store) SetSecrets(ctx context.Context, id string, enc []byte) error {
	return s.update(ctx, id, `secrets_enc = ?`, enc)
}

// ResetInterruptedInstalls cleans up installs that were running when the
// panel stopped: a first install is marked failed, an update falls back to
// the previous install. It returns how many there were.
func (s *Store) ResetInterruptedInstalls(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE instances
		SET install_state = CASE WHEN installed_at IS NULL THEN ? ELSE ? END, install_error = ?, updated_at = ?
		WHERE install_state = ?`,
		InstallFailed, InstallInstalled, "The panel stopped while installing. Run the install again.", s.now(), Installing)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteInstance removes an instance and everything that belongs to it.
func (s *Store) DeleteInstance(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM instances WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- metrics ----

// MetricPoint is one aggregated sample.
type MetricPoint struct {
	TS         int64
	CPUAvg     float64
	CPUMax     float64
	MemAvg     int64
	MemMax     int64
	PlayersMax *int64
}

// AddMinuteMetrics stores per-minute samples.
func (s *Store) AddMinuteMetrics(ctx context.Context, id string, pts []MetricPoint) error {
	for _, p := range pts {
		_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO metrics_1m (instance_id, ts, cpu_avg, cpu_max, mem_avg, mem_max, players_max)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id, p.TS, p.CPUAvg, p.CPUMax, p.MemAvg, p.MemMax, p.PlayersMax)
		if err != nil {
			if isForeignKeyViolation(err) {
				return nil // instance was deleted meanwhile
			}
			return err
		}
	}
	return nil
}

func isForeignKeyViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

// Metrics returns points between from and to (unix seconds), from the
// per-minute table or, with hourly, the per-hour table.
func (s *Store) Metrics(ctx context.Context, id string, from, to int64, hourly bool) ([]MetricPoint, error) {
	table := "metrics_1m"
	if hourly {
		table = "metrics_1h"
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT ts, cpu_avg, cpu_max, mem_avg, mem_max, players_max FROM `+table+`
		WHERE instance_id = ? AND ts >= ? AND ts <= ? ORDER BY ts`, id, from, to)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []MetricPoint
	for rows.Next() {
		var p MetricPoint
		var pl sql.NullInt64
		if err := rows.Scan(&p.TS, &p.CPUAvg, &p.CPUMax, &p.MemAvg, &p.MemMax, &pl); err != nil {
			return nil, err
		}
		if pl.Valid {
			v := pl.Int64
			p.PlayersMax = &v
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// RollupMetrics aggregates finished hours into metrics_1h and deletes old
// rows: per-minute after 7 days, per-hour after 90 days.
func (s *Store) RollupMetrics(ctx context.Context, now time.Time) error {
	hour := now.Truncate(time.Hour).Unix()
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO metrics_1h (instance_id, ts, cpu_avg, cpu_max, mem_avg, mem_max, players_max)
		SELECT instance_id, (ts / 3600) * 3600 AS h, AVG(cpu_avg), MAX(cpu_max), CAST(AVG(mem_avg) AS INTEGER), MAX(mem_max), MAX(players_max)
		FROM metrics_1m WHERE ts >= ? AND ts < ? GROUP BY instance_id, h`, hour-2*3600, hour)
	if err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM metrics_1m WHERE ts < ?`, now.Add(-7*24*time.Hour).Unix()); err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM metrics_1h WHERE ts < ?`, now.Add(-90*24*time.Hour).Unix())
	return err
}
