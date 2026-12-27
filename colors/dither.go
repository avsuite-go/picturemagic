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

// Changed: ported to Go from MagickCore/quantize.c in ImageMagick 7.1.2-39.

package colors

import (
	"math"
	"math/bits"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// dither selects a palette color for each pixel.
//
// Parameters:
//   - to: the image that gets the numbers of the colors, in the channel [raster.Index].
//   - from: the image with the colors.
func (t *tree) dither(to, from *raster.Image) {
	d := ditherer{
		tree: t, reader: newPixels(from, t.associate), from: from, to: to, diffusion: 1, index: to.Offset(raster.Index),
	}
	if t.options.Diffusion != 0 {
		d.diffusion = t.options.Diffusion
	}
	switch t.options.Dither {
	case NoDither:
		parallel.Rows(from.Height(), func(y, end int) {
			for ; y < end; y++ {
				d.row(y)
			}
		})
	case FloydSteinberg:
		d.rows()
	default:
		d.hilbert()
	}
}

// ditherer has the data that all dither methods use.
type ditherer struct {
	*tree
	reader    pixels
	from, to  *raster.Image
	diffusion float64
	index     int                      // The position of the number of the color in a pixel.
	cache     [1 << 15]*[1 << 9]uint32 // The palette colors for groups of similar colors. The value 0 is not known, and 1 is color 0.
}

// row selects the nearest colors for one row.
func (d *ditherer) row(y int) {
	src, dst := d.from.Row(y), d.to.Row(y)
	size := len(d.to.Channels())
	for len(src) > 0 {
		count, s := d.reader.run(src), d.reader.at(src)
		s = shade{clamp(s.red), clamp(s.green), clamp(s.blue), clamp(s.alpha)}
		color := float32(d.nearest(&s))
		for range count {
			dst[d.index] = color
			dst = dst[size:]
		}
		src = src[count*d.reader.size:]
	}
}

// at returns the color of a pixel.
//
// Parameters:
//   - x, y: the position of the pixel.
func (d *ditherer) at(x, y int) shade { return d.reader.at(d.from.Row(y)[x*d.reader.size:]) }

// put selects the color of a pixel and returns the difference that remains.
//
// Parameters:
//   - x, y: the position of the pixel.
//   - s: the color with the differences of other pixels.
func (d *ditherer) put(x, y int, s shade) shade {
	s = s.limited()
	// Colors with the same first 6 bits use the palette color of the first of them.
	r, g, b, a := s.integers()
	key := int(r>>2) | int(g>>2)<<6 | int(b>>2)<<12
	if d.associate {
		key |= int(a>>2) << 18
	}
	block := &d.cache[key>>9]
	if *block == nil {
		*block = new([1 << 9]uint32)
	}
	entry := &(*block)[key&(1<<9-1)]
	if *entry == 0 {
		*entry = uint32(d.nearest(&s)) + 1
	}
	color := int(*entry - 1)
	d.to.Row(y)[x*len(d.to.Channels())+d.index] = float32(color)
	s.add(-1, &d.shades[color])
	if !d.associate {
		s.alpha = 0
	}
	return s
}

// rows uses the method of Floyd and Steinberg. The direction changes after each row.
func (d *ditherer) rows() {
	width := d.from.Width()
	// The lists have one more element at each end, thus the pixels at the sides need no special code.
	previous, current := make([]shade, width+2), make([]shade, width+2)
	for y := range d.from.Height() {
		x, step := 0, 1
		if y&1 != 0 {
			x, step = width-1, -1
		}
		for range width {
			s, at := d.at(x, y), x+1
			s.add(7*d.diffusion/16, &current[at-step])
			s.add(d.diffusion/16, &previous[at+step])
			s.add(5*d.diffusion/16, &previous[at])
			s.add(3*d.diffusion/16, &previous[at-step])
			current[at] = d.put(x, y, s)
			x += step
		}
		previous, current = current, previous
		clear(current)
	}
}

// queueLength is the number of pixels that give their differences to the next pixel.
const queueLength = 16

// direction is a step to the next pixel.
type direction struct{ x, y int }

// These are the four directions.
var (
	north = direction{y: -1}
	south = direction{y: 1}
	west  = direction{x: -1}
	east  = direction{x: 1}
)

// opposite returns the other direction.
func (d direction) opposite() direction { return direction{-d.x, -d.y} }

// first returns the direction of the first small curve in a curve. The last small curve has the opposite direction.
func (d direction) first() direction { return direction{d.y, d.x} }

// walker goes through an image along a Hilbert curve.
type walker struct {
	*ditherer
	x, y          int
	width, height int
	queue         [queueLength]shade // The differences. The last element belongs to the last pixel.
	weights       [queueLength]float64
}

// hilbert uses the method of Riemersma. It goes through the image along a Hilbert curve.
func (d *ditherer) hilbert() {
	w := walker{ditherer: d, width: d.from.Width(), height: d.from.Height()}
	weight := 1.0
	for i := range w.weights {
		w.weights[i] = 1.0 / queueLength * d.diffusion * number.Reciprocal(weight)
		weight *= math.Exp(math.Log(queueLength) / (queueLength - 1))
	}
	if level := bits.Len(uint(max(w.width, w.height) - 1)); level > 0 {
		w.curve(level, north)
	}
	w.step(direction{})
}

// curve goes through a square.
//
// Parameters:
//   - level: the square has 2^level pixels on each side.
//   - to: the direction of the curve.
func (w *walker) curve(level int, to direction) {
	// Go directly to the end if the square is outside of the image.
	extent, x, y := 1<<level-1, w.x, w.y
	if to == east || to == south {
		x, y = x-extent, y-extent
	}
	if x >= w.width || y >= w.height || x+extent < 0 || y+extent < 0 {
		w.x -= to.y * extent
		w.y -= to.x * extent
		return
	}
	turn := to.first()
	if level == 1 {
		w.step(to.opposite())
		w.step(turn.opposite())
		w.step(to)
		return
	}
	w.curve(level-1, turn)
	w.step(to.opposite())
	w.curve(level-1, to)
	w.step(turn.opposite())
	w.curve(level-1, to)
	w.step(to)
	w.curve(level-1, turn.opposite())
}

// step selects the color of the pixel at the current position, and then moves the position.
func (w *walker) step(to direction) {
	if w.x >= 0 && w.x < w.width && w.y >= 0 && w.y < w.height {
		s := w.at(w.x, w.y)
		for i := range w.queue {
			s.add(w.weights[i], &w.queue[i])
		}
		copy(w.queue[:], w.queue[1:])
		w.queue[queueLength-1] = w.put(w.x, w.y, s)
	}
	w.x += to.x
	w.y += to.y
}
