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

// Changed: ported to Go from MagickCore/pixel.c and MagickCore/resize.c in ImageMagick 7.1.2-39.

package transform

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Interpolation is a method to calculate the color at a position between the pixels.
type Interpolation uint8

// These are the methods.
const (
	InterpolateUnknown    Interpolation = iota // The same as InterpolateBilinear.
	InterpolateAverage                         // The average of the nearest 4 pixels.
	InterpolateAverage9                        // The average of the nearest 9 pixels.
	InterpolateAverage16                       // The average of the nearest 16 pixels.
	InterpolateBackground                      // The background in the metadata of the image.
	InterpolateBilinear                        // A linear function of 4 pixels.
	InterpolateBlend                           // The nearest pixel, or the average of 2 or 4 pixels.
	InterpolateCatrom                          // A cubic function of 16 pixels that goes through the pixels.
	InterpolateInteger                         // The pixel at the top left of the position.
	InterpolateMesh                            // A linear function of 3 pixels.
	InterpolateNearest                         // The nearest pixel.
	InterpolateSpline                          // A cubic function of 16 pixels that makes the image less sharp.
)

// interpolations has the names of the methods in ImageMagick.
var interpolations = [...]string{
	"Undefined", "Average", "Average9", "Average16", "Background", "Bilinear", "Blend", "Catrom", "Integer", "Mesh", "Nearest", "Spline",
}

// String returns the name that ImageMagick uses.
func (i Interpolation) String() string { return interpolations[i] }

// ParseInterpolation returns the method with a name. The second result tells if the name is known. The function ignores the case
// of the letters, and the characters "-" and "_".
func ParseInterpolation(text string) (Interpolation, bool) {
	switch text = simplify(text); text {
	case "average4":
		return InterpolateAverage, true
	case "nearestneighbor":
		return InterpolateNearest, true
	}
	i, known := find(interpolations[:], text)
	return Interpolation(i), known
}

// InterpolativeResize changes the number of pixels of an image without a filter. If the result is much smaller, it shows only some
// of the pixels.
//
// Parameters:
//   - width, height: the new size in pixels.
//   - method: the method to calculate a pixel. [InterpolateBackground] operates as [InterpolateBilinear].
func InterpolativeResize(m *raster.Image, width, height int, method Interpolation) (*raster.Image, error) {
	if width == m.Width() && height == m.Height() {
		return Quarter(m, 0)
	}
	if width <= 0 || height <= 0 {
		return nil, raster.ErrSize
	}
	s, err := newSource(m, VirtualUnknown, false, false)
	if err != nil {
		return nil, err
	}
	result, err := NewScaled(s.m, width, height)
	if err != nil {
		return nil, err
	}
	scaleX, scaleY := float64(m.Width())/float64(width), float64(m.Height())/float64(height)
	parallel.Rows(height, func(first, last int) {
		i, values := newInterpolator(s, method, true), make([]float64, s.n)
		for y := first; y < last; y++ {
			row := result.Row(y)
			v := float64((float64(y)+0.5)*scaleY) - 0.5
			for x := range width {
				i.at(float64((float64(x)+0.5)*scaleX)-0.5, v, values)
				for c, value := range values {
					row[x*s.n+c] = sample(value)
				}
			}
		}
	})
	return result, nil
}

// AdaptiveResize changes the number of pixels of an image with [InterpolateMesh].
//
// Parameters:
//   - width, height: the new size in pixels.
func AdaptiveResize(m *raster.Image, width, height int) (*raster.Image, error) {
	return InterpolativeResize(m, width, height, InterpolateMesh)
}

// Sampler gives the colors of an image at any position. Only one goroutine can use a sampler at a time.
type Sampler struct {
	i interface {
		at(x, y float64, q []float64) bool
	}
	pixel  []float64
	places [5]int // The position of each channel in the pixel, or a negative number.
}

// Values is a color. The index is a [raster.Channel], from [raster.Red] to [raster.Alpha].
type Values [raster.Alpha + 1]float64

// NewSampler makes a [Sampler].
//
// Parameters:
//   - m: the image. Do not change it while you use the sampler.
//   - virtual: the method for the positions outside of the image.
//   - method: the method for the positions between the pixels.
func NewSampler(m *raster.Image, virtual VirtualPixel, method Interpolation) (*Sampler, error) {
	s, err := newSource(m, virtual, false, false)
	if err != nil {
		return nil, err
	}
	sampler := s.sampler()
	sampler.i = newInterpolator(s, method, false)
	return &sampler, nil
}

