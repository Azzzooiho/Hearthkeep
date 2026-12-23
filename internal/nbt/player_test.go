// SPDX-License-Identifier: AGPL-3.0-or-later

package nbt

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"testing"
)

func double(b *w, v uint64) { b.Write(binary.BigEndian.AppendUint64(nil, v)) }

func TestMovePlayer(t *testing.T) {
	b := &w{o: binary.BigEndian}
	b.tag(10, "")
	b.tag(3, "XpLevel").i(30)
	b.tag(9, "Pos").WriteByte(6)
	b.i(3)
	for range 3 {
		double(b, 0x40c3880000000000) // 10000
	}
	b.tag(9, "Inventory").WriteByte(10)
	b.i(1)
	b.tag(8, "id").s("minecraft:diamond")
	b.tag(3, "SpawnX").i(5) // inside an item: not a place
	b.WriteByte(0)
	b.tag(8, "Dimension").s("minecraft:the_nether")
	b.tag(10, "respawn").tag(11, "pos").i(3)
	b.i(1)
	b.i(2)
	b.i(3)
	b.WriteByte(0)
	b.tag(12, "longs").i(1)
	double(b, 7)
	b.WriteByte(0)

	at := [3]float64{8.5, 70, -7.5}
	got, err := MovePlayer(gz(b.Bytes()), &at)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	root, err := read(zr, binary.BigEndian)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"Dimension", "respawn"} {
		if _, ok := root[gone]; ok {
			t.Errorf("%s is still there", gone)
		}
	}
	if root["XpLevel"] != int64(30) {
		t.Errorf("experience: %v", root["XpLevel"])
	}
	inv, _ := root["Inventory"].([]any)
	if len(inv) != 1 {
		t.Fatalf("inventory: %v", root["Inventory"])
	}
	if item, _ := inv[0].(map[string]any); item["id"] != "minecraft:diamond" || item["SpawnX"] != int64(5) {
		t.Errorf("item: %v", inv[0])
	}
	if !bytes.Contains(unzip(t, got), append([]byte{9, 0, 3, 'P', 'o', 's', 6, 0, 0, 0, 3}, 0x40, 0x21, 0, 0, 0, 0, 0, 0)) {
		t.Error("the player does not start at the spawn")
	}
	// Moving again changes nothing more, and broken files are refused.
	again, err := MovePlayer(got, &at)
	if err != nil || !bytes.Equal(unzip(t, again), unzip(t, got)) {
		t.Errorf("moved twice: %v", err)
	}
	raw := b.Bytes()
	for n := range len(raw) - 1 {
		if out, err := MovePlayer(gz(raw[:n]), nil); err == nil {
			t.Fatalf("a file cut at %d was accepted: %x", n, out)
		}
	}
}

func unzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err := out.ReadFrom(zr); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestSpawn(t *testing.T) {
	old := &w{o: binary.BigEndian}
	old.tag(10, "").tag(10, "Data").tag(3, "SpawnX").i(16)
	old.tag(3, "SpawnY").i(64)
	old.tag(3, "SpawnZ").i(0xfffffff0)
	old.Write([]byte{0, 0})
	now := &w{o: binary.BigEndian}
	now.tag(10, "").tag(10, "Data").tag(10, "spawn").tag(11, "pos").i(3)
	now.i(16)
	now.i(64)
	now.i(0xfffffff0)
	now.Write([]byte{0, 0, 0})
	for _, b := range [][]byte{old.Bytes(), now.Bytes()} {
		if at, ok := Spawn(gz(b)); !ok || at != [3]float64{16.5, 64, -15.5} {
			t.Errorf("%v %v", at, ok)
		}
	}
	if _, ok := Spawn(gz([]byte{10, 0, 0, 0})); ok {
		t.Error("a world without a spawn")
	}
}
