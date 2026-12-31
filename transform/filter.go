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

// Changed: ported to Go from MagickCore/resize.c, resample.h and option.c in ImageMagick 7.1.2-39.

package transform

import (
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"

	"github.com/avsuite-go/picturemagic/raster"
)

// Filter is a method to calculate a new pixel from the pixels near it.
type Filter uint8

// These are the filters. [FilterUnknown] selects the best filter for the image and its new size.
const (
	FilterUnknown Filter = iota
	FilterPoint
	FilterBox
	FilterTriangle
	FilterHermite
	FilterHann
	FilterHamming
	FilterBlackman
	FilterGaussian
	FilterQuadratic
	FilterCubic
	FilterCatrom
	FilterMitchell
	FilterJinc
	FilterSinc
	FilterSincFast
	FilterKaiser
	FilterWelch
	FilterParzen
	FilterBohman
	FilterBartlett
	FilterLagrange
	FilterLanczos
	FilterLanczosSharp
	FilterLanczos2
	FilterLanczos2Sharp
	FilterRobidoux
	FilterRobidouxSharp
	FilterCosine
	FilterSpline
	FilterLanczosRadius
	FilterCubicSpline
	FilterMagicKernelSharp2013
	FilterMagicKernelSharp2021
)

// shape is the function that gives the weight of a pixel at a distance. The distance is not negative.
type shape uint8

// These are the functions for the weights.
const (
	shapeBox shape = iota
	shapeTriangle
	shapeCubic
	shapeHann
	shapeHamming
	shapeBlackman
	shapeGaussian
	shapeQuadratic
	shapeJinc
	shapeSinc
	shapeSincFast
	shapeKaiser
	shapeWelch
	shapeBohman
	shapeLagrange
	shapeCosine
	shapeCubicSpline
	shapeSharp2013
	shapeSharp2021
)

// filters has the properties of each [Filter].
var filters = [...]struct {
	name string

	// These two filters make the filter with this name. The function of the window reduces the weights at a large distance.
	weight, window Filter

	// This is the function with the same name. The other filters use it as their weight or as their window.
	shape   shape
	support float64 // The largest distance that has a weight.
	zero    float64 // The first position where the function is 0. It must be at the edge of a window.
	b, c    float64 // The parameters of a cubic function.
}{
	FilterUnknown:              {"Undefined", FilterUnknown, FilterBox, shapeBox, 0.5, 0.5, 0, 0},
	FilterPoint:                {"Point", FilterPoint, FilterBox, shapeBox, 0, 0.5, 0, 0},
	FilterBox:                  {"Box", FilterBox, FilterBox, shapeBox, 0.5, 0.5, 0, 0},
	FilterTriangle:             {"Triangle", FilterTriangle, FilterBox, shapeTriangle, 1, 1, 0, 0},
	FilterHermite:              {"Hermite", FilterHermite, FilterBox, shapeCubic, 1, 1, 0, 0},
	FilterHann:                 {"Hann", FilterSincFast, FilterHann, shapeHann, 1, 1, 0, 0},
	FilterHamming:              {"Hamming", FilterSincFast, FilterHamming, shapeHamming, 1, 1, 0, 0},
	FilterBlackman:             {"Blackman", FilterSincFast, FilterBlackman, shapeBlackman, 1, 1, 0, 0},
	FilterGaussian:             {"Gaussian", FilterGaussian, FilterBox, shapeGaussian, 2, 1.5, 0, 0},
	FilterQuadratic:            {"Quadratic", FilterQuadratic, FilterBox, shapeQuadratic, 1.5, 1.5, 0, 0},
	FilterCubic:                {"Cubic", FilterCubic, FilterBox, shapeCubic, 2, 2, 1, 0},
	FilterCatrom:               {"Catrom", FilterCatrom, FilterBox, shapeCubic, 2, 1, 0, 0.5},
	FilterMitchell:             {"Mitchell", FilterMitchell, FilterBox, shapeCubic, 2, 8.0 / 7, 1.0 / 3, 1.0 / 3},
	FilterJinc:                 {"Jinc", FilterJinc, FilterBox, shapeJinc, 3, 1.2196698912665045, 0, 0},
	FilterSinc:                 {"Sinc", FilterSinc, FilterBox, shapeSinc, 4, 1, 0, 0},
	FilterSincFast:             {"SincFast", FilterSincFast, FilterBox, shapeSincFast, 4, 1, 0, 0},
	FilterKaiser:               {"Kaiser", FilterSincFast, FilterKaiser, shapeKaiser, 1, 1, 0, 0},
	FilterWelch:                {"Welch", FilterLanczos, FilterWelch, shapeWelch, 1, 1, 0, 0},
	FilterParzen:               {"Parzen", FilterSincFast, FilterCubic, shapeCubic, 2, 2, 1, 0},
	FilterBohman:               {"Bohman", FilterSincFast, FilterBohman, shapeBohman, 1, 1, 0, 0},
	FilterBartlett:             {"Bartlett", FilterSincFast, FilterTriangle, shapeTriangle, 1, 1, 0, 0},
	FilterLagrange:             {"Lagrange", FilterLagrange, FilterBox, shapeLagrange, 2, 1, 0, 0},
	FilterLanczos:              {"Lanczos", FilterLanczos, FilterLanczos, shapeSincFast, 3, 1, 0, 0},
	FilterLanczosSharp:         {"LanczosSharp", FilterLanczosSharp, FilterLanczosSharp, shapeSincFast, 3, 1, 0, 0},
	FilterLanczos2:             {"Lanczos2", FilterLanczos2, FilterLanczos2, shapeSincFast, 2, 1, 0, 0},
	FilterLanczos2Sharp:        {"Lanczos2Sharp", FilterLanczos2Sharp, FilterLanczos2Sharp, shapeSincFast, 2, 1, 0, 0},
	FilterRobidoux:             {"Robidoux", FilterRobidoux, FilterBox, shapeCubic, 2, 1.1685777620836932, 0.37821575509399867, 0.31089212245300067},
	FilterRobidouxSharp:        {"RobidouxSharp", FilterRobidouxSharp, FilterBox, shapeCubic, 2, 1.105822933719019, 0.2620145123990142, 0.3689927438004929},
	FilterCosine:               {"Cosine", FilterLanczos, FilterCosine, shapeCosine, 1, 1, 0, 0},
	FilterSpline:               {"Spline", FilterSpline, FilterBox, shapeCubic, 2, 2, 1, 0},
	FilterLanczosRadius:        {"LanczosRadius", FilterLanczosRadius, FilterLanczos, shapeSincFast, 3, 1, 0, 0},
	FilterCubicSpline:          {"CubicSpline", FilterCubicSpline, FilterBox, shapeCubicSpline, 2, 0.5, 0, 0},
	FilterMagicKernelSharp2013: {"MagicKernelSharp2013", FilterMagicKernelSharp2013, FilterBox, shapeSharp2013, 2.5, 1, 0, 0},
	FilterMagicKernelSharp2021: {"MagicKernelSharp2021", FilterMagicKernelSharp2021, FilterBox, shapeSharp2021, 4.5, 1, 0, 0},
}

