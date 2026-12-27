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

// Changed: ported to Go from coders/webp.c in ImageMagick 7.1.2-39.

package webp

import (
	"fmt"

	codec "github.com/avsuite-go/imagelibs/webp"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	minDelay   = 10  // Most programs ignore a shorter time.
	usualDelay = 100 // The time that replaces a time that is too short.
)

// encodeAnimation returns a file with an animation, but without its metadata.
//
// Parameters:
//   - images: the images.
//   - o: the options for all images.
func encodeAnimation(images []*raster.Image, o *codec.EncodeOptions) ([]byte, error) {
	if mustCoalesce(images) {
		var err error
		if images, err = layers.Coalesce(images); err != nil {
			return nil, err
		}
	}
	width, height := images[0].Width(), images[0].Height()
	options := &codec.AnimationOptions{Animation: codec.Animation{Background: 0xffffffff}, MinKeyDistance: 3, MaxKeyDistance: 5}
	if o.Lossless {
		options.MinKeyDistance, options.MaxKeyDistance = 9, 17
	}
	e, err := codec.NewAnimationEncoder(width, height, options)
	if err != nil {
		return nil, err
	}
	time := 0
	for i, m := range images {
		pixels, err := pack(m)
		if err != nil {
			return nil, err
		}
		if err := e.Add(pixels, 4*width, time, o); err != nil {
			return nil, fmt.Errorf("image %d: %w", i, err)
		}
		time += duration(images, i)
	}
	if err := e.SetEnd(time); err != nil {
		return nil, err
	}
	return e.Assemble()
}

// mustCoalesce tells if an image must be drawn on the images before it. The library accepts only complete pictures.
func mustCoalesce(images []*raster.Image) bool {
	first := images[0]
	for i, m := range images[1:] {
		if m.Width() != first.Width() || m.Height() != first.Height() || m.Page.X != first.Page.X || m.Page.Y != first.Page.Y ||
			isOverlay(images[i], m) {
			return true
		}
	}
	return false
}

// isOverlay tells if some pixels of an image stay visible after the next image.
//
// Parameters:
//   - previous: the image.
//   - next: the next image. It has the same size.
func isOverlay(previous, next *raster.Image) bool {
	switch previous.Animation.Dispose {
	case raster.DisposePrevious:
		return true
	case raster.DisposeBackground:
		return false
	case raster.DisposeUnknown:
		// In a GIF file, this value has the same effect as [raster.DisposeNone].
		if next.File == nil || next.File.Format != "GIF" || next.File != previous.File {
			return false
		}
	}
	if !next.Has(raster.Alpha) {
		return false
	}
	for y := range next.Height() {
		old, now := previous.Row(y), next.Row(y)
		for x := range next.Width() {
			opaque := !previous.Has(raster.Alpha) || old[x*len(previous.Channels())+previous.Offset(raster.Alpha)] >= raster.Max/2.0
			if opaque && now[x*len(next.Channels())+next.Offset(raster.Alpha)] <= 0 {
				return true
			}
		}
	}
	return false
}

// duration returns the time in milliseconds to show an image. If the time is too short for most programs, it is the time of the image
// before it, or a fixed time.
//
// Parameters:
//   - images: the images of the animation.
//   - i: the number of the image.
func duration(images []*raster.Image, i int) int {
	if d := milliseconds(images[i]); d >= minDelay {
		return d
	}
	if i > 0 && images[i].Animation.Delay == 0 {
		if d := milliseconds(images[i-1]); d >= minDelay {
			return d
		}
	}
	return usualDelay
}

// milliseconds returns the time in an image, without a fraction.
func milliseconds(m *raster.Image) int {
	return int(float64(m.Animation.Delay) * ticks * number.Reciprocal(float64(m.Animation.Ticks)))
}
