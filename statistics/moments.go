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

// Changed: ported to Go from GetImageMoments in MagickCore/statistic.c in ImageMagick 7.1.2-39.

package statistics

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Moments describes how the light in one channel is distributed around its center. The first index is the power of the horizontal
// distance, and the second index is the power of the vertical distance. Only the powers with a sum of 2 or 3 have values. The moments
// do not depend on the size of the shapes.
type Moments [4][4]float64

// MomentsOf calculates the moments of a channel.
//
// The moments of a symmetric shape are almost 0. Then only the rounding errors remain, and [Moments.Hu] can show them. Thus the function
// adds the samples in the same order as the C program, on one processor.
//
// Parameters:
//   - m: the image.
//   - channel: the position of the channel in a pixel.
func MomentsOf(m *raster.Image, channel int) Moments {
	const unit = 1.0 / raster.Max
	step := len(m.Channels())
	light, column, row := 0.0, 0.0, 0.0
	for y := range m.Height() {
		samples := m.Row(y)[channel:]
		for x := range m.Width() {
			v := unit * float64(samples[x*step])
			light += v
			column += float64(float64(x) * v)
			row += float64(float64(y) * v)
		}
	}
	column *= number.Reciprocal(light)
	row *= number.Reciprocal(light)
	var m11, m20, m02, m21, m12, m30, m03 float64
	for y := range m.Height() {
		samples, dy := m.Row(y)[channel:], float64(y)-row
		for x := range m.Width() {
			v, dx := float64(samples[x*step]), float64(x)-column
			m11 += float64(dx * dy * unit * v)
			m20 += float64(dx * dx * unit * v)
			m02 += float64(dy * dy * unit * v)
			m21 += float64(dx * dx * dy * unit * v)
			m12 += float64(dx * dy * dy * unit * v)
			m30 += float64(dx * dx * dx * unit * v)
			m03 += float64(dy * dy * dy * unit * v)
		}
	}
	second, third := number.Reciprocal(math.Pow(light, 2)), number.Reciprocal(math.Pow(light, 2.5))
	var result Moments
	result[1][1], result[2][0], result[0][2] = m11*second, m20*second, m02*second
	result[2][1], result[1][2], result[3][0], result[0][3] = m21*third, m12*third, m30*third, m03*third
	return result
}

// Hu returns the seven numbers of Hu. They do not change if the shapes move, turn or change their size.
func (m *Moments) Hu() [7]float64 {
	sum, difference := m[2][0]+m[0][2], m[2][0]-m[0][2]
	a, b := m[3][0]-float64(3*m[1][2]), float64(3*m[2][1])-m[0][3]
	c, d := m[3][0]+m[1][2], m[2][1]+m[0][3]
	cc, dd := float64(c*c), float64(d*d)
	return [7]float64{
		sum,
		float64(difference*difference) + float64(4*m[1][1]*m[1][1]),
		float64(a*a) + float64(b*b),
		cc + dd,
		float64(a*c*(cc-float64(3*dd))) + float64(b*d*(float64(3*cc)-dd)),
		float64(difference*(cc-dd)) + float64(4*m[1][1]*c*d),
		float64(b*c*(cc-float64(3*dd))) - float64(a*d*(float64(3*cc)-dd)),
	}
}
