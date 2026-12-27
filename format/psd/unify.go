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

// Changed: ported to Go from coders/psd.c in ImageMagick 7.1.2-39.

package psd

import (
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// maxPalette is the number of colors in the palette of a file.
const maxPalette = 256

// documentOf returns the properties of a file with the color space, the palette and the depth of an image.
func documentOf(m *raster.Image) document {
	d := document{mode: modeRGB, depth: m.Depth, colors: len(m.Space.Channels())}
	switch {
	case m.Has(raster.Index):
		d.mode, d.colors = modeIndexed, 1
	case m.Space.IsGray() && m.Depth == 1:
		d.mode = modeBitmap
	case m.Space.IsGray():
		d.mode = modeGray
	case m.Space == raster.CMYK:
		d.mode = modeCMYK
	}
	return d
}

// Unify converts images to one type, because all images of a file must have the same color space and the same depth. A gray image
// becomes a color image if a different image has colors. The images stay gray, or keep their palette, only if this is possible for all.
//
// The space of the results is GRAY, SRGB or CMYK. The setting "colorspace" can select CMYK, and the setting "type" can prevent a
// palette. The depth of the results is 1, 8 or 16.
//
// Parameters:
//   - images: the images. They do not change. The results can use the same samples.
//   - o: the options.
func Unify(images []*raster.Image, o *format.EncodeOptions) ([]*raster.Image, error) {
	depth := 1
	for _, m := range images {
		depth = max(depth, m.Depth)
	}
	var err error
	result := slices.Clone(images)
	switch {
	case !slices.ContainsFunc(images, func(m *raster.Image) bool { return !isGray(m) }):
		if depth > 1 || slices.ContainsFunc(images, func(m *raster.Image) bool { return !isBilevel(m) }) {
			depth = max(depth, 8)
		}
		for i, m := range images {
			if result[i], err = toGray(m); err != nil {
				return nil, err
			}
		}
	case hasOnePalette(images) && !isInkSelected(images[0], o) && !isDirectSelected(o):
		depth = 8
	default:
		depth = max(depth, 8)
		space := raster.SRGB
		if isInkSelected(images[0], o) {
			space = raster.CMYK
		}
		for i, m := range images {
			if m.Space != space && !(space == raster.SRGB && m.Space == raster.GRAY) {
				result[i], err = colors.Convert(m, space, colors.Options{})
			} else {
				result[i], err = m.Direct(false, true)
			}
			if err != nil {
				return nil, err
			}
		}
	}
	if depth > 8 {
		depth = 16
	}
	for i, m := range result {
		if m.Depth != depth {
			changed := *m
			changed.Depth = depth
			result[i] = &changed
		}
	}
	return result, nil
}

// isGray tells if a file can have an image as a gray image. If the image has a color profile, its type or its color space must be gray,
// because the profile can be for colors.
func isGray(m *raster.Image) bool {
	if m.Type.IsGray() || m.Space.IsGray() {
		return true
	}
	_, found := m.Profiles.Get("icc")
	return !found && m.GrayType() != raster.TypeUnknown
}

// isBilevel tells if all pixels of a gray image are black or white, and opaque.
func isBilevel(m *raster.Image) bool {
	if m.Has(raster.Alpha) {
		return false
	}
	examined := *m
	examined.Type = raster.TypeUnknown // The method GrayType then examines the pixels.
	return examined.GrayType() == raster.Bilevel
}

// toGray returns an image with the space GRAY.
func toGray(m *raster.Image) (*raster.Image, error) {
	if m.Space.IsGray() {
		return m.Direct(false, false)
	}
	result, err := colors.Convert(m, raster.GRAY, colors.Options{})
	if err == nil {
		result.Metadata = m.Metadata.Clone() // A usual conversion removes the color profile.
	}
	return result, err
}

// hasOnePalette tells if all images have the same palette, and if it is sufficiently small.
func hasOnePalette(images []*raster.Image) bool {
	palette := images[0].Palette
	return len(palette) <= maxPalette && !slices.ContainsFunc(images, func(m *raster.Image) bool {
		return !m.Has(raster.Index) || m.Space != raster.SRGB || !slices.Equal(m.Palette, palette)
	})
}

// isInkSelected tells if the file has inks.
//
// Parameters:
//   - m: the full picture. Its color space is important only if there is no setting.
//   - o: the options.
func isInkSelected(m *raster.Image, o *format.EncodeOptions) bool {
	setting, found := o.Defines.Get("colorspace")
	if space, known := raster.ParseColorspace(setting); found && known {
		return space == raster.CMYK
	}
	return m.Space == raster.CMYK
}

// isDirectSelected tells if the setting "type" prevents a palette.
func isDirectSelected(o *format.EncodeOptions) bool {
	setting, _ := o.Defines.Get("type")
	kind, _ := raster.ParseType(strings.TrimSpace(setting))
	return kind == raster.TrueColor || kind == raster.TrueColorAlpha
}
