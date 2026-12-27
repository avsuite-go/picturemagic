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

// Changed: ported to Go from MagickCore/morphology.c and MagickCore/gem.c in ImageMagick 7.1.2-39.

package morphology

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
)

const (
	epsilon  = 1e-12   // Values with a smaller difference are equal.
	maxSide  = 65535   // The largest width of a kernel that the package calculates from a sigma.
	maxCells = 1 << 26 // The largest number of values in a kernel.
)

// ErrKernel is the error for a kernel with a text or a size that is not correct.
var ErrKernel = errors.New("the kernel is not correct")

// Kernel has a value for each pixel around a pixel. For a convolution, the values are weights. For the other methods, they select
// the pixels, or are distances.
type Kernel struct {
	Width, Height int
	X, Y          int       // The position of the pixel itself.
	Values        []float64 // The values, one row after the other. NaN is a position that is not a part of the kernel.

	name               string  // The name in ImageMagick, or an empty text for values from the user.
	angle              float64 // The sum of the rotations in degrees.
	minimum, maximum   float64 // The smallest and the largest value.
	negative, positive float64 // The sum of the negative values, and the sum of the others.
}

// newKernel makes a kernel with the values 0 and with the origin in the center.
//
// Parameters:
//   - name: the name in ImageMagick.
//   - width, height: the size.
func newKernel(name string, width, height int) (*Kernel, error) {
	if width < 1 || height < 1 || width > maxCells/height {
		return nil, fmt.Errorf("%d×%d: %w", width, height, ErrKernel)
	}
	return &Kernel{Width: width, Height: height, X: (width - 1) / 2, Y: (height - 1) / 2, Values: make([]float64, width*height), name: name}, nil
}

// fill calculates all values.
//
// Parameters:
//   - f: the function for a value. Its parameters are the distances from the origin.
func (k *Kernel) fill(f func(u, v int) float64) {
	for i := range k.Values {
		k.Values[i] = f(i%k.Width-k.X, i/k.Width-k.Y)
	}
}

// origin returns the value for the pixel itself.
func (k *Kernel) origin() *float64 { return &k.Values[k.Y*k.Width+k.X] }

// add includes a value in the sums.
func (k *Kernel) add(v float64) {
	if v < 0 {
		k.negative += v
	} else {
		k.positive += v
	}
}

// measure calculates the sums and the limits from the values. The limits always include 0.
func (k *Kernel) measure() {
	k.minimum, k.maximum, k.negative, k.positive = 0, 0, 0, 0
	for i, v := range k.Values {
		if v != v {
			continue
		}
		if math.Abs(v) < epsilon {
			v = 0
			k.Values[i] = 0
		}
		k.add(v)
		k.minimum, k.maximum = min(k.minimum, v), max(k.maximum, v)
	}
}

// zeroSum tells if the sum of the values is 0. This is usual for kernels that find edges.
func (k *Kernel) zeroSum() bool {
	sum, size := 0.0, 0.0
	for _, v := range k.Values {
		if v == v {
			sum += v
			size += math.Abs(v)
		}
	}
	return math.Abs(sum) <= epsilon*max(size, 1)
}

// clone returns a separate copy of a list of kernels.
func clone(kernels []*Kernel) []*Kernel {
	list := make([]*Kernel, len(kernels))
	for i, k := range kernels {
		c := *k
		c.Values = slices.Clone(k.Values)
		list[i] = &c
	}
	return list
}

// round has the kernels that do not change if they turn.
var round = []string{
	"Gaussian", "DoG", "LoG", "Disk", "Peaks", "Laplacian", "Chebyshev", "Manhattan", "Euclidean", "Square", "Diamond", "Plus", "Cross",
}

// rotate turns the kernels clockwise. Only a kernel of 3×3 values can turn by 45 degrees, and only a square or a line can turn by 90
// degrees. The function ignores other rotations.
//
// Parameters:
//   - kernels: the kernels. The function changes them.
//   - angle: the angle in degrees. The function uses the nearest multiple of 45 degrees.
func rotate(kernels []*Kernel, angle float64) {
	if angle = math.Mod(angle, 360); angle < 0 {
		angle += 360
	}
	if !(angle > 22.5 && angle <= 337.5) {
		return
	}
	for _, k := range kernels {
		k.rotate(angle)
	}
}

