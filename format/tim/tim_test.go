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

package tim_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/tim" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
)

const headerSize = 30 // The bytes that the test for damaged files changes.

// image makes one image without a pattern.
//
// Parameters:
//   - kind: the type of the pixels.
//   - palette: the image has a palette.
//   - width, height: the size. The unit of the width is two bytes.
func image(kind uint32, palette bool, width, height int) []byte {
	r := rand.New(rand.NewPCG(uint64(kind), 5))
	order := binary.LittleEndian
	flags := kind
	if palette {
		flags |= 8
	}
	data := order.AppendUint32(order.AppendUint32(nil, 16), flags)
	block := func(width, height int) {
		data = order.AppendUint32(data, uint32(12+2*width*height))
		for _, v := range []int{320, 0, width, height} {
			data = order.AppendUint16(data, uint16(v))
		}
		for range width * height {
			data = order.AppendUint16(data, uint16(r.Uint32()))
		}
	}
	if palette {
		block(map[bool]int{true: 256, false: 16}[kind == 1], 1)
	}
	block(width, height)
	return data
}

// files returns the files for the tests.
func files(testing.TB) map[string][]byte {
	list := map[string][]byte{"two": append(image(0, true, 10, 9), image(1, true, 15, 10)...)}
	for kind := range uint32(8) {
		for _, palette := range []bool{false, true} {
			list[fmt.Sprint(kind, palette)] = image(kind, palette, 21, 12)
		}
	}
	return list
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		t.Run(name, func(t *testing.T) {
			if filetest.SameReader(t, program, data, "TIM") == nil {
				t.Error("there is no image")
			}
		})
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	for kind := range uint32(4) {
		data := image(kind, kind < 2, 512, 512)
		b.Run(fmt.Sprint(kind), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				if _, err := format.Decode(data, "TIM", nil); err != nil {
					b.Fatal(err)
				}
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
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "TIM") })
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
		format.Decode(data, "TIM", o)
	})
}
