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

// Changed: ported to Go from MagickCore/pixel.c in ImageMagick 7.1.2-39.

package colors

import (
	"math"

	"github.com/avsuite-go/picturemagic/raster"
)

const scale = 1.0 / raster.Max // The factor from a sample to the range 0 to 1.

// curve calculates x to the power n/d with a Chebyshev polynomial for the fraction and a table for the exponent.
type curve struct {
	terms  [9]float64 // The polynomial for a fraction from 0.5 to 1.
	powers []float64  // The powers of 2 to n/d, for the exponents 0 to d-1.
	step   int        // The value n.
}

// The polynomials and the tables are the same as in the C program, thus the results have the same rounding.
var (
	decodeCurve = curve{ // x to the power 7/5
		terms: [9]float64{1.7917488588043277509, 0.82045614371976854984, 0.027694100686325412819, -0.00094244335181762134018,
			0.000064355540911469709545, -5.7224404636060757485e-06, 5.8767669437311184313e-07, -6.6139920053589721168e-08,
			7.9323242696227458163e-09},
		powers: []float64{1, 2.6390158215457883983, 6.9644045063689921093, 1.8379173679952558018e+01, 4.8502930128332728543e+01},
		step:   7,
	}
	encodeCurve = curve{ // x to the power 5/12
		terms: [9]float64{1.1758200232996901923, 0.16665763094889061230, -0.0083154894939042125035, 0.00075187976780420279038,
			-0.000083240178519391795367, 0.000010229209410070008679, -1.3400466409860246e-06, 1.8333422241635376682e-07,
			-2.5878596761348859722e-08},
		powers: []float64{1, 1.3348398541700343678, 1.7817974362806785482, 2.3784142300054420538, 3.1748021039363991669,
			4.2378523774371812394, 5.6568542494923805819, 7.5509945014535482244, 1.0079368399158985525e1, 1.3454342644059433809e1,
			1.7959392772949968275e1, 2.3972913230026907883e1},
		step: 5,
	}
)

// at returns the value of the curve for a number larger than 0.
func (c *curve) at(x float64) float64 {
	fraction, exponent := math.Frexp(x)
	t := float64(4*fraction) - 3
	before, now := 1.0, t
	p := c.terms[0] + float64(c.terms[1]*t)
	for _, term := range c.terms[2:] {
		before, now = now, float64(2*t*now)-before
		p += float64(term * now)
	}
	n := len(c.powers)
	quotient, rest := (exponent-1)/n, (exponent-1)%n
	if rest < 0 {
		quotient, rest = quotient-1, rest+n
	}
	return math.Ldexp(c.powers[rest]*p, c.step*quotient)
}

// Decode changes a sample of SRGB to linear light.
func Decode(sample float64) float64 {
	if sample <= 0.0404482362771076*raster.Max {
		return sample / 12.92
	}
	x := (float64(scale*sample) + 0.055) / 1.055
	return raster.Max * (x * decodeCurve.at(x))
}

// Encode changes a sample with linear light to SRGB.
func Encode(sample float64) float64 {
	if sample <= 0.0031306684425005883*raster.Max {
		return 12.92 * sample
	}
	return raster.Max * (float64(1.055*encodeCurve.at(scale*sample)) - 0.055)
}
