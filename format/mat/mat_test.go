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

package mat_test

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/mat"  // The format to test.
	_ "github.com/avsuite-go/picturemagic/format/miff" // The format for the C program.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the types of numbers in a file.
var (
	integers = map[uint32]int{1: 1, 2: 1, 3: 2, 4: 2, 5: 4, 6: 4, 12: 8, 13: 8}
	floats   = map[uint32]int{7: 4, 9: 8}
)

// numbers makes numbers with noise.
//
// Parameters:
//   - order: the order of the bytes.
//   - kind: the type of the numbers.
//   - count: how many numbers to make.
func numbers(order binary.AppendByteOrder, kind uint32, count int) []byte {
	r := rand.New(rand.NewPCG(uint64(kind), uint64(count)))
	var data []byte
	for range count {
		switch kind {
		case 7:
			data = order.AppendUint32(data, math.Float32bits(r.Float32()*3-1))
		case 9:
			data = order.AppendUint64(data, math.Float64bits(r.Float64()*3-1))
		default:
			for range integers[kind] {
				data = append(data, byte(r.Uint32())*byte(r.IntN(3)))
			}
		}
	}
	return data
}

// variant tells how to make a file of the level 5.
type variant struct {
	order      binary.AppendByteOrder
	kind       uint32
	flags      uint32
	sizes      []uint32
	imaginary  uint32 // The type of the imaginary parts, or 0.
	long       bool   // The matrix has a long name.
	compressed bool
}

// block returns one matrix.
func (v variant) block() []byte {
	list := []uint32{6, 8, v.flags<<8 | 8, 0, 5, uint32(4 * len(v.sizes))}
	list = append(list, v.sizes...)
	if len(v.sizes)%2 == 1 {
		list = append(list, 0)
	}
	var data []byte
	for _, n := range list {
		data = v.order.AppendUint32(data, n)
	}
	if v.long {
		data = v.order.AppendUint32(append(data, 0, 0, 0, 0), 5)
		data = append(data, "A name\x00\x00"...)
	} else {
		data = append(v.order.AppendUint16(v.order.AppendUint16(data, 1), 1), "M\x00\x00\x00"...)
	}
	count := 1
	for _, n := range v.sizes {
		count *= int(n)
	}
	for _, kind := range []uint32{v.kind, v.imaginary} {
		if kind != 0 {
			pixels := numbers(v.order, kind, count)
			data = v.order.AppendUint32(v.order.AppendUint32(data, kind), uint32(len(pixels)))
			data = append(data, pixels...)
		}
	}
	data = append(data, make([]byte, -len(data)&7)...)
	kind := uint32(14)
	if v.compressed {
		var b bytes.Buffer
		w := zlib.NewWriter(&b)
		w.Write(append(v.order.AppendUint32(v.order.AppendUint32(nil, kind), uint32(len(data))), data...))
		w.Close()
		kind, data = 15, b.Bytes()
	}
	return append(v.order.AppendUint32(v.order.AppendUint32(nil, kind), uint32(len(data))), data...)
}

// file5 makes a file of the level 5.
//
// Parameters:
//   - list: the matrices. All must have the same order of the bytes.
func file5(list ...variant) []byte {
	data := append([]byte(fmt.Sprintf("%-124s", "MATLAB 5.0 MAT-file")), 0, 1)
	if list[0].order == binary.AppendByteOrder(binary.LittleEndian) {
		data = append(data, "IM"...)
	} else {
		data = append(data, "MI"...)
	}
	for _, v := range list {
		data = append(data, v.block()...)
	}
	return data
}

// file4 makes a file of the level 4 with two matrices.
//
// Parameters:
//   - kind: the four digits at the start.
//   - imaginary: the value 1 adds imaginary parts.
func file4(kind, imaginary uint32) []byte {
	order := binary.AppendByteOrder(binary.LittleEndian)
	if kind >= 1000 {
		order = binary.BigEndian
	}
	types := map[uint32]uint32{0: 9, 1: 7, 2: 4, 3: 3}
	number, found := types[kind/100%10]
	if !found {
		number = 2
	}
	var data []byte
	for i := range 2 {
		rows, columns := 9+i, 13+i
		data = binary.LittleEndian.AppendUint32(data, kind)
		for _, n := range []int{rows, columns, int(imaginary), 5} {
			data = order.AppendUint32(data, uint32(n))
		}
		data = append(data, "name\x00"...)
		for range 1 + imaginary {
			data = append(data, numbers(order, number, rows*columns)...)
		}
	}
	return data
}

