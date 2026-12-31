// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

package ase

import (
	"bytes"
	"compress/zlib"
	"math"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/pnm"
	"github.com/avsuite-go/picturemagic/internal/formattest"
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
)

// sprite makes a file with the mark that the C program accepts.
//
// Parameters:
//   - width, height, depth: the size, and the number of bits of a pixel.
//   - frames: the chunks of each frame.
func sprite(width, height, depth int, frames ...[][]byte) []byte {
	file := numbers(0, 0, wrongMark, len(frames), width, height, depth, 1, 0, 100, 0, 0, 0, 0, 2, 0, 0)
	file = append(file, make([]byte, headerSize-len(file))...)
	for i, chunks := range frames {
		data := bytes.Join(chunks, nil)
		file = append(file, numbers(frameSize+len(data), 0, frameMark, len(chunks), 10*i, 0, 0, 0)...)
		file = append(file, data...)
	}
	little.PutUint32(file, uint32(len(file)))
	return file
}

// layerOf makes the chunk for a layer.
func layerOf(flags int, opacity byte) []byte {
	return chunk(layerChunk, numbers(flags, 0, 0, 0, 0, 0), []byte{opacity, 0, 0, 0}, numbers(3), []byte("abc"))
}

// celOf makes the chunk for a picture with random pixels.
//
// Parameters:
//   - layer, x, y, opacity: the settings.
//   - kind: the type.
//   - width, height, size: the size in pixels, and the number of bytes of a pixel.
func celOf(layer, x, y int, opacity byte, kind, width, height, size int) []byte {
	data := formattest.Random(width * height * size)
	if size == 1 {
		for i := range data {
			data[i] %= 6
		}
	}
	if kind == compressedCel {
		var buffer bytes.Buffer
		z := zlib.NewWriter(&buffer)
		_, _ = z.Write(data)
		_ = z.Close()
		data = buffer.Bytes()
	}
	return chunk(celChunk, numbers(layer, x, y), []byte{opacity}, numbers(kind, 0), make([]byte, 5), numbers(width, height), data)
}

// linkOf makes the chunk for a picture from a different frame.
func linkOf(layer, frame int) []byte {
	return chunk(celChunk, numbers(layer, 0, 0), []byte{255}, numbers(linkedCel, 0), make([]byte, 5), numbers(frame))
}

