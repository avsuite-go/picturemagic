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

package sct_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/sct" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
)

const headerSize = 1100 // The bytes that the test for damaged files changes.

// file makes a file without a pattern.
//
// Parameters:
//   - unit: 0 for millimeters, or 1 for inches.
//   - separations, mask: the number of components, and one bit for each of them.
//   - width, height: the size in pixels.
func file(unit byte, separations int, mask uint16, width, height int) []byte {
	r := rand.New(rand.NewPCG(1, 5))
	data := append(fmt.Appendf(nil, "%-80s", "test"), "CT"...)
	data = append(data, make([]byte, 174+768)...)
	data = binary.BigEndian.AppendUint16(append(data, unit, byte(separations)), mask)
	data = fmt.Appendf(data, "%+.7E%+.7E%+012d%+012d", 101.5, 152.25, height, width)
	data = append(data, make([]byte, 200+768)...)
	for range (width + width%2) * height * separations {
		data = append(data, byte(r.Uint32()))
	}
	return data
}

// files returns the files for the tests.
func files(testing.TB) map[string][]byte {
	return map[string][]byte{
		"gray": file(0, 1, 8, 20, 11), "two": file(1, 2, 3, 13, 7), "color": file(1, 3, 7, 17, 9), "four": file(1, 4, 7, 17, 9),
		"inks": file(0, 4, 15, 15, 12),
	}
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		t.Run(name, func(t *testing.T) {
			if filetest.SameReader(t, program, data, "SCT") == nil {
				t.Error("there is no image")
			}
		})
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	data := file(0, 4, 15, 1024, 1024)
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if _, err := format.Decode(data, "SCT", nil); err != nil {
			b.Fatal(err)
		}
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
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "SCT") })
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
		format.Decode(data, "SCT", o)
	})
}
