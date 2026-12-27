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

// Changed: ported to Go from MagickCore/layer.c in ImageMagick 7.1.2-39.

// Package layers has the operations for lists of images that belong together, such as the images of an animation.
package layers

import (
	"strings"

	"github.com/avsuite-go/picturemagic/raster"
)

// box is an area of an image. The right and the bottom side are not a part of it.
type box struct{ left, top, right, bottom int }

func (b box) width() int  { return b.right - b.left }
func (b box) height() int { return b.bottom - b.top }

// empty tells if the area has no pixels.
func (b box) empty() bool { return b.width() <= 0 || b.height() <= 0 }

// visible returns the area of the canvas that an image covers.
//
// Parameters:
//   - canvas: the canvas.
//   - m: the image. Its page has its position.
func visible(canvas, m *raster.Image) box {
	x, y := m.Page.X, m.Page.Y
	return box{max(x, 0), max(y, 0), min(x+m.Width(), canvas.Width()), min(y+m.Height(), canvas.Height())}
}

// Coalesce makes full images from the images of an animation. In the file, an image can have only the part that changes, and its
// [raster.Dispose] tells what occurs with the previous image. In the result, all images have the size of the page, and a program
// can show each image without the images before it.
//
// The first image selects the color space and the size, and it tells if the results have an alpha channel. They also get one if an
// area becomes transparent later.
//
// Parameters:
//   - images: the images in their order. They do not change.
func Coalesce(images []*raster.Image) ([]*raster.Image, error) {
	if len(images) == 0 {
		return nil, nil
	}
	canvas, err := newCanvas(images[0])
	if err != nil {
		return nil, err
	}
	page := raster.Page{Width: canvas.Width(), Height: canvas.Height()}
	base := canvas // The pixels behind the next image. No image can change it, because each result is a copy.
	results := make([]*raster.Image, len(images))
	for i, m := range images {
		if i > 0 {
			previous := images[i-1]
			if previous.Animation.Dispose != raster.DisposePrevious {
				base = results[i-1]
			}
			if previous.Animation.Dispose == raster.DisposeBackground {
				if base, err = cleared(base, visible(canvas, previous)); err != nil {
					return nil, err
				}
			}
		}
		result, blend, err := prepare(base, m, i > 0)
		if err != nil {
			return nil, err
		}
		overlay(result, m, blend)
		result.Metadata, result.Depth = m.Metadata.Clone(), m.Depth
		result.Page, result.Animation.Dispose = page, raster.DisposeNone
		if i > 0 && becomesTransparent(results[i-1], result, visible(canvas, images[i-1])) {
			result.Animation.Dispose = raster.DisposeBackground
		}
		if i == 0 {
			result.Background.Alpha = 0
		} else {
			results[i-1].Animation.Dispose = result.Animation.Dispose
		}
		results[i] = result
	}
	return results, nil
}

// newCanvas returns an image with the size of the page and with the color of the background. It is transparent if the image has an
// alpha channel.
//
// Parameters:
//   - first: the first image of the animation.
func newCanvas(first *raster.Image) (*raster.Image, error) {
	width, height := first.Page.Width, first.Page.Height
	if width == 0 {
		width = first.Width()
	}
	if height == 0 {
		height = first.Height()
	}
	color := first.Background
	if color.Alpha = raster.Max; first.Has(raster.Alpha) {
		color.Alpha = 0
	}
	return first.NewFilled(width, height, color)
}

// prepare returns a copy of the base for the next result, and tells if the next image mixes with it.
//
// Parameters:
//   - base: the pixels behind the image.
//   - m: the next image.
//   - blend: mix the pixels if the image has an alpha channel.
func prepare(base, m *raster.Image, blend bool) (result *raster.Image, mix bool, err error) {
	method, found := m.Properties.Get("webp:mux-blend")
	if blend && found {
		blend = strings.EqualFold(method, "AtopBackgroundAlphaBlend")
		if !blend && m.Has(raster.Alpha) && !base.Has(raster.Alpha) {
			result, err = base.Direct(true, false)
			return result, false, err
		}
	}
	if result, err = base.NewLike(base.Width(), base.Height()); err == nil {
		copy(result.Pix, base.Pix)
	}
	return result, blend, err
}

// cleared returns a copy of an image with a transparent area.
//
// Parameters:
//   - m: the image. It does not change.
//   - area: the area.
func cleared(m *raster.Image, area box) (*raster.Image, error) {
	if area.empty() {
		return m, nil
	}
	result, err := m.Arrange(m.Space, raster.Alpha)
	if err != nil {
		return nil, err
	}
	step := len(result.Channels())
	for y := area.top; y < area.bottom; y++ {
		row := result.Row(y)
		for i := area.left*step + result.Offset(raster.Alpha); i < area.right*step; i += step {
			row[i] = 0
		}
	}
	return result, nil
}

// becomesTransparent tells if an area has a pixel that is opaque in the first image and transparent in the second image.
//
// Parameters:
//   - before, after: the images. They have the same size.
//   - area: the area.
func becomesTransparent(before, after *raster.Image, area box) bool {
	if !after.Has(raster.Alpha) || area.empty() {
		return false
	}
	const half = raster.Max / 2.0
	n, step := len(before.Channels()), len(after.Channels())
	for y := area.top; y < area.bottom; y++ {
		old, now := before.Row(y), after.Row(y)
		for x := area.left; x < area.right; x++ {
			opaque := !before.Has(raster.Alpha) || old[x*n+before.Offset(raster.Alpha)] >= half
			if opaque && now[x*step+after.Offset(raster.Alpha)] < half {
				return true
			}
		}
	}
	return false
}
