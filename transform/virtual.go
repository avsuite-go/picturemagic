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

// Changed: ported to Go from MagickCore/cache.c in ImageMagick 7.1.2-39.

package transform

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/raster"
)

// VirtualPixel is a method to get a color for a position outside of the image.
type VirtualPixel uint8

// These are the methods. In the descriptions, the background is the color in the metadata of the image.
const (
	VirtualUnknown            VirtualPixel = iota // The same as VirtualEdge.
	VirtualBackground                             // The background.
	VirtualBlack                                  // Black.
	VirtualCheckerTile                            // Copies of the image and tiles with the background, in turn.
	VirtualDither                                 // Pixels that are not more than 32 pixels away, in a fixed pattern.
	VirtualEdge                                   // The nearest pixel of the image.
	VirtualGray                                   // Gray.
	VirtualHorizontalTile                         // Copies of the image at the left and at the right. The background above and below.
	VirtualHorizontalTileEdge                     // Copies of the image at the left and at the right. The nearest pixel above and below.
	VirtualMirror                                 // Copies of the image. Each second copy is a mirror image.
	VirtualRandom                                 // A pixel at a random position. The result is not the same each time.
	VirtualTile                                   // Copies of the image.
	VirtualTransparent                            // Transparent black. The result has an alpha channel.
	VirtualVerticalTile                           // Copies of the image above and below. The background at the left and at the right.
	VirtualVerticalTileEdge                       // Copies of the image above and below. The nearest pixel at the left and at the right.
	VirtualWhite                                  // White.
)

// virtualPixels has the names of the methods in ImageMagick.
var virtualPixels = [...]string{
	"Undefined", "Background", "Black", "CheckerTile", "Dither", "Edge", "Gray", "HorizontalTile", "HorizontalTileEdge", "Mirror",
	"Random", "Tile", "Transparent", "VerticalTile", "VerticalTileEdge", "White",
}

// String returns the name that ImageMagick uses.
func (v VirtualPixel) String() string { return virtualPixels[v] }

// ParseVirtualPixel returns the method with a name. The second result tells if the name is known. The function ignores the case of
// the letters, and the characters "-" and "_".
func ParseVirtualPixel(text string) (VirtualPixel, bool) {
	switch text = simplify(text); text {
	case "none":
		return VirtualTransparent, true
	case "constant":
		return VirtualBackground, true
	}
	i, known := find(virtualPixels[:], text)
	return VirtualPixel(i), known
}

// simplify changes a name to a form that is easy to compare: small letters without the characters "-" and "_".
func simplify(text string) string {
	return strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(text))
}

// find returns the position of a name in a list, or 0 if the list does not have it. The second result tells if the name is known.
//
// Parameters:
//   - names: the list. The comparison ignores the case of the letters.
//   - text: the result of [simplify].
func find(names []string, text string) (int, bool) {
	i := slices.IndexFunc(names, func(name string) bool { return strings.EqualFold(name, text) })
	return max(i, 0), i >= 0
}

// source gives the pixels of an image, and the colors for the positions outside of it.
type source struct {
	m                *raster.Image
	width, height, n int // The size of the image and the number of channels.
	virtual          VirtualPixel
	outside          []float32 // The color for the methods that use only one color outside of the image.
	opaque           bool      // The alpha channel is new, thus all pixels are opaque.
}

// newSource prepares an image for the access at all positions.
//
// Parameters:
//   - m: the image.
//   - virtual: the method for the positions outside.
//   - alpha, color: the pixels must have an alpha channel, or more than a gray channel.
func newSource(m *raster.Image, virtual VirtualPixel, alpha, color bool) (*source, error) {
	background, needsAlpha := m.Background, alpha
	alpha = m.Has(raster.Alpha)
	switch virtual {
	case VirtualBackground:
		alpha, color = alpha || background.Alpha != raster.Max, color || !background.IsGray()
	case VirtualTransparent:
		alpha = true
	}
	wasGray := !m.Has(raster.Green)
	opaque := !alpha
	m, err := direct(m, alpha || needsAlpha, color && wasGray)
	if err != nil {
		return nil, err
	}
	fill := func(v float32) { background = raster.Color{Red: v, Green: v, Blue: v, Black: v, Alpha: raster.Max} }
	switch virtual {
	case VirtualBlack, VirtualTransparent:
		fill(0)
	case VirtualGray:
		fill(raster.Max / 2.0)
	case VirtualWhite:
		fill(raster.Max)
	case VirtualBackground:
	default:
		if wasGray { // The tiles of ImageMagick have only the last component of the background.
			background.Red, background.Green = background.Blue, background.Blue
		}
		if opaque {
			background.Alpha = raster.Max
		}
	}
	if virtual == VirtualTransparent {
		background.Alpha = 0
	}
	return &source{m, m.Width(), m.Height(), len(m.Channels()), virtual, colorSamples(m, background), opaque}, nil
}

