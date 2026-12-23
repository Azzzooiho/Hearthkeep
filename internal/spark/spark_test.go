// SPDX-License-Identifier: AGPL-3.0-or-later

package spark

import (
	"os"
	"testing"
)

// cows is a real profile: Paper 26.4.1 with 149 cows in one chunk.
func cows(t testing.TB) []byte {
	b, err := os.ReadFile("testdata/cows.sparkprofile")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParse(t *testing.T) {
	p, err := Parse(cows(t))
	if err != nil {
		t.Fatal(err)
	}
	if p.Ticks != 400 || p.TPS < 19.9 || p.MSPT.Median < 1 || p.MSPT.P95 < p.MSPT.Median || p.Entities != 189 {
		t.Errorf("numbers: %+v", p)
	}
	if p.HeapMax < 1<<30 || p.HeapUsed <= 0 || p.CPUSystem <= 0 || p.MemoryTotal < 1<<30 || p.GCShare <= 0 || p.GCShare > .1 {
		t.Errorf("machine: heap %d of %d, cpu %v %v, memory %d of %d, gc %v", p.HeapUsed, p.HeapMax, p.CPUProcess, p.CPUSystem, p.MemoryUsed, p.MemoryTotal, p.GCShare)
	}
	if len(p.Chunks) == 0 || p.Chunks[0].World != "world" || p.Chunks[0].Entities["cow"] != 149 {
		t.Errorf("chunks: %+v", p.Chunks)
	}
	if len(p.Threads) != 1 || p.Threads[0].Name != "Server thread" || p.Threads[0].Time < 19000 || len(p.Threads[0].Roots) == 0 {
		t.Errorf("threads: %d", len(p.Threads))
	}
}

func FuzzParse(f *testing.F) {
	f.Add(cows(f))
	f.Add([]byte{})
	f.Fuzz(func(_ *testing.T, b []byte) { _, _ = Parse(b) })
}