// sampler returns a [Sampler] that has no method yet.
func (s *source) sampler() Sampler {
	r, g, b := s.m.ColorOffsets()
	places := [...]int{raster.Red: r, raster.Green: g, raster.Blue: b, raster.Black: s.m.Offset(raster.Black), raster.Alpha: s.m.Offset(raster.Alpha)}
	return Sampler{pixel: make([]float64, s.n), places: places}
}

// AreaSampler gives the mean colors of areas with the shape of an ellipse. The first shape is a circle for one pixel. Only one goroutine
// can use an area sampler at a time.
type AreaSampler struct {
	Sampler
	area *ellipse
}

// NewAreaSampler returns a function that makes the samplers for an image. All goroutines can call this function. The samplers use the
// same table with the weights.
//
// Parameters:
//   - m, virtual, method: refer to [NewSampler]. The method is only for areas without pixels.
//   - filter: the weights of the pixels. The usual filter is [FilterRobidoux].
func NewAreaSampler(m *raster.Image, virtual VirtualPixel, method Interpolation, filter FilterOptions) (func() *AreaSampler, error) {
	s, err := newSource(m, virtual, false, false)
	if err != nil {
		return nil, err
	}
	r := newResampler(s, method, filter)
	return func() *AreaSampler {
		a := &AreaSampler{Sampler: s.sampler(), area: r.newEllipse(1, s.width)}
		a.i = a.area
		return a
	}, nil
}

// Scale sets the shape for the next calls of At.
//
// Parameters:
//   - ux, uy, vx, vy: the vectors (ux,vx) and (uy,vy) change a circle with the size of a pixel to the shape.
func (a *AreaSampler) Scale(ux, uy, vx, vy float64) { a.area.scale(ux, uy, vx, vy) }

// At returns the color at a position. An image without alpha gives opaque colors. In a gray image, red, green and blue are the same.
// The second result is false if the position is too far from the image.
//
// Parameters:
//   - x, y: the position. The middle of the first pixel is at (0,0).
func (s *Sampler) At(x, y float64) (color Values, ok bool) {
	color[raster.Alpha] = raster.Max
	if !s.i.at(x, y, s.pixel) {
		return color, false
	}
	for channel, place := range s.places {
		if place >= 0 {
			color[channel] = s.pixel[place]
		}
	}
	return color, true
}

// Read writes the samples of the color at a position. The samples have the same sequence as in [View.Image]. The function returns false
// if the position is too far from the image.
//
// Parameters:
//   - p: the destination.
//   - x, y: the position. The middle of the first pixel is at (0,0).
func (s *Sampler) Read(p []float32, x, y float64) bool {
	if !s.i.at(x, y, s.pixel) {
		return false
	}
	for i, v := range s.pixel {
		p[i] = sample(v)
	}
	return true
}

// interpolator calculates the colors between the pixels of a [source]. Each goroutine must have its own interpolator.
type interpolator struct {
	*source
	method  Interpolation
	resizes bool // ImageMagick has two sets of functions. This selects the set for [InterpolativeResize].

	colors, alpha int // The number of color channels, and the position of the alpha channel or a negative number.

	near    [16][]float32 // The pixels near the position, one row after the other.
	weights [16]float64   // Their alpha values from 0 to 1. Without an alpha channel, the weights are 1.
	line    [16]float64   // The values of one channel.
}

// newInterpolator makes an [interpolator].
//
// Parameters:
//   - s: the image.
//   - method, resizes: refer to [interpolator].
func newInterpolator(s *source, method Interpolation, resizes bool) *interpolator {
	if method == InterpolateUnknown || method == InterpolateBackground && resizes {
		method = InterpolateBilinear
	}
	i := &interpolator{source: s, method: method, resizes: resizes, colors: len(s.m.Space.Channels()), alpha: s.m.Offset(raster.Alpha)}
	for j := range i.weights {
		i.weights[j] = 1
	}
	return i
}

// at calculates the pixel at a position.
//
// Parameters:
//   - x, y: the position. The middle of the first pixel is at (0,0).
//   - q: the function writes the samples of the pixel here.
//
// It returns false if the position is too far from the image.
func (i *interpolator) at(x, y float64, q []float64) bool { return i.with(i.method, x, y, q) }

