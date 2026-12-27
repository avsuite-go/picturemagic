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

// Changed: ported to Go from MagickCore/resample.c in ImageMagick 7.1.2-39.

package transform

import (
	"math"
	"sync"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// lutSize is the number of weights in the table of a [resampler].
const lutSize = 1024

// resampler calculates the average color of an area with the shape of an ellipse. All goroutines use the same resampler, but each
// one has its own [ellipse].
type resampler struct {
	*source
	method Interpolation // The method for a filter without an area, and for an area without pixels.
	point  bool          // The filter has no area.

	support float64          // The radius of the filter.
	lut     [lutSize]float64 // The weight for each square of a distance. The last one is for the edge of the filter.

	average func() []float64 // The color for an area that is too large for a calculation.
}

// newResampler makes a [resampler].
//
// Parameters:
//   - s: the image.
//   - method: the interpolation.
//   - options: the filter. For [FilterUnknown] the function uses [FilterRobidoux].
func newResampler(s *source, method Interpolation, options FilterOptions) *resampler {
	if options.Filter == FilterUnknown {
		options.Filter = FilterRobidoux
	}
	r := &resampler{source: s, method: method, point: options.Filter == FilterPoint}
	r.average = sync.OnceValue(func() []float64 { return averageColor(s, options) })
	if r.point {
		return r
	}
	k := newKernel(options, true)
	r.support = k.reach()
	step := r.support * math.Sqrt(1.0/lutSize)
	for i := range r.lut {
		r.lut[i] = k.at(math.Sqrt(float64(i)) * step)
	}
	return r
}

// averageColor returns the average color of an image. For [VirtualCheckerTile], it is the average with the background.
//
// Parameters:
//   - s: the image.
//   - options: the settings of the filter. The function uses [FilterBox].
func averageColor(s *source, options FilterOptions) []float64 {
	result := make([]float64, s.n)
	options.Filter = FilterBox
	m, err := Resize(s.m, 1, 1, options)
	if err != nil {
		return result // There is not sufficient memory for one pixel, thus this does not occur.
	}
	for c, v := range m.Row(0) {
		result[c] = float64(v)
	}
	if s.virtual != VirtualCheckerTile {
		return result
	}
	alpha, front, back := s.m.Offset(raster.Alpha), 1.0, unit*float64(s.m.Background.Alpha)
	if alpha >= 0 {
		front = unit * result[alpha]
	}
	for c, v := range colorSamples(s.m, s.m.Background) {
		if c != alpha {
			result[c] = (float64(result[c]*front) + float64(back*float64(v))) / (front + back)
		} else if !s.opaque {
			result[c] = (result[c] + float64(v)) / 2
		}
	}
	return result
}

// ellipse is the area of the input that has an effect on one pixel of the result. Each goroutine must have its own ellipse.
type ellipse struct {
	*resampler
	near *interpolator
	step float64 // The distance between two pixels of the result. The function scale multiplies its arguments by it.
	wide float64 // A size that is larger than the result.

	shape    [4]float64 // The arguments of the last call of scale.
	hasShape bool

	// A pixel at the distance (u,v) is in the ellipse if a·u² + b·u·v + c·v² < lutSize.
	a, b, c float64
	// These are the largest distances in the two directions.
	limitX, limitY float64
	// The parallelogram around the ellipse has this half width. The start of its rows moves by slope from row to row.
	halfWidth, slope float64
	unlimited        bool // The ellipse is too large for a calculation.
}

// newEllipse makes an ellipse with the shape of a circle, for a result that has the same size as the input.
//
// Parameters:
//   - step: refer to [ellipse].
//   - width: the width of the result.
func (r *resampler) newEllipse(step float64, width int) *ellipse {
	e := &ellipse{resampler: r, near: newInterpolator(r.source, r.method, false), step: 1, wide: float64(width * 2)}
	e.scale(1, 0, 0, 1)
	e.step, e.hasShape = step, false
	return e
}

// scale sets the shape of the ellipse for the next pixels.
//
// Parameters:
//   - ux, uy, vx, vy: how much the position (u,v) in the input changes if the position (x,y) in the result changes by 1.
func (e *ellipse) scale(ux, uy, vx, vy float64) {
	shape := [4]float64{ux, uy, vx, vy}
	if e.point || e.hasShape && shape == e.shape {
		return
	}
	e.shape, e.hasShape = shape, true

	// If the area is too large, all positions are near its edge.
	e.unlimited, e.limitX, e.limitY = true, math.Inf(1), math.Inf(1)
	long, short, x, y := axes(e.step*ux, e.step*uy, e.step*vx, e.step*vy)
	longX, longY, shortX, shortY := x*long, y*long, -y*short, x*short
	a := float64(longY*longY) + float64(shortY*shortY)
	b := -2 * (float64(longX*longY) + float64(shortX*shortY))
	c := float64(longX*longX) + float64(shortX*shortX)
	f := long * short
	f *= f
	// These conditions are also false for NaN.
	if !(float64(4*a*c)-float64(b*b) <= math.MaxFloat64) {
		return
	}
	f *= e.support
	f *= e.support
	area := float64(a*c) - float64(0.25*b*b)
	if !(a > 0) || !(area > 0) || !(f <= math.MaxFloat64) {
		return
	}
	limitX, limitY := math.Sqrt(c*f/area), math.Sqrt(a*f/area)
	e.halfWidth, e.slope = math.Sqrt(f/a), -b/(2*a)
	if !(e.halfWidth*limitY <= 4*(float64(e.width)*float64(e.height))) {
		return
	}
	e.unlimited, e.limitX, e.limitY = false, limitX, limitY
	scale := lutSize * number.Reciprocal(f)
	e.a, e.b, e.c = a*scale, b*scale, c*scale
}

// axes calculates the axes of the smallest ellipse that contains two ellipses with the same directions: the image of a circle with
// the radius 1, and this circle itself. Nicolas Robidoux and Chantal Racette made this method for ImageMagick. It is a part of a
// singular value decomposition.
//
// Parameters:
//   - a, b, c, d: the matrix that changes the circle. The first row is (a,b).
//
// It returns the lengths of the long and the short axis, and the direction of the long axis.
func axes(a, b, c, d float64) (long, short, x, y float64) {
	n11, n22 := float64(a*a)+float64(b*b), float64(c*c)+float64(d*d)
	n12 := float64(a*c) + float64(b*d)
	det := float64(a*d) - float64(b*c)
	sum := n11 + n22
	root := math.Sqrt(max((sum+(det+det))*(sum-(det+det)), 0))
	long, short = 0.5*(sum+root), 0.5*(sum-root) // The squares of the lengths.
	x, y = n12, long-n11
	if other := long - n22; !(float64(y*y) >= float64(other*other)) {
		x, y = other, n12
	}
	if norm := math.Sqrt(float64(x*x) + float64(y*y)); norm > 0 {
		x, y = x/norm, y/norm
	} else {
		x, y = 1, 0
	}
	// A shorter axis can miss all pixels, thus the minimum is 1.
	clamp := func(square float64) float64 {
		if square <= 1 {
			return 1
		}
		return math.Sqrt(square)
	}
	return clamp(long), clamp(short), x, y
}

// oneColor tells if all pixels of the ellipse are outside of the image and have the same color.
//
// Parameters:
//   - x, y: the middle of the ellipse.
func (e *ellipse) oneColor(x, y float64) bool {
	margin := 0.0
	if e.virtual == VirtualDither {
		margin = 32
	}
	outsideX := x+e.limitX < -margin || x-e.limitX > float64(e.width)-1+margin
	outsideY := y+e.limitY < -margin || y-e.limitY > float64(e.height)-1+margin
	switch e.virtual {
	case VirtualBackground, VirtualTransparent, VirtualBlack, VirtualGray, VirtualWhite:
		return e.unlimited || outsideX || outsideY
	case VirtualUnknown, VirtualEdge, VirtualDither:
		return outsideX && outsideY
	case VirtualHorizontalTile:
		return e.unlimited || outsideY
	case VirtualVerticalTile:
		return e.unlimited || outsideX
	}
	return false
}

// at calculates the color of the ellipse.
//
// Parameters:
//   - x, y: the middle of the ellipse. The middle of the first pixel is at (0,0).
//   - q: the function writes the samples of the color here.
//
// It returns false if the position is too far from the image.
func (e *ellipse) at(x, y float64, q []float64) bool {
	switch {
	case e.point:
		return e.near.at(x, y, q)
	case e.unlimited && (e.virtual == VirtualHorizontalTile || e.virtual == VirtualVerticalTile):
		return e.near.with(InterpolateInteger, -1, -1, q)
	case e.oneColor(x, y):
		return e.near.with(InterpolateInteger, x, y, q)
	case e.unlimited:
		switch e.virtual {
		case VirtualUnknown, VirtualEdge, VirtualDither, VirtualHorizontalTileEdge, VirtualVerticalTileEdge:
			return e.near.with(InterpolateAverage, x, y, q)
		}
		copy(q, e.average())
		return true
	}
	first, last := toInt(math.Ceil(y-e.limitY)), toInt(math.Floor(y+e.limitY))
	left, count := x+float64((float64(first)-y)*e.slope)-e.halfWidth, toInt(2*e.halfWidth)+1
	if column := toInt(math.Ceil(left)); !e.reachable(column, first) || !e.reachable(column, last) {
		return false
	}
	var sums ellipseSums
	alpha := e.near.alpha
	for row := first; row <= last; row++ {
		column := toInt(math.Ceil(left))
		left += e.slope
		u, v := float64(column)-x, float64(row)-y
		square := float64((float64(e.a*u)+float64(e.b*v))*u) + float64(e.c*v*v)
		change := float64(e.a*(float64(2*u)+1)) + float64(e.b*v)
		if row < 0 || row >= e.height || column < 0 || column+count > e.width {
			for i := range count {
				if square > -1 && square < lutSize {
					sums.add(e.source.at(column+i, row), e.lut[int(square)], e.near.colors, alpha)
				}
				square += change
				change += 2 * e.a
			}
			continue
		}
		start := (row*e.width + column) * e.n
		sums.addRow(e, e.m.Pix[start:start+count*e.n], square, change)
	}
	if !(sums.weight > epsilon && sums.color > epsilon) {
		return e.near.at(x, y, q)
	}
	scale := 1 / sums.color
	for c := range e.near.colors {
		q[c] = float64(sample(scale * sums.channels[c]))
	}
	if alpha >= 0 {
		q[alpha] = float64(sample(1 / sums.weight * sums.channels[alpha]))
	}
	return true
}

// ellipseSums has the sums of the pixels in an ellipse.
type ellipseSums struct {
	channels      [5]float64 // The sums of the samples.
	weight, color float64    // The sums of the weights. The alpha value is a part of the weight of a color.
}

// add adds a pixel.
//
// Parameters:
//   - p: the samples of the pixel.
//   - weight: its weight.
//   - colors, alpha: refer to [addPixel].
func (s *ellipseSums) add(p []float32, weight float64, colors, alpha int) {
	s.weight += weight
	if alpha >= 0 {
		s.channels[alpha] += float64(weight * float64(p[alpha]))
		weight *= unit * float64(p[alpha])
	}
	for c, v := range p[:colors] {
		s.channels[c] += float64(weight * float64(v))
	}
	s.color += weight
}

// addRow adds the pixels of a row that are in an ellipse.
//
// Parameters:
//   - e: the ellipse.
//   - row: the pixels.
//   - square: the square of the distance of the first pixel, in the scale of the table with the weights.
//   - change: the difference between the first two squares.
func (s *ellipseSums) addRow(e *ellipse, row []float32, square, change float64) {
	step := 2 * e.a
	n, colors, alpha := e.n, e.near.colors, e.near.alpha
	if n == 3 && colors == 3 { // This is the most frequent case. It operates in the same way as the loop below.
		r, g, b, weights := s.channels[0], s.channels[1], s.channels[2], s.weight
		for ; len(row) >= 3; row = row[3:] {
			if square > -1 && square < lutSize {
				weight := e.lut[int(square)&(lutSize-1)]
				r += float64(weight * float64(row[0]))
				g += float64(weight * float64(row[1]))
				b += float64(weight * float64(row[2]))
				weights += weight
			}
			square += change
			change += step
		}
		s.channels[0], s.channels[1], s.channels[2] = r, g, b
		s.weight, s.color = weights, weights
		return
	}
	for ; len(row) >= n; row = row[n:] {
		if square > -1 && square < lutSize {
			s.add(row[:n:n], e.lut[int(square)], colors, alpha)
		}
		square += change
		change += step
	}
}
