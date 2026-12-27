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

// Changed: ported to Go from MagickCore/colorspace.c and colorspace-private.h in ImageMagick 7.1.2-39.

package colors

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// hues has the functions for the text form of colors with a hue. The components are from 0 to 1, and the results are samples.
var hues = map[string]func(pixel) pixel{
	"hcl": decodeHCL, "hsb": decodeHSB, "hsl": decodeHSL, "hsv": decodeHSV, "hwb": decodeHWB,
}

// sector returns the color for a hue. The color has a component with the full chroma, a component with the value middle, and a
// component with the value 0.
//
// Parameters:
//   - number: the number of the sector of the color circle, from 0 to 5.
//   - chroma, middle: the values of the components.
//   - other: the result for all other numbers.
func sector(number, chroma, middle float64, other pixel) pixel {
	switch number {
	case 0:
		return pixel{x: chroma, y: middle}
	case 1:
		return pixel{x: middle, y: chroma}
	case 2:
		return pixel{y: chroma, z: middle}
	case 3:
		return pixel{y: middle, z: chroma}
	case 4:
		return pixel{x: middle, z: chroma}
	case 5:
		return pixel{x: chroma, z: middle}
	default:
		return other
	}
}

// encodeHCL changes SRGB to hue, chroma and luma.
func encodeHCL(p pixel) pixel {
	top := largest(p.x, p.y, p.z)
	c := top - smallest(p.x, p.y, p.z)
	h := 0.0
	switch {
	case isZero(c):
	case isZero(p.x - top):
		h = math.Mod((p.y-p.z)/c+6, 6)
	case isZero(p.y - top):
		h = (p.z-p.x)/c + 2
	case isZero(p.z - top):
		h = (p.x-p.y)/c + 4
	}
	return pixel{x: h / 6, y: scale * c, z: scale * luma601(p)}
}

// luma601 returns the brightness with the factors of ITU-R BT.601.
func luma601(p pixel) float64 {
	return float64(float64(0.298839*p.x)+float64(0.586811*p.y)) + float64(0.114350*p.z)
}

// chromaColor returns the color without the brightness for HCL and HCLp.
func chromaColor(p pixel) pixel {
	h, c := 6*(p.x-math.Floor(p.x)), p.y
	return sector(math.Floor(h), c, c*(1-math.Abs(math.Mod(h, 2)-1)), pixel{})
}

// decodeHCL changes hue, chroma and luma to SRGB.
func decodeHCL(p pixel) pixel {
	color := chromaColor(p)
	m := p.z - luma601(color)
	return color.each(func(v float64) float64 { return raster.Max * (v + m) })
}

// decodeHCLp changes hue, chroma and luma to SRGB. It decreases the chroma if the color is outside of the range.
func decodeHCLp(p pixel) pixel {
	color, c, light := chromaColor(p), p.y, p.z
	m, z := light-luma601(color), 1.0
	if m < 0 {
		z, m = light/(light-m), 0
	} else if m+c > 1 {
		z = (1 - light) / (m + c - light)
		m = 1 - float64(z*c)
	}
	return color.each(func(v float64) float64 { return raster.Max * (float64(z*v) + m) })
}

// encodeHSB changes SRGB to hue, saturation and brightness.
func encodeHSB(p pixel) pixel {
	low, top := smallest(p.z, p.x, p.y), largest(p.z, p.x, p.y)
	if isZero(top) {
		return pixel{}
	}
	delta := top - low
	result := pixel{y: delta / top, z: scale * top}
	switch {
	case isZero(delta):
		return result
	case isZero(p.x - top):
		result.x = (p.y - p.z) / delta
	case isZero(p.y - top):
		result.x = 2 + (p.z-p.x)/delta
	default:
		result.x = 4 + (p.x-p.y)/delta
	}
	if result.x /= 6; result.x < 0 {
		result.x++
	}
	return result
}

// decodeHSB changes hue, saturation and brightness to SRGB.
func decodeHSB(in pixel) pixel {
	saturation, v := in.y, in.z
	if isZero(saturation) {
		return pixel{x: v, y: v, z: v}.times(raster.Max)
	}
	h := 6 * (in.x - math.Floor(in.x))
	f := h - math.Floor(h)
	p, q, t := v*(1-saturation), v*(1-float64(saturation*f)), v*(1-float64(saturation*(1-f)))
	var result pixel
	switch math.Floor(h) {
	case 1:
		result = pixel{x: q, y: v, z: p}
	case 2:
		result = pixel{x: p, y: v, z: t}
	case 3:
		result = pixel{x: p, y: q, z: v}
	case 4:
		result = pixel{x: t, y: p, z: v}
	case 5:
		result = pixel{x: v, y: p, z: q}
	default:
		result = pixel{x: v, y: t, z: p}
	}
	return result.times(raster.Max)
}

// encodeHSI changes SRGB to hue, saturation and intensity.
func encodeHSI(p pixel) pixel {
	p = p.times(scale)
	intensity := (p.x + p.y + p.z) / 3
	if intensity <= 0 {
		return pixel{z: intensity}
	}
	alpha := 0.5 * (float64(2*p.x) - p.y - p.z)
	beta := 0.8660254037844385 * (p.y - p.z)
	return pixel{x: turn(math.Atan2(beta, alpha)), y: 1 - smallest(p.x, p.y, p.z)/intensity, z: intensity}
}

// turn changes an angle from radians to a part of the circle, from 0 to 1.
func turn(radians float64) float64 {
	v := radians * float64(180/math.Pi) / 360
	if v < 0 {
		v++
	}
	return v
}

