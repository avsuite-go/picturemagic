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

// Changed: ported to Go from coders/jxl.c in ImageMagick 7.1.2-39.

package jxl

import (
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// canvasSize returns the size of an animation: the page of the first image, or the smallest size that contains all images.
//
// Parameters:
//   - images: the images.
func canvasSize(images []*raster.Image) (width, height int) {
	first := images[0]
	if first.Page.Width != 0 && first.Page.Height != 0 {
		return first.Page.Width, first.Page.Height
	}
	width, height = first.Width(), first.Height()
	for _, m := range images {
		width = max(width, m.Page.Width, m.Width()+m.Page.X)
		height = max(height, m.Page.Height, m.Height()+m.Page.Y)
	}
	return width, height
}

// covers tells if an image covers the full canvas.
//
// Parameters:
//   - m: the image.
//   - width, height: the size of the canvas.
func covers(m *raster.Image, width, height int) bool {
	return m.Page.X <= 0 && m.Page.Y <= 0 && m.Width()+m.Page.X >= width && m.Height()+m.Page.Y >= height
}

// needsAlpha tells if the file must have an alpha channel. This is so if an image has one, or if a part of an animation has no color.
//
// Parameters:
//   - images: the images.
//   - width, height: the size of the animation.
func needsAlpha(images []*raster.Image, width, height int) bool {
	exposed := len(images) > 1 // The canvas is transparent before the next image.
	for _, m := range images {
		if m.Has(raster.Alpha) {
			return true
		}
		dispose := m.Animation.Dispose
		if !covers(m, width, height) {
			if exposed {
				return true
			}
		} else if dispose != raster.DisposePrevious {
			exposed = false
		}
		exposed = exposed || len(images) > 1 && dispose == raster.DisposeBackground
	}
	return false
}

// canvas makes full frames from the images of an animation. The C program gives this work to the library.
type canvas struct {
	base  *raster.Image // The pixels behind the next image.
	shown *raster.Image // The last frame.
}

// newCanvas makes a transparent canvas.
//
// Parameters:
//   - like: an image with the same channels.
//   - width, height: the size.
func newCanvas(like *raster.Image, width, height int) (*canvas, error) {
	base, err := like.NewLike(width, height)
	if err != nil {
		return nil, err
	}
	shown, err := like.NewLike(width, height)
	return &canvas{base, shown}, err
}

// draw puts an image on the canvas and returns the frame. The next call changes the frame.
//
// Parameters:
//   - m: the image. Its page has its position.
func (c *canvas) draw(m *raster.Image) *raster.Image {
	copy(c.shown.Pix, c.base.Pix)
	step := len(m.Channels())
	overlap(c.shown, m, func(dst []float32, x, y int) {
		src := m.Row(y)[x*step:][:len(dst)]
		if !m.Has(raster.Alpha) {
			copy(dst, src)
			return
		}
		for i := 0; i < len(dst); i += step {
			blend(dst[i:i+step], src[i:i+step])
		}
	})
	return c.shown
}

// dispose changes the canvas after the frame of an image.
//
// Parameters:
//   - m: the last image.
func (c *canvas) dispose(m *raster.Image) {
	if m.Animation.Dispose == raster.DisposePrevious {
		return
	}
	c.base, c.shown = c.shown, c.base
	if m.Animation.Dispose == raster.DisposeBackground {
		overlap(c.base, m, func(dst []float32, _, _ int) { clear(dst) })
	}
}

// overlap calls a function for each row of the area that an image covers.
//
// Parameters:
//   - target: the canvas.
//   - m: the image.
//   - work: the function. It gets the samples of the canvas, and the position of the first one in the image. The function can be in
//     operation for several rows at the same time.
func overlap(target, m *raster.Image, work func(dst []float32, x, y int)) {
	left, right := max(0, m.Page.X), min(target.Width(), m.Page.X+m.Width())
	top, bottom := max(0, m.Page.Y), min(target.Height(), m.Page.Y+m.Height())
	if left >= right || top >= bottom {
		return
	}
	step := len(target.Channels())
	parallel.Rows(bottom-top, func(from, to int) {
		for y := top + from; y < top+to; y++ {
			work(target.Row(y)[left*step:right*step], left-m.Page.X, y-m.Page.Y)
		}
	})
}

// blend puts a pixel on a different pixel. Alpha is the last sample of a pixel.
//
// Parameters:
//   - dst: the pixel behind, which gets the result.
//   - src: the pixel in front.
func blend(dst, src []float32) {
	last := len(src) - 1
	front, behind := src[last]/raster.Max, dst[last]/raster.Max
	switch {
	case front >= 1 || behind <= 0:
		copy(dst, src)
		return
	case front <= 0:
		return
	}
	alpha := front + behind*(1-front)
	for i := range src[:last] {
		dst[i] = (src[i]*front + dst[i]*behind*(1-front)) / alpha
	}
	dst[last] = alpha * raster.Max
}
