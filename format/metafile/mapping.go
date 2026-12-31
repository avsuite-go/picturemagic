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

package metafile

import (
	"math"

	"github.com/avsuite-go/picturemagic/draw"
)

// mode tells how the numbers of a file become positions on the page.
type mode uint32

// These are the modes.
const (
	pixelMode         mode = 1
	lowMetricMode     mode = 2 // 0.1 mm. In the modes with a fixed unit, the y axis goes up.
	highMetricMode    mode = 3 // 0.01 mm
	lowEnglishMode    mode = 4 // 0.01 inch
	highEnglishMode   mode = 5 // 0.001 inch
	twipMode          mode = 6 // 1/1440 inch
	isotropicMode     mode = 7 // The file gives the units, which are the same in the two directions.
	anisotropicMode   mode = 8
	millimetersInInch      = 25.4
)

// units has the length of the unit of each fixed mode in millimeters.
var units = map[mode]float64{lowMetricMode: 0.1, highMetricMode: 0.01, lowEnglishMode: millimetersInInch / 100,
	highEnglishMode: millimetersInInch / 1000, twipMode: millimetersInInch / 1440}

// mapping changes positions of the file to positions on the page. The window is an area in units of the file, and the view is the same
// area on the page.
type mapping struct {
	mode                 mode
	window, view         draw.Point // The origins.
	windowSize, viewSize draw.Point
	density              draw.Point  // The number of pixels in a millimeter of the page, for the modes with a fixed unit.
	world                draw.Affine // Applies before the window.
}

// matrix returns the matrix of the mapping.
func (m *mapping) matrix() draw.Affine {
	x, y := 1.0, 1.0
	switch m.mode {
	case isotropicMode, anisotropicMode:
		if m.windowSize.X != 0 && m.windowSize.Y != 0 {
			x, y = m.viewSize.X/m.windowSize.X, m.viewSize.Y/m.windowSize.Y
		}
		if m.mode == isotropicMode {
			size := min(math.Abs(x), math.Abs(y))
			x, y = math.Copysign(size, x), math.Copysign(size, y)
		}
	default:
		if unit, found := units[m.mode]; found {
			x, y = unit*m.density.X, -unit*m.density.Y
		}
	}
	page := draw.Affine{SX: x, SY: y, TX: m.view.X - float64(m.window.X*x), TY: m.view.Y - float64(m.window.Y*y)}
	return page.Times(m.world)
}

// scale multiplies a size with two fractions.
//
// Parameters:
//   - size: the size.
//   - x, dx, y, dy: the numerators and the denominators. A fraction with the denominator 0 has no effect.
func scale(size *draw.Point, x, dx, y, dy int) {
	if dx != 0 && dy != 0 && x != 0 && y != 0 {
		size.X *= float64(x) / float64(dx)
		size.Y *= float64(y) / float64(dy)
	}
}
