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

// Changed: ported to Go from filters/analyze.c in ImageMagick 7.1.2-39.

package statistics

import (
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Shape describes how the values of an image are spread. The values are from 0 to [raster.Max].
type Shape struct {
	Mean, Deviation, Kurtosis, Skewness float64
}

// powers has the sums of the first four powers of the values.
type powers [4]float64

// add adds the powers of one value.
func (s *powers) add(v float64) {
	power := v
	for i := range s {
		s[i] += power
		power *= v
	}
}

// merge adds other sums.
func (s *powers) merge(other powers) {
	for i, v := range other {
		s[i] += v
	}
}

// shape calculates the result from the sums.
//
// Parameters:
//   - count: the number of values.
func (s powers) shape(count float64) Shape {
	mean, two, three, four := s[0]/count, s[1]/count, s[2]/count, s[3]/count
	square := float64(mean * mean)
	r := Shape{Mean: mean, Deviation: math.Sqrt(two - square)}
	if math.Abs(r.Deviation) < 1e-12 {
		return r
	}
	variance := float64(r.Deviation * r.Deviation)
	r.Kurtosis = (four-float64(4*mean*three)+float64(6*square*two)-float64(3*square*square))/float64(variance*variance) - 3
	r.Skewness = (three - float64(3*mean*two) + float64(2*square*mean)) / float64(variance*r.Deviation)
	return r
}

// Analyze measures the brightness and the saturation of the pixels. It uses the samples as SRGB.
//
// Parameters:
//   - m: the image.
func Analyze(m *raster.Image) (brightness, saturation Shape) {
	red, green, blue := m.ColorOffsets()
	step := len(m.Channels())
	rows := make([]struct{ light, color powers }, m.Height())
	parallel.Rows(len(rows), func(from, to int) {
		for y := from; y < to; y++ {
			samples, row := m.Row(y), &rows[y]
			for ; len(samples) > 0; samples = samples[step:] {
				_, s, l := colors.HSL(float64(samples[red]), float64(samples[green]), float64(samples[blue]))
				row.light.add(l * raster.Max)
				row.color.add(s * raster.Max)
			}
		}
	})
	var light, color powers
	for _, row := range rows {
		light.merge(row.light)
		color.merge(row.color)
	}
	count := float64(m.Width()) * float64(m.Height())
	return light.shape(count), color.shape(count)
}
