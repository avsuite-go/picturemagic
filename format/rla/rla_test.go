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

package rla_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/rla" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
)

const headerSize = 780 // The bytes that the test for damaged files changes.

// file makes a file. Each row has runs of equal samples, and samples without a pattern.
//
// Parameters:
//   - channels, alphas: the number of color channels and of alpha channels.
//   - width, height: the size in pixels.
//   - missing: the number of pixels that a row does not have.
func file(channels, alphas, width, height, missing int) []byte {
	r := rand.New(rand.NewPCG(1, 5))
	order := binary.BigEndian
	var data []byte
	for _, v := range []int{0, 99, 0, 99, 5, 4 + width, 3, 2 + height, 1, 0, channels, alphas, 0, 0xfffe} {
		data = order.AppendUint16(data, uint16(v))
	}
	data = append(data, make([]byte, 16+4*24+4+128)...)
	data = append(data, "a test"...)
	data = append(data, make([]byte, 740-len(data))...)
	start := len(data)
	data = append(data, make([]byte, 4*height)...)
	for y := range height {
		order.PutUint32(data[start+4*y:], uint32(len(data)))
		if channels == 0 {
			channels = 3
		}
		for range channels + alphas {
			var line []byte
			for left, i := width-missing, 0; left > 0; i++ {
				n := min(left, 1+r.IntN(40))
				if left -= n; i%2 == 0 {
					line = append(line, byte(n-1), byte(r.Uint32()))
					continue
				}
				line = append(line, byte(-n))
				for range n {
					line = append(line, byte(r.Uint32()))
				}
			}
			data = append(order.AppendUint16(data, uint16(len(line))), line...)
		}
	}
	return data
}

// files returns the files for the tests.
func files(testing.TB) map[string][]byte {
	list := map[string][]byte{"missing": file(3, 1, 50, 10, 4)}
	for channels := range 4 {
		for alphas := range 4 {
			list[fmt.Sprint(channels, alphas)] = file(channels, alphas, 70, 12, 0)
		}
	}
	return list
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		t.Run(name, func(t *testing.T) {
			if filetest.SameReader(t, program, data, "RLA") == nil {
				t.Error("there is no image")
			}
		})
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	data := file(3, 1, 1024, 1024, 0)
	b.SetBytes(4 << 20)
	for b.Loop() {
		if _, err := format.Decode(data, "RLA", nil); err != nil {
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
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "RLA") })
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
		format.Decode(data, "RLA", o)
	})
}
