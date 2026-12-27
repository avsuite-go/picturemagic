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

package pict_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/gif"  // This format has a palette.
	_ "github.com/avsuite-go/picturemagic/format/miff" // The format for the C program.
	_ "github.com/avsuite-go/picturemagic/format/pict" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// numbers returns numbers with 16 bits as bytes.
func numbers(list ...int) []byte {
	var data []byte
	for _, n := range list {
		data = binary.BigEndian.AppendUint16(data, uint16(n))
	}
	return data
}

// command returns a command and its data, for a picture of the version 2.
//
// Parameters:
//   - op: the number of the command.
//   - parts: the data.
func command(op int, parts ...[]byte) []byte {
	data := numbers(op)
	for _, p := range parts {
		data = append(data, p...)
	}
	return append(data, make([]byte, len(data)%2)...)
}

// picture makes a file of the version 2 with a size of 40x30 pixels.
//
// Parameters:
//   - commands: the commands after the header.
func picture(commands ...[]byte) []byte {
	data := append(make([]byte, 512), numbers(0, 5, 7, 35, 47, 0x11, 0x2ff)...)
	data = append(data, command(0xc00, make([]byte, 24))...)
	data = append(data, bytes.Join(commands, nil)...)
	return append(data, numbers(0xff)...)
}

// packed makes the compressed rows of an image with noise.
//
// Parameters:
//   - size: the number of bytes of a row.
//   - unit: the number of bytes that a run repeats.
//   - rows: the number of rows.
func packed(size, unit, rows int) []byte {
	r := rand.New(rand.NewPCG(uint64(size), uint64(rows)))
	bytes := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(r.Uint32())
		}
		return b
	}
	var data []byte
	for range rows {
		if size < 8 {
			data = append(data, bytes(size)...)
			continue
		}
		var row []byte
		for left, i := size/unit, 0; left > 0; i++ {
			n := min(left, 1+r.IntN(40))
			if left -= n; i%2 == 0 || n == 1 {
				row = append(append(row, byte(n-1)), bytes(n*unit)...)
			} else {
				row = append(append(row, byte(257-n)), bytes(unit)...)
			}
		}
		if size > 250 {
			data = append(data, byte(len(row)>>8))
		}
		data = append(append(data, byte(len(row))), row...)
	}
	return data
}

// pixels returns the description of pixels.
//
// Parameters:
//   - bits: the number of bits of a pixel.
//   - components: the number of components.
//   - depth: the number of bits of a component.
func pixels(bits, components, depth int) []byte {
	return numbers(0, 4, 0, 0, 100, 0, 90, 0, 16, bits, components, depth, 0, 0, 0, 0, 0, 0)
}

// palette returns colors with noise.
//
// Parameters:
//   - count: the number of colors.
//   - flags: the flags of the palette.
func palette(count, flags int) []byte {
	r := rand.New(rand.NewPCG(uint64(count), 1))
	data := numbers(0, 0, flags, count-1)
	for i := range count {
		data = append(data, numbers(i, r.IntN(65536), r.IntN(65536), r.IntN(65536))...)
	}
	return data
}

// indexed returns the command for an image with a palette.
//
// Parameters:
//   - op: the number of the command.
//   - width, height: the size.
//   - bits: the number of bits of a pixel.
//   - to: the rectangle on the canvas: top, left, bottom, right.
func indexed(op, width, height, bits int, to ...int) []byte {
	size := (width*bits + 7) / 8
	var region []byte
	if op%2 != 0 {
		region = numbers(10, 0, 0, height, width)
	}
	return command(op, numbers(size|0x8000, 0, 0, height, width), pixels(bits, 1, bits), palette(1<<bits, op<<15),
		numbers(0, 0, height, width), numbers(to...), numbers(0), region, packed(size, 1, height))
}

// direct returns the command for an image without a palette. Refer to [indexed] for the other parameters.
//
// Parameters:
//   - components: the number of components of a pixel.
func direct(op, width, height, bits, components int, to ...int) []byte {
	size, unit := width*components, 1
	if bits == 16 {
		size, unit = 2*width, 2
	}
	var region []byte
	if op%2 != 0 {
		region = numbers(10, 0, 0, height, width)
	}
	return command(op, numbers(0, 0xff, 4*width|0x8000, 0, 0, height, width), pixels(bits, components, 8),
		numbers(0, 0, height, width), numbers(to...), numbers(0x40), region, packed(size, unit, height))
}

