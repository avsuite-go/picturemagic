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

// Changed: ported to Go from MagickCore/image.c and MagickCore/colormap.c in ImageMagick 7.1.2-39.

// Package indexed changes the numbers of palette colors to samples, and samples to numbers. The formats with a palette use it.
package indexed

import "github.com/avsuite-go/picturemagic/raster"

// Painter writes palette colors to the rows of an image.
type Painter struct {
	size   int       // The number of samples of a pixel.
	colors int       // The number of colors in the palette.
	pixels []float32 // The samples of all colors, one color after the other.
}

// NewPainter returns a painter for the channels of an image. The image can have the channel [raster.Index], but this is not
// necessary.
//
// Parameters:
//   - m: the image.
//   - palette: the colors. There must be one or more.
func NewPainter(m *raster.Image, palette []raster.Color) *Painter {
	channels := m.Channels()
	p := &Painter{size: len(channels), colors: len(palette), pixels: make([]float32, 0, len(channels)*len(palette))}
	for i, c := range palette {
		samples := [...]float32{raster.Red: c.Red, raster.Green: c.Green, raster.Blue: c.Blue, raster.Black: c.Black,
			raster.Alpha: c.Alpha, raster.Index: float32(i)}
		for _, channel := range channels {
			p.pixels = append(p.pixels, samples[channel])
		}
	}
	return p
}

// Paint writes the samples of a row. A number that is too high selects the color 0. The result tells if all numbers are correct.
//
// Parameters:
//   - p: the painter.
//   - row: the samples of the row.
//   - numbers: the number of the color for each pixel.
func Paint[T uint8 | uint16](p *Painter, row []float32, numbers []T) bool {
	correct := true
	for _, number := range numbers {
		i := int(number)
		if i >= p.colors {
			i, correct = 0, false
		}
		color := p.pixels[i*p.size:][:p.size]
		for j := range row[:p.size] {
			row[j] = color[j]
		}
		row = row[p.size:]
	}
	return correct
}

// Numbers reads the color numbers of a row. The image must have the channel [raster.Index] and not more than 256 colors.
//
// Parameters:
//   - dst: receives one number for each pixel.
//   - m: the image.
//   - y: the number of the row.
func Numbers(dst []byte, m *raster.Image, y int) {
	row, n, index := m.Row(y), len(m.Channels()), m.Offset(raster.Index)
	for x := range dst {
		dst[x] = byte(row[x*n+index])
	}
}
