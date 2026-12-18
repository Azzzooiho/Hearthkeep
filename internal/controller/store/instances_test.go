// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func testInstance(id string, port int) Instance {
	return Instance{
		ID: id, Name: "Server " + id, TemplateID: "minecraft-java", NodeID: "local",
		Settings:     map[string]any{"memory": float64(2048), "flavor": "paper"},
		Install:      map[string]string{},
		InstallState: InstallNew,
		Ports: []Port{
			{Name: "game", Protocol: "tcp", Port: port, Public: true},
			{Name: "rcon", Protocol: "tcp", Port: 25575, Public: false},
		},
	}
}

func TestInstanceCRUD(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if err := s.CreateInstance(ctx, testInstance("aaaa1111", 25565)); err != nil {
		t.Fatal(err)
	}
	// A second instance can reuse the private RCON port but not the public one.
	err := s.CreateInstance(ctx, testInstance("bbbb2222", 25565))
	if !errors.Is(err, ErrPortInUse) {
		t.Fatalf("want ErrPortInUse, got %v", err)
	}
	if _, err := s.Instance(ctx, "bbbb2222"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("failed create must not leave a row: %v", err)
	}
	if err := s.CreateInstance(ctx, testInstance("bbbb2222", 25566)); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateInstance(ctx, testInstance("bbbb2222", 25567)); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate id: want ErrConflict, got %v", err)
	}

	in, err := s.Instance(ctx, "aaaa1111")
	if err != nil {
		t.Fatal(err)
	}
	if in.Name != "Server aaaa1111" || len(in.Ports) != 2 || in.Ports[0].Name != "game" || !in.Ports[0].Public {
		t.Fatalf("unexpected instance: %+v", in)
	}
	if in.Settings["flavor"] != "paper" {
		t.Fatalf("settings not stored: %v", in.Settings)
	}

	pub, err := s.PublicPorts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pub["25565/tcp"] != "aaaa1111" || pub["25566/tcp"] != "bbbb2222" || len(pub) != 2 {
		t.Fatalf("public ports: %v", pub)
	}

	if err := s.SetInstalled(ctx, "aaaa1111", map[string]string{"java": "21"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AcceptEULA(ctx, "aaaa1111", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWantRunning(ctx, "aaaa1111", true); err != nil {
		t.Fatal(err)
	}
	in, _ = s.Instance(ctx, "aaaa1111")
	if in.InstallState != InstallInstalled || in.Install["java"] != "21" || in.InstalledAt == nil ||
		in.EULAAcceptedAt == nil || in.EULAAcceptedBy != "admin" || !in.WantRunning {
		t.Fatalf("updates not stored: %+v", in)
	}

	// Moving a port onto another instance's public port fails.
	err = s.SetPorts(ctx, "bbbb2222", []Port{{Name: "game", Protocol: "tcp", Port: 25565, Public: true}})
	if !errors.Is(err, ErrPortInUse) {
		t.Fatalf("want ErrPortInUse, got %v", err)
	}

	all, err := s.Instances(ctx)
	if err != nil || len(all) != 2 {
		t.Fatalf("list: %v %d", err, len(all))
	}
	if err := s.DeleteInstance(ctx, "aaaa1111"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteInstance(ctx, "aaaa1111"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	pub, _ = s.PublicPorts(ctx)
	if _, ok := pub["25565/tcp"]; ok {
		t.Fatal("ports of a deleted instance must be freed")
	}
	if err := s.RenameInstance(ctx, "missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rename missing: %v", err)
	}
}

func TestResetInterruptedInstalls(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for i, id := range []string{"first111", "update22"} {
		if err := s.CreateInstance(ctx, testInstance(id, 30000+i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetInstalled(ctx, "update22", map[string]string{"java": "21"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first111", "update22"} {
		if err := s.SetInstallState(ctx, id, Installing, ""); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.ResetInterruptedInstalls(ctx)
	if err != nil || n != 2 {
		t.Fatalf("reset: %d %v", n, err)
	}
	a, _ := s.Instance(ctx, "first111")
	b, _ := s.Instance(ctx, "update22")
	if a.InstallState != InstallFailed {
		t.Errorf("first install: want failed, got %s", a.InstallState)
	}
	if b.InstallState != InstallInstalled || b.Install["java"] != "21" {
		t.Errorf("update: want the previous install kept, got %s %v", b.InstallState, b.Install)
	}
}

func TestMetricsRollup(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if err := s.CreateInstance(ctx, testInstance("metrics1", 25565)); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 12, 30, 0, 0, time.UTC)
	hour := now.Truncate(time.Hour).Add(-time.Hour) // 11:00
	three := int64(3)
	pts := []MetricPoint{
		{TS: hour.Unix(), CPUAvg: 10, CPUMax: 20, MemAvg: 100, MemMax: 150},
		{TS: hour.Add(time.Minute).Unix(), CPUAvg: 30, CPUMax: 90, MemAvg: 300, MemMax: 400, PlayersMax: &three},
		// An old point that retention removes.
		{TS: now.Add(-8 * 24 * time.Hour).Unix(), CPUAvg: 1},
	}
	if err := s.AddMinuteMetrics(ctx, "metrics1", pts); err != nil {
		t.Fatal(err)
	}
	// Samples for a deleted instance are ignored, not an error.
	if err := s.AddMinuteMetrics(ctx, "gone0000", pts[:1]); err != nil {
		t.Fatal(err)
	}
	if err := s.RollupMetrics(ctx, now); err != nil {
		t.Fatal(err)
	}
	h, err := s.Metrics(ctx, "metrics1", hour.Unix(), now.Unix(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 1 {
		t.Fatalf("want 1 hourly point, got %d", len(h))
	}
	p := h[0]
	if p.TS != hour.Unix() || p.CPUAvg != 20 || p.CPUMax != 90 || p.MemAvg != 200 || p.MemMax != 400 || p.PlayersMax == nil || *p.PlayersMax != 3 {
		t.Fatalf("hourly point: %+v", p)
	}
	m, _ := s.Metrics(ctx, "metrics1", 0, now.Unix(), false)
	if len(m) != 2 {
		t.Fatalf("want old minute points pruned, have %d", len(m))
	}
}
