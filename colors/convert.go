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

// Changed: ported to Go from MagickCore/colorspace.c in ImageMagick 7.1.2-39.

// Package colors has the operations on the colors of an image, the names of the colors, and the text form of colors.
package colors

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Options has the settings of [Convert]. The zero value is the usual setting.
type Options struct {
	Illuminant Illuminant // The color of white for Lab, Luv and their variants.
}

// Convert returns the image in a different color space. It goes through SRGB, as ImageMagick does. The samples of the result can be
// outside of the usual range.
//
// Some spaces use properties of the image. Jzazbz uses "white-luminance". Log uses "film-gamma", "reference-black" and
// "reference-white".
//
// Parameters:
//   - m: the image. It does not change. Its write mask protects the samples, but not the color space.
//   - space: the color space of the result. For Transparent, the result has the space SRGB.
//   - o: the settings.
func Convert(m *raster.Image, space raster.Colorspace, o Options) (*raster.Image, error) {
	to := space
	if to == raster.Transparent && m.Space != to {
		to = raster.SRGB
	}
	result, err := m.NewSpace(to)
	if err != nil {
		return nil, err
	}
	steps := path(m.Space, space, &m.Metadata, o)
	if m.Space != space {
		setMetadata(result)
	}
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			convertRow(result, m, y, steps)
		}
	})
	if m.Space == space {
		return result.SetMasks(m.ReadMask, m.WriteMask), nil
	}
	return result.Protect(m, 0)
}

// ConvertColor returns a color in a different color space. The alpha component does not change.
//
// Parameters:
//   - c: the color.
//   - from, to: the color space of the color and of the result.
//   - o: the settings.
func ConvertColor(c raster.Color, from, to raster.Colorspace, o Options) raster.Color {
	p := pixel{float64(c.Red), float64(c.Green), float64(c.Blue), float64(c.Black)}
	if to == raster.CMYK && isScreen(from) {
		p = p.each(Decode) // ImageMagick uses linear light for one color, but not for an image.
	}
	for _, step := range path(from, to, &raster.Metadata{}, o) {
		p = step(p).stored()
	}
	return raster.Color{Red: float32(p.x), Green: float32(p.y), Blue: float32(p.z), Black: float32(p.black), Alpha: c.Alpha}
}

// path returns the functions that change a color from one color space to another.
//
// Parameters:
//   - from, to: the color spaces.
//   - data: the metadata of the image.
//   - o: the settings.
func path(from, to raster.Colorspace, data *raster.Metadata, o Options) []func(pixel) pixel {
	var steps []func(pixel) pixel
	switch {
	case from == to:
		return nil
	case isScreen(from) && isScreen(to):
		return append(steps, plain.decode) // ImageMagick rounds the samples to integers here.
	}
	if !isScreen(from) {
		steps = append(steps, newModel(from, data, o).decode)
	}
	if !isScreen(to) {
		steps = append(steps, newModel(to, data, o).encode)
	}
	return steps
}

// isScreen tells if the samples are the same as in SRGB.
func isScreen(space raster.Colorspace) bool {
	return space == raster.SRGB || space == raster.Transparent
}

// Relabel returns an image with the same samples in a different color space. The function does not convert the samples. A gray image
// gives equal samples to the three color channels, and a gray result gets the samples of red.
//
// Parameters:
//   - m: the image. It does not change.
//   - space: the color space of the result.
//   - more: the channels of the result that are not colors.
func Relabel(m *raster.Image, space raster.Colorspace, more ...raster.Channel) (*raster.Image, error) {
	result, err := m.Arrange(space, more...)
	if err != nil {
		return nil, err
	}
	if result.Type = m.Type; space != m.Space {
		SetLight(result)
		if space == raster.CMYK {
			result.Type = m.Type
		}
	}
	return result, nil
}

// setMetadata sets the metadata after a conversion to a new color space.
func setMetadata(m *raster.Image) {
	m.RemoveProfile("icc")
	m.RemoveProfile("icm")
	SetLight(m)
}

// SetLight sets the gamma and the intent for a new color space. The type changes only for gray and for CMYK. The
// function changes the image.
//
// Parameters:
//   - m: the image, which already has the new color space.
func SetLight(m *raster.Image) {
	m.Gamma, m.Chromaticities, m.Intent = 1/2.2, nil, raster.Perceptual
	switch m.Space {
	case raster.GRAY:
		m.Type, m.Intent = raster.Grayscale, raster.IntentUnknown
	case raster.CMYK:
		if m.Type = raster.ColorSeparation; m.Has(raster.Alpha) {
			m.Type = raster.ColorSeparationAlpha
		}
	case raster.LinearGRAY:
		m.Type, m.Intent, m.Gamma = raster.Grayscale, raster.IntentUnknown, 1
	case raster.RGB, raster.SCRGB, raster.XYZ, raster.XyY:
		m.Intent, m.Gamma = raster.IntentUnknown, 1
	}
}

// convertRow calculates one row.
//
// Parameters:
//   - to, from: the images.
//   - y: the number of the row.
//   - steps: the functions for each pixel. A function gets the result of the function before it.
func convertRow(to, from *raster.Image, y int, steps []func(pixel) pixel) {
	src, dst := from.Row(y), to.Row(y)
	r, g, b := from.ColorOffsets()
	black, alpha, n := from.Offset(raster.Black), from.Offset(raster.Alpha), len(from.Channels())
	// A gray image has one position for the three colors. The functions then give three equal numbers.
	toR, toG, toB := to.ColorOffsets()
	toBlack, toAlpha, toN := to.Offset(raster.Black), to.Offset(raster.Alpha), len(to.Channels())
	for ; len(src) >= n && len(dst) >= toN; src, dst = src[n:], dst[toN:] {
		p := pixel{x: float64(src[r]), y: float64(src[g]), z: float64(src[b])}
		if black >= 0 {
			p.black = float64(src[black])
		}
		for _, step := range steps {
			p = step(p).stored()
		}
		dst[toR], dst[toG], dst[toB] = float32(p.x), float32(p.y), float32(p.z)
		if toBlack >= 0 {
			dst[toBlack] = float32(p.black)
		}
		if toAlpha >= 0 {
			dst[toAlpha] = src[alpha]
		}
	}
}

// pixel has the components of one color. A gray color has three equal components.
type pixel struct{ x, y, z, black float64 }

// times multiplies all components with a factor.
func (p pixel) times(f float64) pixel { return pixel{f * p.x, f * p.y, f * p.z, f * p.black} }

// each applies a function to the three colors.
func (p pixel) each(f func(float64) float64) pixel { return pixel{f(p.x), f(p.y), f(p.z), p.black} }

// stored rounds the components in the same way as the samples of an image.
func (p pixel) stored() pixel { return pixel{store(p.x), store(p.y), store(p.z), store(p.black)} }

// store rounds a number to a sample. A number that is not possible becomes 0.
func store(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return float64(float32(v))
}
