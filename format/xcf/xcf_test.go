// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

package xcf_test

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/xcf"
	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// builder makes a file.
type builder struct {
	data    []byte
	version int
	runs    bool // Use the compression.
	random  *rand.Rand
}

// numbers adds numbers with 32 bits.
func (b *builder) numbers(list ...uint32) {
	for _, v := range list {
		b.data = binary.BigEndian.AppendUint32(b.data, v)
	}
}

// place adds a position, and returns the function that sets it to the end of the file.
func (b *builder) place() (set func()) {
	at := len(b.data)
	size := 4
	if b.version >= 11 {
		size = 8
	}
	b.data = append(b.data, make([]byte, size)...)
	return func() { binary.BigEndian.PutUint32(b.data[at+size-4:], uint32(len(b.data))) }
}

// tile adds the data of a tile.
func (b *builder) tile(pixels, components int) {
	if !b.runs {
		for range pixels * components {
			b.data = append(b.data, byte(b.random.Uint32()))
		}
		return
	}
	for range components {
		for left := pixels; left > 0; {
			n := min(left, 1+b.random.IntN([]int{5, 200, 1000}[b.random.IntN(3)]))
			left -= n
			same := b.random.IntN(2) == 0
			long := binary.BigEndian.AppendUint16(nil, uint16(n))
			switch {
			case same && n < 128:
				b.data = append(b.data, byte(n-1))
			case same:
				b.data = append(append(b.data, 127), long...)
			case n < 128:
				b.data = append(b.data, byte(256-n))
			default:
				b.data = append(append(b.data, 128), long...)
			}
			if same {
				n = 1
			}
			for range n {
				b.data = append(b.data, byte(b.random.Uint32()))
			}
		}
	}
}

// layer describes a layer.
type layer struct {
	width, height, components int
	properties                []uint32
	small, empty              bool // The pixels cover only a part of the layer, or there are no pixels.
}

// layer adds a layer to the file.
func (b *builder) layer(l layer) {
	b.numbers(uint32(l.width), uint32(l.height), 0, 5)
	b.data = append(b.data, "name\x00"...)
	b.numbers(l.properties...)
	b.numbers(0, 0)
	pixels := b.place()
	b.place()
	pixels()
	b.numbers(uint32(l.width), uint32(l.height), uint32(l.components))
	level := b.place()
	b.place()
	level()
	width, height := l.width, l.height
	if l.small {
		width, height = (width+1)/2, (height+1)/2
	}
	b.numbers(uint32(width), uint32(height))
	if l.empty {
		b.place()
		return
	}
	columns, rows := (width+63)/64, (height+63)/64
	tiles := make([]func(), columns*rows)
	for i := range tiles {
		tiles[i] = b.place()
	}
	b.place()
	for i, set := range tiles {
		set()
		b.tile(min(64, width-i%columns*64)*min(64, height-i/columns*64), l.components)
	}
}

