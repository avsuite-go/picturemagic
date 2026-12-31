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

// Changed: ported to Go from coders/lottie.c in ImageMagick 7.1.2-39.

// Package lottie reads the animations of the format dotLottie. The name is LOTTIE.
//
// The file DETAILS.md gives the technical information.
package lottie

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/gif" // For the pictures in the animations.
	_ "github.com/avsuite-go/picturemagic/format/jpeg"
	_ "github.com/avsuite-go/picturemagic/format/png"
	_ "github.com/avsuite-go/picturemagic/format/webp"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/media/internal/pages"
	"github.com/avsuite-go/picturemagic/media/internal/thorvg"
	"github.com/avsuite-go/picturemagic/raster"
)

// maxFrames is the largest number of images.
const maxFrames = 1 << 16

func init() {
	format.Register(&format.Format{Name: "LOTTIE", Description: "dotLottie animation", MIME: "application/zip+dotlottie", Decode: decode,
		Explicit: true})
}

// decode reads the images of an animation. It draws only those that the user selected. The others are images with one pixel. It is the
// function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	files, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	limits := format.DefaultLimits
	if o.Limits != nil {
		limits = *o.Limits
	}
	id, _ := o.Defines.Get("lottie:animation")
	scripts, _ := o.Defines.Get("lottie:expressions")
	text, err := (&archive{files, limits}).animation(id, format.IsTrue(scripts))
	if err != nil {
		return nil, err
	}
	a, err := thorvg.Open(text, format.IsTrue(scripts))
	if errors.Is(err, thorvg.ErrAnimation) {
		err = fmt.Errorf("%w: %w", format.ErrCorrupt, err)
	}
	if err != nil {
		return nil, err
	}
	defer a.Close()
	columns, rows, count, err := plan(a, o)
	if err != nil {
		return nil, err
	}
	if err := o.Reserve(1, columns, rows, 1); err != nil { // The library uses this memory.
		return nil, err
	}
	if err := a.Resize(columns, rows); err != nil {
		return nil, err
	}
	return draw(a, count, o)
}

// plan calculates the size and the number of the images.
//
// Parameters:
//   - a: the animation.
//   - o: the options.
func plan(a *thorvg.Animation, o *format.DecodeOptions) (columns, rows, count int, err error) {
	inside := func(v float64) bool { return v > 0 && v < math.MaxInt32 }
	if !inside(a.Width) || !inside(a.Height) || !inside(a.Frames) || !inside(a.Duration) {
		return 0, 0, 0, fmt.Errorf("%w: the size or the time of the animation", format.ErrCorrupt)
	}
	columns, rows = int(math.Ceil(a.Width)), int(math.Ceil(a.Height))
	if size, found := o.Defines.Get("size"); found {
		r, _, err := geometry.Region(size, columns, rows)
		if err != nil {
			return 0, 0, 0, err
		}
		columns, rows = r.Width, r.Height
	}
	count = max(int(math.Floor(a.Frames+0.5)), 1)
	if text, found := o.Defines.Get("lottie:fps"); found { // A lower rate skips images, but it does not change the time.
		rate, _ := number.Parse(text)
		if !(rate > 0) {
			return 0, 0, 0, fmt.Errorf("invalid argument for option 'lottie:fps' '%s'", text)
		}
		if images := rate * a.Duration; images < float64(count) {
			count = max(int(math.Floor(images+0.5)), 1)
		}
	}
	if count > maxFrames {
		return 0, 0, 0, format.ErrLimit
	}
	return columns, rows, count, nil
}

// draw draws the images.
//
// Parameters:
//   - a: the animation.
//   - count: the number of images.
//   - o: the options.
func draw(a *thorvg.Animation, count int, o *format.DecodeOptions) ([]*raster.Image, error) {
	const step = raster.Max / math.MaxUint8
	selected := pages.Selection(o.Scenes)
	columns, rows := a.Size()
	end := func(i int) int { return int(math.Floor(1000*a.Duration*float64(i)/float64(count) + 0.5)) }
	images := make([]*raster.Image, count)
	for i := range images {
		width, height := columns, rows
		if !selected(i) {
			width, height = 1, 1
		}
		m, err := o.NewImage(width, height, raster.SRGB, raster.Alpha)
		if err != nil {
			return nil, err
		}
		m.Depth = 8
		m.Animation.Dispose, m.Animation.Ticks, m.Animation.Delay = raster.DisposeBackground, 1000, end(i+1)-end(i)
		images[i] = m
		if !selected(i) {
			continue
		}
		pixels, err := a.Draw(a.Frames * float64(i) / float64(count))
		if err != nil {
			return nil, fmt.Errorf("image %d: %w", i, err)
		}
		for j, v := range pixels {
			m.Pix[j] = float32(v) * step
		}
	}
	return images, nil
}
