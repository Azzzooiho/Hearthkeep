// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"time"
)

// MemoryUse is what a server really used in a stretch of time. Nil values
// were not told by the machine or the game.
type MemoryUse struct {
	TS, Span                   int64
	Seconds, ReadyS, PlayedS   int64
	PlayersMax                 *int64
	Limit                      int64
	OwnAvg, OwnMax, CacheAvg   int64
	SwapMax, StalledMs         *int64
	HeapSize, HeapLow          *int64
	HeapHigh, HeapNeed         *int64
	GCCount, GCPaused, GCWorst *int64
	OutOfMemory                int64
	Setup                      string
}

const memoryUseCols = `ts, span, seconds, ready_s, played_s, players_max, limit_bytes, own_avg, own_max, cache_avg, swap_max, stalled_ms,
	heap_size, heap_low, heap_high, heap_need, gc_count, gc_paused_ms, gc_longest_ms, out_of_memory, setup`

// Memory pieces: ten minutes, and days once they are older than a month.
const (
	MemorySpan = 600
	memoryDay  = 86400
	memoryKeep = 31 * 24 * time.Hour
	memoryAll  = 400 * 24 * time.Hour
)

// how two rows of the same stretch become one.
const memoryMerge = `ON CONFLICT (instance_id, ts, setup) DO UPDATE SET
	own_avg = (own_avg * seconds + excluded.own_avg * excluded.seconds) / MAX(seconds + excluded.seconds, 1),
	cache_avg = (cache_avg * seconds + excluded.cache_avg * excluded.seconds) / MAX(seconds + excluded.seconds, 1),
	seconds = seconds + excluded.seconds, ready_s = ready_s + excluded.ready_s, played_s = played_s + excluded.played_s,
	players_max = MAX(COALESCE(players_max, excluded.players_max), COALESCE(excluded.players_max, players_max)),
	limit_bytes = MAX(limit_bytes, excluded.limit_bytes), own_max = MAX(own_max, excluded.own_max),
	swap_max = MAX(COALESCE(swap_max, excluded.swap_max), COALESCE(excluded.swap_max, swap_max)),
	stalled_ms = COALESCE(stalled_ms + excluded.stalled_ms, stalled_ms, excluded.stalled_ms),
	heap_size = MAX(COALESCE(heap_size, excluded.heap_size), COALESCE(excluded.heap_size, heap_size)),
	heap_low = MIN(COALESCE(heap_low, excluded.heap_low), COALESCE(excluded.heap_low, heap_low)),
	heap_high = MAX(COALESCE(heap_high, excluded.heap_high), COALESCE(excluded.heap_high, heap_high)),
	heap_need = MAX(COALESCE(heap_need, excluded.heap_need), COALESCE(excluded.heap_need, heap_need)),
	gc_count = COALESCE(gc_count + excluded.gc_count, gc_count, excluded.gc_count),
	gc_paused_ms = COALESCE(gc_paused_ms + excluded.gc_paused_ms, gc_paused_ms, excluded.gc_paused_ms),
	gc_longest_ms = MAX(COALESCE(gc_longest_ms, excluded.gc_longest_ms), COALESCE(excluded.gc_longest_ms, gc_longest_ms)),
	out_of_memory = out_of_memory + excluded.out_of_memory`

// AddMemoryUse stores a stretch, together with what is there for it already.
func (s *Store) AddMemoryUse(ctx context.Context, id string, u MemoryUse) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO memory_use (instance_id, `+memoryUseCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) `+memoryMerge,
		id, u.TS, u.Span, u.Seconds, u.ReadyS, u.PlayedS, u.PlayersMax, u.Limit, u.OwnAvg, u.OwnMax, u.CacheAvg, u.SwapMax, u.StalledMs,
		u.HeapSize, u.HeapLow, u.HeapHigh, u.HeapNeed, u.GCCount, u.GCPaused, u.GCWorst, u.OutOfMemory, u.Setup)
	return ignoreDeleted(err)
}

