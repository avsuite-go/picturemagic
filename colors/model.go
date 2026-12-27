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

// model has the two directions of a color space. The components on both sides are samples. The functions in this package make a
// model from smaller parts, thus the color spaces share almost all code.
type model struct {
	encode func(pixel) pixel // From SRGB.
	decode func(pixel) pixel // To SRGB.
}

// newModel returns the calculations for a color space.
//
// Parameters:
//   - space: the color space, but not SRGB.
//   - data: the metadata of the image, with the properties that some spaces use.
//   - o: the settings.
func newModel(space raster.Colorspace, data *raster.Metadata, o Options) model {
	white := o.Illuminant.white()
	switch space {
	case raster.GRAY:
		return model{luma, lumaSum}
	case raster.LinearGRAY:
		return model{func(p pixel) pixel { return luma(p.each(Decode)) }, func(p pixel) pixel { return lumaSum(p.each(Encode)) }}
	case raster.RGB, raster.SCRGB:
		return model{func(p pixel) pixel { return p.each(Decode) }, func(p pixel) pixel { return p.each(Encode) }}
	case raster.CMYK:
		return model{encodeCMYK, decodeCMYK}
	case raster.CMY:
		invert := func(v float64) float64 { return raster.Max * float64(scale*(raster.Max-v)) }
		return model{
			func(p pixel) pixel { return p.each(invert) },
			func(p pixel) pixel {
				return p.each(func(v float64) float64 { return raster.Max * (1 - float64(scale*v)) })
			},
		}
	case raster.Log:
		return film(&data.Properties)
	case raster.OHTA, raster.Rec601YCbCr, raster.Rec709YCbCr:
		return digital[space].model()
	case raster.YCC:
		return model{encodeYCC, decodeYCC}

	case raster.HCL:
		return unit(encodeHCL, decodeHCL)
	case raster.HCLp:
		return unit(encodeHCL, decodeHCLp)
	case raster.HSB:
		return unit(encodeHSB, decodeHSB)
	case raster.HSI:
		return unit(encodeHSI, decodeHSI)
	case raster.HSL:
		return unit(encodeHSL, decodeHSL)
	case raster.HSV:
		return unit(encodeHSV, decodeHSV)
	case raster.HWB:
		return unit(encodeHWB, decodeHWB)

	case raster.YCbCr, raster.YPbPr, raster.YDbDr, raster.YIQ, raster.YUV:
		return analog[space].model()
	case raster.Oklab:
		return unit(encodeOklab, decodeOklab)
	case raster.Oklch:
		return unit(encodeOklch, decodeOklch)

	case raster.Adobe98, raster.DisplayP3, raster.ProPhoto:
		return screens[space].model()
	case raster.LMS, raster.CAT02LMS:
		return absolute(xyzToLMS.apply, lmsToXYZ.apply)
	case raster.XYZ:
		same := func(p pixel) pixel { return p }
		return absolute(same, same)
	case raster.XyY:
		return absolute(xyzToXyY, xyYToXYZ)
	case raster.Lab:
		return absolute(white.toLab, white.fromLab)
	case raster.LCH, raster.LCHab:
		return absolute(white.toLCHab, white.fromLCHab)
	case raster.Luv:
		return absolute(white.toLuv, white.fromLuv)
	case raster.LCHuv:
		return absolute(white.toLCHuv, white.fromLCHuv)
	case raster.Jzazbz:
		luminance := property(&data.Properties, "white-luminance", 10000)
		if luminance <= 0 {
			luminance = 10000
		}
		return absolute(
			func(p pixel) pixel { return xyzToJzazbz(p, luminance) },
			func(p pixel) pixel { return jzazbzToXYZ(p, luminance) },
		)
	default:
		return plain
	}
}

// property returns a property with a number. A text without a number is 0, as in the C program.
//
// Parameters:
//   - properties: the properties of the image.
//   - name: the name of the property.
//   - usual: the result if there is no such property, or if the number is not finite.
func property(properties *raster.Properties, name string, usual float64) float64 {
	text, ok := properties.Get(name)
	v, _ := number.Parse(text)
	if !ok || math.IsInf(v, 0) || math.IsNaN(v) {
		return usual
	}
	return v
}

