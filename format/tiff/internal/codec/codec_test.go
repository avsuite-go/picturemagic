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

package codec

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
)

// writers has the methods that have a writer.
var writers = []Method{None, PackBits, LZW, Deflate, LZMA, Zstd, LERC, Fax3, Fax4}

// newBlock returns the settings for a block.
//
// Parameters:
//   - m: the compression.
//   - rowBytes: the number of bytes in a row.
func newBlock(m Method, rowBytes int) *Block {
	b := &Block{Method: m, Level: 5, Width: rowBytes, Samples: 1, Bits: 8, RowBytes: rowBytes}
	if m == Fax3 || m == Fax4 {
		b.Width, b.Bits = 8*rowBytes, 1
	}
	return b
}

// loads returns synthetic data: equal bytes, noise, small differences, and long runs.
//
// Parameters:
//   - n: the number of bytes.
func loads(n int) map[string][]byte {
	r := rand.New(rand.NewPCG(1, 1))
	list := map[string][]byte{"equal": make([]byte, n), "noise": make([]byte, n), "differences": make([]byte, n), "runs": make([]byte, n)}
	for i := range n {
		list["noise"][i] = byte(r.Uint32())
		list["differences"][i] = byte(int(3 * r.NormFloat64()))
		if i > 0 {
			list["runs"][i] = list["runs"][i-1]
		}
		if r.IntN(40) == 0 {
			list["runs"][i] = byte(r.Uint32())
		}
	}
	return list
}

// TestRoundTrip makes sure that each reader gets the data of its writer, for blocks of many sizes.
func TestRoundTrip(t *testing.T) {
	for _, size := range []int{1, 7, 4096, 70000} {
		for name, data := range loads(size) {
			for _, m := range writers {
				b := newBlock(m, min(size, 100))
				data := data[:size/b.RowBytes*b.RowBytes]
				packed, err := b.Encode(bytes.Clone(data))
				if err != nil {
					t.Fatal(m, name, size, err)
				}
				got := make([]byte, len(data))
				if err := b.Decode(got, packed); err != nil {
					t.Fatal(m, name, size, err)
				}
				if !bytes.Equal(got, data) {
					t.Errorf("method %d, %s, %d bytes: the data are different", m, name, size)
				}
			}
		}
	}
}

// FuzzDecode makes sure that no data stop the program.
func FuzzDecode(f *testing.F) {
	for m := range codecs {
		f.Add(uint16(m), uint8(8), uint8(1), []byte("\x80\x0b\x02\x01\x00\xff data"))
	}
	f.Fuzz(func(t *testing.T, method uint16, bits, samples uint8, data []byte) {
		m := Method(method)
		if codecs[m] == nil || bits == 0 || bits > 64 || samples == 0 {
			return
		}
		b := newBlock(m, 0)
		b.Width, b.Bits, b.Samples = 33, int(bits), int(samples)
		b.RowBytes = (b.Width*b.Bits*b.Samples + 7) / 8
		_ = b.Decode(make([]byte, 5*b.RowBytes), data)
	})
}

// benchmark calls a function for each method and each load. The block has one million bytes.
//
// Parameters:
//   - f: the function. Its parameters are the settings and the data without compression.
func benchmark(b *testing.B, f func(b *testing.B, block *Block, data []byte)) {
	for name, data := range loads(1 << 20) {
		for _, m := range writers {
			b.Run(fmt.Sprintf("%d/%s", m, name), func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				f(b, newBlock(m, 1024), data)
			})
		}
	}
}

func BenchmarkDecode(b *testing.B) {
	benchmark(b, func(b *testing.B, block *Block, data []byte) {
		packed, err := block.Encode(bytes.Clone(data))
		if err != nil {
			b.Fatal(err)
		}
		dst := make([]byte, len(data))
		for b.Loop() {
			clear(dst)
			if err := block.Decode(dst, packed); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkEncode(b *testing.B) {
	benchmark(b, func(b *testing.B, block *Block, data []byte) {
		src := make([]byte, len(data))
		for b.Loop() {
			copy(src, data) // The writer can change its data.
			if _, err := block.Encode(src); err != nil {
				b.Fatal(err)
			}
		}
	})
}
