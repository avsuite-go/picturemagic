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

// Changed: ported to Go from MagickCore/channel.c in ImageMagick 7.1.2-39.

package composite

import (
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// AlphaChange is a change of the alpha channel for [SetAlpha].
type AlphaChange uint8

// These are the values of [AlphaChange].
//
// Some of them set [raster.AlphaMode]. If the mode is not [raster.AlphaBlend], the changes AlphaDeactivate, AlphaDiscrete, AlphaOn
// and AlphaReset make the image opaque, and AlphaBackground, AlphaOff, AlphaOffIfOpaque and AlphaRemove have no effect.
const (
	AlphaUndefined    AlphaChange = iota // No change.
	AlphaActivate                        // Use the alpha channel again. A new channel is transparent.
	AlphaAssociate                       // Multiply the colors by the alpha values.
	AlphaBackground                      // Give the background color to the transparent pixels.
	AlphaCopy                            // Make the alpha values from the brightness.
	AlphaDeactivate                      // Keep the alpha values, but do not let operations change them.
	AlphaDiscrete                        // Keep the alpha values, but as a channel that is independent from the colors.
	AlphaDisassociate                    // Divide the colors by the alpha values.
	AlphaExtract                         // Make a gray image from the alpha values.
	AlphaOff                             // Remove the channel.
	AlphaOffIfOpaque                     // Remove the channel if no pixel is transparent.
	AlphaOn                              // Add an opaque channel if there is none.
	AlphaOpaque                          // Make all pixels opaque.
	AlphaRemove                          // Put the image on the background color.
	AlphaReset                           // The same as AlphaOn. Its name in ImageMagick is "Set".
	AlphaShape                           // Make the alpha values from the brightness, and give the background color to all pixels.
	AlphaTransparent                     // Make all pixels transparent.
)

// alphaChanges has the names that ImageMagick uses.
var alphaChanges = [...]string{
	"Undefined", "Activate", "Associate", "Background", "Copy", "Deactivate", "Discrete", "Disassociate", "Extract", "Off",
	"OffIfOpaque", "On", "Opaque", "Remove", "Set", "Shape", "Transparent",
}

// String returns the name that ImageMagick uses.
func (a AlphaChange) String() string { return alphaChanges[a] }

// ParseAlphaChange returns the change with a name. The second result tells if the name is known. The function ignores the case of
// the letters.
func ParseAlphaChange(text string) (AlphaChange, bool) {
	if strings.EqualFold(text, "Reset") {
		return AlphaReset, true
	}
	i := slices.IndexFunc(alphaChanges[:], func(name string) bool { return strings.EqualFold(name, text) })
	return AlphaChange(max(i, 0)), i >= 0
}

// SetAlpha changes the alpha channel of an image. The background color comes from the metadata of the image.
//
// If no change is necessary, the result is the image itself.
//
// Parameters:
//   - m: the image. It does not change.
//   - change: the change.
//   - channels: the channels that change. Only AlphaAssociate, AlphaDisassociate and AlphaExtract use it.
func SetAlpha(m *raster.Image, change AlphaChange, channels raster.Selection) (*raster.Image, error) {
	blends := m.Has(raster.Alpha) && m.AlphaMode == raster.AlphaBlend
	switch change {
	case AlphaActivate:
		if m.Has(raster.Alpha) {
			return withMode(m, raster.AlphaBlend)
		}
		return fillAlpha(m, 0)
	case AlphaDeactivate, AlphaDiscrete, AlphaOn, AlphaReset:
		mode := raster.AlphaBlend
		switch change {
		case AlphaDeactivate:
			mode = raster.AlphaCopy
		case AlphaDiscrete:
			mode = raster.AlphaUpdate
		}
		if !blends {
			var err error
			if m, err = fillAlpha(m, raster.Max); err != nil {
				return nil, err
			}
		}
		return withMode(m, mode)
	case AlphaOpaque:
		return fillAlpha(m, raster.Max)
	case AlphaTransparent:
		return fillAlpha(m, 0)
	case AlphaAssociate:
		return associate(m, channels)
	case AlphaDisassociate:
		return disassociate(m, channels)
	case AlphaCopy:
		m, err := m.WithAlpha()
		if err != nil {
			return nil, err
		}
		if m, err = Apply(m, m, Intensity, Options{Area: SourceArea}); err != nil {
			return nil, err
		}
		return withMode(m, raster.AlphaUpdate)
	case AlphaExtract:
		return extract(m, channels)
	case AlphaShape:
		return shape(m)
	}
	if !blends {
		return m, nil
	}
	switch change {
	case AlphaBackground:
		return clearColors(m)
	case AlphaOff:
		return dropAlpha(m)
	case AlphaOffIfOpaque:
		if m.IsOpaque() {
			return dropAlpha(m)
		}
	case AlphaRemove:
		return remove(m)
	}
	return m, nil
}

// others returns the channels that are not colors, but without alpha. The palette of an image needs them.
func others(m *raster.Image) []raster.Channel {
	if m.Has(raster.Index) {
		return []raster.Channel{raster.Index}
	}
	return nil
}

// withMode returns the image with a different [raster.AlphaMode]. The samples are not a copy.
func withMode(m *raster.Image, mode raster.AlphaMode) (*raster.Image, error) {
	if m.AlphaMode == mode {
		return m, nil
	}
	result := *m
	result.Metadata = m.Metadata.Clone()
	result.AlphaMode = mode
	return &result, nil
}

// dropAlpha returns the image without its alpha channel. The type and the palette stay.
func dropAlpha(m *raster.Image) (*raster.Image, error) {
	result, err := m.Arrange(m.Space, others(m)...)
	if err != nil {
		return nil, err
	}
	result.AlphaMode = raster.AlphaBlend
	return result.SetMasks(m.ReadMask, m.WriteMask), nil
}

// fillAlpha returns a copy of the image with the same alpha value in all pixels. Refer to
// [raster.Image.FillAlpha] for an image with a write mask.
//
// Parameters:
//   - value: the alpha value.
func fillAlpha(m *raster.Image, value float32) (*raster.Image, error) {
	result, err := m.Arrange(m.Space, append([]raster.Channel{raster.Alpha}, others(m)...)...)
	if err != nil {
		return nil, err
	}
	result.AlphaMode = raster.AlphaBlend
	result = result.SetMasks(m.ReadMask, m.WriteMask)
	result.FillAlpha(value, !m.Has(raster.Alpha))
	return result, nil
}

// copyDirect returns a copy of the image without a palette, and the positions of the selected colors in a pixel.
//
// Parameters:
//   - channels: the selection. The positions do not include alpha.
func copyDirect(m *raster.Image, channels raster.Selection) (*raster.Image, []int, error) {
	result, err := m.Direct(false, false)
	if err != nil {
		return nil, nil, err
	}
	if result == m {
		result = m.Clone()
	}
	result = result.SetMasks(nil, nil) // The caller changes the samples.
	result.Type = raster.TypeUnknown
	alpha := result.Offset(raster.Alpha)
	places := slices.DeleteFunc(result.Offsets(channels), func(i int) bool { return i == alpha })
	return result, places, nil
}

// associate multiplies the colors by the alpha values. If there is no alpha channel, the colors stay and the new channel is
// transparent, as in ImageMagick.
//
// Parameters:
//   - channels: the colors that change.
func associate(m *raster.Image, channels raster.Selection) (*raster.Image, error) {
	if !m.Has(raster.Alpha) {
		m, err := fillAlpha(m, 0)
		if err != nil {
			return nil, err
		}
		return withMode(m, raster.AlphaCopy)
	}
	return scaleColors(m, channels, raster.AlphaCopy, func(alpha float64) float64 { return alpha })
}

// disassociate divides the colors by the alpha values. It is the opposite of [associate].
//
// Parameters:
//   - channels: the colors that change.
func disassociate(m *raster.Image, channels raster.Selection) (*raster.Image, error) {
	if !m.Has(raster.Alpha) {
		var err error
		if m, err = fillAlpha(m, 0); err != nil {
			return nil, err
		}
	}
	return scaleColors(m, channels, raster.AlphaBlend, number.Reciprocal)
}

// scaleColors multiplies the colors of each pixel by a factor.
//
// Parameters:
//   - m: the image. It has an alpha channel.
//   - channels: the colors that change.
//   - mode: the mode of the result.
//   - factor: the function that returns the factor. Its parameter is the alpha value from 0 to 1.
func scaleColors(m *raster.Image, channels raster.Selection, mode raster.AlphaMode, factor func(float64) float64) (*raster.Image, error) {
	result, places, err := copyDirect(m, channels)
	if err != nil {
		return nil, err
	}
	result.AlphaMode = mode
	alpha := result.Offset(raster.Alpha)
	result.EachPixel(func(p []float32) {
		scale := factor(unit * float64(p[alpha]))
		for _, i := range places {
			p[i] = float32(scale * float64(p[i]))
		}
	})
	return result, nil
}

// extract replaces the colors with the alpha values, and removes the alpha channel. An image without alpha becomes white.
//
// Parameters:
//   - channels: the colors that change.
func extract(m *raster.Image, channels raster.Selection) (*raster.Image, error) {
	result, places, err := copyDirect(m, channels)
	if err != nil {
		return nil, err
	}
	alpha := result.Offset(raster.Alpha)
	result.EachPixel(func(p []float32) {
		value := float32(raster.Max)
		if alpha >= 0 {
			value = p[alpha]
		}
		for _, i := range places {
			p[i] = value
		}
	})
	if alpha < 0 {
		return result, nil
	}
	if result, err = result.Protect(m, channels); err != nil {
		return nil, err
	}
	return dropAlpha(result)
}

// onBackground returns a copy of the image that can have its background color, and the samples of this color for one pixel.
// The copy has an alpha channel.
func onBackground(m *raster.Image) (*raster.Image, []float32, error) {
	var err error
	if m.Space.IsGray() && !m.Background.IsGray() {
		if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
			return nil, nil, err
		}
	}
	result, err := m.Direct(true, false)
	if err != nil {
		return nil, nil, err
	}
	if result == m {
		result = m.Clone()
	}
	result = result.SetMasks(nil, nil) // The caller changes the samples.
	color := transform.Conform(m.Background, m.Space)
	result.Type = raster.TypeUnknown
	values := [...]float32{raster.Red: color.Red, raster.Green: color.Green, raster.Blue: color.Blue, raster.Black: color.Black,
		raster.Alpha: color.Alpha}
	pixel := make([]float32, len(result.Channels()))
	for i, c := range result.Channels() {
		pixel[i] = values[c]
	}
	return result, pixel, nil
}

