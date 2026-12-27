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

// Changed: ported to Go from MagickCore/resize.c in ImageMagick 7.1.2-39.

package transform

import "math"

// horner calculates c[0] + c[1]·x + c[2]·x² and so on.
func horner(x float64, c ...float64) float64 {
	sum := c[len(c)-1]
	for i := len(c) - 2; i >= 0; i-- {
		sum = c[i] + float64(x*sum)
	}
	return sum
}

// besselI0 returns the modified Bessel function of the first kind with the order 0. It limits the size of the argument, so that
// the result is finite.
func besselI0(x float64) float64 {
	if x != x {
		return 1
	}
	x = min(math.Abs(x), maxKaiserBeta)
	y := x * x / 4
	sum := 1.0
	for i, term := 2, y; term > epsilon && i < 4096; i++ {
		sum += term
		term *= y / float64(i*i)
	}
	return sum
}

// ratio calculates the quotient of two polynomials with the argument s·s. The first coefficient is that of the constant.
//
// Parameters:
//   - s: the square root of the argument.
//   - p, q: the coefficients of the numerator and of the denominator. The lengths are equal.
func ratio(s float64, p, q []float64) float64 {
	top, bottom := p[len(p)-1], q[len(q)-1]
	for i := len(p) - 2; i >= 0; i-- {
		top = float64(top*s*s) + p[i]
		bottom = float64(bottom*s*s) + q[i]
	}
	return top / bottom
}

// These are the coefficients for [besselJ1]. The first pair is for small arguments. The others are for large arguments.
var (
	smallP = []float64{
		0.581199354001606143928050809e+21, -0.6672106568924916298020941484e+20, 0.2316433580634002297931815435e+19,
		-0.3588817569910106050743641413e+17, 0.2908795263834775409737601689e+15, -0.1322983480332126453125473247e+13,
		0.3413234182301700539091292655e+10, -0.4695753530642995859767162166e+7, 0.270112271089232341485679099e+4,
	}
	smallQ = []float64{
		0.11623987080032122878585294e+22, 0.1185770712190320999837113348e+20, 0.6092061398917521746105196863e+17,
		0.2081661221307607351240184229e+15, 0.5243710262167649715406728642e+12, 0.1013863514358673989967045588e+10,
		0.1501793594998585505921097578e+7, 0.1606931573481487801970916749e+4, 0.1e+1,
	}
	cosP = []float64{
		0.352246649133679798341724373e+5, 0.62758845247161281269005675e+5, 0.313539631109159574238669888e+5,
		0.49854832060594338434500455e+4, 0.2111529182853962382105718e+3, 0.12571716929145341558495e+1,
	}
	cosQ = []float64{
		0.352246649133679798068390431e+5, 0.626943469593560511888833731e+5, 0.312404063819041039923015703e+5,
		0.4930396490181088979386097e+4, 0.2030775189134759322293574e+3, 0.1e+1,
	}
	sinP = []float64{
		0.3511751914303552822533318e+3, 0.7210391804904475039280863e+3, 0.4259873011654442389886993e+3,
		0.831898957673850827325226e+2, 0.45681716295512267064405e+1, 0.3532840052740123642735e-1,
	}
	sinQ = []float64{
		0.74917374171809127714519505e+4, 0.154141773392650970499848051e+5, 0.91522317015169922705904727e+4,
		0.18111867005523513506724158e+4, 0.1038187585462133728776636e+3, 0.1e+1,
	}
)

// besselJ1 returns the Bessel function of the first kind with the order 1. The argument must not be negative.
func besselJ1(x float64) float64 {
	if x == 0 {
		return 0
	}
	if x < 8 {
		return x * ratio(x, smallP, smallQ)
	}
	const half = 1 / math.Sqrt2
	sin, cos := math.Sincos(x)
	first := ratio(8/x, cosP, cosQ) * (half * (sin - cos))
	second := 8 / x * ratio(8/x, sinP, sinQ) * (-half * (sin + cos))
	return math.Sqrt(2/(math.Pi*x)) * (float64(first) - float64(second))
}