// jpeg returns the command for a JPEG image with a size of 30x20 pixels.
//
// Parameters:
//   - space: the color space.
//   - top, left: the position on the canvas.
func jpeg(t testing.TB, space raster.Colorspace, top, left int) []byte {
	var file bytes.Buffer
	if err := format.Encode(&file, []*raster.Image{reftest.Noise(t, 30, 20, space)}, "JPEG", nil); err != nil {
		t.Fatal(err)
	}
	size := file.Len() + 154
	return command(0x8200, numbers(size>>16, size), make([]byte, 24), numbers(top, left, top+20, left+30), make([]byte, 122), file.Bytes())
}

// files returns the files for the tests.
func files(t testing.TB) map[string][]byte {
	whole := []int{0, 0, 30, 40}
	result := map[string][]byte{
		"16 bits":        picture(direct(0x9a, 40, 30, 16, 3, whole...)),
		"three planes":   picture(direct(0x9a, 40, 30, 32, 3, whole...)),
		"four planes":    picture(direct(0x9a, 40, 30, 32, 4, whole...)),
		"region":         picture(direct(0x9b, 40, 30, 32, 3, whole...), indexed(0x99, 20, 10, 8, 10, 10, 20, 30)),
		"wide":           picture(direct(0x9a, 100, 20, 32, 3, 0, 0, 20, 100)),
		"small":          picture(direct(0x9a, 2, 9, 32, 3, 3, 3, 12, 5), direct(0x9a, 3, 9, 16, 3, 13, 3, 22, 6)),
		"resize":         picture(indexed(0x98, 20, 10, 8, 2, 3, 27, 36)),
		"resize color":   picture(direct(0x9a, 20, 10, 32, 3, 2, 3, 27, 36)),
		"outside":        picture(indexed(0x98, 40, 30, 8, 10, 20, 40, 60)),
		"black, white":   picture(command(0x98, numbers(5, 0, 0, 30, 40), numbers(whole...), numbers(whole...), numbers(0), packed(5, 1, 30))),
		"rows of 9":      picture(command(0x90, numbers(9, 0, 0, 30, 72), numbers(whole...), numbers(whole...), numbers(0), packed(9, 1, 30)), indexed(0x98, 9, 9, 8, 0, 0, 9, 9)),
		"clip":           picture(command(1, numbers(10, 0, 0, 20, 25)), indexed(0x98, 20, 10, 8, 0, 0, 10, 20)),
		"clip region":    picture(command(1, numbers(14, 0, 0, 20, 25, 1, 2)), indexed(0x98, 20, 10, 8, 0, 0, 10, 20)),
		"other commands": picture(command(3, numbers(1)), command(0x24, numbers(9)), command(0x71, numbers(4, 5)), command(0xd1, numbers(4, 5, 6)), command(0x200, numbers(1, 1)), command(0xb0), command(0x8001), command(0x1b, numbers(1, 2, 3)), command(0xa0, numbers(1)), command(0xa1, numbers(100, 6, 1, 2, 3)), command(0x14, numbers(2, 0, 0, 0, 0, 0, 0), []byte{0}), indexed(0x98, 20, 10, 8, 0, 0, 10, 20)),
		"pattern":        picture(command(0x12, numbers(1, 0, 0, 0, 0, 20, 0, 0, 8, 8), pixels(8, 1, 8), numbers(0, 0, 0, 1, 1, 2, 3, 4), []byte("12345678")), indexed(0x98, 20, 10, 8, 0, 0, 10, 20)),
		"JPEG":           picture(jpeg(t, raster.SRGB, 2, 3), indexed(0x98, 20, 10, 8, 0, 0, 10, 20)),
		"JPEG outside":   picture(indexed(0x98, 20, 10, 8, 0, 0, 10, 20), jpeg(t, raster.SRGB, 20, 30)),
		"JPEG gray":      picture(indexed(0x98, 20, 10, 8, 0, 0, 10, 20), jpeg(t, raster.GRAY, 3, 2)),
		"PICT":           append([]byte("PICT"), picture(indexed(0x98, 20, 10, 8, 0, 0, 10, 20))[512:]...),
		"version 1":      append(append(make([]byte, 512), numbers(0, 0, 0, 20, 30, 0x1101)...), append(append([]byte{3, 0, 1, 0, 0x98}, indexed(0x98, 20, 10, 8, 0, 0, 10, 20)[2:]...), 0xff)...),
	}
	for _, bits := range []int{1, 2, 4, 8} {
		result[fmt.Sprint(bits, " bits, palette")] = picture(indexed(0x98, 40, 30, bits, whole...))
	}
	short := picture(indexed(0x98, 20, 10, 8, 0, 0, 10, 20))[512:]
	copy(short, numbers(len(short)))
	result["no header"] = short
	return result
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		t.Run(name, func(t *testing.T) {
			if filetest.SameReader(t, program, data, "PICT") == nil {
				t.Error("there is no image")
			}
		})
	}
}