// with is the same as at, but the caller selects the method.
func (i *interpolator) with(method Interpolation, x, y float64, q []float64) bool {
	left, top := math.Floor(x), math.Floor(y)
	column, row := toInt(left), toInt(top)
	if !i.reachable(column, row) {
		return false
	}
	dx, dy := x-left, y-top
	switch method {
	case InterpolateAverage:
		i.average(column, row, 2, q)
	case InterpolateAverage9:
		i.average(toInt(math.Floor(x+0.5)-1), toInt(math.Floor(y+0.5)-1), 3, q)
	case InterpolateAverage16:
		i.average(column-1, row-1, 4, q)
	case InterpolateBackground:
		for c, v := range colorSamples(i.m, i.m.Background) {
			q[c] = float64(v)
		}
	case InterpolateBlend:
		i.blend(column, row, dx, dy, q)
	case InterpolateCatrom:
		i.cubic(column, row, catromWeights(dx), catromWeights(dy), q)
	case InterpolateSpline:
		i.cubic(column, row, splineWeights(dx), splineWeights(dy), q)
	case InterpolateMesh:
		i.mesh(column, row, dx, dy, q)
	case InterpolateInteger, InterpolateNearest:
		if method == InterpolateNearest {
			column, row = toInt(math.Floor(x+0.5)), toInt(math.Floor(y+0.5))
		}
		for c, v := range i.source.at(column, row) {
			q[c] = float64(v)
		}
	default:
		i.load(column, row, 2)
		horizontal, vertical := [2]float64{1 - dx, dx}, [2]float64{1 - dy, dy}
		one := number.Reciprocal(float64(vertical[0]*(horizontal[0]+dx)) + float64(vertical[1]*(horizontal[0]+dx)))
		i.product(horizontal[:], vertical[:], one, one, q)
	}
	return true
}

// load gets a square of pixels and their alpha values.
//
// Parameters:
//   - x, y: the position of the first pixel.
//   - size: the number of columns and rows.
func (i *interpolator) load(x, y, size int) {
	for j := range size * size {
		i.near[j] = i.source.at(x+j%size, y+j/size)
		if i.alpha >= 0 {
			i.weights[j] = unit * float64(i.near[j][i.alpha])
		}
	}
}

// average calculates the average of a square of pixels. ImageMagick does not use the alpha values as weights.
//
// Parameters:
//   - x, y, size: the square. Refer to [interpolator.load].
//   - q: the function writes the samples of the pixel here.
func (i *interpolator) average(x, y, size int, q []float64) {
	i.load(x, y, size)
	count := size * size
	for c := range q {
		sum := 0.0
		for j, p := range i.near[:count] {
			v := float64(p[c])
			if c != i.alpha && i.alpha >= 0 {
				v = number.Reciprocal(i.weights[j]) * float64(i.weights[j]*v)
			}
			sum += v
		}
		if i.resizes {
			q[c] = sum / float64(count)
		} else {
			q[c] = sum * (1 / float64(count))
		}
	}
}

// product calculates the sum of a square of pixels. The weight of a pixel is the product of the weights of its column and its row.
// Call [interpolator.load] first.
//
// Parameters:
//   - horizontal, vertical: the weights of the columns and of the rows.
//   - color, alpha: the factors for the color channels and for the alpha channel. An image with alpha does not use color.
//   - q: the function writes the samples of the pixel here.
func (i *interpolator) product(horizontal, vertical []float64, color, alpha float64, q []float64) {
	n := len(horizontal) * len(vertical)
	if i.alpha >= 0 {
		for j, p := range i.near[:n] {
			i.line[j] = float64(p[i.alpha])
		}
		q[i.alpha] = alpha * weigh(horizontal, vertical, i.line[:n])
		color = number.Reciprocal(weigh(horizontal, vertical, i.weights[:n]))
	}
	for c := range i.colors {
		for j, p := range i.near[:n] {
			i.line[j] = i.weights[j] * float64(p[c])
		}
		q[c] = color * weigh(horizontal, vertical, i.line[:n])
	}
}

// weigh returns the sum of values in a square. The weight of a value is the product of the weights of its column and its row.
//
// Parameters:
//   - horizontal, vertical: the weights.
//   - values: the values, one row after the other.
func weigh(horizontal, vertical, values []float64) float64 {
	total := 0.0
	for j, weight := range vertical {
		sum := 0.0
		for i, v := range values[j*len(horizontal) : (j+1)*len(horizontal)] {
			sum += float64(horizontal[i] * v)
		}
		total += float64(weight * sum)
	}
	return total
}

// cubic calculates a pixel from 16 pixels.
//
// Parameters:
//   - x, y: the position of the pixel at the top left of the position.
//   - horizontal, vertical: the weights of the columns and of the rows.
//   - q: the function writes the samples of the pixel here.
func (i *interpolator) cubic(x, y int, horizontal, vertical [4]float64, q []float64) {
	i.load(x-1, y-1, 4)
	color := 1.0
	if !i.resizes && i.alpha < 0 {
		color = number.Reciprocal(weigh(horizontal[:], vertical[:], i.weights[:]))
	}
	i.product(horizontal[:], vertical[:], color, 1, q)
}

