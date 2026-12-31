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

// Changed: ported to Go from MagickCore/colorspace-private.h in ImageMagick 7.1.2-39.

package colors

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Illuminant is the color of white.
type Illuminant uint8

// These are the values of [Illuminant]. D65 is the usual value.
const (
	D65 Illuminant = iota
	A
	B
	C
	D50
	D55
	D75
	E
	F2
	F7
	F11
)

// whites has the values of CIE XYZ for each illuminant.
var whites = [...]whitePoint{
	D65: {0.95047, 1, 1.08883},
	A:   {1.09850, 1, 0.35585},
	B:   {0.99072, 1, 0.85223},
	C:   {0.98074, 1, 1.18232},
	D50: {0.96422, 1, 0.82521},
	D55: {0.95682, 1, 0.92149},
	D75: {0.94972, 1, 1.22638},
	E:   {1, 1, 1},
	F2:  {0.99186, 1, 0.67393},
	F7:  {0.95041, 1, 1.08747},
	F11: {1.00962, 1, 0.64350},
}

// white returns the values of CIE XYZ. An unknown illuminant gives D65.
func (i Illuminant) white() *whitePoint {
	if int(i) >= len(whites) {
		i = D65
	}
	return &whites[i]
}

// whitePoint is the color of white in CIE XYZ. Its methods are the color spaces that are relative to white.
type whitePoint struct{ x, y, z float64 }

// These are the limits of the straight line in Lab and Luv.
const (
	cieEpsilon = 216.0 / 24389.0
	cieK       = 24389.0 / 27.0
)

// darkLimit is the lightness at the end of the straight line. The variable gives the same rounding as in the C program.
var darkLimit = float64(cieK) * float64(cieEpsilon)

// toLab changes XYZ to Lab.
func (w *whitePoint) toLab(p pixel) pixel {
	root := func(v, white float64) float64 {
		if v/white > cieEpsilon {
			return number.Pow(v/white, 1.0/3)
		}
		return (cieK*v/white + 16) / 116
	}
	x, y, z := root(p.x, w.x), root(p.y, w.y), root(p.z, w.z)
	return pixel{
		x: (float64(116*y) - 16) / 100,
		y: (500*(x-y))/255 + 0.5,
		z: (200*(y-z))/255 + 0.5,
	}
}

// fromLab changes Lab to XYZ.
func (w *whitePoint) fromLab(p pixel) pixel { return w.labColor(100*p.x, 255*(p.y-0.5), 255*(p.z-0.5)) }

// labColor changes Lab with its usual range to XYZ.
//
// Parameters:
//   - l: the lightness, from 0 to 100.
//   - a, b: the color differences. The value 0 is gray.
func (w *whitePoint) labColor(l, a, b float64) pixel {
	cube := func(v float64) float64 {
		if third := v * v * v; third > cieEpsilon {
			return third
		}
		return (float64(116*v) - 16) / cieK
	}
	y := (l + 16) / 116
	x, z := cube(y+a/500), cube(y-b/200)
	if l > darkLimit {
		y = y * y * y
	} else {
		y = l / cieK
	}
	return pixel{x: w.x * x, y: w.y * y, z: w.z * z}
}

// toLCHab changes XYZ to lightness, chroma and hue of Lab.
func (w *whitePoint) toLCHab(p pixel) pixel {
	lab := w.toLab(p)
	a, b := lab.y-0.5, lab.z-0.5
	return pixel{x: lab.x, y: math.Hypot(a, b) + 0.5, z: angle(b, a)}
}

// fromLCHab changes lightness, chroma and hue of Lab to XYZ.
func (w *whitePoint) fromLCHab(p pixel) pixel { return w.labColor(polar(p)) }

// angle returns the angle of a point as a part of the circle, from 0 to 1.
//
// Parameters:
//   - y, x: the position of the point.
func angle(y, x float64) float64 {
	v := 180 * math.Atan2(y, x) / math.Pi / 360
	if v < 0 {
		v++
	}
	return v
}

// polar changes lightness, chroma and hue to a lightness from 0 to 100 and two color differences.
func polar(p pixel) (l, a, b float64) {
	chroma := 255 * (p.y - 0.5)
	hue := math.Pi * (360 * p.z) / 180
	return 100 * p.x, chroma * math.Cos(hue), chroma * math.Sin(hue)
}

// chromaticity returns the position of white on the diagram of Luv.
func (w *whitePoint) chromaticity() (u, v float64) {
	sum := w.x + 15*w.y + float64(3*w.z)
	return 4 * w.x / sum, 9 * w.y / sum
}