// String returns the name that ImageMagick uses.
func (f Filter) String() string { return filters[f].name }

// ParseFilter returns the filter with a name. The second result tells if the name is known. The function ignores the case of the
// letters, and the characters "-" and "_".
func ParseFilter(text string) (Filter, bool) {
	switch text = simplify(text); text { // These are frequent errors.
	case "hanning":
		return FilterHann, true
	case "welsh":
		return FilterWelch, true
	}
	for i := range filters {
		if strings.EqualFold(filters[i].name, text) {
			return Filter(i), true
		}
	}
	return FilterUnknown, false
}

// FilterOptions has the settings of a filter. The value zero selects the usual settings.
//
// Most programs use only the field Filter. A nil pointer selects the usual value.
type FilterOptions struct {
	Filter Filter

	// Channels has the channels that [Resize] calculates with the filter. The other channels get the sample of the nearest pixel.
	Channels raster.Selection

	Weight Filter // Replaces the function of the filter. If Window is not set, there is no window.
	Window Filter // Replaces the window of the filter. If Weight is not set, the function is a sinc or a jinc.

	Lobes         *int     // The number of waves of a sinc or a jinc.
	Support       *float64 // The largest distance that has a weight.
	WindowSupport *float64 // The size of the window.
	Blur          *float64 // A factor for the distances. A value above 1 makes the result less sharp.
	Sigma         *float64 // The width of a Gaussian function.
	KaiserBeta    *float64 // The parameter of the Kaiser window.
	B, C          *float64 // The parameters of a cubic function. If only one is set, the function calculates the other.

	// SharpOutput makes the MagicKernelSharp filters operate on the distances of the new pixels, if the image becomes larger.
	SharpOutput bool
}

// MaxKaiserBeta is the largest parameter of the Kaiser window with a finite result.
const MaxKaiserBeta = 700

