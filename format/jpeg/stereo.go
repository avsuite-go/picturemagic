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

// Changed: ported to Go from coders/jpeg.c and MagickCore/image.c in ImageMagick 7.1.2-39.

package jpeg

import (
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// encodeStereo writes the images side by side in one picture, for two views of a scene. It is the function
// [format.Format.Encode].
func encodeStereo(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	if len(images) > 1 {
		m, err := join(images)
		if err != nil {
			return err
		}
		images = []*raster.Image{m}
	}
	return encode(w, images, o)
}

// join returns an image with all images from left to right. The area below a smaller image has the color of the background.
//
// Parameters:
//   - images: the images. The result has the color space and the metadata of the first one.
func join(images []*raster.Image) (*raster.Image, error) {
	width, height, space := 0, 0, images[0].Space
	for _, m := range images {
		width, height = width+m.Width(), max(height, m.Height())
		if space.IsGray() && !m.Space.IsGray() {
			space = raster.SRGB
		}
	}
	first, err := colors.Convert(images[0], space, colors.Options{})
	if err != nil {
		return nil, err
	}
	result, err := first.NewFilled(width, height, colors.ConvertColor(images[0].Background, raster.SRGB, space, colors.Options{}))
	if err != nil {
		return nil, err
	}
	x := 0
	for _, m := range images {
		if m.Space != result.Space {
			if m, err = colors.Convert(m, result.Space, colors.Options{}); err != nil {
				return nil, err
			}
		}
		if m, err = m.Arrange(result.Space, result.Channels()[len(result.Space.Channels()):]...); err != nil {
			return nil, err
		}
		for y := range m.Height() {
			copy(result.Row(y)[x*len(result.Channels()):], m.Row(y))
		}
		x += m.Width()
	}
	return result, nil
}
