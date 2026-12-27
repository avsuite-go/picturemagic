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

// Changed: ported to Go from MagickCore/paint.c and ColorThresholdImage in MagickCore/threshold.c in ImageMagick 7.1.2-39.

package colors

import "github.com/avsuite-go/picturemagic/raster"

// MatchOptions has the settings for operations that search for a color.
type MatchOptions struct {
	Fuzz     float64 // The permitted distance from the color, from 0 to [raster.Max].
	Opposite bool    // Change the pixels that do not have the color.
	Channels raster.Selection
	Convert  Options
}

// Replace gives a new color to all pixels that have almost the same color as target.
//
// Parameters:
//   - m: the image. It does not change. If one of the colors has an alpha value, the result has an alpha channel.
//   - target: the color to find.
//   - color: the new color.
//   - o: the settings.
func Replace(m *raster.Image, target, color Spec, o MatchOptions) (*raster.Image, error) {
	result, err := copyDirect(m)
	if err != nil {
		return nil, err
	}
	if result.Space.IsGray() && !m.Background.IsGray() { // The C program examines the background, not the new color.
		if result, err = Convert(result, raster.SRGB, o.Convert); err != nil {
			return nil, err
		}
	}
	if target.HasAlpha || color.HasAlpha {
		if result, err = result.Direct(true, false); err != nil {
			return nil, err
		}
	}
	result = unmasked(result)
	result.Type = raster.TypeUnknown
	matcher := raster.NewMatcher(result, conform(result, target, o.Convert), o.Fuzz, 0)
	values, channels := parts(conform(result, color, o.Convert)), result.Channels()
	offsets := result.Offsets(o.Channels)
	if result.Space.IsGray() {
		// The C program writes red, green and blue to the same sample. The selection has an effect only on red.
		values[raster.Red] = values[raster.Blue]
		if !o.Channels.Has(raster.Red) {
			offsets = append(offsets, result.Offset(raster.Red))
		}
	}
	eachPixel(result, func(p []float32) {
		if matcher.Match(p) != o.Opposite {
			for _, i := range offsets {
				p[i] = float32(values[channels[i]])
			}
		}
	})
	return result, nil
}

// conform returns a color in the color space of an image. If the color is RGB, the function converts it only for a CMYK image. This is
// what ImageMagick does.
//
// Parameters:
//   - m: the image.
//   - s: the color.
//   - o: the settings.
func conform(m *raster.Image, s Spec, o Options) raster.Color {
	to := m.Space
	if to.IsSRGBCompatible() {
		to = raster.SRGB
	}
	switch {
	case s.Space == m.Space, s.Space.IsSRGBCompatible() && m.Space != raster.CMYK, s.Space == raster.CMYK && to != raster.SRGB:
		return s.Color
	}
	return ConvertColor(s.Color, s.Space, to, o)
}

// Hide makes all pixels fully transparent that have almost the same color as target.
//
// Parameters:
//   - m: the image. It does not change. The result has an alpha channel.
//   - target: the color to find. The function does not convert it to the color space of the image.
//   - o: the settings. The selected channels and the conversion have no effect.
func Hide(m *raster.Image, target raster.Color, o MatchOptions) (*raster.Image, error) {
	blended, err := m.Blended()
	if err != nil {
		return nil, err
	}
	result := blended.Clone()
	result.Type = raster.TypeUnknown
	matcher, alpha := raster.NewMatcher(result, target, o.Fuzz, 0), result.Offset(raster.Alpha)
	eachPixel(result, func(p []float32) {
		if matcher.Match(p) != o.Opposite {
			p[alpha] = 0
		}
	})
	return result.Protect(blended, 0)
}

// ColorThreshold makes the pixels white if all their components are in a range, and all other pixels black.
//
// Parameters:
//   - m: the image. It does not change. The result is SRGB and has a palette with two colors.
//   - first, last: the two ends of the range, in SRGB.
//   - channels: the channels that the function compares.
//   - o: the settings.
func ColorThreshold(m *raster.Image, first, last raster.Color, channels raster.Selection, o Options) (*raster.Image, error) {
	more := []raster.Channel{raster.Index}
	if m.Has(raster.Alpha) {
		more = append(more, raster.Alpha)
	}
	result, err := m.Arrange(raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	result.Palette = []raster.Color{{Alpha: raster.Max}, {Red: raster.Max, Green: raster.Max, Blue: raster.Max, Alpha: raster.Max}}

	low, high := parts(first), parts(last)
	switch m.Space {
	case raster.HCL, raster.HSB, raster.HSL, raster.HSV, raster.HWB, raster.Lab:
		steps := path(raster.SRGB, m.Space, &m.Metadata, o)
		for _, values := range []*[5]float64{&low, &high} {
			p := pixel{x: values[0], y: values[1], z: values[2]}
			for _, step := range steps {
				p = step(p)
			}
			values[0], values[1], values[2] = p.x, p.y, p.z
		}
	}
	offsets, n, index, step := m.Offsets(channels), len(m.Channels()), result.Offset(raster.Index), len(result.Channels())
	kinds := m.Channels()
	for from, to := m.Pix, result.Pix; len(to) > 0; from, to = from[n:], to[step:] {
		to[index] = 1
		for _, i := range offsets {
			if v, c := float64(from[i]), kinds[i]; v < low[c] || v > high[c] {
				to[index] = 0
				break
			}
		}
	}
	applyPalette(result)
	return result, nil
}