// files returns the files for the tests.
func files(testing.TB) map[string][]byte {
	little, big := binary.LittleEndian, binary.BigEndian
	result := map[string][]byte{
		"logical":        file5(variant{order: little, kind: 2, flags: 2, sizes: []uint32{13, 10}}),
		"complex single": file5(variant{order: little, kind: 7, flags: 8, sizes: []uint32{13, 10}, imaginary: 7}),
		"complex double": file5(variant{order: big, kind: 9, flags: 8, sizes: []uint32{13, 10}, imaginary: 9}),
		"complex bytes":  file5(variant{order: big, kind: 2, flags: 8, sizes: []uint32{13, 10}, imaginary: 2}),
		"color complex":  file5(variant{order: big, kind: 7, flags: 8, sizes: []uint32{13, 10, 3}, imaginary: 0}),
		"frames":         file5(variant{order: little, kind: 2, sizes: []uint32{13, 10, 3, 4}}, variant{order: little, kind: 4, sizes: []uint32{9, 10, 1, 2}}),
		"compressed":     file5(variant{order: little, kind: 4, sizes: []uint32{13, 10, 3}, compressed: true}, variant{order: little, kind: 9, sizes: []uint32{200, 210}, compressed: true}),
		"compressed frames": file5(variant{order: little, kind: 2, sizes: []uint32{13, 10, 3, 4}, compressed: true},
			variant{order: little, kind: 2, flags: 2, sizes: []uint32{33, 10}, compressed: true}),
	}
	for _, kinds := range []map[uint32]int{integers, floats} {
		for kind := range kinds {
			result[fmt.Sprint("gray ", kind)] = file5(variant{order: little, kind: kind, sizes: []uint32{13, 10}, long: kind%2 == 0})
			result[fmt.Sprint("color ", kind)] = file5(variant{order: big, kind: kind, sizes: []uint32{13, 10, 3}, long: kind%2 == 0})
		}
	}
	for _, kind := range []uint32{0, 100, 200, 300, 400, 500, 900, 1000, 1200} {
		result[fmt.Sprint("level 4 ", kind)] = file4(kind, 0)
		result[fmt.Sprint("level 4 complex ", kind)] = file4(kind, 1)
	}
	return result
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		t.Run(name, func(t *testing.T) {
			if filetest.SameReader(t, program, data, "MAT") == nil {
				t.Error("there is no image")
			}
		})
	}
	t.Run("settings", func(t *testing.T) {
		filetest.SameReader(t, program, files(t)["gray 7"], "MAT", "quantum:scale", "100", "quantum:polarity", "min-is-white")
	})
}

// TestDamaged compares files with errors with the C program.
func TestDamaged(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		for i := range uint64(8) {
			r := rand.New(rand.NewPCG(i, uint64(len(data))))
			bad := bytes.Clone(data[:len(data)-int(i%4*i*3)])
			for range i % 3 {
				bad[r.IntN(min(len(bad), 200))] = byte(r.Uint32())
			}
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "MAT") })
		}
	}
}

// TestEncode compares the writer with the C program. The function ignores the time in the files.
func TestEncode(t *testing.T) {
	program := reftest.Find(t)
	for name, m := range map[string]*raster.Image{
		"gray": reftest.Noise(t, 7, 5, raster.GRAY), "color": reftest.Noise(t, 7, 5, raster.SRGB), "alpha": reftest.Noise(t, 7, 5, raster.SRGB, raster.Alpha),
		"CMYK": reftest.Noise(t, 7, 5, raster.CMYK), "HSL": reftest.Noise(t, 7, 5, raster.HSL),
	} {
		t.Run(name, func(t *testing.T) {
			var file, got bytes.Buffer
			if err := format.Encode(&file, []*raster.Image{m, m}, "MIFF", nil); err != nil {
				t.Fatal(err)
			}
			images, err := format.Decode(file.Bytes(), "MIFF", nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := format.Encode(&got, images, "MAT", nil); err != nil {
				t.Fatal(err)
			}
			want := program.Run(t, file.Bytes(), "MIFF:-", "MAT:-")
			const start, end = 48, 76 // The position of the time.
			if len(want) != got.Len() || !bytes.Equal(want[end:], got.Bytes()[end:]) || !bytes.Equal(want[:start], got.Bytes()[:start]) {
				t.Errorf("the file is\n%q\nand the C program has\n%q", got.Bytes(), want)
			}
		})
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for name, kind := range map[string]uint32{"bytes": 2, "single": 7} {
		data := file5(variant{order: binary.LittleEndian, kind: kind, sizes: []uint32{1024, 1024}})
		b.Run(name, func(b *testing.B) {
			b.SetBytes(1 << 20)
			for b.Loop() {
				if _, err := format.Decode(data, "MAT", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	for _, data := range files(f) {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 1000, Height: 1000, Memory: 1 << 26}}
		format.Decode(data, "MAT", o)
	})
}
