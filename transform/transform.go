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

// Changed: ported to Go from MagickCore/image.c and MagickCore/transform.c in ImageMagick 7.1.2-39.

// Package transform changes the size, the position and the direction of images.
//
// Each function returns a new image and does not change its input. The coordinate (0,0) is the pixel at the top left. The positive
// directions are right and down.
package transform

import (
	"errors"
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	epsilon = 1e-12            // Values with a smaller difference are equal.
	unit    = 1.0 / raster.Max // The factor from a sample to a number from 0 to 1.
	maxSize = math.MaxInt / 8  // No image has this width or height. Calculations with it do not overflow.
)

// ErrOutside is the error for an area that has no pixels of the image.
var ErrOutside = errors.New("the area does not contain a part of the image")

// pageOf returns the page of an image. If the page has no size, the result has the size of the image. ImageMagick does this when it
// reads a file.
func pageOf(m *raster.Image) raster.Page {
	page := m.Page
	if page.Width == 0 {
		page.Width = m.Width()
	}
	if page.Height == 0 {
		page.Height = m.Height()
	}
	return page
}

// NewScaled makes an image with a different size, and changes its page by the same factor. The samples are 0.
//
// Parameters:
//   - m: the image that gives the channels and the metadata.
//   - width, height: the new size in pixels.
func NewScaled(m *raster.Image, width, height int) (*raster.Image, error) {
	result, err := m.NewLike(width, height)
	if err == nil {
		result.Page = scalePage(m, width, height)
	}
	return result, err
}

// scalePage returns the page of an image after a change of its size.
//
// Parameters:
//   - m: the image.
//   - width, height: the new size in pixels.
func scalePage(m *raster.Image, width, height int) raster.Page {
	x, y := float64(width)/float64(m.Width()), float64(height)/float64(m.Height())
	page := pageOf(m)
	page.Width = int(math.Floor(float64(x*float64(page.Width)) + 0.5))
	page.Height = int(math.Floor(float64(y*float64(page.Height)) + 0.5))
	// ImageMagick uses one factor for the offset if the two factors are almost equal.
	if math.Abs(x-y) < 2 {
		x = min(x, y)
		y = x
	}
	page.X = int(math.Ceil(float64(x*float64(m.Page.X)) - 0.5))
	page.Y = int(math.Ceil(float64(y*float64(m.Page.Y)) - 0.5))
	return page
}

// newFilled makes an image with one color. A gray image becomes a color image if the color is not gray.
//
// Parameters:
//   - m: the image that gives the channels and the metadata.
//   - width, height: the size in pixels.
//   - color: the color. Refer to [Conform].
func newFilled(m *raster.Image, width, height int, color raster.Color) (*raster.Image, error) {
	if !m.Has(raster.Green) && !color.IsGray() && m.Space != raster.GRAY {
		// The other metadata and the size come from the arguments, thus one pixel is sufficient.
		small, err := m.NewLike(1, 1)
		if err != nil {
			return nil, err
		}
		if m, err = direct(small, false, true); err != nil {
			return nil, err
		}
	}
	return m.NewFilled(width, height, Conform(color, m.Space))
}

// Conform adapts a color from the user to the color space of an image. As in ImageMagick, only CMYK has a conversion. For all other
// spaces, the components of the color are the samples.
//
// ImageMagick has a different result for a color with a gray name, such as gray50, because it does not decode the gamma of such a
// color. A [raster.Color] does not contain the name, thus the result here is the same as for #7f7f7f.
//
// Parameters:
//   - color: the color.
//   - space: the color space of the image.
func Conform(color raster.Color, space raster.Colorspace) raster.Color {
	if space == raster.CMYK {
		return colors.ConvertColor(color, raster.SRGB, space, colors.Options{})
	}
	return color
}

// direct is the same as [raster.Image.Direct], but it can also change an image with linear gray samples to a color image. As in
// ImageMagick, the samples of the gray image do not change, although their meaning is different in the new color space.
//
// Parameters:
//   - alpha: the result must have an alpha channel.
//   - color: the result must have three or more color channels.
func direct(m *raster.Image, alpha, color bool) (*raster.Image, error) {
	if !color || m.Has(raster.Green) || m.Space == raster.GRAY {
		return m.Direct(alpha, color)
	}
	if alpha || m.Has(raster.Alpha) {
		return m.Arrange(raster.SRGB, raster.Alpha)
	}
	return m.Arrange(raster.SRGB)
}

// TransparentPixel returns an image with one transparent pixel. It is the result for an area without pixels.
//
// Parameters:
//   - m: the image that gives the channels and the metadata.
//   - width, height: the size of the page.
func TransparentPixel(m *raster.Image, width, height int) (*raster.Image, error) {
	color := m.Background
	color.Alpha = 0
	result, err := newFilled(m, 1, 1, color)
	if err == nil {
		result.Page, result.AlphaMode = raster.Page{Width: width, Height: height, X: -1, Y: -1}, raster.AlphaBlend
	}
	return result, err
}

// limit makes a number from the user so small that calculations with it cannot overflow.
func limit(v int) int { return min(max(v, -maxSize), maxSize) }