// rotate turns one kernel. The angle is from 22.5 to 337.5 degrees.
func (k *Kernel) rotate(angle float64) {
	if slices.Contains(round, k.name) {
		return
	}
	if k.name == "Blur" { // The two directions of a line are the same.
		if angle > 135 && angle <= 225 {
			return
		}
		if angle > 225 && angle <= 315 {
			angle -= 180
		}
	}
	if rest := math.Mod(angle, 90); rest > 22.5 && rest <= 67.5 && k.Width == 3 && k.Height == 3 {
		k.turnEighth()
		angle = math.Mod(angle+315, 360)
	}
	if rest := math.Mod(angle, 180); rest > 45 && rest <= 135 {
		switch {
		case k.Width == 1 || k.Height == 1:
			k.Width, k.Height, k.X, k.Y = k.Height, k.Width, k.Y, k.X
			turn := 90.0
			if k.Width != 1 {
				turn = 270
			}
			angle = math.Mod(angle+360-turn, 360)
			k.angle = math.Mod(k.angle+turn, 360)
		case k.Width == k.Height:
			k.turnQuarter()
			angle = math.Mod(angle+270, 360)
		}
	}
	if angle > 135 && angle <= 225 {
		slices.Reverse(k.Values)
		k.X, k.Y = k.Width-k.X-1, k.Height-k.Y-1
		k.angle = math.Mod(k.angle+180, 360)
	}
}

// turnEighth turns a kernel of 3×3 values by 45 degrees.
func (k *Kernel) turnEighth() {
	circle := [...]int{0, 1, 2, 5, 8, 7, 6, 3} // The positions around the center.
	old := slices.Clone(k.Values)
	for i, to := range circle {
		k.Values[to] = old[circle[(i+7)%8]]
	}
	if i := slices.Index(circle[:], k.Y*3+k.X); i >= 0 {
		to := circle[(i+1)%8]
		k.X, k.Y = to%3, to/3
	}
	k.angle = math.Mod(k.angle+45, 360)
}

// turnQuarter turns a square kernel by 90 degrees.
func (k *Kernel) turnQuarter() {
	n, old := k.Width, slices.Clone(k.Values)
	for i, v := range old {
		x, y := i%n, i/n
		k.Values[x*n+n-1-y] = v
	}
	k.X, k.Y = n-1-k.Y, k.X
	k.angle = math.Mod(k.angle+90, 360)
}

// same tells if two kernels have the same size, origin and values.
func same(a, b *Kernel) bool {
	return a.Width == b.Width && a.Height == b.Height && a.X == b.X && a.Y == b.Y && slices.EqualFunc(a.Values, b.Values, func(v, w float64) bool {
		return v != v && w != w || math.Abs(v-w) < epsilon
	})
}

// expandRotated adds rotated copies of the kernels until the first kernel occurs again.
//
// Parameters:
//   - kernels: the kernels.
//   - angle: the angle between two copies in degrees.
func expandRotated(kernels []*Kernel, angle float64) []*Kernel {
	list, last := kernels, kernels
	for {
		last = clone(last)
		rotate(last, angle)
		// The angles are multiples of 45 degrees, thus there are not more than 8 copies.
		if same(kernels[0], last[0]) {
			return list
		}
		list = append(list, last...)
	}
}

// expandMirrored adds copies of the kernels in the order 180, 270 and 90 degrees. This order keeps a shape more symmetrical if a method
// makes it thinner.
func expandMirrored(kernels []*Kernel) []*Kernel {
	list, last := kernels, kernels
	for _, angle := range []float64{180, 90, 180} {
		last = clone(last)
		rotate(last, angle)
		list = append(list, last...)
	}
	return list
}

// Normalization is a rule for the sum of the values of a kernel.
type Normalization uint8

// These are the values of [Normalization].
const (
	Unchanged     Normalization = iota
	NormalizeSum                // The sum becomes 1. If the sum is 0, the sum of the positive values becomes 1.
	NormalizeEach               // The sum of the positive values becomes 1, and the sum of the negative values becomes -1.
)

// Scale is a change of the values of a kernel before a convolution. ImageMagick has it in the setting "convolve:scale".
type Scale struct {
	Factor    float64
	Normalize Normalization // The rule that the function applies before the factor.
	Original  float64       // The part of the original image in the result. The function adds it to the value of the pixel itself.
}

// apply changes the kernels.
func (s Scale) apply(kernels []*Kernel) {
	for _, k := range kernels {
		k.scale(s.Factor, s.Normalize)
		if s.Original != 0 {
			if p := k.origin(); *p != *p {
				*p = s.Original
			} else {
				*p += s.Original
			}
			k.measure()
		}
	}
}