// decodeHSI changes hue, saturation and intensity to SRGB.
func decodeHSI(p pixel) pixel {
	h := 360 * p.x
	h -= float64(360 * math.Floor(h/360))
	// Each third of the circle has the same calculation, but the components have other positions.
	switch {
	case h < 120:
		high, rest, low := hsiThird(h, p.y, p.z)
		return pixel{x: high, y: rest, z: low}
	case h < 240:
		high, rest, low := hsiThird(h-120, p.y, p.z)
		return pixel{x: low, y: high, z: rest}
	default:
		high, rest, low := hsiThird(h-240, p.y, p.z)
		return pixel{x: rest, y: low, z: high}
	}
}

// hsiThird returns the three samples of a color in one third of the circle.
//
// Parameters:
//   - h: the angle in degrees, from 0 to 120.
//   - saturation, intensity: the other components.
func hsiThird(h, saturation, intensity float64) (high, rest, low float64) {
	const degree = math.Pi / 180
	low = intensity * (1 - saturation)
	high = intensity * (1 + float64(saturation*math.Cos(h*degree))/math.Cos((60-h)*degree))
	rest = float64(3*intensity) - low - high
	return raster.Max * high, raster.Max * rest, raster.Max * low
}

// circle returns the hue for HSL and HSV.
//
// Parameters:
//   - p: the color, from 0 to 1.
//   - top: the largest component.
//   - c: the difference between the largest and the smallest component. It must be larger than 0.
func circle(p pixel, top, c float64) float64 {
	var h float64
	switch {
	case isZero(top - p.x):
		h = (p.y - p.z) / c
		if p.y < p.z {
			h += 6
		}
	case isZero(top - p.y):
		h = 2 + (p.z-p.x)/c
	default:
		h = 4 + (p.x-p.y)/c
	}
	return h * (60.0 / 360.0)
}

// encodeHSL changes SRGB to hue, saturation and lightness.
func encodeHSL(p pixel) pixel {
	p = p.times(scale)
	top, low := largest(p.x, p.y, p.z), smallest(p.x, p.y, p.z)
	c, light := top-low, (top+low)/2
	if c <= 0 {
		return pixel{z: light}
	}
	double := 2 * light
	if !(light <= 0.5) {
		double = 2 - double
	}
	return pixel{x: circle(p, top, c), y: c * number.Reciprocal(double), z: light}
}

// HSL returns the hue, the saturation and the lightness of a color, from 0 to 1.
//
// Parameters:
//   - red, green, blue: the samples of SRGB, from 0 to [raster.Max].
func HSL(red, green, blue float64) (hue, saturation, lightness float64) {
	p := encodeHSL(pixel{x: red, y: green, z: blue})
	return p.x, p.y, p.z
}

// decodeHSL changes hue, saturation and lightness to SRGB.
func decodeHSL(p pixel) pixel {
	double := 2 * p.z
	if !(p.z <= 0.5) {
		double = 2 - double
	}
	c := double * p.y
	return hueColor(p.x, c, p.z-float64(0.5*c))
}

// encodeHSV changes SRGB to hue, saturation and value.
func encodeHSV(p pixel) pixel {
	p = p.times(scale)
	top := largest(p.x, p.y, p.z)
	c := top - smallest(p.x, p.y, p.z)
	if c <= 0 {
		return pixel{z: top}
	}
	return pixel{x: circle(p, top, c), y: c * number.Reciprocal(top), z: top}
}

// decodeHSV changes hue, saturation and value to SRGB.
func decodeHSV(p pixel) pixel {
	c := p.z * p.y
	return hueColor(p.x, c, p.z-c)
}

// hueColor returns the color for HSL and HSV.
//
// Parameters:
//   - hue: the hue, as a part of the circle.
//   - c: the chroma.
//   - low: the smallest component of the result.
func hueColor(hue, c, low float64) pixel {
	h := hue * 360
	h -= float64(360 * math.Floor(h/360))
	h /= 60
	middle := c * (1 - math.Abs(h-float64(2*math.Floor(h/2))-1))
	color := sector(math.Floor(h), c, middle, pixel{x: c, y: middle})
	return color.each(func(v float64) float64 { return raster.Max * (low + v) })
}

// encodeHWB changes SRGB to hue, whiteness and blackness. The hue of gray is -1.
func encodeHWB(p pixel) pixel {
	w, v := smallest(p.x, p.y, p.z), largest(p.x, p.y, p.z)
	result := pixel{x: -1, y: scale * w, z: 1 - float64(scale*v)}
	if isZero(v - w) {
		return result
	}
	f, start := p.x-p.y, 1.0
	if isZero(p.x - w) {
		f, start = p.y-p.z, 3
	} else if isZero(p.y - w) {
		f, start = p.z-p.x, 5
	}
	result.x = (start - f/(v-w)) / 6
	return result
}

// decodeHWB changes hue, whiteness and blackness to SRGB.
func decodeHWB(p pixel) pixel {
	v, w := 1-p.z, p.y
	if isZero(p.x + 1) {
		return pixel{x: v, y: v, z: v}.times(raster.Max)
	}
	i := math.Floor(6 * p.x)
	f := float64(6*p.x) - i
	if math.Mod(i, 2) != 0 {
		f = 1 - f
	}
	n := w + float64(f*(v-w))
	var result pixel
	switch i {
	case 1:
		result = pixel{x: n, y: v, z: w}
	case 2:
		result = pixel{x: w, y: v, z: n}
	case 3:
		result = pixel{x: w, y: n, z: v}
	case 4:
		result = pixel{x: n, y: w, z: v}
	case 5:
		result = pixel{x: v, y: w, z: n}
	default:
		result = pixel{x: v, y: n, z: w}
	}
	return result.times(raster.Max)
}
