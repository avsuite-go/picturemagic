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
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Moments describes how the light in one channel is distributed around its center. The first index is the power of the horizontal
// distance, and the second index is the power of the vertical distance. Only the powers with a sum of 2 or 3 have values. The moments
// do not depend on the size of the shapes.
type Moments [4][4]float64

// MomentsOf calculates the moments of a channel.
//
// Parameters:
//   - m: the image.
//   - channel: the position of the channel in a pixel.
func MomentsOf(m *raster.Image, channel int) Moments {
	list := []int{channel}
	l := add(m, list, centers(m, list))
	return l.moments()
}

// light has the total of the light, and the sums of the light with the powers of the distances to the center. The numbers in a name are
// the powers of the horizontal and the vertical distance.
type light struct {
	total                             float64
	m11, m20, m02, m21, m12, m30, m03 float64
}

// centers returns the center of the light in some channels.
//
// Parameters:
//   - m: the image.
//   - channels: the positions of the channels in a pixel.
func centers(m *raster.Image, channels []int) []raster.Point {
	list := make([]raster.Point, len(channels))
	for i, channel := range channels {
		list[i] = center(m, []int{channel})
	}
	return list
}

// center returns the center of the light in all given channels together. Refer to [centers] for the parameters.
func center(m *raster.Image, channels []int) raster.Point {
	step := len(m.Channels())
	light, column, row := 0.0, 0.0, 0.0
	for y := range m.Height() {
		samples := m.Row(y)
		for x := range m.Width() {
			for _, channel := range channels {
				v := unit * float64(samples[x*step+channel])
				light += v
				column += float64(float64(x) * v)
				row += float64(float64(y) * v)
			}
		}
	}
	return raster.Point{X: column * number.Reciprocal(light), Y: row * number.Reciprocal(light)}
}

// add calculates the sums for all given channels together.
//
// The moments of a symmetric shape are almost 0. Then only the rounding errors remain, and [Moments.Hu] can show them. Thus the function
// adds the samples in the same order as the C program, on one processor.
//
// Parameters:
//   - m: the image.
//   - channels: the positions of the channels in a pixel.
//   - centers: the center of each channel.
func add(m *raster.Image, channels []int, centers []raster.Point) light {
	step := len(m.Channels())
	var s light
	for y := range m.Height() {
		samples := m.Row(y)
		for x := range m.Width() {
			for i, channel := range channels {
				v, dx, dy := float64(samples[x*step+channel]), float64(x)-centers[i].X, float64(y)-centers[i].Y
				s.total += unit * v
				s.m11 += float64(dx * dy * unit * v)
				s.m20 += float64(dx * dx * unit * v)
				s.m02 += float64(dy * dy * unit * v)
				s.m21 += float64(dx * dx * dy * unit * v)
				s.m12 += float64(dx * dy * dy * unit * v)
				s.m30 += float64(dx * dx * dx * unit * v)
				s.m03 += float64(dy * dy * dy * unit * v)
			}
		}
	}
	return s
}

// divide divides all sums by a number.
func (s *light) divide(n float64) {
	for _, v := range []*float64{&s.total, &s.m11, &s.m20, &s.m02, &s.m21, &s.m12, &s.m30, &s.m03} {
		*v /= n
	}
}

// moments returns the moments, which do not depend on the total of the light.
func (s *light) moments() Moments {
	second, third := number.Reciprocal(math.Pow(s.total, 2)), number.Reciprocal(math.Pow(s.total, 2.5))
	var result Moments
	result[1][1], result[2][0], result[0][2] = s.m11*second, s.m20*second, s.m02*second
	result[2][1], result[1][2], result[3][0], result[0][3] = s.m21*third, s.m12*third, s.m30*third, s.m03*third
	return result
}

// epsilon prevents a division by a very small number.
const epsilon = 1e-12

// Ellipse describes the light in a channel with an ellipse, and with numbers that do not change if the shapes in the image turn.
type Ellipse struct {
	Center       raster.Point // The center of the light.
	Axes         raster.Point // The length of half of the long axis and of the short axis.
	Angle        float64      // The angle of the long axis, in degrees.
	Eccentricity float64      // The value 0 is a circle.
	Intensity    float64      // The mean light in the ellipse.
	Invariants   [8]float64   // The numbers of [Moments.Hu], and one more number.
}

// Ellipses calculates the ellipse of some channels.
//
// Parameters:
//   - m: the image.
//   - channels: the positions of the channels in a pixel.
//
// The second result is the ellipse of all channels together.
func Ellipses(m *raster.Image, channels []int) (list []Ellipse, all Ellipse) {
	list = make([]Ellipse, len(channels))
	points := centers(m, channels)
	parallel.Tasks(len(channels)+1, func(i int) {
		if i < len(channels) {
			s := add(m, channels[i:i+1], points[i:i+1])
			list[i] = s.ellipse(points[i])
			return
		}
		s := add(m, channels, points)
		s.divide(float64(max(len(channels), 1)))
		all = s.ellipse(center(m, channels))
	})
	return list, all
}

// Dark returns the ellipse of a channel without light.
func Dark() Ellipse {
	var s light
	return s.ellipse(raster.Point{})
}

// ellipse calculates the ellipse and the numbers for the sums.
//
// Parameters:
//   - center: the center of the light.
func (s *light) ellipse(center raster.Point) Ellipse {
	r := Ellipse{Center: center}
	scale := 2 * number.Reciprocal(s.total)
	sum, difference := s.m20+s.m02, s.m20-s.m02
	root := math.Sqrt(float64(4*s.m11*s.m11) + float64(difference*difference))
	r.Axes = raster.Point{X: math.Sqrt(scale * (sum + root)), Y: math.Sqrt(scale * (sum - root))}
	r.Angle = 180 * (0.5 * math.Atan(2*s.m11*number.Reciprocal(difference))) / math.Pi
	switch {
	case difference < 0:
		r.Angle += 90
	case s.m11 < 0:
		r.Angle += 180
	}
	r.Eccentricity = math.Sqrt(1 - float64(r.Axes.Y*r.Axes.Y*number.Reciprocal(r.Axes.X*r.Axes.X)))
	r.Intensity = s.total * number.Reciprocal(float64(math.Pi*r.Axes.X*r.Axes.Y)+epsilon)
	m := s.moments()
	hu := m.Hu()
	copy(r.Invariants[:], hu[:])
	c, d := m[3][0]+m[1][2], m[0][3]+m[2][1]
	r.Invariants[7] = float64(m[1][1]*(float64(c*c)-float64(d*d))) - float64((m[2][0]-m[0][2])*c*d)
	return r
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
