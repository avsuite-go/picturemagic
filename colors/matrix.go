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
	"sync"

	"github.com/avsuite-go/picturemagic/raster"
)

// matrix has three rows. Each row has the factors of the three components.
type matrix [3][3]float64

// apply multiplies the matrix with a color.
func (m *matrix) apply(p pixel) pixel {
	// The conversions prevent fused operations, which give a different result on some processors.
	return pixel{
		x: float64(float64(m[0][0]*p.x)+float64(m[0][1]*p.y)) + float64(m[0][2]*p.z),
		y: float64(float64(m[1][0]*p.x)+float64(m[1][1]*p.y)) + float64(m[1][2]*p.z),
		z: float64(float64(m[2][0]*p.x)+float64(m[2][1]*p.y)) + float64(m[2][2]*p.z),
	}
}

// These matrices change linear light to CIE XYZ, and XYZ to other components.
var (
	srgbToXYZ = matrix{
		{0.4123955889674142161, 0.3575834307637148171, 0.1804926473817015735},
		{0.2125862307855955516, 0.7151703037034108499, 0.07220049864333622685},
		{0.01929721549174694484, 0.1191838645808485318, 0.9504971251315797660},
	}
	xyzToSRGB = matrix{
		{3.240969941904521, -1.537383177570093, -0.498610760293},
		{-0.96924363628087, 1.87596750150772, 0.041555057407175},
		{0.055630079696993, -0.20397695888897, 1.056971514242878},
	}
	xyzToLMS = matrix{{0.7328, 0.4296, -0.1624}, {-0.7036, 1.6975, 0.0061}, {0.0030, 0.0136, 0.9834}}
	lmsToXYZ = matrix{
		{1.096123820835514, -0.278869000218287, 0.182745179382773},
		{0.454369041975359, 0.473533154307412, 0.072097803717229},
		{-0.009627608738429, -0.005698031216113, 1.015325639954543},
	}
)

// screen is a color space with red, green and blue that have other primary colors than SRGB.
type screen struct{ toXYZ, fromXYZ matrix }

// screens has the data of such color spaces. All of them use the curve of SRGB, as in ImageMagick.
var screens = map[raster.Colorspace]*screen{
	raster.Adobe98: {
		toXYZ: matrix{
			{0.57666904291013050, 0.18555823790654630, 0.18822864623499470},
			{0.29734497525053605, 0.62736356625546610, 0.07529145849399788},
			{0.02703136138641234, 0.07068885253582723, 0.99133753683763880},
		},
		fromXYZ: matrix{
			{2.041587903810746500, -0.56500697427885960, -0.34473135077832956},
			{-0.969243636280879500, 1.87596750150772020, 0.04155505740717557},
			{0.013444280632031142, -0.11836239223101838, 1.01517499439120540},
		},
	},
	raster.DisplayP3: {
		toXYZ: matrix{
			{0.4865709486482162, 0.26566769316909306, 0.1982172852343625},
			{0.2289745640697488, 0.69173852183650640, 0.0792869140937450},
			{0, 0.04511338185890264, 1.0439443689009760},
		},
		fromXYZ: matrix{
			{2.49349691194142500, -0.93138361791912390, -0.402710784450716840},
			{-0.82948896956157470, 1.76266406031834630, 0.023624685841943577},
			{0.03584583024378447, -0.07617238926804182, 0.956884524007687200},
		},
	},
	raster.ProPhoto: {
		toXYZ: matrix{
			{0.7977604896723027, 0.13518583717574031, 0.03134934958152480000},
			{0.2880711282292934, 0.71184321781010140, 0.00008565396060525902},
			{0, 0, 0.82510460251046010000},
		},
		fromXYZ: matrix{
			{1.3457989731028281, -0.25558010007997534, -0.05110628506753401},
			{-0.5446224939028347, 1.50823274131327810, 0.02053603239147973},
			{0, 0, 1.21196754563894540},
		},
	},
}

