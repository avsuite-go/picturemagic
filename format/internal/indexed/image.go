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

// Changed: ported to Go from MagickCore/colormap.c and MagickCore/colormap-private.h in ImageMagick 7.1.2-39.

package indexed

import (
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// MaxColors is the largest number of colors in a palette.
const MaxColors = 65536

// Ramp returns a palette from black to white. This is the palette of ImageMagick for a file without colors.
//
// Parameters:
//   - count: the number of colors.
func Ramp(count int) []raster.Color {
	palette := make([]raster.Color, count)
	step := raster.Max / float64(max(count-1, 1))
	for i := range palette {
		v := float32(float64(i) * step)
		palette[i] = raster.Color{Red: v, Green: v, Blue: v, Alpha: raster.Max}
	}
	return palette
}

// Bytes returns the colors of a palette in a file. All colors are opaque. If the file has fewer colors, the others are black.
//
// Parameters:
//   - data: the bytes of red, green and blue for each color.
//   - count: the number of colors in the palette.
func Bytes(data []byte, count int) []raster.Color {
	palette := make([]raster.Color, count)
	for i := range palette {
		palette[i].Alpha = raster.Max
		if c := data[min(3*i, len(data)):]; len(c) >= 3 {
			palette[i].Red, palette[i].Green, palette[i].Blue = raster.From8(c[0]), raster.From8(c[1]), raster.From8(c[2])
		}
	}
	return palette
}

// NewImage makes an SRGB image with a palette, and the painter for its rows.
//
// Parameters:
//   - o: the options of the reader.
//   - width, height: the size in pixels.
//   - palette: the colors. There must be one or more.
//   - more: the channels other than the colors and [raster.Index], such as [raster.Alpha].
func NewImage(o *format.DecodeOptions, width, height int, palette []raster.Color, more ...raster.Channel) (*raster.Image, *Painter, error) {
	m, err := o.NewImage(width, height, raster.SRGB, append(more, raster.Index)...)
	if err != nil {
		return nil, nil, err
	}
	m.Palette = palette
	return m, NewPainter(m, palette), nil
}

// Unpack reads the color numbers of a row. The first pixel is in the highest bits of a byte.
//
// Parameters:
//   - dst: receives one number for each pixel.
//   - src: the bytes of the row.
//   - bits: the number of bits of a color number: 1, 2, 4 or 8.
func Unpack(dst, src []byte, bits int) {
	switch bits {
	case 1:
		for x := range dst {
			dst[x] = src[x/8] >> (7 - x%8) & 1
		}
	case 2:
		for x := range dst {
			dst[x] = src[x/4] >> (6 - x%4*2) & 3
		}
	case 4:
		for x := range dst {
			dst[x] = src[x/2] >> (4 - x%2*4) & 15
		}
	default:
		copy(dst, src)
	}
}

// Has tells if an image has a palette with not more colors than a number.
func Has(m *raster.Image, count int) bool { return m.Has(raster.Index) && len(m.Palette) <= count }
