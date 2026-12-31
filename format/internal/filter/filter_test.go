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

package filter

import (
	"bytes"
	"encoding/ascii85"
	"io"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/raster"
)

// loads returns data that is easy, usual and difficult to compress.
func loads() map[string][]byte {
	const size = 3 << 20
	random := rand.New(rand.NewPCG(1, 2))
	noise, smooth := make([]byte, size), make([]byte, size)
	for i := range noise {
		noise[i] = byte(random.Uint32())
		smooth[i] = byte(i/200 + i%3*20 + random.IntN(4))
	}
	return map[string][]byte{"flat": make([]byte, size), "noise": noise, "smooth": smooth, "small": noise[:3000]}
}

// TestASCII85 reads the text with a different program.
func TestASCII85(t *testing.T) {
	for name, data := range loads() {
		for size := 2990; size <= 3000; size++ {
			text := bytes.TrimSuffix(bytes.TrimSpace(ASCII85(data[:size])), []byte("~>"))
			got, err := io.ReadAll(ascii85.NewDecoder(bytes.NewReader(text)))
			if err != nil || !bytes.Equal(got, data[:size]) {
				t.Errorf("%s, %d bytes: the result is different, or there is an error: %v", name, size, err)
			}
		}
	}
}

// BenchmarkFilters measures the methods with synthetic data.
func BenchmarkFilters(b *testing.B) {
	methods := map[string]func([]byte) []byte{"ASCII85": ASCII85, "LZW": func(data []byte) []byte { return Encode(data, raster.CompressionLZW, 0) }, "RunLength": RunLength}
	for load, data := range loads() {
		for name, method := range methods {
			b.Run(name+"/"+load, func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				for b.Loop() {
					method(data)
				}
			})
		}
	}
}
