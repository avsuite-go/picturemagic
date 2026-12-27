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

// Changed: ported to Go from MagickCore/image.c and MagickCore/pixel.c in ImageMagick 7.1.2-39.

package raster

import (
	"errors"
	"fmt"
	"slices"
)

// ErrConversion is the error for a change of the color space that the port does not have.
var ErrConversion = errors.New("the conversion between these color spaces is not available")

// Direct returns an image with the same pixels but without a palette. An operation that makes new colors needs such an image.
//
// If no change is necessary, the result is the image itself.
//
// Parameters:
//   - alpha: the result must have an alpha channel. A new alpha channel is opaque.
//   - color: the result must have three color channels, or four for CMYK.
func (m *Image) Direct(alpha, color bool) (*Image, error) {
	alpha = alpha || m.Has(Alpha)
	space := m.Space
	if color && len(space.Channels()) == 1 {
		if space != GRAY {
			return nil, fmt.Errorf("from %v to %v: %w", space, SRGB, ErrConversion)
		}
		space = SRGB
	}
	if space == m.Space && alpha == m.Has(Alpha) && !m.Has(Index) && m.Palette == nil {
		return m, nil
	}
	var more []Channel
	if alpha {
		more = []Channel{Alpha}
	}
	for _, c := range []Channel{MaskRead, MaskWrite} { // Refer to [Image.Together].
		if m.Has(c) {
			more = append(more, c)
		}
	}
	result, err := m.Arrange(space, more...)
	if err != nil {
		return nil, err
	}
	return result.withMasks(m), nil
}

// Blended returns an image with an alpha channel that has the mode [AlphaBlend], and without a palette. If the image has no such alpha
// channel, all pixels of the result are opaque.
//
// If no change is necessary, the result is the image itself.
func (m *Image) Blended() (*Image, error) {
	result, err := m.Direct(true, false)
	if err != nil || m.Has(Alpha) && m.AlphaMode == AlphaBlend || !m.Has(Alpha) && m.WriteMask == nil {
		return result, err
	}
	if result == m {
		result = m.Clone().withMasks(m)
	}
	result.AlphaMode = AlphaBlend
	result.FillAlpha(Max, !m.Has(Alpha))
	return result, nil
}

// WithAlpha returns an image with an alpha channel and without a palette. If the image has no alpha channel, all pixels of the result are
// opaque. But if the image has a mask, they are transparent, because the operation after this one cannot change all of them.
func (m *Image) WithAlpha() (*Image, error) {
	result, err := m.Direct(true, false)
	if err != nil || m.Has(Alpha) || m.ReadMask == nil && m.WriteMask == nil {
		return result, err
	}
	result.Map(Select(Alpha), func(float32) float32 { return 0 })
	return result, nil
}

// FillAlpha gives the same alpha value to all pixels, and changes the image itself. If the image has a write mask, ImageMagick changes
// only the pixels that the mask protects from other operations.
//
// Parameters:
//   - value: the alpha value.
//   - isNew: the image did not have an alpha channel before. It is then transparent in the pixels that do not get the value.
func (m *Image) FillAlpha(value float32, isNew bool) {
	for i, j := 0, m.Offset(Alpha); j < len(m.Pix); i, j = i+1, j+len(m.channels) {
		if m.WriteMask == nil || m.WriteMask[i] > Max/2 {
			m.Pix[j] = value
		} else if isNew {
			m.Pix[j] = 0
		}
	}
}

// Arrange returns an image with the same samples but with other channels. It does not convert the samples to the new color space.
//
// A gray image gives equal samples to the three color channels. If the gray image is the result, it gets the samples of red. A
// new alpha channel is opaque. The result has a palette only if it has the channel [Index]. It has no masks.
//
// Parameters:
//   - space: the color space of the result.
//   - more: the channels that are not colors.
func (m *Image) Arrange(space Colorspace, more ...Channel) (*Image, error) {
	var palette []Color
	if slices.Contains(more, Index) {
		palette = slices.Clone(m.Palette)
	}
	result, err := m.newAs(m.width, m.height, space, more, palette)
	if err != nil {
		return nil, err
	}
	result.Type = TypeUnknown

	// Copy one channel at a time. The offset -1 is for a new alpha channel.
	n, step := len(m.channels), len(result.channels)
	r, g, b := m.ColorOffsets()
	from := [channelCount]int{r, g, b, m.Offset(Black), m.Offset(Alpha), m.Offset(Index), m.Offset(MaskRead), m.Offset(MaskWrite)}
	for to, channel := range result.channels {
		source := from[channel]
		for i, j := to, source; i < len(result.Pix); i, j = i+step, j+n {
			switch {
			case source >= 0:
				result.Pix[i] = m.Pix[j]
			case channel == Alpha:
				result.Pix[i] = Max
			}
		}
	}
	return result, nil
}

// NewFilled makes an image with the color space and the metadata of another image, and with one color in all pixels.
//
// The result has an alpha channel if the other image has one, or if the color is not opaque. The result of a [GRAY] image has three
// color channels if the color is not gray. The result has no palette.
//
// Parameters:
//   - width, height: the size in pixels.
//   - color: the color, in the color space of the image. The function does no conversion.
func (m *Image) NewFilled(width, height int, color Color) (*Image, error) {
	space := m.Space
	if len(space.Channels()) == 1 && !color.IsGray() {
		if space != GRAY {
			return nil, fmt.Errorf("from %v to %v: %w", space, SRGB, ErrConversion)
		}
		space = SRGB
	}
	var more []Channel
	if m.Has(Alpha) || color.Alpha != Max {
		more = []Channel{Alpha}
	}
	result, err := New(width, height, space, more...)
	if err != nil {
		return nil, err
	}
	result.Depth, result.Metadata = m.Depth, m.Metadata.Clone()
	values := [channelCount]float32{Red: color.Red, Green: color.Green, Blue: color.Blue, Black: color.Black, Alpha: color.Alpha}
	for i, channel := range result.channels {
		result.Pix[i] = values[channel]
	}
	// Each step copies all pixels that are ready, thus their number doubles.
	for done := len(result.channels); done < len(result.Pix); done *= 2 {
		copy(result.Pix[done:], result.Pix[:done])
	}
	return result, nil
}