// catromWeights returns the weights of four pixels for [InterpolateCatrom].
//
// Parameters:
//   - x: the distance from the second pixel.
func catromWeights(x float64) (w [4]float64) {
	rest := 1 - x
	b := -0.5 * x * rest
	w[0], w[3] = rest*b, x*b
	d := w[3] - w[0]
	w[1], w[2] = rest-w[0]+d, x-w[3]-d
	return w
}

// splineWeights returns the weights of four pixels for [InterpolateSpline].
//
// Parameters:
//   - x: the distance from the second pixel.
func splineWeights(x float64) (w [4]float64) {
	const sixth = 1.0 / 6
	rest := 1 - x
	w[3], w[0] = sixth*x*x*x, sixth*rest*rest*rest
	d := w[3] - w[0]
	w[1], w[2] = rest-w[0]+d, x-w[3]-d
	return w
}

// blend calculates a pixel for [InterpolateBlend].
//
// Parameters:
//   - column, row: the position of the first pixel.
//   - x, y: the distance from this pixel.
//   - q: the function writes the samples of the pixel here.
func (i *interpolator) blend(column, row int, x, y float64, q []float64) {
	i.load(column, row, 2)
	// reduce calculates one value from two values, or from two sums.
	reduce := func(a, b, distance float64) float64 {
		switch {
		case distance >= 0.75:
			return b
		case distance > 0.25:
			return a + b
		}
		return a
	}
	square := func(v []float64) float64 { return reduce(reduce(v[0], v[2], y), reduce(v[1], v[3], y), x) }
	ones := [4]float64{1, 1, 1, 1}
	count, total := square(ones[:]), square(i.weights[:4])
	for c := range q {
		scale := number.Reciprocal(total)
		if c == i.alpha {
			scale = 1 / count
		}
		for j, p := range i.near[:4] {
			i.line[j] = float64(p[c])
			if c != i.alpha {
				i.line[j] *= i.weights[j]
			}
		}
		q[c] = scale * square(i.line[:4])
	}
}

// mesh calculates a pixel for [InterpolateMesh]. A line between two opposite pixels with a similar brightness divides the square
// into two triangles.
//
// Parameters:
//   - column, row: the position of the first pixel.
//   - x, y: the distance from this pixel.
//   - q: the function writes the samples of the pixel here.
func (i *interpolator) mesh(column, row int, x, y float64, q []float64) {
	i.load(column, row, 2)
	var corner, horizontal, vertical int // The corner of the triangle, and its neighbors in the row and in the column.
	if math.Abs(i.luma(0)-i.luma(3)) < math.Abs(i.luma(1)-i.luma(2)) {
		if x <= y {
			corner, horizontal, vertical, y = 2, 3, 0, 1-y
		} else {
			corner, horizontal, vertical, x = 1, 0, 3, 1-x
		}
	} else if x <= 1-y {
		corner, horizontal, vertical = 0, 1, 2
	} else {
		corner, horizontal, vertical, x, y = 3, 2, 1, 1-x, 1-y
	}
	at := func(v func(j int) float64) float64 {
		return float64(x*v(horizontal)) + float64(y*v(vertical)) + float64((1-x-y)*v(corner))
	}
	one := at(func(int) float64 { return 1 })
	if i.resizes {
		one = number.Reciprocal(one)
	}
	scale := number.Reciprocal(at(func(j int) float64 { return i.weights[j] }))
	for c := range q {
		switch {
		case c == i.alpha:
			q[c] = one * at(func(j int) float64 { return float64(i.near[j][c]) })
		case i.resizes: // ImageMagick does not multiply the color by its alpha value here.
			q[c] = scale * at(func(j int) float64 { return float64(i.near[j][c]) })
		default:
			q[c] = scale * at(func(j int) float64 { return i.weights[j] * float64(i.near[j][c]) })
		}
	}
}

// luma returns the brightness of a pixel from [interpolator.load].
//
// Parameters:
//   - j: the number of the pixel.
func (i *interpolator) luma(j int) float64 {
	p := i.near[j]
	if i.colors < 3 || p[0] == p[1] && p[1] == p[2] {
		return float64(p[0])
	}
	return float64(0.212656*float64(p[0])) + float64(0.715158*float64(p[1])) + float64(0.072186*float64(p[2]))
}
