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

// Changed: ported to Go from SeparateImages, CombineImages and ChannelFxImage in MagickCore/channel.c in ImageMagick 7.1.2-39.

// Package channels divides images into channels, and makes images from channels.
package channels

import (
	"errors"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// ErrNoImages tells that a list has no images.
var ErrNoImages = errors.New("there are no images")

// Separate returns a gray image for each selected channel. If the image has none of these channels, the result is one black image.
//
// Parameters:
//   - m: the image. It does not change.
//   - channels: the channels.
func Separate(m *raster.Image, channels raster.Selection) ([]*raster.Image, error) {
	offsets := m.Offsets(channels)
	if len(offsets) == 0 {
		offsets = []int{-1}
	}
	result := make([]*raster.Image, len(offsets))
	var first *raster.Image // The first channel. As in ImageMagick, all results have its samples where the write mask is white.
	if m.WriteMask != nil {
		var err error
		if first, err = colors.Relabel(m, raster.GRAY); err != nil {
			return nil, err
		}
		copyChannel(first, 0, m, 0)
	}
	for i, offset := range offsets {
		gray, err := colors.Relabel(m, raster.GRAY)
		if err != nil {
			return nil, err
		}
		if result[i] = gray; offset < 0 {
			clear(gray.Pix)
		} else {
			copyChannel(gray, 0, m, offset)
		}
		if first != nil {
			gray.Restore(first, m.WriteMask, channels)
		}
		gray.Gamma = m.Gamma
	}
	return result, nil
}

// copyChannel copies the samples of one channel to a channel of a different image. It copies only the area that the two images have.
//
// Parameters:
//   - to, offset: the image that changes, and the position of its channel in a pixel.
//   - from, source: the other image, and the position of its channel in a pixel.
func copyChannel(to *raster.Image, offset int, from *raster.Image, source int) {
	step, n, width := len(to.Channels()), len(from.Channels()), min(to.Width(), from.Width())
	parallel.Rows(min(to.Height(), from.Height()), func(y, end int) {
		for ; y < end; y++ {
			dst, src := to.Row(y)[offset:], from.Row(y)[source:]
			for x := range width {
				dst[x*step] = src[x*n]
			}
		}
	})
}

// Combine makes one image from several images. The brightness of each image becomes one channel. Alpha comes after the colors.
//
// Parameters:
//   - images: the images. They do not change. The first image gives the size, the metadata and the samples of channels that have no
//     image. If there are more images than channels, the function ignores the last images.
//   - space: the color space of the result.
func Combine(images []*raster.Image, space raster.Colorspace) (*raster.Image, error) {
	if len(images) == 0 {
		return nil, ErrNoImages
	}
	var more []raster.Channel
	if first := images[0]; first.Has(raster.Alpha) || len(images) > len(space.Channels()) {
		more = append(more, raster.Alpha)
	}
	result, err := colors.Relabel(images[0], space, more...)
	if err != nil {
		return nil, err
	}
	result.Type = raster.TypeUnknown
	n := len(result.Channels())
	if !images[0].Has(raster.Alpha) && len(more) > 0 { // A smaller image does not give alpha to all pixels.
		fill(result, result.Width(), result.Height(), result.Offset(raster.Alpha), 0)
	}
	for i, m := range images[:min(n, len(images))] {
		light, step, width := colors.Meter(m), len(m.Channels()), min(result.Width(), m.Width())
		parallel.Rows(result.Height(), func(y, end int) {
			for ; y < end; y++ {
				// Below a small image, the last row repeats.
				dst, src := result.Row(y)[i:], m.Row(min(y, m.Height()-1))
				for x := range width {
					dst[x*n] = float32(light(src[x*step:]))
				}
			}
		})
	}
	return result, nil
}

// CombinedSpace returns the usual color space for [Combine].
//
// Parameters:
//   - images: the images.
func CombinedSpace(images []*raster.Image) raster.Colorspace {
	if len(images) == 0 || len(images[0].Channels()) < len(images) {
		return raster.SRGB
	}
	return images[0].Space
}

// fill sets all samples of a channel to one value.
//
// Parameters:
//   - m: the image. The function changes it.
//   - width, height: the area that changes.
//   - offset: the position of the channel in a pixel.
//   - v: the value.
func fill(m *raster.Image, width, height, offset int, v float32) {
	n := len(m.Channels())
	for y := range min(height, m.Height()) {
		row := m.Row(y)
		for x := range min(width, m.Width()) {
			row[x*n+offset] = v
		}
	}
}