// colorSamples returns the samples of a color. The function does not change the color space.
//
// Parameters:
//   - m: an image with the channels of the result.
//   - color: the color.
func colorSamples(m *raster.Image, color raster.Color) []float32 {
	result := make([]float32, len(m.Channels()))
	for i, channel := range m.Channels() {
		result[i] = [...]float32{raster.Red: color.Red, raster.Green: color.Green, raster.Blue: color.Blue, raster.Black: color.Black,
			raster.Alpha: color.Alpha, raster.Index: 0}[channel]
	}
	return result
}

// dither has the distances for [VirtualDither]. Subtract 32 from the values.
var dither = [8]int{0, 48, 12, 60, 3, 51, 15, 63}

// at returns the samples of the pixel at a position. The caller must not change them.
//
// Parameters:
//   - x, y: the position. It can be outside of the image.
func (s *source) at(x, y int) []float32 {
	outsideX, outsideY := uint(x) >= uint(s.width), uint(y) >= uint(s.height)
	if outsideX || outsideY {
		switch s.virtual {
		case VirtualUnknown, VirtualEdge:
			x, y = near(x, s.width), near(y, s.height)
		case VirtualRandom:
			x, y = rand.IntN(s.width), rand.IntN(s.height)
		case VirtualDither:
			x, y = near(limit(x)+dither[x&7]-32, s.width), near(limit(y)+dither[y&7]-32, s.height)
		case VirtualTile, VirtualMirror, VirtualCheckerTile:
			var copyX, copyY int
			copyX, x = tile(x, s.width)
			copyY, y = tile(y, s.height)
			if s.virtual == VirtualCheckerTile && (copyX^copyY)&1 != 0 {
				return s.outside
			}
			if s.virtual == VirtualMirror && copyX&1 != 0 {
				x = s.width - 1 - x
			}
			if s.virtual == VirtualMirror && copyY&1 != 0 {
				y = s.height - 1 - y
			}
		case VirtualHorizontalTile, VirtualHorizontalTileEdge:
			if outsideY && s.virtual == VirtualHorizontalTile {
				return s.outside
			}
			_, x = tile(x, s.width)
			y = near(y, s.height)
		case VirtualVerticalTile, VirtualVerticalTileEdge:
			if outsideX && s.virtual == VirtualVerticalTile {
				return s.outside
			}
			x = near(x, s.width)
			_, y = tile(y, s.height)
		default:
			return s.outside
		}
	}
	i := (y*s.width + x) * s.n
	return s.m.Pix[i : i+s.n : i+s.n]
}

// near returns the position in an image that is the nearest to a position.
//
// Parameters:
//   - v: the position.
//   - size: the width or the height of the image.
func near(v, size int) int { return min(max(v, 0), size-1) }

// tile finds a position in a sequence of copies of an image.
//
// Parameters:
//   - v: the position.
//   - size: the width or the height of the image.
//
// It returns the number of the copy and the position in the copy.
func tile(v, size int) (number, position int) {
	number, position = v/size, v%size
	if position < 0 {
		number, position = number-1, position+size
	}
	return number, position
}

// reachable tells if calculations with a position do not overflow. ImageMagick gives an error for such a position.
//
// Parameters:
//   - x, y: the position.
func (s *source) reachable(x, y int) bool {
	return limit(x) == x && limit(y) == y && y <= math.MaxInt/s.width && y >= math.MinInt/s.width
}

// toInt changes a number to an integer. It removes the fraction. The result for a number without a value is 0.
func toInt(v float64) int {
	switch {
	case v != v:
		return 0
	case v >= math.MaxInt:
		return math.MaxInt
	case v <= math.MinInt:
		return math.MinInt
	}
	return int(v)
}
