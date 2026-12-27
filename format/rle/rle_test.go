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

package rle_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/rle" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

const headerSize = 24 // The bytes that the test for damaged files changes.

// picture describes an image in a file.
type picture struct {
	flags         byte // 1: clear, 2: no background, 4: alpha, 8: comment.
	planes        int
	palettes      int
	logarithm     int // Of the number of colors.
	width, height int
	comment       string
	skip          bool // Some pixels and rows are missing.
	full          bool // The file has the last pixel of the first row. ImageMagick gives an error for this pixel of a fourth plane.
}

// file makes an image without a pattern.
func (p picture) file() []byte {
	r := rand.New(rand.NewPCG(uint64(p.planes), uint64(p.palettes)))
	order := binary.LittleEndian
	data := []byte{0x52, 0xcc}
	for _, v := range []int{3, 4, p.width, p.height} {
		data = order.AppendUint16(data, uint16(v))
	}
	data = append(data, p.flags, byte(p.planes), 8, byte(p.palettes), byte(p.logarithm))
	if p.flags&2 == 0 {
		data = append(data, []byte{10, 20, 30, 40}[:p.planes]...)
	} else {
		data = append(data, 0)
	}
	data = append(data, make([]byte, 1-p.planes%2)...)
	for range p.palettes << p.logarithm {
		data = order.AppendUint16(data, uint16(r.Uint32()))
	}
	if p.flags&8 != 0 {
		data = append(order.AppendUint16(data, uint16(len(p.comment)+1)), p.comment...)
		data = append(data, make([]byte, 1+(len(p.comment)+1)%2)...)
	}
	// operation adds an operation with an operand of the necessary size.
	operation := func(code byte, operand int) {
		if operand < 256 {
			data = append(data, code, byte(operand))
		} else {
			data = order.AppendUint16(append(data, code|0x40, 0), uint16(operand))
		}
	}
	planes := make([]int, p.planes)
	for i := range planes {
		planes[i] = i
	}
	if p.flags&4 != 0 {
		planes = append(planes, 255)
	}
	for y := range p.height {
		for _, plane := range planes {
			operation(2, plane)
			for x, i := 0, 0; x < p.width; i++ {
				n := min(p.width-x, 1+r.IntN(300))
				if x += n; y == 0 && x == p.width && len(planes) > 3 && !p.full {
					n--
				}
				switch {
				case n == 0:
				case p.skip && i%3 == 2:
					operation(3, n)
				case i%2 == 0:
					operation(6, n-1)
					data = append(data, byte(r.Uint32()), 0)
				default:
					operation(5, n-1)
					for range n + n%2 {
						data = append(data, byte(r.Uint32()))
					}
				}
			}
		}
		if p.skip && y == p.height-4 {
			operation(1, 3)
			break
		}
		operation(1, 1)
	}
	return append(data, 7, 0)
}

// files returns the files for the tests.
func files(testing.TB) map[string][]byte {
	first := picture{flags: 0, planes: 3, width: 700, height: 6}
	list := map[string][]byte{"two images": append(first.file(), picture{flags: 6, planes: 3, width: 9, height: 7}.file()...)}
	for i, p := range []picture{
		{planes: 1}, {planes: 1, palettes: 1, logarithm: 8}, {planes: 1, palettes: 1, logarithm: 6}, {planes: 3, palettes: 1, logarithm: 8},
		{planes: 3, palettes: 3, logarithm: 8}, {planes: 3, palettes: 4, logarithm: 5}, {flags: 4, planes: 3, palettes: 3, logarithm: 8},
		{flags: 5, planes: 3, skip: true}, {flags: 1, planes: 3, skip: true}, {flags: 3, planes: 3, skip: true}, {flags: 1, planes: 1, skip: true},
		{planes: 4}, {flags: 4, planes: 4}, {flags: 9, planes: 3, comment: "a comment"}, {flags: 8, planes: 3, comment: "comments"},
	} {
		p.width, p.height = 420, 17
		list[fmt.Sprint(i)] = p.file()
	}
	return list
}

// TestPalette examines an image with one plane and a palette of colors. ImageMagick gives an error for it.
func TestPalette(t *testing.T) {
	p := picture{flags: 1, planes: 1, palettes: 3, logarithm: 8, width: 30, height: 4}
	data := p.file()
	images, err := format.Decode(data, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := images[0]
	if len(m.Palette) != 256 {
		t.Fatalf("there are %d colors", len(m.Palette))
	}
	for i, c := range m.Palette {
		sample := func(plane int) float32 {
			return raster.From8(raster.To8(raster.From16(binary.LittleEndian.Uint16(data[16+512*plane+2*i:]))))
		}
		if c.Red != sample(0) || c.Green != sample(1) || c.Blue != sample(2) {
			t.Fatalf("the color %d is %v", i, c)
		}
	}
}

// TestAlpha examines the last pixel of the first row, for which ImageMagick gives an error.
func TestAlpha(t *testing.T) {
	p := picture{flags: 4, planes: 3, width: 50, height: 6}
	part, err := format.Decode(p.file(), "RLE", nil)
	if err != nil {
		t.Fatal(err)
	}
	p.full = true
	full, err := format.Decode(p.file(), "RLE", nil)
	if err != nil {
		t.Fatal(err)
	}
	if last := full[0].Pix[len(full[0].Pix)-4:]; slices.Equal(last, part[0].Pix[len(part[0].Pix)-4:]) {
		t.Errorf("the last pixel is %v", last)
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	data := picture{planes: 3, width: 1024, height: 1024}.file()
	b.SetBytes(3 << 20)
	for b.Loop() {
		if _, err := format.Decode(data, "RLE", nil); err != nil {
			b.Fatal(err)
		}
	}
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		t.Run(name, func(t *testing.T) {
			if filetest.SameReader(t, program, data, "RLE") == nil {
				t.Error("there is no image")
			}
		})
	}
}

// TestDamaged compares files with errors with the C program.
func TestDamaged(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		for i := range uint64(25) {
			r := rand.New(rand.NewPCG(i, uint64(len(data))))
			bad := bytes.Clone(data[:len(data)-int(i%5*i)])
			for range i % 4 {
				if position := r.IntN(min(len(bad), headerSize)); position != 11 && position != 13 { // The programs are different for four planes, and for one plane with palettes.
					bad[position] = byte(r.Uint32())
				}
			}
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "RLE") })
		}
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	for _, data := range files(f) {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 1000, Height: 1000, Memory: 1 << 26}}
		format.Decode(data, "RLE", o)
	})
}
