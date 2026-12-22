// SPDX-License-Identifier: AGPL-3.0-or-later

package nbt

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"testing"
)

type w struct {
	bytes.Buffer
	o binary.AppendByteOrder
}

func (b *w) tag(kind byte, name string) *w {
	b.WriteByte(kind)
	b.s(name)
	return b
}
func (b *w) s(s string) { b.Write(b.o.AppendUint16(nil, uint16(len(s)))); b.WriteString(s) }
func (b *w) i(n uint32) { b.Write(b.o.AppendUint32(nil, n)) }

func gz(b []byte) []byte {
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	_, _ = zw.Write(b)
	_ = zw.Close()
	return out.Bytes()
}

func TestJava(t *testing.T) {
	b := &w{o: binary.BigEndian}
	b.tag(10, "").tag(10, "Data")
	b.tag(11, "ints").i(2)
	b.i(1)
	b.i(2)
	b.tag(12, "longs").i(1)
	b.i(0)
	b.i(0)
	b.tag(8, "LevelName").s("My World")
	b.tag(10, "Version").tag(8, "Name").s("1.21.4")
	b.Write([]byte{0, 0, 0})
	got, err := Level(gz(b.Bytes()))
	if err != nil || got != (World{"My World", "1.21.4"}) {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := Level(gz(b.Bytes()[:30])); err == nil {
		t.Fatal("a cut-off file was accepted")
	}
}

func TestBedrock(t *testing.T) {
	b := &w{o: binary.LittleEndian}
	b.tag(10, "").tag(8, "LevelName").s("Île")
	b.tag(9, "lastOpenedWithVersion").WriteByte(3)
	b.i(5)
	for _, n := range []uint32{1, 21, 50, 7, 0} {
		b.i(n)
	}
	b.WriteByte(0)
	data := binary.LittleEndian.AppendUint32(nil, 10)
	data = binary.LittleEndian.AppendUint32(data, uint32(b.Len()))
	got, err := Level(append(data, b.Bytes()...))
	if err != nil || got != (World{"Île", "1.21.50.7"}) {
		t.Fatalf("%+v %v", got, err)
	}
}

func FuzzLevel(f *testing.F) {
	f.Add([]byte{0x1f, 0x8b, 8})
	f.Add([]byte{10, 0, 0, 0, 4, 0, 0, 0, 10, 0, 0, 0})
	f.Fuzz(func(_ *testing.T, b []byte) { _, _ = Level(b) })
}
