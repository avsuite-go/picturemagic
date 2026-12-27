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

// Changed: ported to Go from AdaptiveBlurImage and AdaptiveSharpenImage in MagickCore/effect.c in ImageMagick 7.1.2-39.

package effects

import (
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/morphology"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// AdaptiveBlur blurs the image more near its edges than in the other areas.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius, sigma: the size of the area and the standard deviation. Refer to [morphology.Blur].
//   - o: the settings.
func AdaptiveBlur(m *raster.Image, radius, sigma float64, o Options) (*raster.Image, error) {
	return adapt(m, radius, sigma, o, false)
}

// AdaptiveSharpen sharpens the image more near its edges than in the other areas.
//
// Parameters:
//   - m: the image. It does not change.
//   - radius, sigma: the size of the area and the standard deviation. Refer to [morphology.Blur].
//   - o: the settings.
func AdaptiveSharpen(m *raster.Image, radius, sigma float64, o Options) (*raster.Image, error) {
	return adapt(m, radius, sigma, o, true)
}

// adapt gives each pixel the average of an area. The brightness of the edges gives the size of the area.
//
// Parameters:
//   - m, radius, sigma, o: refer to [AdaptiveBlur].
//   - sharpen: the function sharpens the image and does not blur it.
func adapt(m *raster.Image, radius, sigma float64, o Options, sharpen bool) (*raster.Image, error) {
	if math.Abs(sigma) < epsilon {
		return m, nil
	}
	edges, err := morphology.Edge(m, radius, o.around())
	if err != nil {
		return nil, err
	}
	if edges, err = morphology.Blur(colors.AutoLevel(edges, o.Channels), radius, sigma, o.around()); err != nil {
		return nil, err
	}
	edges = colors.AutoLevel(edges, o.Channels)
	meter := colors.Meter(edges)
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	width := squareWidth(radius, sigma)
	squares := make([]square, width/2+1)
	for i := range squares {
		squares[i] = newSquare(i, sigma, sharpen)
	}
	m = view.Image()
	result, n, half := m.Clone(), len(m.Channels()), width/2
	parallel.Rows(m.Height(), func(y, end int) {
		window, sums := view.Window(-half, m.Width()+2*half, width), newAverage(m, 1, o.Channels)
		for ; y < end; y++ {
			rows, light, out := window.Rows(y-half), edges.Row(y), result.Row(y)
			for x := range m.Width() {
				// The C program calculates an even number of pixels to remove from the width of the area.
				less := int(math.Ceil(float64(width)*(1-float64(unit*meter(light[x*len(edges.Channels()):]))) - 0.5))
				s := &squares[half-min(max(less, 0), width)/2]
				sums.reset()
				weights := s.weights
				for _, row := range rows[half-s.half : half+s.half+1] {
					first := x + half - s.half
					for i, weight := range weights[:2*s.half+1] {
						sums.add(row[(first+i)*n:(first+i+1)*n], weight)
					}
					weights = weights[2*s.half+1:]
				}
				sums.store(out[x*n:(x+1)*n], s.total)
			}
		}
	})
	return result, nil
}

// square has the weights for a square area around a pixel.
type square struct {
	half    int       // The number of pixels on each side of the pixel in the center.
	weights []float64 // The weights of the rows, one after the other.
	total   float64   // The sum of the weights.
}

// newSquare calculates the weights.
//
// Parameters:
//   - half: the number of pixels on each side of the pixel in the center.
//   - sigma: the standard deviation.
//   - sharpen: the weights sharpen the image and do not blur it.
func newSquare(half int, sigma float64, sharpen bool) square {
	s, sign, sum := square{half: half}, 1.0, 0.0
	if sharpen {
		sign = -1
	}
	for v := -half; v <= half; v++ {
		for u := -half; u <= half; u++ {
			weight := sign * number.Exp(-float64(u*u+v*v)/(2*sigma*sigma)) / (2 * math.Pi * sigma * sigma)
			s.weights, sum = append(s.weights, weight), sum+weight
		}
	}
	center := &s.weights[len(s.weights)/2]
	switch {
	case sigma < epsilon:
		*center = 1
	case sharpen:
		*center = -2 * sum
	default:
		*center += 1 - sum
	}
	for _, weight := range s.weights {
		s.total += weight
	}
	return s
}
