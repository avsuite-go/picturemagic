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

// Changed: ported to Go from AcquireKernelBuiltIn in MagickCore/morphology.c in ImageMagick 7.1.2-39.

package morphology

import (
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// unit is the factor from a sample to a number from 0 to 1.
const unit = 1.0 / raster.Max

// builder makes the kernels for a name.
//
// Parameters:
//   - name: the name in ImageMagick.
//   - v, flags: the arguments.
type builder func(name string, v geometry.Values, flags geometry.Flags) ([]*Kernel, error)

// builders has the function for each name.
var builders map[string]builder

// init fills the table of the names. Some kernels are lists of other kernels, thus the table cannot be a constant expression.
func init() {
	builders = map[string]builder{
		"Unity": single(unity), "Gaussian": single(gaussian), "DoG": single(gaussian), "LoG": single(laplaceGaussian),
		"Blur": single(blurLine), "Comet": single(comet), "Binomial": single(binomial),

		"Laplacian": single(laplacian), "FreiChen": freiChen,
		"Sobel": turned("3: 1,0,-1  2,0,-2  1,0,-1"), "Roberts": turned("3: 0,0,0  1,-1,0  0,0,0"),
		"Prewitt": turned("3: 1,0,-1  1,0,-1  1,0,-1"), "Compass": turned("3: 1,1,-1  1,-2,-1  1,1,-1"),
		"Kirsch": turned("3: 5,-3,-3  5,0,-3  5,-3,-3"),

		"Square": single(square), "Rectangle": single(rectangle),
		"Diamond": shape(1, func(u, v, radius int) bool { return abs(u)+abs(v) <= radius }),
		"Octagon": shape(2, func(u, v, radius int) bool { return abs(u)+abs(v) <= radius+radius/2 }),
		"Plus":    shape(2, func(u, v, _ int) bool { return u == 0 || v == 0 }),
		"Cross":   shape(2, func(u, v, _ int) bool { return u == v || u == -v }),
		"Disk":    single(disk), "Ring": single(ring), "Peaks": single(ring),

		"Edges": edges, "Corners": corners, "Diagonals": diagonals, "LineEnds": lineEnds, "LineJunctions": lineJunctions,
		"Ridges": ridges, "ConvexHull": convexHull, "Skeleton": skeleton, "ThinSe": thinning,

		"Chebyshev": distance(1, func(u, v float64) float64 { return max(math.Abs(u), math.Abs(v)) }),
		"Manhattan": distance(1, func(u, v float64) float64 { return math.Abs(u) + math.Abs(v) }),
		"Octagonal": distance(2, func(u, v float64) float64 {
			return max(math.Abs(u), math.Abs(v), math.Floor((math.Abs(u)+math.Abs(v)+1)/1.5))
		}),
		"Euclidean": distance(1, func(u, v float64) float64 { return math.Sqrt(float64(u*u) + float64(v*v)) }),
	}
}

// buildNamed makes the kernels for a name. The function ignores the case of the letters, and the characters "-" and "_".
//
// Parameters:
//   - word: the name from the user.
//   - v, flags: the arguments.
func buildNamed(word string, v geometry.Values, flags geometry.Flags) ([]*Kernel, error) {
	word = strings.NewReplacer("-", "", "_", "").Replace(word)
	for name, build := range builders {
		if strings.EqualFold(name, word) {
			return build(name, v, flags)
		}
	}
	return nil, fmt.Errorf("unknown name '%s': %w", word, ErrKernel)
}

// single makes a [builder] from a function that makes one kernel.
func single(build func(name string, v geometry.Values, flags geometry.Flags) (*Kernel, error)) builder {
	return func(name string, v geometry.Values, flags geometry.Flags) ([]*Kernel, error) {
		k, err := build(name, v, flags)
		if err != nil {
			return nil, err
		}
		return []*Kernel{k}, nil
	}
}

// constant returns the kernels for a text that is a part of the program, with a new name.
func constant(name, text string) []*Kernel {
	kernels, err := ParseKernels(text)
	if err != nil {
		panic(err)
	}
	for _, k := range kernels {
		k.name = name
	}
	return kernels
}

// turned returns a [builder] for a constant kernel. The first argument is the angle.
func turned(text string) builder {
	return func(name string, v geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
		kernels := constant(name, text)
		rotate(kernels, v.Rho)
		return kernels, nil
	}
}

// selected returns a constant kernel. The first argument is its number, and the second one is the angle.
//
// Parameters:
//   - name: the name of the kernel.
//   - texts: the kernels with their numbers.
//   - v: the arguments.
//   - usual: the number of the kernel that replaces an unknown one.
func selected(name string, texts map[int]string, v geometry.Values, usual int) []*Kernel {
	text, found := texts[toInt(v.Rho)]
	if !found {
		text = texts[usual]
	}
	kernels := constant(name, text)
	rotate(kernels, v.Sigma)
	return kernels
}

// newSquare makes an empty square kernel.
//
// Parameters:
//   - name: the name of the kernel.
//   - radius: the number of values on each side of the center.
//   - usual: the function uses this radius if the other one is less than 1.
func newSquare(name string, radius, usual float64) (*Kernel, error) {
	if radius < 1 {
		radius = usual
	}
	size := 2*toInt(radius) + 1
	return newKernel(name, size, size)
}

// abs returns the absolute value.
func abs(v int) int { return max(v, -v) }

// second returns the second argument, or a usual value if it is not there.
func second(v geometry.Values, flags geometry.Flags, usual float64) float64 {
	if flags.Has(geometry.HasHeight) {
		return v.Sigma
	}
	return usual
}

// unity makes a kernel that multiplies the samples by a factor.
func unity(name string, v geometry.Values, flags geometry.Flags) (*Kernel, error) {
	k, err := newKernel(name, 1, 1)
	if err != nil {
		return nil, err
	}
	if k.Values[0] = 1; flags.Has(geometry.HasWidth) {
		k.Values[0] = v.Rho
	}
	k.measure()
	return k, nil
}

// normal returns the function of a normal distribution in two dimensions. If sigma is 0, only the center has a value.
func normal(sigma float64) func(u, v int) float64 {
	if !(sigma > epsilon) {
		return func(u, v int) float64 {
			if u == 0 && v == 0 {
				return 1
			}
			return 0
		}
	}
	a, b := 1/(2*sigma*sigma), 1/(2*math.Pi*sigma*sigma)
	return func(u, v int) float64 { return number.Exp(-float64(u*u+v*v)*a) * b }
}

// gaussian makes the kernel "Gaussian", or "DoG", which is the difference of two Gaussian kernels.
func gaussian(name string, v geometry.Values, _ geometry.Flags) (*Kernel, error) {
	sigma, other := math.Abs(v.Sigma), math.Abs(v.Xi)
	largest := sigma
	if name == "DoG" {
		largest = max(sigma, other)
	}
	k, err := newGaussian(name, v.Rho, largest)
	if err != nil {
		return nil, err
	}
	k.fill(normal(sigma))
	if name == "DoG" {
		f := normal(other)
		for i := range k.Values {
			k.Values[i] -= f(i%k.Width-k.X, i/k.Width-k.Y)
		}
	}
	k.measure()
	k.scale(1, NormalizeEach)
	return k, nil
}

// newGaussian makes an empty kernel for a normal distribution.
//
// Parameters:
//   - name: the name of the kernel.
//   - radius: the number of values on each side of the center. If it is less than 1, the function calculates the size.
//   - sigma: the standard deviation.
func newGaussian(name string, radius, sigma float64) (*Kernel, error) {
	size := 2*toInt(radius) + 1
	if radius < 1 {
		size = OptimalWidth(radius, sigma, true)
	}
	return newKernel(name, size, size)
}

// laplaceGaussian makes the kernel "LoG", the second derivative of a normal distribution.
func laplaceGaussian(name string, v geometry.Values, _ geometry.Flags) (*Kernel, error) {
	sigma := math.Abs(v.Sigma)
	k, err := newGaussian(name, v.Rho, sigma)
	if err != nil {
		return nil, err
	}
	if sigma > epsilon {
		a, b := 1/(2*sigma*sigma), 1/(math.Pi*sigma*sigma*sigma*sigma)
		k.fill(func(u, v int) float64 {
			r := float64(u*u+v*v) * a
			return (1 - r) * number.Exp(-r) * b
		})
	} else {
		*k.origin() = 1
	}
	k.measure()
	k.scale(1, NormalizeEach)
	return k, nil
}

// rank is the number of points for each value of a line. ImageMagick calculates each value as a sum, because this is better for a
// small sigma.
const rank = 3

// rootTwoPi is the square root of 2π, with the digits that ImageMagick has. The last digits are not correct.
const rootTwoPi = 2.50662827463100024161235523934010416269302368164062

// blurLine makes the kernel "Blur", a normal distribution on a line.
func blurLine(name string, v geometry.Values, _ geometry.Flags) (*Kernel, error) {
	sigma, width := math.Abs(v.Sigma), 2*toInt(v.Rho)+1
	if !(v.Rho >= 1) {
		width = OptimalWidth(v.Rho, sigma, false)
	}
	k, err := newKernel(name, width, 1)
	if err != nil {
		return nil, err
	}
	if sigma > epsilon {
		sigma *= rank
		a, b := 1/(2*sigma*sigma), 1/(rootTwoPi*sigma)
		end := (width*rank - 1) / 2
		for u := -end; u <= end; u++ {
			k.Values[(u+end)/rank] += float64(number.Exp(-float64(u*u)*a) * b)
		}
	} else {
		*k.origin() = 1
	}
	k.measure()
	k.scale(1, NormalizeEach)
	rotate([]*Kernel{k}, v.Xi)
	return k, nil
}

// comet makes the kernel "Comet", one half of a normal distribution on a line.
func comet(name string, v geometry.Values, _ geometry.Flags) (*Kernel, error) {
	sigma, width := math.Abs(v.Sigma), toInt(v.Rho)
	if v.Rho < 1 {
		width = (OptimalWidth(v.Rho, sigma, false)-1)/2 + 1
	}
	k, err := newKernel(name, width, 1)
	if err != nil {
		return nil, err
	}
	k.X = 0
	if sigma > epsilon {
		sigma *= rank
		a := 1 / (2 * sigma * sigma)
		for u := range width * rank {
			k.Values[u/rank] += number.Exp(-float64(u*u) * a)
		}
	} else {
		k.Values[0] = 1
	}
	for _, value := range k.Values {
		k.positive += value
	}
	k.maximum = k.Values[0]
	k.scale(1, NormalizeSum)
	rotate([]*Kernel{k}, v.Xi)
	return k, nil
}

// binomial makes the kernel "Binomial" from the numbers of the triangle of Pascal.
func binomial(name string, v geometry.Values, _ geometry.Flags) (*Kernel, error) {
	k, err := newSquare(name, v.Rho, 1)
	if err != nil || k.Width > 21 {
		return nil, ErrKernel
	}
	line := make([]float64, k.Width)
	for i := range line {
		line[i] = 1
		for j := i - 1; j > 0; j-- {
			line[j] += line[j-1]
		}
	}
	for i := range k.Values {
		k.Values[i] = line[i/k.Width] * line[i%k.Width]
		k.positive += k.Values[i]
	}
	k.minimum, k.maximum = 1, *k.origin()
	return k, nil
}

// laplacians has the kernels for the numbers of the kernel "Laplacian". The last two include a normal distribution.
var laplacians = map[int]string{
	0: "3: -1,-1,-1  -1,8,-1  -1,-1,-1",
	1: "3: 0,-1,0  -1,4,-1  0,-1,0",
	2: "3: -2,1,-2  1,4,1  -2,1,-2",
	3: "3: 1,-2,1  -2,4,-2  1,-2,1",
	5: "5: -4,-1,0,-1,-4  -1,2,3,2,-1  0,3,4,3,0  -1,2,3,2,-1  -4,-1,0,-1,-4",
	7: "7: -10,-5,-2,-1,-2,-5,-10  -5,0,3,4,3,0,-5  -2,3,6,7,6,3,-2  -1,4,7,8,7,4,-1  -2,3,6,7,6,3,-2  -5,0,3,4,3,0,-5  " +
		"-10,-5,-2,-1,-2,-5,-10",
	15: "5: 0,0,-1,0,0  0,-1,-2,-1,0  -1,-2,16,-2,-1  0,-1,-2,-1,0  0,0,-1,0,0",
	19: "9: 0,-1,-1,-2,-2,-2,-1,-1,0  -1,-2,-4,-5,-5,-5,-4,-2,-1  -1,-4,-5,-3,-0,-3,-5,-4,-1  -2,-5,-3,12,24,12,-3,-5,-2  " +
		"-2,-5,-0,24,40,24,-0,-5,-2  -2,-5,-3,12,24,12,-3,-5,-2  -1,-4,-5,-3,-0,-3,-5,-4,-1  -1,-2,-4,-5,-5,-5,-4,-2,-1  " +
		"0,-1,-1,-2,-2,-2,-1,-1,0",
}

// laplacian makes the kernel "Laplacian". The argument is its number.
func laplacian(name string, v geometry.Values, _ geometry.Flags) (*Kernel, error) {
	v.Sigma = 0 // These kernels do not turn.
	return selected(name, laplacians, v, 0)[0], nil
}

// freiChens has the kernels for the numbers of the kernel "FreiChen". The letter r is the square root of 2. The number after the
// kernel is the divisor.
var freiChens = map[int]struct {
	text    string
	divisor float64
}{
	0:  {"3: 1,0,-1  r,0,-r  1,0,-1", 0},
	1:  {"3: 1,0,-1  r,0,-r  1,0,-1", 2 * math.Sqrt2},
	2:  {"3: 1,r,0  r,0,-r  0,-r,-1", 2 * math.Sqrt2},
	11: {"3: 1,0,-1  r,0,-r  1,0,-1", 2 * math.Sqrt2},
	12: {"3: 1,r,1  0,0,0  -1,-r,-1", 2 * math.Sqrt2},
	13: {"3: r,-1,0  -1,0,1  0,1,-r", 2 * math.Sqrt2},
	14: {"3: 0,1,-r  -1,0,1  r,-1,0", 2 * math.Sqrt2},
	15: {"3: 0,-1,0  1,0,1  0,-1,0", 2},
	16: {"3: 1,0,-1  0,0,0  -1,0,1", 2},
	17: {"3: 1,-2,1  -2,4,-2  1,-2,1", 6},
	18: {"3: -2,1,-2  1,4,1  -2,1,-2", 6},
	19: {"3: 1,1,1  1,1,1  1,1,1", 3},
}

// freiChen makes the kernel "FreiChen". The first argument is its number, and the second one is the angle. The number 10 selects the
// list of all kernels from 11 to 19.
func freiChen(name string, v geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
	index := toInt(v.Rho)
	var kernels []*Kernel
	if index == 10 {
		for i := 11; i <= 19; i++ {
			more, _ := freiChen(name, geometry.Values{Rho: float64(i)}, 0)
			kernels = append(kernels, more...)
		}
	} else {
		entry, found := freiChens[index]
		if !found {
			entry = freiChens[0]
		}
		kernels = constant(name, strings.ReplaceAll(entry.text, "r", "1.4142135623730951"))
		if strings.Contains(entry.text, "r") {
			kernels[0].measure()
		}
		if entry.divisor != 0 {
			kernels[0].scale(1/entry.divisor, Unchanged)
		}
	}
	if math.Abs(v.Sigma) >= epsilon {
		rotate(kernels, v.Sigma)
	} else if math.Abs(v.Rho) > 30 {
		rotate(kernels, v.Rho) // The number is an angle.
	}
	return kernels, nil
}

// flat gives one value to the positions of a shape. The other positions are not a part of the kernel.
//
// Parameters:
//   - value: the value.
//   - inside: the function that tells if a position is in the shape.
func (k *Kernel) flat(value float64, inside func(u, v int) bool) {
	k.fill(func(u, v int) float64 {
		if !inside(u, v) {
			return math.NaN()
		}
		k.positive += value
		return value
	})
	k.minimum, k.maximum = value, value
}

// shape returns a [builder] for a flat square kernel. The first argument is the radius, and the second one is the value.
//
// Parameters:
//   - usual: the usual radius.
//   - inside: the function that tells if a position is in the shape. It also gets the radius.
func shape(usual float64, inside func(u, v, radius int) bool) builder {
	return single(func(name string, v geometry.Values, flags geometry.Flags) (*Kernel, error) {
		k, err := newSquare(name, v.Rho, usual)
		if err != nil {
			return nil, err
		}
		k.flat(second(v, flags, 1), func(x, y int) bool { return inside(x, y, k.X) })
		return k, nil
	})
}

// square makes the kernel "Square". The width uses the fraction of the radius.
func square(name string, v geometry.Values, flags geometry.Flags) (*Kernel, error) {
	size := 3
	if v.Rho >= 1 {
		size = toInt(float64(v.Rho*2) + 1)
	}
	k, err := newKernel(name, size, size)
	if err == nil {
		k.flat(second(v, flags, 1), func(_, _ int) bool { return true })
	}
	return k, err
}

// rectangle makes the kernel "Rectangle". The arguments are the size and the position of the origin.
func rectangle(name string, v geometry.Values, flags geometry.Flags) (*Kernel, error) {
	if !flags.Has(geometry.HasWidth) {
		v.Rho = v.Sigma
	}
	if v.Rho < 1 {
		v.Rho = 3
	}
	if v.Sigma < 1 {
		v.Sigma = v.Rho
	}
	k, err := newKernel(name, toInt(v.Rho), toInt(v.Sigma))
	if err != nil {
		return nil, err
	}
	if flags.Has(geometry.HasX) {
		k.X = toInt(v.Xi)
	}
	if flags.Has(geometry.HasY) {
		k.Y = toInt(v.Psi)
	}
	if v.Xi < 0 || v.Psi < 0 || k.X >= k.Width || k.Y >= k.Height {
		return nil, ErrKernel
	}
	k.flat(1, func(_, _ int) bool { return true })
	return k, nil
}

// disk makes the kernel "Disk". The radius can have a fraction.
func disk(name string, v geometry.Values, flags geometry.Flags) (*Kernel, error) {
	radius, limit := math.Abs(v.Rho), toInt(v.Rho*v.Rho)
	if v.Rho < 0.4 {
		radius, limit = 4, 18
	}
	size := 2*toInt(radius) + 1
	k, err := newKernel(name, size, size)
	if err == nil {
		k.flat(second(v, flags, 1), func(x, y int) bool { return x*x+y*y <= limit })
	}
	return k, err
}

// ring makes the kernel "Ring", or "Peaks", which also has a value in the center. The first two arguments are the radii.
func ring(name string, v geometry.Values, flags geometry.Flags) (*Kernel, error) {
	small, large := v.Rho, v.Sigma
	if !(small < large) {
		small, large = large, small
	}
	radius, from, to := toInt(large), toInt(small*small), toInt(large*large)
	if to <= 0 {
		radius, from, to = 3, 7, 11
	}
	k, err := newKernel(name, 2*radius+1, 2*radius+1)
	if err != nil {
		return nil, err
	}
	value := 1.0
	if flags.Has(geometry.HasX) {
		value = v.Xi
	}
	if name == "Peaks" {
		value = 0
	}
	k.flat(value, func(x, y int) bool { return from < x*x+y*y && x*x+y*y <= to })
	if name == "Peaks" {
		*k.origin(), k.positive, k.maximum = 1, 1, 1
	}
	return k, nil
}

// distance returns a [builder] for a kernel with distances. The first argument is the radius, and the second one is the factor.
//
// Parameters:
//   - least: the smallest radius.
//   - f: the function for the distance from the center.
func distance(least float64, f func(u, v float64) float64) builder {
	return single(func(name string, v geometry.Values, flags geometry.Flags) (*Kernel, error) {
		factor := second(v, flags, 100)
		if flags.Has(geometry.HasHeight) {
			if flags.Has(geometry.Exact) { // The number of steps from black to white.
				factor = raster.Max / (v.Sigma + 1)
			} else if flags.Has(geometry.Percent) {
				factor *= raster.Max / 100.0
			}
		}
		k, err := newSquare(name, max(v.Rho, least), least)
		if err != nil {
			return nil, err
		}
		k.fill(func(x, y int) float64 {
			value := factor * f(float64(x), float64(y))
			k.positive += value
			return value
		})
		k.maximum = k.Values[0]
		return k, nil
	})
}

// edges makes the kernel "Edges", which finds the straight edges of a shape.
func edges(name string, _ geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
	return expandMirrored(constant(name, "ThinSE:482")), nil
}

// corners makes the kernel "Corners", which finds the corners of a shape.
func corners(name string, _ geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
	return expandRotated(constant(name, "ThinSE:87"), 90), nil
}

// diagonals makes the kernel "Diagonals", which makes diagonal lines thinner.
func diagonals(name string, v geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
	texts := map[int]string{1: "3: 0,0,0  0,-,1  1,1,-", 2: "3: 0,0,1  0,-,1  0,1,-"}
	if _, found := texts[toInt(v.Rho)]; !found {
		return expandMirrored(constant(name, texts[1]+";"+texts[2])), nil
	}
	return selected(name, texts, v, 1), nil
}

// lineEnds makes the kernel "LineEnds", which finds the ends of lines. The argument is the number of the kernel.
func lineEnds(name string, v geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
	texts := map[int]string{
		1: "3: 0,0,-  0,1,1  0,0,-", // A line whose pixels have a common side.
		2: "3: 0,0,0  0,1,0  0,0,1", // A diagonal line.
		3: "3: 0,0,0  0,1,1  0,0,0", // A straight line. This does not find corners.
		4: "3: 0,0,0  0,1,-  0,0,-", // The usual method for all lines.
	}
	if _, found := texts[toInt(v.Rho)]; !found {
		return constant(name, "LineEnds:1>;LineEnds:2>"), nil
	}
	return selected(name, texts, v, 1), nil
}

// lineJunctions makes the kernel "LineJunctions", which finds the points where lines meet. The argument is the number of the kernel.
func lineJunctions(name string, v geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
	texts := map[int]string{
		1: "3: 1,-,1  -,1,-  -,1,-", // The form of a Y.
		2: "3: 1,-,-  -,1,-  1,-,1", // The form of a T with diagonal lines.
		3: "3: -,-,-  1,1,1  -,1,-", // The form of a T.
		4: "3: 1,-,1  -,1,-  1,-,1", // The form of an X.
		5: "3: -,1,-  1,1,1  -,1,-", // The form of a +.
	}
	if _, found := texts[toInt(v.Rho)]; !found {
		return constant(name, "LineJunctions:1@;LineJunctions:2>"), nil
	}
	return selected(name, texts, v, 1), nil
}

// ridges makes the kernel "Ridges", which finds lines with a width of one pixel, or of two pixels if the argument is 2.
func ridges(name string, v geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
	if toInt(v.Rho) != 2 {
		return expandRotated(constant(name, "3x1:0,1,0"), 90), nil
	}
	return append(expandRotated(constant(name, "4x1:0,1,1,0"), 90), constant(name,
		"4x3+1+1:0,1,1,- -,1,1,- -,1,1,0; 4x3+2+1:0,1,1,- -,1,1,- -,1,1,0;"+
			"4x3+1+1:-,1,1,0 -,1,1,- 0,1,1,-; 4x3+2+1:-,1,1,0 -,1,1,- 0,1,1,-;"+
			"3x4+1+1:0,-,- 1,1,1 1,1,1 -,-,0; 3x4+1+2:0,-,- 1,1,1 1,1,1 -,-,0;"+
			"3x4+1+1:-,-,0 1,1,1 1,1,1 0,-,-; 3x4+1+2:-,-,0 1,1,1 1,1,1 0,-,-")...), nil
}

// convexHull makes the kernel "ConvexHull", which fills the space around a shape until it has eight sides.
func convexHull(name string, _ geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
	return append(expandRotated(constant(name, "3: 1,1,-  1,0,-  1,-,0"), 90),
		expandRotated(constant(name, "3: 1,1,1  1,0,-  -,-,0"), 90)...), nil
}

// skeleton makes the kernel "Skeleton", which makes a shape thinner until only lines remain. The argument is the number of the method.
func skeleton(name string, v geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
	switch toInt(v.Rho) {
	case 2:
		return expandRotated(constant(name, "ThinSE:482; ThinSE:87x90"), 90), nil
	case 3:
		return expandMirrored(constant(name, "ThinSE:41; ThinSE:42; ThinSE:43")), nil
	}
	return expandRotated(constant(name, "ThinSE:482"), 45), nil
}

// thinnings has the kernels for the numbers of the kernel "ThinSe". They are from the document "Connectivity-Preserving Morphological
// Image Transformations" of Dan S. Bloomberg, http://www.leptonica.com/papers/conn.pdf.
var thinnings = map[int]string{
	41: "3: -,-,1  0,-,1  -,-,1", 42: "3: -,-,1  0,-,1  -,0,-", 43: "3: -,0,-  0,-,1  -,-,1", 44: "3: -,0,-  0,-,1  -,0,-",
	45: "3: -,0,1  0,-,1  -,0,-", 46: "3: -,0,-  0,-,1  -,0,1", 47: "3: -,1,1  0,-,1  -,0,-", 48: "3: -,-,1  0,-,1  0,-,1",
	49: "3: 0,-,1  0,-,1  -,-,1",
	81: "3: -,1,-  0,-,1  -,1,-", 82: "3: -,1,-  0,-,1  0,-,-", 83: "3: 0,-,-  0,-,1  -,1,-", 84: "3: 0,-,-  0,-,1  0,-,-",
	85: "3: 0,-,1  0,-,1  0,-,-", 86: "3: 0,-,-  0,-,1  0,-,1", 87: "3: -,1,-  0,-,1  0,0,-", 88: "3: -,1,-  0,-,1  0,1,-",
	89:  "3: 0,1,-  0,-,1  -,1,-",
	423: "3: -,-,1  0,-,-  -,0,-", 823: "3: -,1,-  -,-,1  0,-,-", 481: "3: -,1,1  0,-,1  0,0,-", 482: "3: 0,-,1  0,-,1  0,-,1",
}

// thinning makes the kernel "ThinSe". The arguments are the number and the angle.
func thinning(name string, v geometry.Values, _ geometry.Flags) ([]*Kernel, error) {
	return selected(name, thinnings, v, 482), nil
}