// kernel is a filter that is ready for use.
type kernel struct {
	weight, window shape
	support        float64 // The largest distance that has a weight, without the blur.
	windowSupport  float64
	blur           float64
	windowScale    float64 // The factor from a distance to a position in the window.

	cubic      [7]float64
	gaussian   float64 // The factor for the square of the distance.
	kaiserBeta float64
	kaiserUnit float64 // The factor that makes the middle of a Kaiser window 1.

	sharpOutput bool
	sharpStep   float64 // The distance between the positions that the MagicKernelSharp filters combine.
	fullSupport float64 // The support before a change of sharpStep.
}

// jincZeros has the first positions where the function jinc is 0.
var jincZeros = [...]float64{
	1.2196698912665045, 2.2331305943815286, 3.2383154841662362, 4.2410628637960699, 5.2427643768701817, 6.2439216898644877,
	7.2447598687199570, 8.2453949139520427, 9.2458926849494673, 10.246293348754916, 11.246622794877883, 12.246898461138105,
	13.247132522181061, 14.247333735806849, 15.247508563037300, 16.247661874700962,
}

// newKernel makes a [kernel].
//
// Parameters:
//   - options: the settings. The filter must not be [FilterUnknown].
//   - round: the distance is a radius in two dimensions. If false, the filter operates in one direction.
func newKernel(options FilterOptions, round bool) *kernel {
	weight, window := filters[options.Filter].weight, filters[options.Filter].window
	if round && weight == FilterSincFast && options.Filter != FilterSincFast {
		weight = FilterJinc
	}
	switch {
	case options.Weight != FilterUnknown:
		weight, window = options.Weight, FilterBox
		if options.Window != FilterUnknown {
			window = options.Window
		}
	case options.Window != FilterUnknown:
		weight, window = FilterSincFast, options.Window
		if round {
			weight = FilterJinc
		}
	}
	k := &kernel{
		weight: filters[weight].shape, window: filters[window].shape,
		support: filters[weight].support, windowScale: filters[window].zero,
		blur: 1, sharpStep: 1,
	}
	if round {
		switch weight {
		case FilterBox:
			k.support = math.Sqrt2 / 2
		case FilterLanczos, FilterLanczosSharp, FilterLanczos2, FilterLanczos2Sharp, FilterLanczosRadius:
			k.weight, k.window, k.windowScale = shapeJinc, shapeJinc, filters[FilterJinc].zero
		}
	}
	switch weight {
	case FilterLanczosSharp:
		k.blur = 0.9812505644269356
	case FilterLanczos2Sharp:
		k.blur = 0.9549963639785485
	}
	if k.uses(shapeGaussian) {
		k.setGaussian(options)
	}
	if k.uses(shapeKaiser) {
		k.kaiserBeta = 6.5
		if v := options.KaiserBeta; v != nil && math.Abs(*v) <= MaxKaiserBeta {
			k.kaiserBeta = *v
		}
		k.kaiserUnit = number.Reciprocal(besselI0(k.kaiserBeta))
	}
	if options.Lobes != nil {
		k.support = float64(max(*options.Lobes, 1))
	}
	if k.weight == shapeJinc {
		k.support = jincZeros[min(max(int(k.support), 1), len(jincZeros))-1]
		if weight == FilterLanczosRadius {
			k.blur *= math.Floor(k.support) / k.support
		}
	}
	if options.Blur != nil {
		k.blur *= *options.Blur
	}
	if !(k.blur >= epsilon) { // This is also true for NaN.
		k.blur = epsilon
	}
	k.blur = min(k.blur, math.MaxFloat64)
	if v := options.Support; v != nil && math.Abs(*v) <= math.MaxFloat64 {
		k.support = math.Abs(*v)
	}
	k.windowSupport, k.fullSupport = k.support, k.support
	if v := options.WindowSupport; v != nil && math.Abs(*v) <= math.MaxFloat64 {
		k.windowSupport = math.Abs(*v)
	}
	k.windowScale *= number.Reciprocal(k.windowSupport)
	k.sharpOutput = options.SharpOutput && !round && (k.weight == shapeSharp2013 || k.weight == shapeSharp2021)
	if k.uses(shapeCubic) {
		from := weight
		if k.window == shapeCubic {
			from = window
		}
		k.setCubic(filters[from].b, filters[from].c, options)
	}
	return k
}

// uses tells if a function is the weight or the window of the filter.
func (k *kernel) uses(s shape) bool { return k.weight == s || k.window == s }

