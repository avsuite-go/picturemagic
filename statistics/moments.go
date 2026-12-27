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

// Moments describes how the light in one channel is distributed. The first index is the power of the horizontal distance, and the
// second index is the power of the vertical distance. The moments with a sum of the powers of 2 or 3 use the distances from the center
// of the light. The others use the distances from the first pixel.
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
	result := Moments{{light, row}, {column}}
	column, row = result.Center()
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
	result[1][1], result[2][0], result[0][2] = m11, m20, m02
	result[2][1], result[1][2], result[3][0], result[0][3] = m21, m12, m30, m03
	return result
}

// MeanMoments returns the mean of the moments of several channels.
func MeanMoments(channels []Moments) Moments {
	var mean Moments
	for i := range mean {
		for j := range mean[i] {
			for _, m := range channels {
				mean[i][j] += m[i][j]
			}
			mean[i][j] /= float64(len(channels))
		}
	}
	return mean
}

// Center returns the position of the center of the light.
func (m *Moments) Center() (x, y float64) {
	return m[1][0] * number.Reciprocal(m[0][0]), m[0][1] * number.Reciprocal(m[0][0])
}

// Ellipse is a shape with the same moments as a channel.
type Ellipse struct {
	Major, Minor float64 // One half of the length and one half of the width in pixels.
	Angle        float64 // The direction of the length in degrees.
	Eccentricity float64 // 0 for a circle. The value of a line is 1.
	Intensity    float64 // The mean light in the shape. The value of white is 1.
}

// Ellipse returns the ellipse that has the same moments.
func (m *Moments) Ellipse() Ellipse {
	sum, difference := m[2][0]+m[0][2], m[2][0]-m[0][2]
	root := math.Sqrt(float64(4*m[1][1]*m[1][1]) + float64(difference*difference))
	scale := 2 * number.Reciprocal(m[0][0])
	e := Ellipse{Major: math.Sqrt(scale * (sum + root)), Minor: math.Sqrt(scale * (sum - root))}
	e.Angle = 180 / math.Pi * (math.Atan(2*m[1][1]*number.Reciprocal(difference)) / 2)
	if difference < 0 {
		e.Angle += 90
	} else if m[1][1] < 0 {
		e.Angle += 180
	}
	e.Eccentricity = math.Sqrt(1 - float64(e.Minor*e.Minor*number.Reciprocal(e.Major*e.Major)))
	e.Intensity = m[0][0] * number.Reciprocal(float64(math.Pi*e.Major*e.Minor)+1e-12)
	return e
}

// Hu returns the seven numbers of Hu and one more number of Flusser and Suk. They do not change if the shapes move, turn or change
// their size.
func (m *Moments) Hu() [8]float64 {
	second, third := number.Reciprocal(math.Pow(m[0][0], 2)), number.Reciprocal(math.Pow(m[0][0], 2.5))
	m11, m20, m02 := m[1][1]*second, m[2][0]*second, m[0][2]*second
	m21, m12, m30, m03 := m[2][1]*third, m[1][2]*third, m[3][0]*third, m[0][3]*third
	sum, difference := m20+m02, m20-m02
	a, b := m30-float64(3*m12), float64(3*m21)-m03
	c, d := m30+m12, m21+m03
	cc, dd := float64(c*c), float64(d*d)
	return [8]float64{
		sum,
		float64(difference*difference) + float64(4*m11*m11),
		float64(a*a) + float64(b*b),
		cc + dd,
		float64(a*c*(cc-float64(3*dd))) + float64(b*d*(float64(3*cc)-dd)),
		float64(difference*(cc-dd)) + float64(4*m11*c*d),
		float64(b*c*(cc-float64(3*dd))) - float64(a*d*(float64(3*cc)-dd)),
		float64(m11*(cc-dd)) - float64(difference*c*d),
	}
}