// paletteOf makes a chunk with six colors. The color 2 is transparent, and the color 1 has a name.
func paletteOf() []byte {
	data := numbers(6, 0, 0, 0, 5, 0, 0, 0, 0, 0)
	for i := range 6 {
		alpha := byte(255)
		if i == 2 {
			alpha = 0
		}
		data = append(data, byte(i&1), 0, byte(40*i), byte(200-30*i), byte(i*i), alpha)
		if i&1 != 0 {
			data = append(data, 2, 0, 'o', 'k')
		}
	}
	return chunk(paletteChunk, data)
}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "colors", Format: "ASE", Data: sprite(9, 7, 32, [][]byte{layerOf(1, 255), celOf(0, 0, 0, 255, rawCel, 9, 7, 4)})},
		{Name: "gray", Format: "ASEPRITE", Data: sprite(9, 7, 16, [][]byte{layerOf(1, 255), layerOf(1, 128), celOf(0, 0, 0, 255, rawCel, 9, 7, 2),
			celOf(1, 2, -3, 200, compressedCel, 8, 6, 2)})},
		{Name: "layers", Format: "ASE", Data: sprite(20, 15, 32, [][]byte{layerOf(1, 255), layerOf(0, 255), layerOf(3, 100),
			celOf(0, -4, 3, 255, compressedCel, 18, 14, 4), celOf(1, 0, 0, 255, rawCel, 9, 7, 4), celOf(2, 1, 2, 255, compressedCel, 19, 13, 4)})},
		{Name: "links", Format: "ASE", Data: sprite(9, 7, 32, [][]byte{layerOf(1, 255), chunk(0x2018, []byte{1, 2}), celOf(0, 1, 1, 90, rawCel, 7, 5, 4)},
			[][]byte{linkOf(0, 0)}, [][]byte{linkOf(0, 9)}, nil)},
		{Name: "palette", Format: "ASE", Data: sprite(9, 7, 8, [][]byte{layerOf(1, 255), paletteOf(), celOf(0, 2, 1, 255, compressedCel, 6, 6, 1)},
			[][]byte{celOf(0, 0, 0, 255, rawCel, 9, 7, 1), celOf(3, 0, 0, 100, rawCel, 9, 7, 1)})},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "ASE"},
		{Name: "mark", Format: "ASE", Data: make([]byte, 200)},
		{Name: "width", Format: "ASE", Data: sprite(0, 7, 32, [][]byte{layerOf(1, 255)})},
		{Name: "no frames", Format: "ASE", Data: sprite(9, 7, 32)},
		{Name: "depth", Format: "ASE", Data: sprite(9, 7, 24, [][]byte{layerOf(1, 255)})},
		{Name: "short picture", Format: "ASE", Data: sprite(9, 7, 32, [][]byte{layerOf(1, 255), celOf(0, 0, 0, 255, rawCel, 9, 7, 3)})},
		{Name: "short zlib", Format: "ASE", Data: sprite(9, 7, 32, [][]byte{layerOf(1, 255), celOf(0, 0, 0, 255, compressedCel, 9, 7, 3)})},
		{Name: "short file", Format: "ASE", Data: sprite(9, 7, 32, [][]byte{layerOf(1, 255), celOf(0, 0, 0, 255, rawCel, 9, 7, 4)})[:200]},
	},
	Writers:  []string{"ASE"},
	Multiple: true,
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// TestTransparent examines the transparent color of an indexed sprite. It is opaque only if there is a background.
func TestTransparent(t *testing.T) {
	palette := chunk(paletteChunk, numbers(3, 0, 0, 0, 2, 0, 0, 0, 0, 0), bytes.Repeat([]byte{0, 0, 9, 9, 9, 255}, 3))
	for flags, want := range map[int]float32{visibleLayer: 0, visibleLayer | backgroundLayer: raster.Max} {
		data := sprite(2, 1, 8, [][]byte{layerOf(flags, 255), palette, chunk(celChunk, numbers(0, 0, 0), []byte{255}, numbers(rawCel, 0), make([]byte, 5), numbers(2, 1), []byte{1, 2})})
		images, err := format.Decode(data, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if alpha := images[0].Plane(raster.Alpha); alpha[0] != raster.Max || alpha[1] != want {
			t.Errorf("flags %d: the alpha samples are %v", flags, alpha)
		}
	}
}

// TestEncode compares the files without compression with the C program, and reads the compressed files again.
func TestEncode(t *testing.T) {
	program := reftest.Find(t)
	plain := format.EncodeOptions{Compression: raster.CompressionNone}
	for name, m := range reftest.Kinds(t, 9, 7) {
		if m.Has(raster.Black) {
			continue // The C program and the port use different steps for the colors.
		}
		m.Animation.Delay, m.Animation.Ticks = 7, 100
		want, err := program.TryEncodeList([]*raster.Image{m, m}, "ASE", "-compress", "none")
		if err != nil {
			t.Fatal(name, err)
		}
		var got, compressed bytes.Buffer
		if err := format.Encode(&got, []*raster.Image{m, m}, "ASE", &plain); err != nil {
			t.Fatal(name, err)
		}
		little.PutUint16(want[4:], fileMark) // The mark from the C program is incorrect.
		if !bytes.Equal(got.Bytes(), want) {
			t.Errorf("%s: the files with %d and %d bytes are different", name, got.Len(), len(want))
		}
		if err := format.Encode(&compressed, []*raster.Image{m, m}, "ASE", nil); err != nil {
			t.Fatal(name, err)
		}
		same(t, compressed.Bytes(), got.Bytes())
	}
}

// same makes sure that two files have the same pixels.
func same(t *testing.T, a, b []byte) {
	t.Helper()
	first, err := format.Decode(a, "ASE", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := format.Decode(b, "ASE", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != len(second) {
		t.Fatalf("the files have %d and %d images", len(first), len(second))
	}
	for i, m := range first {
		if !slices.Equal(m.Pix, second[i].Pix) || m.Animation != second[i].Animation {
			t.Errorf("the images %d are different", i)
		}
	}
}

// TestPalette writes an image with a palette, and reads it again.
func TestPalette(t *testing.T) {
	images, err := format.Decode(sprite(9, 7, 8, [][]byte{layerOf(9, 255), paletteOf(), celOf(0, 0, 0, 255, rawCel, 9, 7, 1)}), "ASE", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, opaque := range []bool{false, true} {
		if opaque {
			images[0].Palette[2].Alpha = raster.Max
			images[0].FillAlpha(raster.Max, true)
		}
		var file bytes.Buffer
		if err := format.Encode(&file, images, "ASE", nil); err != nil {
			t.Fatal(err)
		}
		if depth := file.Bytes()[12]; depth != 8 {
			t.Errorf("the file has %d bits for a pixel", depth)
		}
		again, err := format.Decode(file.Bytes(), "ASE", nil)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(again[0].Pix, images[0].Pix) {
			t.Errorf("opaque %v: the pixels are different", opaque)
		}
	}
	large, err := raster.New(math.MaxUint16+1, 1, raster.GRAY)
	if err != nil {
		t.Fatal(err)
	}
	if err := format.Encode(&bytes.Buffer{}, []*raster.Image{large}, "ASE", nil); err == nil {
		t.Error("an image that is too large gives no error")
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }
