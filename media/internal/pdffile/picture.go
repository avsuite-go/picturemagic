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

package pdffile

import (
	"bytes"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/media/internal/samples"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// Picture adds a picture, and returns its name. If many pixels are in one pixel of the page, it uses their average.
//
// Parameters:
//   - colors: the picture. It is gray if it has one component for each pixel, or has the colors red, green and blue. If it has only one
//     pixel, all pixels of the picture have this color.
//   - shades: the alpha values with one component for each pixel, or nil.
//   - m: changes a square with the size 1 to the area of the picture on the page.
//   - pixel: the size of a pixel of the page.
func (d *Document) Picture(colors, shades *samples.Picture, m shape.Matrix, pixel float64) string {
	count := func(size int, x, y float64) int {
		return int(max(1, min(float64(size), float64(size)*pixel/math.Hypot(x, y))))
	}
	size := colors
	if shades != nil {
		size = shades
	}
	columns, rows := count(size.Width, m[0], m[1]), count(size.Height, m[2], m[3])
	block := columns*rows > 1
	switch {
	case shades == nil && block:
		colors = colors.Reduce(columns, rows)
	case shades != nil && colors.Width*colors.Height == 1:
		if block {
			shades = shades.Reduce(columns, rows)
		}
		colors = &samples.Picture{Width: shades.Width, Height: shades.Height, Components: colors.Components,
			Pix: bytes.Repeat(colors.Pix, shades.Width*shades.Height)}
	case shades != nil && block:
		colors, shades = colors.ReduceVisible(shades, columns, rows)
	}
	mask := ""
	if shades != nil {
		mask = fmt.Sprintf("/SMask %d 0 R", d.Stream(pictureText(shades), shades.Pix))
	}
	return d.Resource("XObject", StreamObject(pictureText(colors)+mask, colors.Pix))
}

// pictureText returns the entries of the dictionary for a picture.
func pictureText(s *samples.Picture) string {
	space := "DeviceGray"
	if s.Components == 3 {
		space = "DeviceRGB"
	}
	return fmt.Sprintf("/Subtype/Image/BitsPerComponent 8/Width %d/Height %d/ColorSpace/%s", s.Width, s.Height, space)
}
