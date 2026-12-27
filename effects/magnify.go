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

// Changed: ported to Go from MagnifyImage in MagickCore/resize.c in ImageMagick 7.1.2-39.

package effects

import (
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Magnifier is a method of [Magnify]. The name tells the factor.
type Magnifier struct {
	Name   string
	factor int // The width of the square that replaces one pixel.
	size   int // The width of the square of pixels that the method examines.
	draw   func(b *block)
}

// magnifiers has all methods. The first one is the usual one.
var magnifiers = []Magnifier{
	{"scale2x", 2, 3, scale2x}, {"scale3x", 3, 3, scale3x}, {"eagle2x", 2, 3, eagle2x}, {"eagle3x", 3, 3, eagle3x},
	{"eagle3xb", 3, 3, eagle3xb}, {"epbx2x", 2, 3, epbx2x}, {"fish2x", 2, 3, fish2x}, {"hq2x", 2, 3, hq2x}, {"xbr2x", 2, 5, xbr2x},
}

// Magnifiers returns all methods of [Magnify].
func Magnifiers() []Magnifier { return slices.Clone(magnifiers) }

// FindMagnifier returns the method with a name, or the usual method if there is none. The case of the letters has no effect.
func FindMagnifier(name string) Magnifier {
	for _, m := range magnifiers {
		if strings.EqualFold(m.Name, name) {
			return m
		}
	}
	return magnifiers[0]
}

// Magnify makes a small drawing two or three times larger, and keeps the shape of its lines. The method is for drawings with few colors,
// such as those of old games.
//
// Parameters:
//   - m: the image. It does not change.
//   - method: the method. Refer to [FindMagnifier].
//   - o: the settings.
func Magnify(m *raster.Image, method Magnifier, o Options) (*raster.Image, error) {
	source, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	switch m.Space {
	case raster.SRGB, raster.RGB, raster.SCRGB, raster.GRAY, raster.LinearGRAY, raster.Transparent:
	default:
		if source, err = colors.Convert(source, raster.SRGB, colors.Options{}); err != nil {
			return nil, err
		}
	}
	view, err := transform.NewView(source, o.Virtual)
	if err != nil {
		return nil, err
	}
	source = view.Image()
	result, err := transform.NewScaled(source, source.Width()*method.factor, source.Height()*method.factor)
	if err != nil {
		return nil, err
	}
	n, half := len(source.Channels()), method.size/2
	parallel.Rows(source.Height(), func(y, end int) {
		window, b := view.Window(-half, source.Width()+2*half, method.size), &block{light: colors.Meter(source)}
		for ; y < end; y++ {
			rows := window.Rows(y - half)
			for x := range source.Width() {
				for v, row := range rows {
					for u := range method.size {
						b.in[v*method.size+u] = row[(x+u)*n : (x+u+1)*n]
					}
				}
				for v := range method.factor {
					row := result.Row(y*method.factor + v)[x*method.factor*n:]
					for u := range method.factor {
						b.out[v*method.factor+u] = row[u*n : (u+1)*n]
					}
				}
				method.draw(b)
			}
		}
	})
	return result, nil
}

// block has the pixels near one pixel, and the pixels of the result that replace it. The first pixel is at the top left, and the next one is
// to the right of it.
type block struct {
	in    [25][]float32
	out   [9][]float32
	light func([]float32) float64 // The function for the brightness of a pixel.
}

// same tells if all pixels of a list are equal.
func (b *block) same(list ...int) bool {
	for _, i := range list[1:] {
		if !slices.Equal(b.in[list[0]], b.in[i]) {
			return false
		}
	}
	return true
}

// put sets a pixel of the result to the average of some pixels.
//
// Parameters:
//   - to: the pixel of the result.
//   - from: the pixels. A pixel can be there more than one time.
func (b *block) put(to int, from ...int) {
	if len(from) == 1 {
		copy(b.out[to], b.in[from[0]])
		return
	}
	for i := range b.out[to] {
		sum := 0.0
		for _, f := range from {
			sum += float64(b.in[f][i])
		}
		b.out[to][i] = float32(sum / float64(len(from)))
	}
}

// putIf sets a pixel of the result to one pixel if a condition is true, and to another pixel if it is false.
func (b *block) putIf(condition bool, to, from, other int) {
	if condition {
		b.put(to, from)
	} else {
		b.put(to, other)
	}
}

// fill sets some pixels of the result to the pixel in the center of a square of 3×3 pixels.
func (b *block) fill(list ...int) {
	for _, i := range list {
		b.put(i, 4)
	}
}

// scale2x uses the color of two equal pixels at a corner.
func scale2x(b *block) {
	if b.same(1, 7) || b.same(3, 5) {
		b.fill(0, 1, 2, 3)
		return
	}
	b.putIf(b.same(1, 3), 0, 3, 4)
	b.putIf(b.same(1, 5), 1, 5, 4)
	b.putIf(b.same(3, 7), 2, 3, 4)
	b.putIf(b.same(5, 7), 3, 5, 4)
}

// scale3x is the same as [scale2x] for a square of 3×3 pixels.
func scale3x(b *block) {
	if b.same(1, 7) || b.same(3, 5) {
		b.fill(0, 1, 2, 3, 4, 5, 6, 7, 8)
		return
	}
	b.putIf(b.same(3, 1), 0, 3, 4)
	b.putIf(b.same(3, 1) && !b.same(4, 2) || b.same(5, 1) && !b.same(4, 0), 1, 1, 4)
	b.putIf(b.same(5, 1), 2, 5, 4)
	b.putIf(b.same(3, 1) && !b.same(4, 6) || b.same(3, 7) && !b.same(4, 0), 3, 3, 4)
	b.fill(4)
	b.putIf(b.same(5, 1) && !b.same(4, 8) || b.same(5, 7) && !b.same(4, 2), 5, 5, 4)
	b.putIf(b.same(3, 7), 6, 3, 4)
	b.putIf(b.same(3, 7) && !b.same(4, 8) || b.same(5, 7) && !b.same(4, 6), 7, 7, 4)
	b.putIf(b.same(5, 7), 8, 5, 4)
}

// eagle2x uses the color of three equal pixels at a corner.
func eagle2x(b *block) {
	b.putIf(b.same(0, 1, 3), 0, 0, 4)
	b.putIf(b.same(1, 2, 5), 1, 2, 4)
	b.putIf(b.same(3, 6, 7), 2, 6, 4)
	b.putIf(b.same(5, 8, 7), 3, 8, 4)
}

// eagle3x is the same as [eagle2x] for a square of 3×3 pixels. A side gets a mix of the colors of two corners.
func eagle3x(b *block) {
	topLeft, topRight, bottomLeft, bottomRight := b.same(0, 1, 3), b.same(1, 2, 5), b.same(3, 6, 7), b.same(5, 7, 8)
	eagle3xb(b)
	if topLeft && topRight {
		b.put(1, 0, 2)
	}
	if topLeft && bottomLeft {
		b.put(3, 0, 6)
	}
	if topRight && bottomRight {
		b.put(5, 2, 8)
	}
	if bottomLeft && bottomRight {
		b.put(7, 6, 8)
	}
}

// eagle3xb is the same as [eagle3x], but the sides get the color of the pixel in the center.
func eagle3xb(b *block) {
	b.fill(1, 3, 4, 5, 7)
	b.putIf(b.same(0, 1, 3), 0, 0, 4)
	b.putIf(b.same(1, 2, 5), 2, 1, 4)
	b.putIf(b.same(3, 6, 7), 6, 3, 4)
	b.putIf(b.same(5, 7, 8), 8, 5, 4)
}

// epbx2x mixes two equal pixels at a corner, if other pixels show that there is a line.
func epbx2x(b *block) {
	b.fill(0, 1, 2, 3)
	if b.same(3, 5) || b.same(1, 7) {
		return
	}
	if !(b.same(4, 3) || b.same(4, 7) || b.same(4, 5) || b.same(4, 1) ||
		(!b.same(0, 8) || b.same(4, 6) || b.same(3, 2)) && (!b.same(6, 2) || b.same(4, 0) || b.same(4, 8))) {
		return
	}
	for to, p := range [4][6]int{{1, 3, 0, 8, 2, 6}, {5, 1, 2, 6, 8, 0}, {3, 7, 6, 2, 0, 8}, {7, 5, 8, 0, 6, 2}} {
		if b.same(p[0], p[1]) && (b.same(4, p[2]) || b.same(4, p[3]) || b.same(p[0], p[4]) || b.same(p[1], p[5])) {
			b.put(to, p[0], p[1])
		}
	}
}

// fish2x mixes the pixels at the right and below. It prefers bright pixels.
func fish2x(b *block) {
	var light [5]float32
	for _, i := range []int{0, 1, 3, 4} {
		light[i] = float32(b.light(b.in[i]))
	}
	b.put(0, 0)
	b.putIf(light[0] > light[1], 1, 0, 1)
	b.putIf(light[0] > light[3], 2, 0, 3)
	// The corner has one color, and the other three pixels have a different color.
	corner := func(p, q, r, s int) {
		if light[q] > light[p] {
			b.put(3, q, r, s)
		} else {
			b.put(3, p, q, r)
		}
	}
	line := func(p, q, r, s int) {
		if light[r] > light[p] {
			b.put(3, r, s)
		} else {
			b.put(3, p, q)
		}
	}
	ae, bd, ab, de, ad, be := b.same(0, 4), b.same(1, 3), b.same(0, 1), b.same(3, 4), b.same(0, 3), b.same(1, 4)
	switch {
	case ae && bd && ab:
		b.put(3, 0)
	case ad && de && !ab:
		corner(1, 0, 4, 3)
	case be && de && !ab:
		corner(0, 1, 3, 4)
	case ad && ab && !be:
		corner(4, 3, 1, 0)
	case ab && be && !ad:
		corner(3, 0, 4, 1)
	case ae && (!bd || light[1] > light[0]):
		b.put(3, 0, 4)
	case bd && (!ae || light[0] > light[1]):
		b.put(3, 1, 3)
	case ab:
		line(0, 1, 3, 4)
	case de:
		line(3, 4, 0, 1)
	case ad:
		line(0, 3, 1, 4)
	case be:
		line(1, 4, 0, 3)
	default:
		b.put(3, 0, 1, 3, 4)
	}
}

// xbr2x examines the differences along the two diagonals in a square of 5×5 pixels.
func xbr2x(b *block) {
	differences := func(pairs ...[2]int) int {
		count := 0
		for i, p := range pairs {
			if !b.same(p[0], p[1]) {
				count++
				if i == 4 { // The last pair is more important.
					count += 3
				}
			}
		}
		return count
	}
	type pairs = [5][2]int
	for to, c := range [4]struct {
		along, across pairs
		first, second int
	}{
		{pairs{{12, 16}, {12, 8}, {6, 10}, {6, 2}, {11, 7}}, pairs{{11, 17}, {11, 5}, {7, 13}, {7, 1}, {12, 6}}, 11, 7},
		{pairs{{12, 18}, {12, 6}, {8, 14}, {8, 2}, {7, 13}}, pairs{{13, 17}, {13, 9}, {11, 7}, {7, 3}, {12, 8}}, 7, 13},
		{pairs{{12, 6}, {12, 18}, {16, 10}, {16, 22}, {11, 17}}, pairs{{11, 7}, {11, 15}, {13, 17}, {17, 21}, {12, 16}}, 11, 17},
		{pairs{{12, 8}, {12, 16}, {18, 14}, {18, 22}, {13, 17}}, pairs{{11, 17}, {17, 23}, {17, 19}, {7, 13}, {12, 18}}, 13, 17},
	} {
		if differences(c.along[:]...) >= differences(c.across[:]...) {
			b.put(to, 12)
			continue
		}
		from := c.second
		if b.same(12, c.first) || !b.same(12, c.second) {
			from = c.first
		}
		b.put(to, from, 12)
	}
}

// hqRules has the rule of [hq2x] for each pattern of different pixels.
var hqRules = [256]uint8{
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 15, 12, 5, 3, 17, 13,
	4, 4, 6, 18, 4, 4, 6, 18, 5, 3, 12, 12, 5, 3, 1, 12,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 17, 13, 5, 3, 16, 14,
	4, 4, 6, 18, 4, 4, 6, 18, 5, 3, 16, 12, 5, 3, 1, 14,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 19, 12, 12, 5, 19, 16, 12,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 16, 12, 5, 3, 16, 12,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 19, 1, 12, 5, 19, 1, 14,
	4, 4, 6, 2, 4, 4, 6, 18, 5, 3, 16, 12, 5, 19, 1, 14,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 15, 12, 5, 3, 17, 13,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 16, 12, 5, 3, 16, 12,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 17, 13, 5, 3, 16, 14,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 16, 13, 5, 3, 1, 14,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 16, 12, 5, 3, 16, 13,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 16, 12, 5, 3, 1, 12,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 16, 12, 5, 3, 1, 14,
	4, 4, 6, 2, 4, 4, 6, 2, 5, 3, 1, 12, 5, 3, 1, 14,
}

// hq2x mixes pixels with weights. The pattern of the pixels that are different from the center selects the weights.
func hq2x(b *block) {
	var different [9]bool
	for i := range different {
		different[i] = !b.same(4, i)
	}
	// A corner has the pixels of the top left corner in a different sequence: the corner, its two sides, and the side near each of them.
	for to, corner := range [4]struct {
		pattern [8]int // The sequence of the bits of the pattern. The first is the largest.
		pixels  [5]int
	}{
		{[8]int{8, 7, 6, 5, 3, 2, 1, 0}, [5]int{0, 1, 3, 5, 7}},
		{[8]int{6, 3, 0, 7, 1, 8, 5, 2}, [5]int{2, 5, 1, 7, 3}},
		{[8]int{2, 5, 8, 1, 7, 0, 3, 6}, [5]int{6, 3, 7, 1, 5}},
		{[8]int{0, 1, 2, 3, 5, 6, 7, 8}, [5]int{8, 7, 5, 3, 1}},
	} {
		pattern := 0
		for _, i := range corner.pattern {
			pattern <<= 1
			if different[i] {
				pattern |= 1
			}
		}
		b.hq(to, hqRules[pattern], corner.pixels)
	}
}

// hq calculates one pixel of [hq2x].
//
// Parameters:
//   - to: the pixel of the result.
//   - rule: the number of the rule.
//   - pixels: the pixels for the letters in the rules.
func (b *block) hq(to int, rule uint8, pixels [5]int) {
	const e = 4
	p, q, r, f, h := pixels[0], pixels[1], pixels[2], pixels[3], pixels[4]
	soft := []int{e, e, e, e, e, e, e, e, e, e, e, e, e, e, r, q}
	strong := []int{e, e, r, r, r, q, q, q}
	either := func(condition bool, list []int, other ...int) {
		if condition {
			b.put(to, list...)
		} else {
			b.put(to, other...)
		}
	}
	switch rule {
	case 0:
		b.put(to, e)
	case 1:
		b.put(to, e, e, e, p)
	case 2:
		b.put(to, e, e, e, r)
	case 3:
		b.put(to, e, e, e, q)
	case 4:
		b.put(to, e, e, r, q)
	case 5:
		b.put(to, e, e, p, q)
	case 6:
		b.put(to, e, e, p, r)
	case 7:
		b.put(to, e, e, e, e, e, q, q, r)
	case 8:
		b.put(to, e, e, e, e, e, r, r, q)
	case 9:
		b.put(to, e, e, e, e, e, e, r, q)
	case 10:
		b.put(to, strong...)
	case 11:
		b.put(to, soft...)
	case 12:
		either(b.same(q, r), []int{e, e, r, q}, e)
	case 13:
		either(b.same(q, r), strong, e)
	case 14:
		either(b.same(q, r), soft, e)
	case 15:
		either(b.same(q, r), []int{e, e, r, q}, e, e, e, p)
	case 16:
		either(b.same(q, r), []int{e, e, e, e, e, e, r, q}, e, e, e, p)
	case 17:
		either(b.same(q, r), strong, e, e, e, p)
	case 18:
		either(b.same(q, f), []int{e, e, e, e, e, q, q, r}, e, e, e, r)
	default:
		either(b.same(r, h), []int{e, e, e, e, e, r, r, q}, e, e, e, q)
	}
}
