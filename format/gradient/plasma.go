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

// Changed: ported to Go from coders/plasma.c, and from the function PlasmaImage of MagickCore/visual-effects.c, in ImageMagick
// 7.1.2-39.

package gradient

import (
	"math/bits"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/gradient"
	"github.com/avsuite-go/picturemagic/internal/random"
	"github.com/avsuite-go/picturemagic/raster"
)

// plasma makes an image with random clouds.
//
// Parameters:
//   - text: the colors of a gradient below the clouds, or "fractal" for random colors.
//   - o: the options.
func plasma(text string, o *format.DecodeOptions) ([]*raster.Image, error) {
	m, err := paint(text, gradient.Linear, o)
	if err != nil {
		return nil, err
	}
	if m, err = m.Direct(false, true); err != nil {
		return nil, err
	}
	if m.Space.IsGray() {
		m.Space = raster.SRGB
	}
	if alpha, n := m.Offset(raster.Alpha), len(m.Channels()); alpha >= 0 {
		for i := alpha; i < len(m.Pix); i += n {
			m.Pix[i] = raster.Max / 2.0
		}
	}
	var seed *uint64
	if value, found := o.Defines.Get("seed"); found {
		seed = random.ParseSeed(value)
	}
	c := clouds{m: m, n: len(m.Channels()), random: random.New(seed)}
	right, bottom := m.Width()-1, m.Height()-1
	if strings.EqualFold(text, "fractal") {
		for _, x := range [...]int{0, (right + 1) / 2, right} {
			for _, y := range [...]int{0, (bottom + 1) / 2, bottom} {
				for i := range 3 {
					c.at(x, y)[i] = float32(float64(raster.Max*c.random.Next()) + 0.5)
				}
			}
		}
	}
	for depth := 1; depth <= bits.UintSize; depth++ {
		c.random = random.New(seed) // As in ImageMagick, each step uses the same random numbers if there is a seed.
		if c.divide(0, 0, right, bottom, 0, depth) {
			break
		}
	}
	return []*raster.Image{m}, nil
}

// clouds changes an image step by step. Each step uses smaller areas and smaller changes.
type clouds struct {
	m      *raster.Image
	n      int // The number of channels.
	random *random.Generator
}

// at returns the samples of a pixel.
func (c *clouds) at(x, y int) []float32 { return c.m.Row(y)[x*c.n : (x+1)*c.n] }

// divide changes the pixels in the middle and at the sides of the smallest areas. It returns true if smaller areas are not possible.
//
// Parameters:
//   - left, top, right, bottom: the corners of the area.
//   - level: the number of divisions before this one. A high number gives a small change.
//   - depth: the number of divisions to do.
func (c *clouds) divide(left, top, right, bottom, level, depth int) bool {
	if left == right && top == bottom {
		return true
	}
	x, y := (left+right)/2, (top+bottom)/2
	if depth > 0 {
		// All four parts are necessary, thus the calls must not be operands of "&&".
		a := c.divide(left, top, x, y, level+1, depth-1)
		b := c.divide(left, y, x, bottom, level+1, depth-1)
		d := c.divide(x, top, right, y, level+1, depth-1)
		e := c.divide(x, y, right, bottom, level+1, depth-1)
		return a && b && d && e
	}
	noise := raster.Max / (2 * float64(level))
	if left != x || right != x {
		c.mix(left, y, left, top, left, bottom, noise)
		if left != right {
			c.mix(right, y, right, top, right, bottom, noise)
		}
	}
	if top != y || bottom != y {
		if left != x || bottom != y {
			c.mix(x, bottom, left, bottom, right, bottom, noise)
		}
		if top != bottom {
			c.mix(x, top, left, top, right, top, noise)
		}
	}
	c.mix(x, y, left, top, right, bottom, noise)
	return right-left < 3 && bottom-top < 3
}

// mix replaces a pixel with the mean of two pixels and a random change.
//
// Parameters:
//   - x, y: the position of the pixel.
//   - x1, y1, x2, y2: the positions of the two pixels.
//   - noise: the range of the change.
func (c *clouds) mix(x, y, x1, y1, x2, y2 int, noise float64) {
	q, u, v := c.at(x, y), c.at(x1, y1), c.at(x2, y2)
	for i := range q {
		mean := (float64(u[i]) + float64(v[i])) / 2
		q[i] = float32(mean + float64(noise*c.random.Next()) - noise/2)
	}
}