// model returns the calculations.
func (s *screen) model() model {
	return absolute(
		func(p pixel) pixel {
			return s.fromXYZ.apply(p).each(func(v float64) float64 { return scale * Encode(raster.Max*v) })
		},
		func(p pixel) pixel {
			return s.toXYZ.apply(p.each(func(v float64) float64 { return linear(raster.Max * v) }))
		},
	)
}

// video is a color space with a brightness and two color differences. The value 0.5 of a difference is gray.
type video struct{ from, to matrix }

// analog has the data of the color spaces that ImageMagick calculates with real numbers.
var analog = map[raster.Colorspace]*video{
	raster.YCbCr: &ypbpr,
	raster.YPbPr: &ypbpr,
	raster.YDbDr: {
		from: matrix{{0.298839, 0.586811, 0.114350}, {-0.450, -0.883, 1.333}, {-1.333, 1.116, 0.217}},
		to: matrix{
			{1, 9.2303716147657e-05, -0.52591263066186533},
			{1, -0.12913289889050927, 0.26789932820759876},
			{1, 0.66467905997895482, -7.9202543533108e-05},
		},
	},
	raster.YIQ: {
		from: matrix{{0.298839, 0.586811, 0.114350}, {0.595716, -0.274453, -0.321263}, {0.211456, -0.522591, 0.311135}},
		to: matrix{
			{1, 0.9562957197589482261, 0.6210244164652610754},
			{1, -0.2721220993185104464, -0.6473805968256950427},
			{1, -1.1069890167364901945, 1.7046149983646481374},
		},
	},
	raster.YUV: {
		from: matrix{{0.298839, 0.586811, 0.114350}, {-0.147, -0.289, 0.436}, {0.615, -0.515, -0.100}},
		to: matrix{
			{1, -3.945707070708279e-05, 1.1398279671717170825},
			{1, -0.3946101641414141437, -0.5805003156565656797},
			{1, 2.0319996843434342537, -4.813762626262513e-04},
		},
	},
}

// ypbpr has the data of YCbCr and YPbPr.
var ypbpr = video{
	from: matrix{{0.298839, 0.586811, 0.114350}, {-0.1687367, -0.331264, 0.5}, {0.5, -0.418688, -0.081312}},
	to:   rec601Decode,
}

// rec601Decode changes the components of ITU-R BT.601 to red, green and blue.
var rec601Decode = matrix{
	{0.99999999999914679361, -1.2188941887145875e-06, 1.4019995886561440468},
	{0.99999975910502514331, -0.34413567816504303521, -0.71413649331646789076},
	{1.00000124040004623180, 1.77200006607230409200, 2.1453384174593273e-06},
}

// model returns the calculations.
func (v *video) model() model {
	return unit(
		func(p pixel) pixel {
			p = v.from.apply(p).times(scale)
			return pixel{x: p.x, y: p.y + 0.5, z: p.z + 0.5}
		},
		func(p pixel) pixel { return v.to.apply(pixel{x: p.x, y: p.y - 0.5, z: p.z - 0.5}).times(raster.Max) },
	)
}

// integral is a color space that ImageMagick calculates with tables. The samples are thus integers before the calculation, and the
// result cannot be outside of the usual range.
type integral struct{ from, to matrix }

// digital has the data of such color spaces.
var digital = map[raster.Colorspace]*integral{
	raster.OHTA: {
		from: matrix{{0.33333, 0.33334, 0.33333}, {0.5, 0, -0.5}, {-0.25, 0.5, -0.25}},
		to:   matrix{{1, 1, -0.66668}, {1, 0, 1.33333}, {1, -1, -0.66668}},
	},
	raster.Rec601YCbCr: {from: ypbpr.from, to: rec601Decode},
	raster.Rec709YCbCr: {
		from: matrix{{0.212656, 0.715158, 0.072186}, {-0.114572, -0.385428, 0.5}, {0.5, -0.454153, -0.045847}},
		to:   matrix{{1, 0, 1.5748}, {1, -0.187324, -0.468124}, {1, 1.8556, 0}},
	},
}