// toLuv changes XYZ to Luv.
func (w *whitePoint) toLuv(p pixel) pixel {
	l := cieK * (p.y / w.y)
	if p.y/w.y > cieEpsilon {
		l = float64(116*number.Pow(p.y/w.y, 1.0/3)) - 16
	}
	alpha := number.Reciprocal(p.x + float64(15*p.y) + float64(3*p.z))
	whiteU, whiteV := w.chromaticity()
	u, v := 13*l*(float64(4*alpha*p.x)-whiteU), 13*l*(float64(9*alpha*p.y)-whiteV)
	return pixel{x: l / 100, y: (u + 134) / 354, z: (v + 140) / 262}
}

// fromLuv changes Luv to XYZ.
func (w *whitePoint) fromLuv(p pixel) pixel {
	return w.luvColor(100*p.x, float64(354*p.y)-134, float64(262*p.z)-140)
}

// luvColor changes Luv with its usual range to XYZ.
//
// Parameters:
//   - l: the lightness, from 0 to 100.
//   - u, v: the color differences. The value 0 is gray.
func (w *whitePoint) luvColor(l, u, v float64) pixel {
	y := l / cieK
	if l > darkLimit {
		y = number.Pow((l+16)/116, 3)
	}
	whiteU, whiteV := w.chromaticity()
	first := (float64(52*l*number.Reciprocal(u+float64(13*l*whiteU))) - 1) / 3
	second := float64(39*l*number.Reciprocal(v+float64(13*l*whiteV))) - 5
	x := number.Reciprocal(first+1.0/3) * (float64(y*second) + float64(5*y))
	return pixel{x: x, y: y, z: float64(x*first) - float64(5*y)}
}

// toLCHuv changes XYZ to lightness, chroma and hue of Luv.
func (w *whitePoint) toLCHuv(p pixel) pixel {
	luv := w.toLuv(p)
	u, v := float64(354*luv.y)-134, float64(262*luv.z)-140
	return pixel{x: luv.x, y: math.Hypot(u, v)/255 + 0.5, z: angle(v, u)}
}

// fromLCHuv changes lightness, chroma and hue of Luv to XYZ.
func (w *whitePoint) fromLCHuv(p pixel) pixel { return w.luvColor(polar(p)) }

// xyzToXyY changes XYZ to the position on the chromaticity diagram and the brightness.
func xyzToXyY(p pixel) pixel {
	gamma := number.Reciprocal(p.x + p.y + p.z)
	return pixel{x: gamma * p.x, y: gamma * p.y, z: p.y}
}

// xyYToXYZ changes the position on the chromaticity diagram and the brightness to XYZ.
func xyYToXYZ(p pixel) pixel {
	factor := number.Reciprocal(p.y) * p.z
	return pixel{x: factor * p.x, y: p.z, z: factor * (1 - p.x - p.y)}
}

// These are the data of Oklab.
var (
	oklabFromLight = matrix{
		{0.4122214708, 0.5363325363, 0.0514459929},
		{0.2119034982, 0.6806995451, 0.1073969566},
		{0.0883024619, 0.2817188376, 0.6299787005},
	}
	oklabFromLMS = matrix{
		{0.2104542553, 0.7936177850, -0.0040720468},
		{1.9779984951, -2.4285922050, 0.4505937099},
		{0.0259040371, 0.7827717662, -0.8086757660},
	}
	oklabToLMS = matrix{
		{1, 0.3963377774, 0.2158037573},
		{1, -0.1055613458, -0.0638541728},
		{1, -0.0894841775, -1.2914855480},
	}
	oklabToLight = matrix{
		{4.0767416621, -3.3077115913, 0.2309699292},
		{-1.2684380046, 2.6097574011, -0.3413193965},
		{-0.0041960863, -0.7034186147, 1.7076147010},
	}
)

// oklab changes SRGB to Oklab. The value 0 of the differences is gray.
func oklab(p pixel) pixel {
	return oklabFromLMS.apply(oklabFromLight.apply(p.each(linear)).each(math.Cbrt))
}

// fromOklab changes Oklab to SRGB. The value 0 of the differences is gray.
func fromOklab(p pixel) pixel {
	light := oklabToLight.apply(oklabToLMS.apply(p).each(func(v float64) float64 { return v * (v * v) }))
	return light.times(raster.Max).each(Encode)
}

// encodeOklab changes SRGB to Oklab.
func encodeOklab(p pixel) pixel {
	p = oklab(p)
	return pixel{x: p.x, y: p.y + 0.5, z: p.z + 0.5}
}