// MemoryUse returns a server's stretches since a time, oldest first.
func (s *Store) MemoryUse(ctx context.Context, id string, since time.Time) ([]MemoryUse, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+memoryUseCols+` FROM memory_use WHERE instance_id = ? AND ts >= ? ORDER BY ts, setup`, id, since.Unix())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []MemoryUse
	for rows.Next() {
		var u MemoryUse
		if err := rows.Scan(&u.TS, &u.Span, &u.Seconds, &u.ReadyS, &u.PlayedS, &u.PlayersMax, &u.Limit, &u.OwnAvg, &u.OwnMax, &u.CacheAvg,
			&u.SwapMax, &u.StalledMs, &u.HeapSize, &u.HeapLow, &u.HeapHigh, &u.HeapNeed, &u.GCCount, &u.GCPaused, &u.GCWorst, &u.OutOfMemory, &u.Setup); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// RollupMemoryUse makes days of what is older than a month, and forgets
// what is older than a year. In a day, heap_low is the highest of its lows:
// the most the server needed at any time of that day.
func (s *Store) RollupMemoryUse(ctx context.Context, now time.Time) error {
	day := now.Add(-memoryKeep).Unix() / memoryDay * memoryDay
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE memory_days AS SELECT instance_id, ts / 86400 * 86400 AS day, 86400 AS span,
			SUM(seconds) AS seconds, SUM(ready_s), SUM(played_s), MAX(players_max), MAX(limit_bytes),
			SUM(own_avg * seconds) / MAX(SUM(seconds), 1), MAX(own_max), SUM(cache_avg * seconds) / MAX(SUM(seconds), 1), MAX(swap_max), SUM(stalled_ms),
			MAX(heap_size), MAX(heap_low), MAX(heap_high), MAX(heap_need), SUM(gc_count), SUM(gc_paused_ms), MAX(gc_longest_ms), SUM(out_of_memory), setup
		FROM memory_use WHERE span < 86400 AND ts < ? GROUP BY instance_id, day, setup`, day); err != nil {
		return err
	}
	for _, q := range []string{
		`DELETE FROM memory_use WHERE span < 86400 AND ts < ?`,
		`INSERT OR REPLACE INTO memory_use (instance_id, ` + memoryUseCols + `) SELECT * FROM memory_days WHERE ? > 0`,
	} {
		if _, err := tx.ExecContext(ctx, q, day); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE memory_days`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM memory_use WHERE ts < ?`, now.Add(-memoryAll).Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// PermissionUse is when someone last used a permission on a server.
type PermissionUse struct {
	UserID     int64
	InstanceID string
	Permission string
	LastDay    time.Time
}

// NotePermission records that someone used a permission today.
func (s *Store) NotePermission(ctx context.Context, userID int64, instanceID, permission string, day int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO permission_use (user_id, instance_id, permission, last_day) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id, instance_id, permission) DO UPDATE SET last_day = excluded.last_day`, userID, instanceID, permission, day)
	return ignoreDeleted(err)
}

// PermissionUses lists what everybody used, and when last.
func (s *Store) PermissionUses(ctx context.Context) ([]PermissionUse, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id, instance_id, permission, last_day FROM permission_use`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []PermissionUse
	for rows.Next() {
		var u PermissionUse
		var day int64
		if err := rows.Scan(&u.UserID, &u.InstanceID, &u.Permission, &day); err != nil {
			return nil, err
		}
		u.LastDay = time.Unix(day*memoryDay, 0)
		out = append(out, u)
	}
	return out, rows.Err()
}

// LastActive returns when each person was last seen: signed in with a
// browser, or did something, also over SFTP.
func (s *Store) LastActive(ctx context.Context) (map[int64]time.Time, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT user_id, MAX(ts) FROM (
			SELECT user_id, last_seen_at AS ts FROM sessions
			UNION ALL SELECT user_id, ts FROM audit_log WHERE user_id IS NOT NULL AND action NOT IN ('auth.login_failed', 'auth.login_throttled')
		) GROUP BY user_id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]time.Time{}
	for rows.Next() {
		var id, ts int64
		if err := rows.Scan(&id, &ts); err != nil {
			return nil, err
		}
		out[id] = time.Unix(ts, 0)
	}
	return out, rows.Err()
}