// unit returns a model for functions with components from 0 to 1. The samples of SRGB keep their range.
//
// Parameters:
//   - encode: the function from SRGB.
//   - decode: the function to SRGB.
func unit(encode, decode func(pixel) pixel) model {
	return model{
		func(p pixel) pixel { return encode(p).times(raster.Max) },
		func(p pixel) pixel { return decode(p.times(scale)) },
	}
}

// absolute returns a model for functions that start from the colors of CIE XYZ.
//
// Parameters:
//   - encode: the function from XYZ. All components are from 0 to 1.
//   - decode: the function to XYZ.
func absolute(encode, decode func(pixel) pixel) model {
	return unit(
		func(p pixel) pixel { return encode(srgbToXYZ.apply(p.each(linear))) },
		func(p pixel) pixel { return xyzToSRGB.apply(decode(p)).times(raster.Max).each(Encode) },
	)
}

// linear changes a sample of SRGB to linear light from 0 to 1.
func linear(v float64) float64 { return scale * Decode(v) }

// reciprocal returns 1/v, but not more than 1e12.
func reciprocal(v float64) float64 {
	const epsilon = 1e-12
	switch {
	case math.Abs(v) >= epsilon || math.IsNaN(v):
		return 1 / v
	case v < 0:
		return -1 / epsilon
	default:
		return 1 / epsilon
	}
}

// luma returns the brightness of a color.
func luma(p pixel) pixel {
	if p.x == p.y && p.y == p.z {
		return p
	}
	return lumaSum(p)
}

// lumaSum is [luma] without the special case for gray. The rounding is then different.
func lumaSum(p pixel) pixel {
	v := float64(float64(0.212656*p.x)+float64(0.715158*p.y)) + float64(0.072186*p.z)
	return pixel{x: v, y: v, z: v}
}

// encodeCMYK changes SRGB to the inks of a printer.
func encodeCMYK(p pixel) pixel {
	light := p.times(scale)
	if isZero(light.x) && isZero(light.y) && isZero(light.z) {
		return pixel{black: raster.Max}
	}
	ink := light.each(func(v float64) float64 { return 1 - v })
	black := smallest(ink.x, ink.y, ink.z)
	factor := reciprocal(1 - black)
	ink = ink.each(func(v float64) float64 { return factor * (v - black) })
	ink.black = black
	return ink.times(raster.Max)
}

// decodeCMYK changes the inks of a printer to SRGB.
func decodeCMYK(p pixel) pixel {
	return p.each(func(v float64) float64 { return raster.Max - (float64(scale*v*(raster.Max-p.black)) + p.black) })
}

// isZero tells if a number is almost 0.
func isZero(v float64) bool { return math.Abs(v) < 1e-12 }

// smallest returns the smallest of three numbers.
func smallest(a, b, c float64) float64 {
	if !(b < c) {
		b = c
	}
	if a < b {
		return a
	}
	return b
}

// largest returns the largest of three numbers.
func largest(a, b, c float64) float64 {
	if !(b > c) {
		b = c
	}
	if a > b {
		return a
	}
	return b
}

// film returns the model for the densities of a film.
//
// Parameters:
//   - properties: the properties of the image, with the settings.
func film(properties *raster.Properties) model {
	const steps = 1024.0
	gamma := property(properties, "film-gamma", 0.6)
	if gamma <= 0 {
		gamma = 0.6
	}
	white := max(0, min(property(properties, "reference-white", 685), steps))
	low := min(max(0, min(property(properties, "reference-black", 95), steps)), white)
	black := math.Pow(10, (low-white)*0.002*reciprocal(gamma))

	// Each table is made on its first use, because a conversion usually needs only one of them.
	encode := table(func(i float64) float64 {
		density := math.Log10(black+float64(i/raster.Max*(1-black))) * reciprocal(0.002*reciprocal(gamma))
		return clamp(raster.Max * (white + density) / steps)
	})
	first, last := math.Trunc(low*raster.Max/steps), math.Trunc(white*raster.Max/steps)
	decode := table(func(i float64) float64 {
		switch {
		case i <= first:
			return 0
		case i >= last:
			return raster.Max
		}
		return raster.Max * reciprocal(1-black) * (math.Pow(10, (steps*i/raster.Max-white)*0.002*reciprocal(gamma)) - black)
	})
	return model{
		func(p pixel) pixel {
			return p.each(func(v float64) float64 { return encode()[int(step(store(Decode(v))))] })
		},
		func(p pixel) pixel {
			return p.each(func(v float64) float64 { return Encode(decode()[int(step(v))]) })
		},
	}
}
