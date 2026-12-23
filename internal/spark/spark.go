// SPDX-License-Identifier: AGPL-3.0-or-later

// Package spark reads the profile files of the spark profiler
// (https://spark.lucko.me), which is part of Paper and available for the
// other server types.
//
// The files are protocol buffers. The field numbers were read from spark
// 1.10.191, the version in Paper 26.4.1, on 2026-12-23. Unknown fields are
// skipped, so newer files stay readable as long as spark keeps its format
// compatible.
package spark

import (
	"errors"
	"math"
	"strings"

	"google.golang.org/protobuf/encoding/protowire"
)

// MaxFile is the largest profile that is read. A minute of a busy server
// is well below 1 MB.
const MaxFile = 32 << 20

// ErrFormat means the file is not a profile the panel understands.
var ErrFormat = errors.New("not a spark profile")

// Average sums up a number that changes all the time.
type Average struct{ Mean, Max, Min, Median, P95 float64 }

// Profile is what a profile says, as far as the panel uses it.
type Profile struct {
	Ticks int64
	// TPS is ticks per second and MSPT the milliseconds a tick takes, over
	// the last minute. A tick should take less than 50.
	TPS  float64
	MSPT Average
	// Ping is the players' connection delay in milliseconds; Mean is 0
	// when nobody is online.
	Ping    Average
	Players int64
	// Heap is the memory Java uses for the game.
	HeapUsed, HeapMax int64
	// GCShare is the part of the time the game stood still to tidy its
	// memory (0 to 1), measured since the server started.
	GCShare float64
	// CPUProcess and CPUSystem are the server's own and the whole
	// machine's CPU use in the last minute (0 to 1).
	CPUProcess, CPUSystem float64
	// Physical memory of the machine.
	MemoryUsed, MemoryTotal int64
	Entities                int64
	Chunks                  []Chunk
	// Threads are the watched threads, usually only the server's.
	Threads []Thread
	// Sources says which plugin or mod a class belongs to.
	Sources map[string]string
}

// Chunk is a piece of the world with entities in it.
type Chunk struct {
	World string
	// Region numbers a group of chunks with entities that lie together.
	Region   int
	X, Z     int32
	Entities map[string]int64
}

// Thread is a thread and where it spent its time.
type Thread struct {
	Name string
	// Time is in milliseconds.
	Time  float64
	Nodes []Node
	Roots []int
}

// Node is a method that ran, below the method that called it.
type Node struct {
	Class, Method string
	Time          float64
	Children      []int
}

// fields calls f for every field of a message.
func fields(b []byte, f func(num protowire.Number, v uint64, b []byte) error) error {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return ErrFormat
		}
		b = b[n:]
		var v uint64
		var data []byte
		switch typ {
		case protowire.VarintType:
			v, n = protowire.ConsumeVarint(b)
		case protowire.Fixed64Type:
			v, n = protowire.ConsumeFixed64(b)
		case protowire.Fixed32Type:
			var x uint32
			x, n = protowire.ConsumeFixed32(b)
			v = uint64(x)
		case protowire.BytesType:
			data, n = protowire.ConsumeBytes(b)
		default:
			return ErrFormat
		}
		if n < 0 {
			return ErrFormat
		}
		b = b[n:]
		if err := f(num, v, data); err != nil {
			return err
		}
	}
	return nil
}

