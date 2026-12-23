// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

// Leaderboards. The game counts everything itself and saves it in the
// world's folder; the panel reads those files now and then. Only causes of
// death come from the console, because the files do not have them.

import (
	"context"
	"errors"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/mcstats"
)

const (
	countInterval = 5 * time.Minute
	// countPause is the rest between two files, so that a server with many
	// players does not notice the reading.
	countPause = 50 * time.Millisecond
	// maxCounted players are read per server.
	maxCounted = 2000
)

// HasStats says whether a game keeps numbers about its players that the
// panel can read.
func HasStats(t *templates.Template) bool {
	return t.Worlds != nil && t.Worlds.Edition == "java" && t.Access != nil && t.Access.Format == templates.AccessFormatJava
}

// playerFile is a file about one player.
var playerFile = regexp.MustCompile(`^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.json$`)

// countLoop reads the numbers of running servers every few minutes, and of
// all servers once when the panel starts.
func (m *Manager) countLoop(ctx context.Context) {
	t := time.NewTicker(countInterval)
	defer t.Stop()
	for first := true; ; first = false {
		all, err := m.d.Store.Instances(ctx)
		if err != nil && ctx.Err() == nil {
			m.d.Log.Warn("leaderboards", "err", err)
		}
		for _, in := range all {
			if in.InstallState == store.InstallInstalled && (first || m.isRunning(in.ID)) {
				m.countPlayers(ctx, in.ID)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// countPlayers brings a server's numbers up to date.
func (m *Manager) countPlayers(ctx context.Context, id string) {
	if err := m.CountPlayers(ctx, id); err != nil && ctx.Err() == nil {
		m.d.Log.Debug("leaderboards", "instance", id, "err", err)
	}
}

// CountPlayers reads the files that changed since the last time.
func (m *Manager) CountPlayers(ctx context.Context, id string) error {
	m.counting.Lock() // one server at a time
	defer m.counting.Unlock()
	in, t, err := m.getWithTemplate(ctx, id)
	if err != nil || !HasStats(t) {
		return err
	}
	view, err := m.Settings(ctx, id)
	if err != nil {
		return err
	}
	world := path.Join(t.Worlds.Dir, templates.Format(view.Values[t.Worlds.Setting]))
	statFiles, err := m.playerFiles(ctx, id, world, "stats")
	if err != nil {
		return err
	}
	advFiles, err := m.playerFiles(ctx, id, world, "advancements")
	if err != nil {
		return err
	}
	if len(statFiles) == 0 {
		return nil // no world yet, or nobody played
	}
	seasons, err := m.d.Store.Seasons(ctx, id)
	if err != nil {
		return err
	}
	season := seasons[0].Number
	if err := m.d.Store.SetSeasonWorld(ctx, id, season, world); err != nil {
		return err
	}
	have, err := m.d.Store.PlayerStats(ctx, id, season, world)
	if err != nil {
		return err
	}
	old := map[string]store.PlayerStats{}
	for _, p := range have {
		old[p.AccountID] = p
	}
	var names map[string]string
	for acct, f := range statFiles {
		p := old[acct]
		adv, hasAdv := advFiles[acct]
		if p.StatsTime == f.at && (!hasAdv || p.FirstsTime == adv.at) {
			continue
		}
		if names == nil {
			names = m.accountNames(ctx, in)
		}
		if n := names[acct]; n != "" {
			p.Name = n
		}
		if p.Name == "" {
			continue // a player the server forgot
		}
		p.AccountID, p.UpdatedAt = acct, time.Now()
		if p.StatsTime != f.at {
			b, _, err := m.readFile(ctx, id, f.path)
			if err != nil {
				return err
			}
			c, err := mcstats.Counts(b)
			if err != nil {
				m.d.Log.Debug("cannot read a player's numbers", "instance", id, "file", f.path, "err", err)
				continue // being written, or broken; tried again next time
			}
			if n, ok := p.Counts[mcstats.Advancements]; ok {
				c[mcstats.Advancements] = n
			}
			p.Counts, p.StatsTime = c, f.at
		}
		if hasAdv && p.FirstsTime != adv.at {
			b, _, err := m.readFile(ctx, id, adv.path)
			if err != nil {
				return err
			}
			if n, firsts, err := mcstats.Firsts(b); err == nil {
				p.Counts[mcstats.Advancements] = n
				p.Firsts, p.FirstsTime = firsts, adv.at
			}
		}
		if p.Firsts == nil {
			p.Firsts = map[string]int64{}
		}
		if err := m.d.Store.SavePlayerStats(ctx, id, season, world, p); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(countPause):
		}
	}
	return nil
}

type countedFile struct {
	path string
	at   int64
}

// playerFiles finds a world's files of a kind, by account. Minecraft 26.1
// moved them from the world's folder into "players".
func (m *Manager) playerFiles(ctx context.Context, id, world, kind string) (map[string]countedFile, error) {
	out := map[string]countedFile{}
	for _, dir := range []string{path.Join(world, "players", kind), path.Join(world, kind)} {
		list, err := m.ListFiles(ctx, id, dir)
		if errors.Is(err, ErrFileMissing) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, f := range list {
			g := playerFile.FindStringSubmatch(f.Name)
			if g == nil || f.IsDir || len(out) >= maxCounted {
				continue
			}
			if at := f.ModTime.Unix(); out[g[1]].at < at {
				out[g[1]] = countedFile{f.Path, at}
			}
		}
	}
	return out, nil
}

// accountNames maps the accounts a server knows to names.
func (m *Manager) accountNames(ctx context.Context, in store.Instance) map[string]string {
	out := map[string]string{}
	if seen, err := m.d.Store.SeenPlayers(ctx, in.ID, maxCounted); err == nil {
		for _, s := range seen {
			if s.AccountID != "" && out[s.AccountID] == "" {
				out[s.AccountID] = s.Name
			}
		}
	}
	var known []javaPlayer
	if err := m.readJSONList(ctx, in.ID, userCache, &known); err == nil {
		for _, k := range known {
			out[strings.ToLower(k.str("uuid"))] = k.str("name")
		}
	}
	return out
}

// noteDeath records a death the console tells about.
func (m *Manager) noteDeath(ctx context.Context, id, line string, at time.Time) {
	name, cause := mcstats.Death(line)
	if name == "" {
		return
	}
	if err := m.d.Store.PlayerDied(ctx, id, name, cause, at); err != nil {
		m.d.Log.Debug("record death", "instance", id, "err", err)
	}
}
