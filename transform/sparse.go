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

// Changed: ported to Go from SparseColorImage in MagickCore/distort.c in ImageMagick 7.1.2-39.

package transform

import (
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// SparseMethod tells how [SparseColor] calculates the colors between the points.
type SparseMethod uint8

// These are the methods.
const (
	SparseBarycentric SparseMethod = iota // A plane through three points. With more points, the plane is the nearest one.
	SparseBilinear                        // A curved area through four points. With fewer points, it is a plane.
	SparseInverse                         // An average of all points. The weight is the inverse of the distance.
	SparseShepards                        // An average of all points. The weight is the inverse of the square of the distance.
	SparseVoronoi                         // The color of the nearest point.
	SparseManhattan                       // The color of the nearest point. The distance is the sum of the horizontal and vertical distances.
)

// sparseNames has the names for the option "-sparse-color".
var sparseNames = [...]string{"Barycentric", "Bilinear", "Inverse", "Shepards", "Voronoi", "Manhattan"}

// String returns the name of the method.
func (s SparseMethod) String() string { return sparseNames[s] }

// ParseSparseMethod returns the method for a name. The case of the letters has no effect.
func ParseSparseMethod(text string) (SparseMethod, bool) {
	for i, name := range sparseNames {
		if strings.EqualFold(name, text) {
			return SparseMethod(i), true
		}
	}
	return 0, false
}

// SparsePoint is a position with a known color.
type SparsePoint struct {
	X, Y   float64
	Values []float64 // The samples for the channels from [SparseChannels]. The usual range is 0 to 1.
}

// SparseOptions has the settings of [SparseColor].
type SparseOptions struct {
	Channels raster.Selection // The channels that change.
	Power    float64          // The exponent of the distance for [SparseShepards]. The value 0 is the same as 2.
}

// SparseChannels returns the channels that [SparseColor] changes. For a gray image, these are red, green and blue.
func SparseChannels(m *raster.Image, selection raster.Selection) []raster.Channel {
	var list []raster.Channel
	for _, c := range []raster.Channel{raster.Red, raster.Green, raster.Blue, raster.Black, raster.Alpha} {
		if (c < raster.Black || m.Has(c)) && m.Changes(selection, c) {
			list = append(list, c)
		}
	}
	return list
}

// SparseArguments returns the channels that have a number in the arguments of the C program. For a gray image, these are always green and
// blue. The C program gives the first numbers to the channels of [SparseChannels], and ignores the others.
func SparseArguments(m *raster.Image, selection raster.Selection) []raster.Channel {
	if m.Space.IsGray() && selection != 0 {
		selection |= raster.Select(raster.Green, raster.Blue)
	}
	return SparseChannels(m, selection)
}

// field calculates the values at a position from the known points.
type field interface {
	// at writes the values for a position.
	at(x, y float64, values []float64)
}

// SparseColor makes a gradient from the colors at some points. It replaces all pixels. The result is not gray.
//
// Parameters:
//   - m: the image that gives the size and the channels that do not change.
//   - method: the method for the colors between the points.
//   - points: the points. Their positions can be outside of the image.
//   - o: the settings.
func SparseColor(m *raster.Image, method SparseMethod, points []SparsePoint, o SparseOptions) (*raster.Image, error) {
	channels := SparseChannels(m, o.Channels)
	if len(channels) == 0 {
		return nil, fmt.Errorf("%v: no color channels are selected: %w", method, ErrArguments)
	}
	if len(points) == 0 {
		return nil, fmt.Errorf("%v: one or more points are necessary: %w", method, ErrArguments)
	}
	for _, p := range points {
		if len(p.Values) != len(channels) {
			return nil, fmt.Errorf("%v: a point has %d values and not %d: %w", method, len(p.Values), len(channels), ErrArguments)
		}
		for _, v := range append([]float64{p.X, p.Y}, p.Values...) {
			if !(math.Abs(v) <= math.MaxFloat64) {
				return nil, fmt.Errorf("%v: %v is not a possible number: %w", method, v, ErrArguments)
			}
		}
	}
	f, err := newField(method, points, o.Power)
	if err != nil {
		return nil, fmt.Errorf("%v: %w", method, err)
	}
	source, err := m.Direct(false, true)
	if err != nil {
		return nil, err
	}
	result, n := source.Clone(), len(source.Channels())
	offsets := make([]int, len(channels))
	for i, c := range channels {
		offsets[i] = result.Offset(c)
	}
	parallel.Rows(result.Height(), func(y, end int) {
		values := make([]float64, len(channels))
		for ; y < end; y++ {
			row := result.Row(y)
			for x := range result.Width() {
				f.at(float64(x), float64(y), values)
				for i, v := range values {
					row[x*n+offsets[i]] = raster.Sample(min(max(raster.Max*v, 0), raster.Max))
				}
			}
		}
	})
	return result, nil
}

// newField prepares a method.
//
// Parameters:
//   - method, points: refer to [SparseColor].
//   - power: refer to [SparseOptions].
func newField(method SparseMethod, points []SparsePoint, power float64) (field, error) {
	if method == SparseBilinear && len(points) < 4 {
		method = SparseBarycentric
	}
	switch method {
	case SparseBarycentric:
		return solveFlat(points, func(x, y float64) []float64 { return []float64{x, y, 1} })
	case SparseBilinear:
		return solveFlat(points, func(x, y float64) []float64 { return []float64{x, y, x * y, 1} })
	case SparseVoronoi:
		return &nearestPoint{points, func(x, y float64) float64 { return float64(x*x) + float64(y*y) }}, nil
	case SparseManhattan:
		return &nearestPoint{points, func(x, y float64) float64 { return math.Abs(x) + math.Abs(y) }}, nil
	}
	switch power /= 2; {
	case method == SparseInverse:
		power = 0.5
	case power == 0:
		power = 1
	case !(power >= epsilon):
		return nil, fmt.Errorf("the power %v: %w", 2*power, ErrArguments)
	}
	return &weightedPoints{points, power}, nil
}

// flat calculates each value from the position with an equation. The number of coefficients selects the equation: three for a plane, and
// four for a curved area.
type flat [][]float64

// solveFlat calculates the coefficients of a [flat].
//
// Parameters:
//   - points: the points.
//   - terms: the function returns the factors of the coefficients.
func solveFlat(points []SparsePoint, terms func(x, y float64) []float64) (field, error) {
	first, rank := points[0], len(terms(0, 0))
	if len(points) == 1 { // All positions have the same color.
		f := make(flat, len(first.Values))
		for i, v := range first.Values {
			f[i] = []float64{0, 0, v}
		}
		return f, nil
	}
	s := newSystem(rank, len(first.Values))
	for _, p := range points {
		s.add(terms(p.X, p.Y), p.Values...)
	}
	if len(points) == 2 { // Make a third point with the color of the first one: turn the second point around it by 90 degrees.
		second := points[1]
		s.add(terms(first.X-(second.Y-first.Y), first.Y+(second.X-first.X)), first.Values...)
	}
	return solved(s.solve())
}

// solved returns the solution as a [field].
func solved(solution [][]float64, err error) (field, error) { return flat(solution), err }

// at implements [field].
func (f flat) at(x, y float64, values []float64) {
	for i, c := range f {
		if len(c) == 3 {
			values[i] = linear(c[0], c[1], c[2], x, y)
		} else {
			values[i] = float64(c[0]*x) + float64(c[1]*y) + float64(c[2]*x*y) + c[3]
		}
	}
}

// nearestPoint uses the color of the nearest point.
type nearestPoint struct {
	points   []SparsePoint
	distance func(x, y float64) float64
}

// at implements [field].
func (f *nearestPoint) at(x, y float64, values []float64) {
	least := math.MaxFloat64
	for i := range f.points {
		p := &f.points[i]
		if d := f.distance(x-p.X, y-p.Y); d < least {
			least = d
			copy(values, p.Values)
		}
	}
}

// weightedPoints uses the average of all colors.
type weightedPoints struct {
	points []SparsePoint
	power  float64 // The exponent for the square of the distance.
}

// at implements [field].
func (f *weightedPoints) at(x, y float64, values []float64) {
	// The weights are relative to the nearest point. Thus a large exponent does not make all weights 0.
	nearest := math.MaxFloat64
	square := func(p *SparsePoint) float64 {
		dx, dy := x-p.X, y-p.Y
		return max(float64(dx*dx)+float64(dy*dy), 1)
	}
	for i := range f.points {
		nearest = min(nearest, square(&f.points[i]))
	}
	clear(values)
	total := 0.0
	for i := range f.points {
		p := &f.points[i]
		weight := nearest / square(p)
		switch f.power {
		case 1: // The value does not change.
		case 0.5:
			weight = math.Sqrt(weight)
		default:
			weight = number.Pow(weight, f.power)
		}
		for j, v := range p.Values {
			values[j] += float64(v * weight)
		}
		total += weight
	}
	if total > epsilon {
		for j := range values {
			values[j] /= total
		}
	}
}
