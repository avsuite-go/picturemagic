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

// Changed: ported to Go from coders/cut.c in ImageMagick 7.1.2-39.

// Package cut reads the images of the program Dr. Halo.
//
// The palette is in a different file with the extension ".PAL". Without this file, the image is gray.
package cut

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	format.Register(&format.Format{Name: "CUT", Description: "DR Halo", Decode: decode})
}

const (
	headerSize   = 6
	repeat       = 0x80 // The bit for a run of equal bytes. The other bits are the length.
	pageSize     = 512  // No color in the file of the palette is in two of these areas.
	colorSize    = 6    // The number of bytes of a color.
	paletteStart = "AH" // The signature of the file of the palette.
)

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	s = format.NewSource(data)
	width, height, reserved := int(s.Little16()), int(s.Little16()), s.Little16()
	if s.Short() || width == 0 || height == 0 || reserved != 0 {
		return nil, corrupt("the header")
	}
	stride, err := measure(s)
	if err != nil {
		return nil, err
	}
	bits := 0
	for _, n := range []int{8, 4, 1} {
		if stride*8/n == width && stride*8%n == 0 {
			bits = n
		}
	}
	if bits == 0 {
		return nil, corrupt("the number of bits of a pixel")
	}
	if height > len(data)/2 {
		return nil, corrupt("the end of the file is missing")
	}
	palette, err := findPalette(o)
	if err != nil {
		return nil, err
	}
	m, err := o.NewImage(width, height, raster.SRGB, raster.Index)
	if err != nil {
		return nil, err
	}
	numbers := make([]byte, width*height)
	highest, err := rows(format.NewSource(data[headerSize:]), numbers, width, stride, bits)
	if err != nil {
		return nil, err
	}
	if palette == nil {
		palette = make([]raster.Color, 256)
		for i := range palette {
			v := raster.From8(uint8(i))
			palette[i] = raster.Color{Red: v, Green: v, Blue: v, Alpha: raster.Max}
		}
		if highest < 2 { // The image is black and white.
			palette[1] = raster.White
		}
	}
	m.Depth, m.Palette = 8, palette
	painter := indexed.NewPainter(m, palette)
	for y := range height {
		indexed.Paint(painter, m.Row(y), numbers[y*width:][:width])
	}
	return []*raster.Image{m}, nil
}

// measure examines the first row of the pixels, and returns its number of bytes without the compression.
//
// Parameters:
//   - s: the file, after the header.
func measure(s *format.Source) (int, error) {
	left, stride := int(s.Little16()), 0
	for {
		b, found := s.Byte()
		if !found {
			return 0, corrupt("the end of the file is missing")
		}
		left--
		n := int(b &^ repeat)
		if n == 0 {
			break
		}
		stride += n
		if b >= repeat {
			n = 1
		}
		s.Next(n)
		left -= n
	}
	if left != 0 {
		return 0, corrupt("the size of a row")
	}
	return stride, nil
}

// rows reads the pixels, and returns the highest color number.
//
// Parameters:
//   - s: the file, after the header.
//   - numbers: receives the color numbers.
//   - width: the number of pixels in a row.
//   - stride: the number of bytes of a row without the compression.
//   - bits: the number of bits of a pixel.
func rows(s *format.Source, numbers []byte, width, stride, bits int) (byte, error) {
	line := make([]byte, stride) // If a row is too short, the end of the previous row stays.
	highest := byte(0)
	for ; len(numbers) > 0; numbers = numbers[width:] {
		s.Next(2) // The number of bytes in the file.
		for rest := line; ; {
			b, _ := s.Byte()
			n := min(int(b&^repeat), len(rest))
			if n == 0 {
				break
			}
			if b > repeat {
				v, _ := s.Byte()
				for i := range rest[:n] {
					rest[i] = v
				}
			} else {
				copy(rest, s.Next(n))
			}
			rest = rest[n:]
		}
		if s.Short() {
			return 0, corrupt("the end of the file is missing")
		}
		for x := range numbers[:width] {
			position := x * bits
			v := line[position/8] >> (8 - bits - position%8) & (1<<bits - 1)
			numbers[x], highest = v, max(highest, v)
		}
	}
	return highest, nil
}

// findPalette reads the file of the palette. The result is nil if there is no such file.
//
// Parameters:
//   - o: the options.
func findPalette(o *format.DecodeOptions) ([]raster.Color, error) {
	if o.Beside == nil {
		return nil, nil
	}
	for _, extension := range []string{".PAL", ".pal", ""} {
		data, err := o.Beside(extension)
		if err != nil {
			return nil, err
		}
		if data != nil {
			return readPalette(data)
		}
	}
	return nil, nil
}

// readPalette reads the colors. The result is nil if the file has no palette.
//
// Parameters:
//   - data: the file.
func readPalette(data []byte) ([]raster.Color, error) {
	s := format.NewSource(data)
	if string(s.Next(len(paletteStart))) != paletteStart {
		return nil, nil
	}
	s.Next(10) // The version, the size, the types and the graphics adapter.
	count := int(s.Little16()) + 1
	var limits [3]int // The highest value of each component.
	for i := range limits {
		if limits[i] = int(s.Little16()); limits[i] == 0 {
			limits[i] = raster.Max
		}
	}
	s.Next(20) // The name.
	if count < 2 && !s.Short() {
		return nil, nil
	}
	palette := make([]raster.Color, count)
	for i := range palette {
		if position := s.Size() - s.Left(); position%pageSize > pageSize-colorSize {
			s.Next(pageSize - position%pageSize)
		}
		c := &palette[i]
		c.Alpha = raster.Max
		for j, component := range []*float32{&c.Red, &c.Green, &c.Blue} {
			v := float64(s.Little16())
			if limits[j] != raster.Max {
				v = (float64(v*raster.Max) + float64(limits[j]/2)) / float64(limits[j])
			}
			*component = float32(v) // As in ImageMagick, the rounding can give a value that is more than raster.Max.
		}
	}
	if s.Short() {
		return nil, corrupt("the end of the palette is missing")
	}
	return palette, nil
}
