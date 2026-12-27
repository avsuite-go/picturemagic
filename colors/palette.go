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

// Changed: ported to Go from CycleColormapImage in MagickCore/colormap.c and SortImagePixels in MagickCore/pixel.c in ImageMagick 7.1.2-39.

package colors

import (
	"cmp"
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Cycle replaces the color of each pixel with a later color in the palette. After the last color, it continues with the first.
//
// Parameters:
//   - m: the image. It does not change. If it has no palette, the function makes one with a maximum of 256 colors.
//   - distance: the number of positions in the palette. A negative number selects colors before the color.
//   - dither: the method for the new palette.
func Cycle(m *raster.Image, distance int, dither Dither) (*raster.Image, error) {
	var err error
	if m.Has(raster.Index) {
		m = m.Clone()
	} else if m, err = SetType(m, raster.Paletted, dither); err != nil {
		return nil, err
	}
	size := len(m.Palette)
	distance = (distance%size + size) % size
	index, n := m.Offset(raster.Index), len(m.Channels())
	for i := index; i < len(m.Pix); i += n {
		m.Pix[i] = float32((int(m.Pix[i]) + distance) % size)
	}
	applyPalette(m)
	return m, nil
}

// SortRows sorts the pixels of each row by their brightness, with the darkest pixel first.
//
// Parameters:
//   - m: the image. It does not change.
func SortRows(m *raster.Image) *raster.Image {
	result, light, n := m.Clone(), Brightness(m), len(m.Channels())
	type position struct {
		light float64
		x     int
	}
	parallel.Rows(m.Height(), func(y, end int) {
		order := make([]position, m.Width())
		for ; y < end; y++ {
			from, to := m.Row(y), result.Row(y)
			for x := range order {
				order[x] = position{light(from[x*n:]), x}
				if order[x].light != order[x].light {
					order[x].light = math.Inf(-1)
				}
			}
			slices.SortFunc(order, func(a, b position) int { return cmp.Or(cmp.Compare(a.light, b.light), a.x-b.x) })
			for x, p := range order {
				copy(to[x*n:(x+1)*n], from[p.x*n:])
			}
		}
	})
	return result
}