// plain only rounds the samples to integers. ImageMagick does this if it changes SRGB to SRGB.
var plain = model{encode: roundAll, decode: roundAll}

// roundAll rounds the samples to integers.
func roundAll(p pixel) pixel { return p.each(step) }

// model returns the calculations.
func (d *integral) model() model {
	const middle = 32768
	return model{
		func(p pixel) pixel {
			p = d.from.apply(p.each(step))
			return pixel{x: p.x, y: p.y + middle, z: p.z + middle}.each(clamp)
		},
		func(p pixel) pixel {
			p = p.each(step)
			// The differences are from -0.5 to 0.5 of the full range.
			p.y, p.z = 0.5*(2*p.y-raster.Max), 0.5*(2*p.z-raster.Max)
			return d.to.apply(p).each(clamp)
		},
	}
}

// step rounds a sample to an integer from 0 to 65535. A number that is not possible becomes 0.
func step(v float64) float64 {
	switch {
	case v >= raster.Max:
		return raster.Max
	case v > 0:
		return math.Trunc(float64(float32(v) + 0.5)) // The C program also uses a number with 32 bits here.
	default:
		return 0
	}
}

// clamp limits a number to the usual range of a sample. A number that is not possible becomes 0.
func clamp(v float64) float64 {
	switch {
	case v >= raster.Max:
		return raster.Max
	case v > 0:
		return v
	default:
		return 0
	}
}

// levels returns a function that gives a table with a value for each integer sample. The first call calculates the table.
//
// Parameters:
//   - value: the function that calculates a value.
func levels(value func(i float64) float64) func() []float64 {
	return sync.OnceValue(func() []float64 {
		values := make([]float64, raster.Max+1)
		for i := range values {
			values[i] = store(value(float64(i)))
		}
		return values
	})
}

// These are the data of Photo CD. The C program uses a straight line for dark samples, and another matrix for bright samples.
var (
	yccDark = matrix{
		{0.005382, 0.010566, 0.002052}, {-0.003296, -0.006471, 0.009768}, {0.009410, -0.007880, -0.001530},
	}
	yccBright = matrix{
		{0.298839, 0.586811, 0.114350}, {-0.298839, -0.586811, 0.88600}, {0.70100, -0.586811, -0.114350},
	}
	yccDecode = matrix{{1.3584, 0, 1.8215}, {1.3584, -0.4302726, -0.9271435}, {1.3584, 2.2179, 0}}
)

// These are the samples of gray in the second and third component of Photo CD.
const yccBlue, yccRed = 156 * 257, 137 * 257

// encodeYCC changes SRGB to the components of Photo CD.
func encodeYCC(p pixel) pixel {
	part := func(v float64, column int) pixel {
		v, m := step(v), &yccDark
		if v > math.Floor(0.018*raster.Max) {
			v, m = float64(1.099*v)-0.099, &yccBright
		}
		return pixel{x: m[0][column] * v, y: m[1][column] * v, z: m[2][column] * v}
	}
	r, g, b := part(p.x, 0), part(p.y, 1), part(p.z, 2)
	return pixel{x: r.x + g.x + b.x, y: r.y + g.y + b.y + yccBlue, z: r.z + g.z + b.z + yccRed}.each(clamp)
}

// yccLevels has the brightness for each step of a Photo CD.
var yccLevels = sync.OnceValue(func() *[1389]float64 {
	var levels [1389]float64
	for i := range levels {
		// The C program has a table with six decimals, made from numbers with 32 bits.
		levels[i] = raster.Max * float64(float32(math.Round(float64(float32(float64(i)/1388))*1e6)/1e6))
	}
	return &levels
})

// decodeYCC changes the components of Photo CD to SRGB.
func decodeYCC(p pixel) pixel {
	levels := yccLevels()
	p = p.each(step)
	return yccDecode.apply(pixel{x: p.x, y: p.y - yccBlue, z: p.z - yccRed}).each(func(v float64) float64 {
		v = 1024 * v / raster.Max
		if !(v > 0) {
			return levels[0]
		}
		return levels[int(min(v, 1388)+0.5)]
	})
}