// clearColors gives the background color to the pixels that are fully transparent. They stay transparent.
func clearColors(m *raster.Image) (*raster.Image, error) {
	result, background, err := onBackground(m)
	if err != nil {
		return nil, err
	}
	alpha := result.Offset(raster.Alpha)
	background[alpha] = 0
	result.EachPixel(func(p []float32) {
		if p[alpha] == 0 {
			copy(p, background)
		}
	})
	return result, nil
}

// remove puts the image on the background color. The result has an alpha channel only if the background is not opaque.
func remove(m *raster.Image) (*raster.Image, error) {
	result, background, err := onBackground(m)
	if err != nil {
		return nil, err
	}
	alpha := result.Offset(raster.Alpha)
	da := unit * float64(background[alpha])
	result.EachPixel(func(p []float32) {
		sa := unit * float64(p[alpha])
		// The order of the operations is that of the C program. A different order changes the last bit.
		total := float64(da*-sa) + da + sa
		scale := number.Reciprocal(total)
		for i, v := range p {
			p[i] = float32(scale * (float64(sa*float64(v)) + float64(da*float64(background[i])*(1-sa))))
		}
		p[alpha] = float32(raster.Max * total)
	})
	if result, err = result.Protect(m, 0); err != nil {
		return nil, err
	}
	if m.Background.Alpha == raster.Max {
		return dropAlpha(result)
	}
	return result, nil
}

// shape gives the background color to all pixels, and makes the alpha values from the brightness that they had before.
func shape(m *raster.Image) (*raster.Image, error) {
	result, background, err := onBackground(m)
	if err != nil {
		return nil, err
	}
	result.AlphaMode = raster.AlphaBlend
	alpha := result.Offset(raster.Alpha)
	r, g, b := result.ColorOffsets()
	light := colors.Intensity(result.Intensity, result.Space)
	result.EachPixel(func(p []float32) {
		v := light(float64(p[r]), float64(p[g]), float64(p[b]))
		copy(p, background)
		p[alpha] = float32(v)
	})
	return result, nil
}