// scale multiplies the values with a factor.
//
// Parameters:
//   - factor: the factor.
//   - rule: the change of the sums before the multiplication.
func (k *Kernel) scale(factor float64, rule Normalization) {
	above, below := 1.0, 1.0
	switch rule {
	case NormalizeSum:
		if above = math.Abs(k.positive + k.negative); !(above >= epsilon) {
			above = k.positive
		}
		below = above
	case NormalizeEach:
		above, below = k.positive, -k.negative
	}
	divisor := func(v float64) float64 {
		if math.Abs(v) < epsilon {
			return factor
		}
		return factor / v
	}
	above, below = divisor(above), divisor(below)
	change := func(v *float64) {
		if *v >= 0 {
			*v *= above
		} else {
			*v *= below
		}
	}
	for i := range k.Values {
		change(&k.Values[i])
	}
	change(&k.maximum)
	change(&k.minimum)
	k.positive, k.negative = k.positive*above, k.negative*below
	if factor < 0 {
		k.positive, k.negative, k.maximum, k.minimum = k.negative, k.positive, k.minimum, k.maximum
	}
}

// Describe returns a text with the properties and the values of the kernels. It is the same as for the setting "morphology:showKernel"
// in ImageMagick.
//
// Parameters:
//   - kernels: the kernels.
//   - precision: the number of digits.
func Describe(kernels []*Kernel, precision int) string {
	var b strings.Builder
	format := func(v float64) string { return number.Format(v, precision) }
	for i, k := range kernels {
		b.WriteString("Kernel")
		if len(kernels) > 1 {
			fmt.Fprintf(&b, " #%d", i)
		}
		name := k.name
		if name == "" {
			name = "User Defined"
		}
		if math.Abs(k.angle) >= epsilon {
			name += "@" + number.Format(k.angle, 6)
		}
		fmt.Fprintf(&b, " %q of size %dx%d%+d%+d with values from %s to %s\n", name, k.Width, k.Height, k.X, k.Y, format(k.minimum), format(k.maximum))
		fmt.Fprintf(&b, "Forming a output range from %s to %s", format(k.negative), format(k.positive))
		switch sum := k.positive + k.negative; {
		case math.Abs(sum) < epsilon:
			b.WriteString(" (Zero-Summing)\n")
		case math.Abs(sum-1) < epsilon:
			b.WriteString(" (Normalized)\n")
		default:
			fmt.Fprintf(&b, " (Sum %s)\n", format(sum))
		}
		for y := range k.Height {
			fmt.Fprintf(&b, "%2d:", y)
			for _, v := range k.Values[y*k.Width : (y+1)*k.Width] {
				fmt.Fprintf(&b, " %*s", precision+3, format(v))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// optimalWidth returns the width of a kernel for a normal distribution. The values outside of this width have no effect on a sample
// with 16 bits.
//
// Parameters:
//   - radius: the number of values on each side of the center, or 0 if the function must calculate it.
//   - sigma: the standard deviation.
//   - square: the kernel is a square and not a line.
func optimalWidth(radius, sigma float64, square bool) int {
	if radius > epsilon {
		return 2*int(min(math.Ceil(radius), (maxSide-1)/2)) + 1
	}
	sigma = math.Abs(sigma)
	if radius != radius || !(sigma > epsilon) || math.IsInf(sigma, 0) {
		return 3
	}
	alpha := number.Reciprocal(2 * sigma * sigma)
	sum := 1 + float64(2*exp(-alpha))
	for width := 5; ; width += 2 {
		j := float64((width - 1) / 2)
		term := exp(-(j * j) * alpha)
		sum += float64(2 * term)
		value := term / sum
		if square {
			value = term / (sum * sum)
		}
		if value < unit {
			return width - 2
		}
		if width >= maxSide {
			return maxSide
		}
	}
}

// exp returns the power of e, correct to the last bit in almost all cases. The function of the package math can have an error in the last
// bit, and the weights would then be different from those of the C program.
func exp(x float64) float64 {
	if !(x > -700 && x < 700) {
		return math.Exp(x)
	}
	// The rest is x-n·ln(2), as the sum of two numbers. The first part of ln(2) has zeros at the end, thus the product is exact.
	const ln2High, ln2Low = 6.93147180369123816490e-01, 1.90821492927058770002e-10
	n := math.Round(x / math.Ln2)
	high := x - float64(n*ln2High)
	low := float64(-n * ln2Low)
	sum := high + low
	low -= sum - high
	high = sum
	// Calculate the polynomial 1+r(1+r/2(1+r/3(…))) with sums of two numbers.
	a, b := 1.0, 0.0
	for i := 24.0; i > 0; i-- {
		product := a * high
		rest := math.FMA(a, high, -product) + float64(a*low) + float64(b*high)
		quotient := product / i
		rest = (math.FMA(-quotient, i, product) + rest) / i
		a = 1 + quotient
		b = quotient - (a - 1) + rest
	}
	return math.Ldexp(a+b, int(n))
}