// setGaussian calculates the parameters of a Gaussian function.
//
// Parameters:
//   - options: the settings of the filter.
func (k *kernel) setGaussian(options FilterOptions) {
	sigma := 0.5
	if v := options.Sigma; v != nil && math.Abs(*v) <= math.MaxFloat64 {
		sigma = *v
	}
	k.gaussian = number.Reciprocal(2 * sigma * sigma)
	if sigma > 0.5 {
		k.support *= 2 * sigma
	}
}

// setCubic calculates the coefficients of a cubic function.
//
// Parameters:
//   - b, c: the usual parameters.
//   - options: the settings of the filter.
func (k *kernel) setCubic(b, c float64, options FilterOptions) {
	switch {
	case options.B != nil && options.C != nil:
		b, c = *options.B, *options.C
	case options.B != nil:
		b, c = *options.B, (1-*options.B)/2
	case options.C != nil:
		b, c = 1-float64(2**options.C), *options.C
	}
	const third, sixth = 1.0 / 3, 1.0 / 6
	k.cubic = [7]float64{
		1 - float64(third*b), -3 + (b + b) + c, 2 - float64(1.5*b) - c,
		float64(4.0/3*b) + float64(4*c), float64(-8*c) - (b + b), b + float64(5*c), float64(-sixth*b) - c,
	}
}

// setMagnification adapts the MagicKernelSharp filters to a new distance between the pixels, if this is one of the settings.
//
// Parameters:
//   - factor: the new size divided by the old size.
func (k *kernel) setMagnification(factor float64) {
	if !k.sharpOutput {
		return
	}
	k.sharpStep = 1
	if factor > 1 && factor <= math.MaxFloat64 {
		k.sharpStep = 1 / factor
	}
	k.support = k.fullSupport
	if k.fullSupport > 1.5 {
		k.support = 1.5 + float64(k.sharpStep*(k.fullSupport-1.5))
	}
}

// reach returns the largest distance that has a weight.
func (k *kernel) reach() float64 { return k.support * k.blur }

// at returns the weight of a pixel.
//
// Parameters:
//   - x: the distance of the pixel. It can be negative.
func (k *kernel) at(x float64) float64 {
	x = math.Abs(x) * number.Reciprocal(k.blur)
	window := 1.0
	if k.windowSupport >= epsilon && k.window != shapeBox {
		window = k.value(k.window, x*k.windowScale)
	}
	return window * k.value(k.weight, x)
}

// value calculates a function.
//
// Parameters:
//   - s: the function.
//   - x: the argument. It is not negative.
func (k *kernel) value(s shape, x float64) float64 {
	switch s {
	case shapeTriangle:
		return max(1-x, 0)
	case shapeCubic:
		switch c := &k.cubic; {
		case x < 1:
			return c[0] + float64(x*float64(x*(c[1]+float64(x*c[2]))))
		case x < 2:
			return horner(x, c[3], c[4], c[5], c[6])
		}
		return 0
	case shapeHann:
		return 0.5 + float64(0.5*math.Cos(math.Pi*x))
	case shapeHamming:
		return 0.54 + float64(0.46*math.Cos(math.Pi*x))
	case shapeBlackman:
		return horner(math.Cos(math.Pi*x), 0.34, 0.5, 0.16)
	case shapeGaussian:
		return number.QuickExp(-k.gaussian * x * x)
	case shapeQuadratic:
		return magic(x)
	case shapeJinc:
		if x == 0 {
			return math.Pi / 2
		}
		return besselJ1(math.Pi*x) / x
	case shapeSinc:
		return sinc(x)
	case shapeSincFast:
		return sincFast(x)
	case shapeKaiser:
		return k.kaiserUnit * besselI0(k.kaiserBeta*math.Sqrt(1-float64(x*x)))
	case shapeWelch:
		return max(1-float64(x*x), 0)
	case shapeBohman:
		cos := math.Cos(math.Pi * x)
		return float64((1-x)*cos) + float64(1/math.Pi*math.Sqrt(1-float64(cos*cos)))
	case shapeLagrange:
		return k.lagrange(x)
	case shapeCosine:
		return math.Cos(math.Pi / 2 * x)
	case shapeCubicSpline:
		return k.cubicSpline(x)
	case shapeSharp2013:
		return k.sharp2013(x)
	case shapeSharp2021:
		return k.sharp2021(x)
	}
	return 1 // The box has no limit here, because a filter for one pixel also uses it.
}

// sinc returns sin(πx)/(πx).
func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	return math.Sin(math.Pi*x) / (math.Pi * x)
}

