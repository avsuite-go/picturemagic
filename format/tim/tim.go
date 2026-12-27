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

// Changed: ported to Go from coders/tim.c in ImageMagick 7.1.2-39.

// Package tim reads the images of games for the PlayStation.
//
// As in ImageMagick, the reader uses only the first palette of an image, and it ignores the transparent colors.
package tim

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	format.Register(&format.Format{Name: "TIM", Description: "PSX TIM", Decode: decode})
}

const (
	signature  = 0x10
	hasPalette = 8 // A bit of the flags. The low three bits give the type of the pixels.
)

// bits has the number of bits of a pixel for each type of the pixels. The other types have four bits.
var bits = [8]int{4, 8, 16, 24, 4, 4, 4, 4}

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if s.Little32() != signature {
		return nil, corrupt("the signature")
	}
	var images []*raster.Image
	for {
		m, err := image(s, o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
		if s.Little32() != signature {
			return images, nil
		}
	}
}

// block reads the header of the palette or of the pixels, and returns the size. The unit of the width is two bytes.
func block(s *format.Source) (width, height int) {
	s.Next(8) // The length and the position in the video memory.
	return int(s.Little16()), int(s.Little16())
}

// color returns the components of a color with five bits for each component.
func color(v uint16) (red, green, blue float32) {
	scale := func(v uint16) float32 { return raster.From8(uint8(v&31<<3 | v&31>>2)) }
	return scale(v), scale(v >> 5), scale(v >> 10)
}

// image reads one image.
//
// Parameters:
//   - s: the file, after the signature of the image.
//   - o: the options.
func image(s *format.Source, o *format.DecodeOptions) (*raster.Image, error) {
	flags := s.Little32()
	depth := bits[flags&7]
	var palette []raster.Color
	var more []raster.Channel
	if flags&hasPalette != 0 {
		block(s)
		palette = make([]raster.Color, 16)
		if depth == 8 {
			palette = make([]raster.Color, 256)
		}
		for i := range palette {
			palette[i].Red, palette[i].Green, palette[i].Blue = color(s.Little16())
			palette[i].Alpha = raster.Max
		}
		more = append(more, raster.Index)
	}
	width, height := block(s)
	stride := 2 * width
	data := s.Next(stride * height)
	if data == nil {
		return nil, corrupt("the end of the file is missing")
	}
	m, err := o.NewImage(width*16/depth, height, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	m.Depth, m.Palette = 8, palette
	switch {
	case palette != nil:
		// If the pixels have no color numbers, ImageMagick gives the first color to all of them.
		painter, numbers := indexed.NewPainter(m, palette), make([]byte, m.Width())
		for y := range height {
			unpack(numbers, data[y*stride:][:stride], depth)
			indexed.Paint(painter, m.Row(y), numbers)
		}
	case depth == 16:
		for y := range height {
			for row, line := m.Row(y), data[y*stride:]; len(row) > 0; row, line = row[3:], line[2:] {
				row[0], row[1], row[2] = color(uint16(line[0]) | uint16(line[1])<<8)
			}
		}
	case depth == 24:
		for y := range height {
			row := m.Row(y)
			for i := range row {
				row[i] = raster.From8(data[y*stride+i])
			}
		}
	}
	return m, nil
}

// unpack reads the color numbers of a row.
//
// Parameters:
//   - numbers: receives one number for each pixel.
//   - line: the bytes of the row.
//   - depth: the number of bits of a pixel. If it is more than 8, the function does nothing.
func unpack(numbers, line []byte, depth int) {
	switch depth {
	case 4:
		for i := range numbers {
			numbers[i] = line[i/2] >> (i % 2 * 4) & 15
		}
	case 8:
		copy(numbers, line)
	}
}
