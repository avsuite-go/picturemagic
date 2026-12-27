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

// Changed: ported to Go from ComplexImages in MagickCore/fourier.c in ImageMagick 7.1.2-39.

package fourier

import (
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// Operator is a calculation with complex numbers. A pair of images has the real and the imaginary parts.
type Operator uint8

// These are the operators. The letters a and b are the numbers of the first and of the second pair.
const (
	Conjugate      Operator = iota // The conjugate of a.
	Add                            // a + b
	Divide                         // a / b
	MagnitudePhase                 // The magnitude and the phase of a.
	Multiply                       // a · b
	RealImaginary                  // The real and the imaginary part, if a has a magnitude and a phase.
	Subtract                       // a - b
)

// operators has the names of the operators.
var operators = [...]string{"Conjugate", "Add", "Divide", "MagnitudePhase", "Multiply", "RealImaginary", "Subtract"}

// OperatorNames returns the names of all operators. The number of a name is its [Operator].
func OperatorNames() []string { return operators[:] }

// String returns the name of the operator.
func (o Operator) String() string { return operators[min(int(o), len(operators)-1)] }

// ParseOperator returns the operator with a name. It ignores the case of the letters.
func ParseOperator(text string) (Operator, bool) {
	for i, name := range operators {
		if strings.EqualFold(name, text) {
			return Operator(i), true
		}
	}
	return 0, false
}

// calculation returns the function for an operator. The parameters and the results are the real and the imaginary parts.
//
// Parameters:
//   - noise: refer to [ComplexOptions].
func (o Operator) calculation(noise float64) func(ar, ai, br, bi float64) (cr, ci float64) {
	switch o {
	case Add:
		return func(ar, ai, br, bi float64) (cr, ci float64) { return ar + br, ai + bi }
	case Divide:
		return func(ar, ai, br, bi float64) (cr, ci float64) {
			factor := number.Reciprocal(float64(br*br) + float64(bi*bi) + noise)
			return factor * (float64(ar*br) + float64(ai*bi)), factor * (float64(ai*br) - float64(ar*bi))
		}
	case MagnitudePhase:
		return func(ar, ai, _, _ float64) (cr, ci float64) {
			return math.Sqrt(float64(ar*ar) + float64(ai*ai)), math.Atan2(ai, ar)/(2*math.Pi) + 0.5
		}
	case Multiply:
		return func(ar, ai, br, bi float64) (cr, ci float64) {
			return float64(ar*br) - float64(ai*bi), float64(ai*br) + float64(ar*bi)
		}
	case RealImaginary:
		return func(ar, ai, _, _ float64) (cr, ci float64) {
			sin, cos := number.SinCos(2 * math.Pi * (ai - 0.5))
			return ar * cos, ar * sin
		}
	case Subtract:
		return func(ar, ai, br, bi float64) (cr, ci float64) { return ar - br, ai - bi }
	default:
		return func(ar, ai, _, _ float64) (cr, ci float64) { return ar, -ai }
	}
}

// ComplexOptions has the settings of [Complex].
type ComplexOptions struct {
	Noise   float64                // This number increases the divisor of [Divide], so that a small divisor does not give a very large result.
	Virtual transform.VirtualPixel // The pixels outside of an image that is smaller than the first image.
}

// Complex does a calculation with images that have complex numbers.
//
// Parameters:
//   - images: the real and the imaginary parts of one or two numbers. If there are less than four images, the second number is the same
//     as the first one. The function ignores other images.
//   - operator: the calculation.
func Complex(images []*raster.Image, operator Operator, o ComplexOptions) (first, second *raster.Image, err error) {
	if len(images) < 2 {
		return nil, nil, ErrPair
	}
	var results [2]*raster.Image
	for i, m := range images[:2] {
		if m, err = m.Direct(false, false); err != nil {
			return nil, nil, err
		}
		results[i] = m.Clone()
		results[i].Depth = 32
	}
	numbers := [4]*raster.Image{images[0], images[1], images[0], images[1]}
	if len(images) > 3 {
		copy(numbers[:], images)
	}
	first, second = results[0], results[1]
	// The C program uses the position in the pixel, not the name of the channel.
	width, height := min(first.Width(), second.Width()), min(first.Height(), second.Height())
	count := min(len(first.Channels()), len(second.Channels()))
	var views [4]*transform.View
	for i, m := range numbers {
		if views[i], err = transform.NewView(m, o.Virtual); err != nil {
			return nil, nil, err
		}
		count = min(count, len(m.Channels()))
	}
	calculate := operator.calculation(o.Noise)
	parallel.Rows(height, func(from, to int) {
		var rows [4][]float32
		var steps [4]int
		for i, m := range numbers {
			steps[i] = len(m.Channels())
			rows[i] = make([]float32, width*steps[i])
		}
		n, nextN := len(first.Channels()), len(second.Channels())
		for y := from; y < to; y++ {
			for i, v := range views {
				v.Read(rows[i], 0, y)
			}
			firstRow, secondRow := first.Row(y), second.Row(y)
			for x := range width {
				for c := range count {
					at := func(i int) float64 { return scale * float64(rows[i][x*steps[i]+c]) }
					cr, ci := calculate(at(0), at(1), at(2), at(3))
					firstRow[x*n+c], secondRow[x*nextN+c] = raster.Sample(raster.Max*cr), raster.Sample(raster.Max*ci)
				}
			}
		}
	})
	return first, second, nil
}
