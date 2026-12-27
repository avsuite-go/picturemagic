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

// Changed: ported to Go from MagickCore/compare.c and MagickCore/compare-private.h in ImageMagick 7.1.2-39.

// Package compare calculates how different two images are, and shows the pixels that are different.
package compare

import (
	"slices"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Side is one of the two images, with its settings.
type Side struct {
	*raster.Image
	Channels raster.Selection
	Virtual  transform.VirtualPixel // The method for the positions outside of the image.
	Fuzz     float64                // The distance from 0 to [raster.Max] at which two samples are equal.
}

// Options are the settings of a comparison. The zero value has the usual settings.
type Options struct {
	Extend bool // Compare the area of the larger image. If not, compare only the area that the two images have.

	Window *Window // The settings of [StructuralSimilarity]. The value nil selects [UsualWindow].

	Spaces    []raster.Colorspace // The color spaces for [PerceptualHash]. The value nil selects xyY and HSB.
	Normalize bool                // The result of [PerceptualHash] is the square root of the mean for the color spaces.
}

// pair is the two images while a function compares them.
type pair struct {
	sides         [2]Side
	first, second reader
	channels      []raster.Channel // The channels to compare.
	width, height int
	limit         float64 // The largest square of a difference at which two samples are equal.
}

// reader gives the samples of one image. Several goroutines can use it at the same time.
type reader struct {
	*transform.View
	offsets []int     // For each compared channel, its position in a pixel.
	alpha   int       // The position of alpha, or a negative number.
	plain   bool      // The alpha channel has no effect on the colors.
	means   []float64 // If it is not nil, the number to subtract from the samples of each channel.
}

// newPair prepares two images.
//
// Parameters:
//   - first, second: the images. A channel is part of the comparison if the first image has it and the two images select it.
//   - o: the settings.
func newPair(first, second Side, o Options) (*pair, error) {
	p := &pair{sides: [2]Side{first, second}, width: min(first.Width(), second.Width()), height: min(first.Height(), second.Height()),
		limit: float64(first.Fuzz*first.Fuzz) + float64(second.Fuzz*second.Fuzz)}
	if o.Extend {
		p.width, p.height = max(first.Width(), second.Width()), max(first.Height(), second.Height())
	}
	if p.limit <= 0 {
		p.limit = epsilon
	}
	p.limit *= 1 + epsilon
	var err error
	if p.first.View, err = transform.NewView(first.Image, first.Virtual); err != nil {
		return nil, err
	}
	if p.second.View, err = transform.NewView(second.Image, second.Virtual); err != nil {
		return nil, err
	}
	a, b := p.first.Image(), p.second.Image()
	for _, c := range a.Channels() {
		from := b.Offset(c)
		if from < 0 && c < raster.Black {
			from = 0 // A gray image has the same sample for red, green and blue.
		}
		if from < 0 || !first.Channels.Has(c) || !second.Channels.Has(c) {
			continue
		}
		p.channels = append(p.channels, c)
		p.first.offsets = append(p.first.offsets, a.Offset(c))
		p.second.offsets = append(p.second.offsets, from)
	}
	p.first.alpha, p.second.alpha = a.Offset(raster.Alpha), b.Offset(raster.Alpha)
	return p, nil
}

// masked tells if one of the images has a read mask.
func (p *pair) masked() bool { return p.sides[0].ReadMask != nil || p.sides[1].ReadMask != nil }

// accepts tells if the read masks of the two images accept a pixel. Outside of an image, the nearest pixel of its mask is important.
//
// Parameters:
//   - x, y: the position of the pixel.
func (p *pair) accepts(x, y int) bool {
	for _, s := range p.sides {
		if !s.Readable(min(y, s.Height()-1)*s.Width() + min(x, s.Width()-1)) {
			return false
		}
	}
	return true
}

// area returns the number of pixels to compare. If the masks accept no pixel, the result is 1, because then all sums are 0.
func (p *pair) area() float64 {
	if !p.masked() {
		return float64(p.width) * float64(p.height)
	}
	n := 0
	for y := range p.height {
		for x := range p.width {
			if p.accepts(x, y) {
				n++
			}
		}
	}
	return float64(max(n, 1))
}

// row is one row of the two images. It has only the samples to compare. Each goroutine must have its own row.
type row struct {
	a, b   []float64
	pixels []float32
}

// read gets a row of the two images. The colors have less weight if their pixel is almost transparent.
//
// Parameters:
//   - r: the destination.
//   - x, y: the position of the first pixel.
//   - width: the number of pixels.
func (p *pair) read(r *row, x, y, width int) {
	r.a, r.pixels = p.first.read(r.a, r.pixels, x, y, width)
	r.b, r.pixels = p.second.read(r.b, r.pixels, x, y, width)
}

// hide removes the pixels that the masks do not accept from a row. The metric can thus ignore the masks.
//
// Parameters:
//   - r: the row. It starts at the first column of the images.
//   - y: the number of the row.
func (p *pair) hide(r *row, y int) {
	if !p.masked() {
		return
	}
	n, a, b := len(p.channels), r.a[:0], r.b[:0]
	for x := range p.width {
		if p.accepts(x, y) {
			a, b = append(a, r.a[x*n:x*n+n]...), append(b, r.b[x*n:x*n+n]...)
		}
	}
	r.a, r.b = a, b
}

// read gets a row of one image. It returns the two slices, possibly with more memory.
//
// Parameters:
//   - samples: the destination.
//   - pixels: memory for the pixels of the image.
//   - x, y: the position of the first pixel.
//   - width: the number of pixels.
func (s *reader) read(samples []float64, pixels []float32, x, y, width int) ([]float64, []float32) {
	step, n := len(s.Image().Channels()), len(s.offsets)
	samples = slices.Grow(samples[:0], width*n)[:width*n]
	pixels = slices.Grow(pixels[:0], width*step)[:width*step]
	s.Read(pixels, x, y)
	for i, from := range s.offsets {
		weighted, mean := !s.plain && s.alpha >= 0 && from != s.alpha, 0.0
		if s.means != nil {
			mean = s.means[i]
		}
		for x := range width {
			q := pixels[x*step : (x+1)*step]
			v := float64(q[from])
			if weighted {
				v *= unit * float64(q[s.alpha])
			}
			samples[x*n+i] = v - mean
		}
	}
	return samples, pixels
}

// sum calculates one value for each row and adds the values in the order of the rows. Thus the result does not change with the number
// of processors.
//
// Parameters:
//   - p: the images.
//   - zero: makes an empty value.
//   - calculate: adds the samples of a row to an empty value.
//   - add: adds the second value to the first.
func sum[T any](p *pair, zero func() T, calculate func(total T, r *row), add func(total, more T)) T {
	rows := make([]T, p.height)
	parallel.Rows(p.height, func(y, end int) {
		var r row
		for ; y < end; y++ {
			p.read(&r, 0, y, p.width)
			p.hide(&r, y)
			rows[y] = zero()
			calculate(rows[y], &r)
		}
	})
	total := zero()
	for _, r := range rows {
		add(total, r)
	}
	return total
}