// file makes a file.
//
// Parameters:
//   - version: the version.
//   - gray: the image has only gray colors.
//   - runs: use the compression.
//   - layers: the layers, from the highest to the lowest.
func file(version int, gray, runs bool, layers ...layer) []byte {
	b := &builder{version: version, runs: runs, random: rand.New(rand.NewPCG(1, uint64(version)))}
	name := fmt.Sprintf("v%03d", version)
	if version == 0 {
		name = "file"
	}
	b.data = []byte("gimp xcf " + name + "\x00")
	b.numbers(150, 100, map[bool]uint32{true: 1}[gray])
	if version >= 4 {
		b.numbers(150)
	}
	b.numbers(19, 8, math.Float32bits(300), math.Float32bits(72.5), 21, 3)
	b.data = append(b.data, "abc"...)
	if runs {
		b.numbers(17, 1)
		b.data = append(b.data, 1)
	}
	b.numbers(0, 0)
	places := make([]func(), len(layers))
	for i := range places {
		places[i] = b.place()
	}
	b.place() // The end of the list.
	b.place() // The channels.
	for i, l := range layers {
		places[i]()
		b.layer(l)
	}
	b.data = append(b.data, 0)
	return b.data
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	read := func(name string, data []byte) {
		t.Helper()
		images, err := format.Decode(data, "XCF", nil)
		text, _ := program.Try(data, "XCF:-", "-format", "%wx%h%O %P %x %y %[label] %[compose] %[colorspace] %[type]|", "info:")
		if err != nil || len(text) == 0 {
			if (err == nil) != (len(text) > 0) {
				t.Errorf("%s: the error is %v, but the C program has %q", name, err, text)
			}
			return
		}
		t.Run(name, func(t *testing.T) {
			reftest.Same(t, images, program.Read(t, data, "XCF"), 0)
			for i, want := range strings.Split(strings.TrimSuffix(string(text), "|"), "|") {
				m := images[i]
				compose, label := "Undefined", ""
				if m.Layer != nil {
					compose = m.Layer.Compose
				}
				label, _ = m.Properties.Get("label")
				got := fmt.Sprintf("%dx%d%+d%+d %dx%d %g %g %s %s", m.Width(), m.Height(), m.Page.X, m.Page.Y, m.Page.Width, m.Page.Height,
					m.Resolution.X, m.Resolution.Y, label, compose)
				if m.Layer != nil && !strings.HasPrefix(want, got+" ") {
					t.Errorf("the image %d has the properties %q and not %q", i, got, want)
				}
			}
		})
	}
	float := math.Float32bits
	for _, version := range []int{0, 3, 4, 11} {
		for i := range 4 {
			gray, runs := i&1 != 0, i&2 != 0
			color := 3
			if gray {
				color = 1
			}
			read(fmt.Sprint(version, gray, runs), file(version, gray, runs,
				layer{width: 150, height: 100, components: color, properties: []uint32{8, 4, 1, 6, 4, 128, 7, 4, 3}},
				layer{width: 64, height: 65, components: color + 1, properties: []uint32{8, 4, 1, 33, 4, float(0.3), 15, 8, 12, 0xfffffffb, 7, 4, 41, 2, 0}},
				layer{width: 30, height: 20, components: color + 1, small: true, properties: []uint32{6, 4, 100}},
				layer{width: 30, height: 20, components: color, small: true, properties: []uint32{8, 4, 1}},
				layer{width: 30, height: 20, components: color, empty: true, properties: []uint32{8, 4, 1, 6, 4, 9, 7, 4, 28}},
				layer{width: 30, height: 20, components: color, empty: true},
			))
		}
	}
	var modes []layer
	for mode := range uint32(63) {
		modes = append(modes, layer{width: 2, height: 1, components: 3, properties: []uint32{8, 4, 1, 7, 4, mode}})
	}
	read("modes", file(3, false, true, modes...))
	read("no layers", file(3, false, true))
	data := file(3, false, true, layer{width: 70, height: 9, components: 3, properties: []uint32{8, 4, 1}})
	r := rand.New(rand.NewPCG(3, 4))
	for i := range 60 { // Files with errors.
		bad := append([]byte(nil), data[:len(data)-i%7*i]...)
		for range i % 4 {
			bad[r.IntN(min(len(bad), 300))] = byte(r.Uint32())
		}
		read(fmt.Sprint("incorrect ", i), bad)
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	f.Add(file(3, false, true, layer{width: 70, height: 9, components: 3}))
	f.Add(file(11, true, false, layer{width: 5, height: 9, components: 2}))
	f.Add([]byte("gimp xcf"))
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 1000, Height: 1000}}
		format.Decode(data, "XCF", o)
	})
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for name, runs := range map[string]bool{"plain": false, "runs": true} {
		data := file(3, false, runs, layer{width: 1024, height: 1024, components: 4})
		b.Run(name, func(b *testing.B) {
			b.SetBytes(4 << 20)
			for b.Loop() {
				if _, err := format.Decode(data, "XCF", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