// decodeOklab changes Oklab to SRGB.
func decodeOklab(p pixel) pixel { return fromOklab(pixel{x: p.x, y: p.y - 0.5, z: p.z - 0.5}) }

// encodeOklch changes SRGB to lightness, chroma and hue of Oklab.
func encodeOklch(p pixel) pixel {
	p = oklab(p)
	hue := math.Atan2(p.z, p.y) / (2 * math.Pi)
	if hue < 0 {
		hue++
	}
	if hue >= 1 {
		hue = 0
	}
	return pixel{x: p.x, y: math.Sqrt(float64(p.y*p.y) + float64(p.z*p.z)), z: hue}
}

// decodeOklch changes lightness, chroma and hue of Oklab to SRGB.
func decodeOklch(p pixel) pixel {
	h := 2 * math.Pi * (p.z - math.Floor(p.z))
	return fromOklab(pixel{x: p.x, y: p.y * math.Cos(h), z: p.y * math.Sin(h)})
}

// These are the data of Jzazbz.
const (
	jzB, jzG         = 1.15, 0.66
	jzC1, jzC2, jzC3 = 3424.0 / 4096.0, 2413.0 / 128.0, 2392.0 / 128.0
	jzN, jzP         = 2610.0 / 16384.0, 1.7 * 2523.0 / 32.0
	jzD, jzD0        = -0.56, 1.6295499532821566e-11
)

// These are the matrices of Jzazbz.
var (
	jzToLMS   = matrix{{0.0146480, 0.41478972, 0.579999}, {0.0531008, -0.2015100, 1.120649}, {0.6684799, -0.0166008, 0.264800}}
	jzFromLMS = matrix{
		{1.92422643578761, -1.00479231259537, 0.037651404030618},
		{0.350316762094999, 0.726481193931655, -0.065384422948085},
		{-0.0909828109828476, -0.312728290523074, 1.52276656130526},
	}
	jzDifferences = matrix{{}, {3.52400, -4.066708, 0.542708}, {0.199076, 1.096799, -1.295875}}
)

// possible returns a number, or a replacement if the calculation had no result.
//
// Parameters:
//   - v: the number.
//   - other: the replacement.
func possible(v, other float64) float64 {
	if math.IsNaN(v) {
		return other
	}
	return v
}

// xyzToJzazbz changes XYZ to Jzazbz.
//
// Parameters:
//   - p: the color.
//   - luminance: the brightness of white in candelas for each square meter.
func xyzToJzazbz(p pixel, luminance float64) pixel {
	factor := number.Reciprocal(luminance)
	lms := jzToLMS.apply(pixel{x: p.z, y: p.z + float64(jzB*(p.x-p.z)), z: p.x + float64(jzG*(p.y-p.x))})
	lms = lms.each(func(v float64) float64 {
		g := number.Pow(v*factor, jzN)
		return number.Pow((jzC1+float64(jzC2*g))/(1+float64(jzC3*g)), jzP)
	})
	i := (lms.x + lms.y) * 0.5
	di := jzD * i
	// The C program starts the sum with 0.5, which changes the rounding.
	sum := func(row *[3]float64) float64 {
		return float64(float64(0.5+float64(row[0]*lms.x))+float64(row[1]*lms.y)) + float64(row[2]*lms.z)
	}
	return pixel{
		x: possible((di+i)/(di+1)-jzD0, 0),
		y: possible(sum(&jzDifferences[1]), 0.5),
		z: possible(sum(&jzDifferences[2]), 0.5),
	}
}

// jzazbzToXYZ changes Jzazbz to XYZ.
//
// Parameters:
//   - p: the color.
//   - luminance: the brightness of white in candelas for each square meter.
func jzazbzToXYZ(p pixel, luminance float64) pixel {
	g, a, b := p.x+jzD0, p.y-0.5, p.z-0.5
	c := float64(0.138605043271539*a) + float64(0.0580473161561189*b)
	i := g / (1 + float64(jzD*(1-g)))
	lms := pixel{x: i + c, y: i - c, z: float64(i+float64(-0.0960192420263189*a)) + float64(-0.811891896056039*b)}
	lms = lms.each(func(v float64) float64 {
		g := number.Pow(v, 1/float64(jzP))
		return luminance * number.Pow((g-jzC1)/(jzC2+float64(-jzC3*g)), 1/float64(jzN))
	})
	sums := jzFromLMS.apply(lms)
	z := possible(sums.z, 0)
	x := possible(z+(sums.x-z)/jzB, 0)
	return pixel{x: x, y: possible(x+(sums.y-x)/jzG, 0), z: z}
}