// TestDamaged compares files with errors with the C program.
func TestDamaged(t *testing.T) {
	program := reftest.Find(t)
	for name, data := range files(t) {
		if name == "no header" { // The size of the file selects how the C program reads it.
			continue
		}
		start := min(len(data)-200, 510)
		for i := range uint64(12) {
			r := rand.New(rand.NewPCG(i, uint64(len(data))))
			bad := bytes.Clone(data[:len(data)-int(i%4*i*3)])
			for range i % 3 {
				bad[start+r.IntN(100)] = byte(r.Uint32())
			}
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "PICT") })
		}
	}
}

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) {
	program := reftest.Find(t)
	profiles := reftest.Noise(t, 9, 5, raster.SRGB)
	profiles.SetProfile("iptc", []byte("\x1c\x02\x05\x00\x03abc"))
	profiles.Resolution = raster.Resolution{X: 40.6, Y: 30.3, Unit: raster.PixelsPerCentimeter}
	paletted := func(width int) *raster.Image {
		images, err := format.Decode(picture(indexed(0x98, width, 10, 8, 0, 0, 10, width)), "PICT", nil)
		if err != nil {
			t.Fatal(err)
		}
		var file bytes.Buffer
		if err := format.Encode(&file, images, "GIF", nil); err != nil {
			t.Fatal(err)
		}
		if images, err = format.Decode(file.Bytes(), "GIF", nil); err != nil {
			t.Fatal(err)
		}
		return images[0]
	}
	flat, err := profiles.NewFilled(700, 9, raster.White)
	if err != nil {
		t.Fatal(err)
	}
	copy(flat.Pix[3*900:], reftest.Noise(t, 700, 3, raster.SRGB).Pix)
	for name, m := range map[string]*raster.Image{
		"gray": reftest.Noise(t, 7, 5, raster.GRAY), "color": reftest.Noise(t, 90, 5, raster.SRGB), "alpha": reftest.Noise(t, 70, 5, raster.SRGB, raster.Alpha),
		"CMYK": reftest.Noise(t, 7, 5, raster.CMYK), "profiles": profiles, "palette": paletted(20), "flat": flat,
	} {
		for _, compression := range []raster.Compression{0, raster.CompressionJPEG} {
			t.Run(fmt.Sprint(name, " ", compression), func(t *testing.T) {
				var file bytes.Buffer
				if err := format.Encode(&file, []*raster.Image{m}, "MIFF", nil); err != nil {
					t.Fatal(err)
				}
				filetest.SameWriter(t, program, file.Bytes(), "MIFF", "PICT", format.EncodeOptions{Compression: compression})
			})
		}
	}
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	data := picture(command(1, numbers(10, 0, 0, 1024, 1024)), direct(0x9a, 1024, 1024, 32, 3, 0, 0, 1024, 1024))
	b.SetBytes(1 << 20)
	for b.Loop() {
		if _, err := format.Decode(data, "PICT", nil); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) {
	images := []*raster.Image{reftest.Noise(b, 1024, 1024, raster.SRGB)}
	b.SetBytes(1 << 20)
	for b.Loop() {
		if err := format.Encode(&bytes.Buffer{}, images, "PICT", nil); err != nil {
			b.Fatal(err)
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
		format.Decode(data, "PICT", o)
	})
}
