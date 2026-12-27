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

package tim2_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/tim2" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
)

const headerSize = 64 // The bytes that the test for damaged files changes.

// file makes a file without a pattern.
//
// Parameters:
//   - kind: 1 for a file with 112 more bytes in the header, or 0.
//   - palette, pixel: the types of the colors in the palette and of the pixels.
//   - colors: the number of colors in the palette.
//   - width, height: the size in pixels.
func file(kind, palette, pixel byte, colors, width, height int) []byte {
	r := rand.New(rand.NewPCG(uint64(palette), uint64(pixel)))
	order := binary.LittleEndian
	paletteSize := map[byte]int{1: 2, 2: 3, 3: 4}[palette&15] * colors
	imageSize := (width*map[byte]int{1: 16, 2: 24, 3: 32, 4: 4, 5: 8}[pixel] + 7) / 8 * height
	data := order.AppendUint16(append([]byte("TIM2"), 4, kind), 1)
	data = append(data, make([]byte, 8+112*int(kind))...)
	for _, v := range []int{48 + 6 + paletteSize + imageSize, paletteSize, imageSize, 48 + 6 | colors<<16} {
		data = order.AppendUint32(data, uint32(v))
	}
	data = append(data, 0, 1, palette, pixel)
	data = order.AppendUint16(order.AppendUint16(data, uint16(width)), uint16(height))
	data = append(data, make([]byte, 24+6)...)
	for range paletteSize + imageSize {
		data = append(data, byte(r.Uint32()))
	}
	return data
}

// files returns the files for the tests.
func files(testing.TB) map[string][]byte {
	list := map[string][]byte{"long": file(1, 3, 5, 256, 17, 9), "few colors": file(0, 3, 5, 77, 17, 9), "one color": file(0, 3, 4, 1, 17, 9)}
	for pixel := range byte(3) {
		list[fmt.Sprint("direct ", pixel+1)] = file(0, 0, pixel+1, 0, 21, 12)
		for _, mode := range []byte{0, 0x10} {
			list[fmt.Sprint("4 bits ", pixel, mode)] = file(0, mode|pixel+1, 4, 16, 21, 12)
			list[fmt.Sprint("8 bits ", pixel, mode)] = file(0, mode|pixel+1, 5, 256, 21, 12)
		}
	}
	return list
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for name, data := range map[string][]byte{"palette": file(0, 3, 5, 256, 1024, 1024), "direct": file(0, 0, 3, 0, 1024, 1024)} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(1 << 20)
			for b.Loop() {
				if _, err := format.Decode(data, "TM2", nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		t.Run(name, func(t *testing.T) {
			if filetest.SameReader(t, program, data, "TM2") == nil {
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
				bad[r.IntN(min(len(bad), headerSize))] = byte(r.Uint32())
			}
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "TM2") })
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
		format.Decode(data, "TM2", o)
	})
}