func double(v uint64) float64 {
	f := math.Float64frombits(v)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

// Parse reads a profile.
func Parse(b []byte) (*Profile, error) {
	if len(b) == 0 || len(b) > MaxFile {
		return nil, ErrFormat
	}
	p := &Profile{Sources: map[string]string{}}
	hasMeta := false
	err := fields(b, func(num protowire.Number, _ uint64, d []byte) error {
		switch num {
		case 1:
			hasMeta = true
			return p.meta(d)
		case 2:
			t, err := thread(d)
			if err == nil {
				p.Threads = append(p.Threads, t)
			}
			return err
		case 3: // class -> source
			k, v, err := entry(d)
			if err == nil {
				p.Sources[k] = v
			}
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !hasMeta || len(p.Threads) == 0 {
		return nil, ErrFormat
	}
	return p, nil
}

func entry(b []byte) (k, v string, err error) {
	err = fields(b, func(num protowire.Number, _ uint64, d []byte) error {
		switch num {
		case 1:
			k = string(d)
		case 2:
			v = string(d)
		}
		return nil
	})
	return k, v, err
}

func average(b []byte) (a Average, err error) {
	err = fields(b, func(num protowire.Number, v uint64, _ []byte) error {
		if f := [...]*float64{nil, &a.Mean, &a.Max, &a.Min, &a.Median, &a.P95}; num < 6 {
			*f[num] = double(v)
		}
		return nil
	})
	return a, err
}

// sub reads one message field of a message.
func sub(b []byte, want protowire.Number, f func([]byte) error) error {
	return fields(b, func(num protowire.Number, _ uint64, d []byte) error {
		if num == want {
			return f(d)
		}
		return nil
	})
}

func (p *Profile) meta(b []byte) error {
	return fields(b, func(num protowire.Number, v uint64, d []byte) error {
		switch num {
		case 8:
			return p.platform(d)
		case 9:
			return p.system(d)
		case 12:
			p.Ticks = int64(v) //nolint:gosec // a count
		}
		return nil
	})
}

func (p *Profile) platform(b []byte) error {
	return fields(b, func(num protowire.Number, v uint64, d []byte) error {
		switch num {
		case 1:
			return sub(d, 1, func(d []byte) error {
				return fields(d, func(num protowire.Number, v uint64, _ []byte) error {
					switch num {
					case 1:
						p.HeapUsed = int64(v) //nolint:gosec // bytes
					case 4:
						p.HeapMax = int64(v) //nolint:gosec // bytes
					}
					return nil
				})
			})
		case 2:
			return p.gc(d)
		case 4:
			return fields(d, func(num protowire.Number, v uint64, _ []byte) error {
				if num == 1 {
					p.TPS = double(v)
				}
				return nil
			})
		case 5:
			return sub(d, 1, func(d []byte) (err error) { p.MSPT, err = average(d); return err })
		case 6:
			return sub(d, 1, func(d []byte) (err error) { p.Ping, err = average(d); return err })
		case 7:
			p.Players = int64(v) //nolint:gosec // a count
		case 8:
			return p.world(d)
		}
		return nil
	})
}

func (p *Profile) gc(b []byte) error {
	var name string
	var took, every float64
	err := fields(b, func(num protowire.Number, _ uint64, d []byte) error {
		if num == 1 {
			name = string(d)
			return nil
		}
		return fields(d, func(num protowire.Number, v uint64, _ []byte) error {
			switch num {
			case 2:
				took = double(v)
			case 3:
				every = double(v)
			}
			return nil
		})
	})
	// Collectors that work beside the game do not hold it up.
	if every > 0 && !strings.Contains(strings.ToLower(name), "concurrent") && !strings.Contains(name, "Cycles") {
		p.GCShare += took / every
	}
	return err
}

func (p *Profile) system(b []byte) error {
	last := func(b []byte, to *float64) error {
		return fields(b, func(num protowire.Number, v uint64, _ []byte) error {
			if num == 1 {
				*to = double(v)
			}
			return nil
		})
	}
	return fields(b, func(num protowire.Number, _ uint64, d []byte) error {
		switch num {
		case 1:
			return fields(d, func(num protowire.Number, _ uint64, d []byte) error {
				switch num {
				case 2:
					return last(d, &p.CPUProcess)
				case 3:
					return last(d, &p.CPUSystem)
				}
				return nil
			})
		case 2:
			return sub(d, 1, func(d []byte) error {
				return fields(d, func(num protowire.Number, v uint64, _ []byte) error {
					switch num {
					case 1:
						p.MemoryUsed = int64(v) //nolint:gosec // bytes
					case 2:
						p.MemoryTotal = int64(v) //nolint:gosec // bytes
					}
					return nil
				})
			})
		}
		return nil
	})
}

func (p *Profile) world(b []byte) error {
	region := 0
	return fields(b, func(num protowire.Number, v uint64, d []byte) error {
		switch num {
		case 1:
			p.Entities = int64(v) //nolint:gosec // a count
		case 3:
			var name string
			first := len(p.Chunks)
			err := fields(d, func(num protowire.Number, _ uint64, d []byte) error {
				switch num {
				case 1:
					name = string(d)
				case 3:
					region++
					return sub(d, 2, func(d []byte) error {
						c := Chunk{Region: region, Entities: map[string]int64{}}
						err := fields(d, func(num protowire.Number, v uint64, d []byte) error {
							switch num {
							case 1:
								c.X = int32(v) //nolint:gosec // negative numbers are stored this way
							case 2:
								c.Z = int32(v) //nolint:gosec // the same
							case 4:
								return count(d, c.Entities)
							}
							return nil
						})
						p.Chunks = append(p.Chunks, c)
						return err
					})
				}
				return nil
			})
			for i := first; i < len(p.Chunks); i++ {
				p.Chunks[i].World = name
			}
			return err
		}
		return nil
	})
}

func count(b []byte, to map[string]int64) error {
	var k string
	var n int64
	err := fields(b, func(num protowire.Number, v uint64, d []byte) error {
		switch num {
		case 1:
			k = string(d)
		case 2:
			n = int64(v) //nolint:gosec // a count
		}
		return nil
	})
	to[k] += n
	return err
}

// times adds up a list of numbers, one per part of the measured time.
func times(b []byte) (sum float64) {
	for len(b) >= 8 {
		v, n := protowire.ConsumeFixed64(b)
		sum += double(v)
		b = b[n:]
	}
	return sum
}

func refs(b []byte) (out []int, err error) {
	for len(b) > 0 {
		v, n := protowire.ConsumeVarint(b)
		if n < 0 || v > MaxFile {
			return nil, ErrFormat
		}
		out = append(out, int(v)) //nolint:gosec // bounded above
		b = b[n:]
	}
	return out, nil
}

func thread(b []byte) (t Thread, err error) {
	err = fields(b, func(num protowire.Number, _ uint64, d []byte) (err error) {
		switch num {
		case 1:
			t.Name = string(d)
		case 3:
			var n Node
			err = fields(d, func(num protowire.Number, _ uint64, d []byte) (err error) {
				switch num {
				case 3:
					n.Class = string(d)
				case 4:
					n.Method = string(d)
				case 8:
					n.Time = times(d)
				case 9:
					n.Children, err = refs(d)
				}
				return err
			})
			t.Nodes = append(t.Nodes, n)
		case 4:
			t.Time = times(d)
		case 5:
			t.Roots, err = refs(d)
		}
		return err
	})
	if err != nil {
		return t, err
	}
	// spark writes children before their parents. Insisting on that means a
	// broken file cannot send the reader round in circles.
	for i, n := range t.Nodes {
		for _, c := range n.Children {
			if c >= i {
				return t, ErrFormat
			}
		}
	}
	for _, r := range t.Roots {
		if r >= len(t.Nodes) {
			return t, ErrFormat
		}
	}
	return t, nil
}
