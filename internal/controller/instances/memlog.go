// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
)

// memBucket adds up a server's memory use for ten minutes.
type memBucket struct {
	u           store.MemoryUse
	n           int64
	own, cache  float64
	stalledFrom *uint64
}

func more(p **int64, v uint64) {
	x := int64(v) //nolint:gosec // memory and times fit
	if *p == nil || **p < x {
		*p = &x
	}
}

func plus(p **int64, v uint64) {
	x := int64(v) //nolint:gosec // small
	if *p != nil {
		x += **p
	}
	*p = &x
}

// java adds what Java said; it is told only once, so every reading counts.
func (b *memBucket) java(j *agentv1.JavaMemory) {
	if j == nil {
		return
	}
	plus(&b.u.GCCount, uint64(j.GetCount()))
	plus(&b.u.GCPaused, uint64(j.GetPausedMs()))
	more(&b.u.GCWorst, uint64(j.GetLongestMs()))
	if v := int64(j.GetLowBytes()); v > 0 && (b.u.HeapLow == nil || v < *b.u.HeapLow) { //nolint:gosec // memory fits
		b.u.HeapLow = &v
	}
	for p, v := range map[**int64]uint64{&b.u.HeapHigh: j.GetHighBytes(), &b.u.HeapNeed: j.GetNeedBytes(), &b.u.HeapSize: j.GetSizeBytes()} {
		if v > 0 {
			more(p, v)
		}
	}
}

// add takes a reading. It stands for the time until the next one.
func (b *memBucket) add(s *agentv1.InstanceStats, ready bool, players *int) {
	const seconds = int64(historyEvery * statsInterval / time.Second)
	b.n++
	b.own += float64(s.GetOwnBytes())
	b.cache += float64(s.GetCacheBytes())
	b.u.OwnMax = max(b.u.OwnMax, int64(s.GetOwnBytes()))       //nolint:gosec // memory fits
	b.u.Limit = max(b.u.Limit, int64(s.GetMemoryLimitBytes())) //nolint:gosec // memory fits
	b.u.Seconds += seconds
	if ready {
		b.u.ReadyS += seconds
	}
	if players != nil {
		more(&b.u.PlayersMax, uint64(max(*players, 0))) //nolint:gosec // not negative
		if *players > 0 {
			b.u.PlayedS += seconds
		}
	}
	if s.SwapBytes != nil {
		more(&b.u.SwapMax, s.GetSwapBytes())
	}
	if s.StalledUs != nil {
		now := s.GetStalledUs()
		if b.stalledFrom == nil || now < *b.stalledFrom {
			b.stalledFrom = &now
		}
		ms := int64((now - *b.stalledFrom) / 1000) //nolint:gosec // small
		b.u.StalledMs = &ms
	}
}

// empty means that nothing was learned: the server stopped right after the
// ten minutes began, before the first reading.
func (b *memBucket) empty() bool { return b.n == 0 && b.u.GCCount == nil }

func (b *memBucket) done() store.MemoryUse {
	if b.n > 0 {
		b.u.OwnAvg, b.u.CacheAvg = int64(b.own/float64(b.n)), int64(b.cache/float64(b.n))
	}
	return b.u
}

// memorySetup names what a server's need depends on. When it changes, what
// was learned no longer counts.
func memorySetup(in store.Instance, t *templates.Template) string {
	parts := []string{in.TemplateID, in.Install["flavor"], in.Install["version"], in.Install[installKeyModpack]}
	set := t.WithDefaults(in.Settings)
	for _, k := range t.Runtime.Memory.Relearn {
		parts = append(parts, k+"="+fmt.Sprint(set[k]))
	}
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:6])
}

// MemorySetup names what a server's need for memory depends on. It reads the
// database, so not under m.mu.
func (m *Manager) MemorySetup(ctx context.Context, id string) string {
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil {
		return ""
	}
	return memorySetup(in, t)
}

func (m *Manager) storeMemory(ctx context.Context, id string, b *memBucket, outOfMemory bool) {
	if !outOfMemory && (b == nil || b.empty()) {
		return
	}
	if b == nil {
		b = &memBucket{u: store.MemoryUse{TS: m.memorySlot(time.Now())}}
	}
	u := b.done()
	u.Span = store.MemorySpan
	u.Setup = b.u.Setup
	if u.Setup == "" {
		u.Setup = m.MemorySetup(ctx, id)
	}
	if outOfMemory {
		u.OutOfMemory = 1
	}
	if err := m.d.Store.AddMemoryUse(ctx, id, u); err != nil {
		m.d.Log.Warn("store memory use", "instance", id, "err", err)
	}
	l := m.get(id)
	m.mu.Lock()
	l.advice = nil // there is something new to go by
	m.mu.Unlock()
}

func memorySlot(t time.Time) int64 { return t.Unix() / store.MemorySpan * store.MemorySpan }

// memorySlot is when the record that t belongs to began.
func (m *Manager) memorySlot(t time.Time) int64 {
	if n := int64(m.d.MemoryStretch / time.Second); n > 0 {
		return t.Unix() / n * n
	}
	return memorySlot(t)
}
