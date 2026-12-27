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

package jnx_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/jnx" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

const headerSize = 250 // The bytes that the test for damaged files changes.

// file makes a file with two levels.
//
// Parameters:
//   - version: 3 or 4.
//   - tiles: the JPEG files. The value nil is for a tile that is not there.
func file(version int, tiles ...[]byte) []byte {
	order := binary.LittleEndian
	var data []byte
	add := func(list ...int) {
		for _, v := range list {
			data = order.AppendUint32(data, uint32(v))
		}
	}
	add(version, 7, 1<<30, 1<<29, -1<<28, 12345678, 2, 1, 2, 3, 4, 5)
	if version > 3 {
		add(30)
	}
	levels := len(data)
	for i := range 2 {
		add([]int{len(tiles) - 1, 1}[i], 0, 1000)
		if version > 3 {
			add(2, 'a'|'b'<<16)
			data = append(data, 0, 0)
		}
	}
	size := (len(data) - levels) / 2
	order.PutUint32(data[levels+4:], uint32(len(data)))
	order.PutUint32(data[levels+size+4:], uint32(len(data)+28*(len(tiles)-1)))
	position := len(data) + 28*len(tiles)
	for i, tile := range tiles {
		add(1<<30+i, 1<<29, -1<<28, 99999999*i, 40|30<<16)
		if tile == nil {
			add(0, -1)
			continue
		}
		add(len(tile)-2, position)
		position += len(tile) - 2
	}
	for _, tile := range tiles {
		data = append(data, tile[min(2, len(tile)):]...)
	}
	return data
}

// tile makes a JPEG file.
func tile(t testing.TB, width, height int, space raster.Colorspace) []byte {
	var b bytes.Buffer
	if err := format.Encode(&b, []*raster.Image{reftest.Noise(t, width, height, space)}, "JPEG", &format.EncodeOptions{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// files returns the files for the tests.
func files(t testing.TB) map[string][]byte {
	color, gray := tile(t, 40, 30, raster.SRGB), tile(t, 16, 9, raster.GRAY)
	return map[string][]byte{"3": file(3, color, gray), "4": file(4, gray, nil, color, color)}
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		t.Run(name, func(t *testing.T) {
			if filetest.SameReader(t, program, data, "JNX") == nil {
				t.Error("there is no image")
			}
		})
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	picture := tile(b, 256, 256, raster.SRGB)
	data := file(4, picture, picture, picture, picture)
	b.SetBytes(3 * 4 << 16)
	for b.Loop() {
		if _, err := format.Decode(data, "JNX", nil); err != nil {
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
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "JNX") })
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
		format.Decode(data, "JNX", o)
	})
}