// sincPolynomial has the coefficients for [sincFast]. The largest relative error is 2.2e-8.
var sincPolynomial = [...]float64{
	0.173611107357320220183368594093166520811e-2, -0.384240921114946632192116762889211361285e-3,
	0.394201182359318128221229891724947048771e-4, -0.250963301609117217660068889165550534856e-5,
	0.111902032818095784414237782071368805120e-6, -0.372895101408779549368465614321137048875e-8,
	0.957694196677572570319816780188718518330e-10, -0.187208577776590710853865174371617338991e-11,
	0.253524321426864752676094495396308636823e-13, -0.177084805010701112639035485248501049364e-15,
}

// sincFast returns almost the same value as [sinc], but usually without a trigonometric function.
func sincFast(x float64) float64 {
	if x > 4 {
		return sinc(x)
	}
	xx := x * x
	return (xx - 1) * (xx - 4) * (xx - 9) * (xx - 16) * horner(xx, sincPolynomial[:]...)
}

// lagrange returns the value of a sinc that consists of polynomials. The support selects their degree.
func (k *kernel) lagrange(x float64) float64 {
	if x > k.support {
		return 0
	}
	const maxOrder = 1024
	order := int(min(2*k.windowSupport, maxOrder))
	n := int(min(k.windowSupport+x, float64(order)))
	value := 1.0
	for i := range order {
		if i != n {
			value *= (float64(n-i) - x) / float64(n-i)
		}
	}
	return value
}

// splines has the polynomials for [kernel.cubicSpline] with two, three and four lobes. The first coefficient is that of the
// constant. The argument is the distance from the start of the piece.
var splines = [...][][4]float64{
	{{1, -1.0 / 5, -9.0 / 5, 1}, {0, -7.0 / 15, 4.0 / 5, -1.0 / 3}},
	{{1, -3.0 / 209, -453.0 / 209, 13.0 / 11}, {0, -156.0 / 209, 270.0 / 209, -6.0 / 11}, {0, 26.0 / 209, -45.0 / 209, 1.0 / 11}},
	{
		{1, -3.0 / 2911, -6387.0 / 2911, 49.0 / 41}, {0, -2328.0 / 2911, 4032.0 / 2911, -24.0 / 41},
		{0, 582.0 / 2911, -1008.0 / 2911, 6.0 / 41}, {0, -97.0 / 2911, 168.0 / 2911, -1.0 / 41},
	},
}

// cubicSpline returns the value of a function that consists of cubic polynomials. The support selects their number.
func (k *kernel) cubicSpline(x float64) float64 {
	pieces := splines[2]
	if k.support <= 2 {
		pieces = splines[0]
	} else if k.support <= 3 {
		pieces = splines[1]
	}
	if x >= float64(len(pieces)) {
		return 0
	}
	c := pieces[int(x)]
	return horner(x-math.Floor(x), c[:]...)
}

// magic returns the value of a quadratic function that is similar to a Gaussian function.
func magic(x float64) float64 {
	x = math.Abs(x)
	switch {
	case x < 0.5:
		return 0.75 - float64(x*x)
	case x < 1.5:
		return 0.5 * (x - 1.5) * (x - 1.5)
	}
	return 0
}

// sharp2013 returns the value of the filter MagicKernelSharp2013. Refer to https://johncostella.com/magic/mks.pdf.
func (k *kernel) sharp2013(x float64) float64 {
	if s := k.sharpStep; s != 1 {
		return float64(1.5*magic(x)) - float64(0.25*(magic(x-s)+magic(x+s)))
	}
	switch {
	case x < 0.5:
		return 0.625 + float64(1.75*(0.5-x)*(0.5+x))
	case x < 1.5:
		return (1 - x) * (1.75 - x)
	case x < 2.5:
		return -0.125 * (2.5 - x) * (2.5 - x)
	}
	return 0
}

// sharp2021 returns the value of the filter MagicKernelSharp2021. Refer to https://johncostella.com/magic/mks.pdf.
func (k *kernel) sharp2021(x float64) float64 {
	if s := k.sharpStep; s != 1 {
		pair := func(n float64) float64 { return magic(x-float64(n*s)) + magic(x+float64(n*s)) }
		return (float64(204*magic(x)) - float64(35*pair(1)) + float64(6*pair(2)) - pair(3)) / 144
	}
	switch {
	case x < 0.5:
		return 577.0/576 - float64(239.0/144*x*x)
	case x < 1.5:
		return 35.0 / 36 * (x - 1) * (x - 239.0/140)
	case x < 2.5:
		return 1.0 / 6 * (x - 2) * (65.0/24 - x)
	case x < 3.5:
		return 1.0 / 36 * (x - 3) * (x - 3.75)
	case x < 4.5:
		return -1.0 / 288 * (x - 4.5) * (x - 4.5)
	}
	return 0
}
