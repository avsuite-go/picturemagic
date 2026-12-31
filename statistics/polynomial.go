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

// Changed: ported to Go from PolynomialImage in MagickCore/statistic.c in ImageMagick 7.1.2-39.

package statistics

import (
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

const unit = 1.0 / raster.Max

// Term changes the samples of an image in [Polynomial]: it calculates the power of a sample from 0 to 1, and multiplies it.
type Term struct{ Factor, Exponent float64 }

// Polynomial calculates one image from the sum of several images. The result has the size of the largest image. It has the channels and the
// metadata of the first image that has the most channels.
//
// Parameters:
//   - layers: one or more images. They do not change.
//   - terms: the calculation for each image. If the number of images and the number of terms are different, the others have no effect.
//
// The second result is the position of the image that gives the channels and the metadata.
func Polynomial(layers []Layer, terms []Term) (*raster.Image, int, error) {
	c, err := newCanvas(layers)
	if err != nil {
		return nil, 0, err
	}
	result, selection := c.result, layers[c.base].FilterOptions.Channels
	offsets, count := result.Offsets(selection), min(len(layers), len(terms))
	parallel.Rows(result.Height(), func(y, end int) {
		step := len(result.Channels())
		sums, row := make([]float64, result.Width()*step), []float32(nil)
		for ; y < end; y++ {
			clear(sums)
			for i, t := range terms[:count] {
				m := c.views[i].Image()
				n := len(m.Channels())
				row = append(row[:0], make([]float32, result.Width()*n)...)
				c.views[i].Read(row, 0, y)
				for j, channel := range m.Channels() {
					if j >= step || !m.Changes(layers[i].FilterOptions.Channels, channel) || !has(result, channel) || !result.Changes(selection, channel) {
						continue
					}
					// As in the C program, the position of the channel in the pixel selects the sum, and not its name.
					for x := range result.Width() {
						sums[x*step+j] += float64(t.Factor * number.Pow(unit*float64(row[x*n+j]), t.Exponent))
					}
				}
			}
			out := result.Row(y)
			for _, i := range offsets {
				for x := i; x < len(out); x += step {
					out[x] = raster.Sample(raster.Max * sums[x])
				}
			}
		}
	})
	return result, c.base, nil
}

// has tells if an image has a channel. A gray image has red, green and blue, which are the same.
func has(m *raster.Image, c raster.Channel) bool {
	return m.Has(c) || m.Space.IsGray() && c < raster.Black
}

// canvas is the empty result of a calculation with several images.
type canvas struct {
	views  []*transform.View
	result *raster.Image
	base   int // The position of the image that gives the channels and the metadata.
}

// newCanvas makes a [canvas] for some images.
func newCanvas(layers []Layer) (*canvas, error) {
	c, width, height := &canvas{views: make([]*transform.View, len(layers))}, 0, 0
	for i, l := range layers {
		view, err := transform.NewView(l.Image, l.Virtual)
		if err != nil {
			return nil, err
		}
		c.views[i] = view
		width, height = max(width, l.Width()), max(height, l.Height())
		if len(view.Image().Channels()) > len(c.views[c.base].Image().Channels()) {
			c.base = i
		}
	}
	result, err := transform.NewScaled(c.views[c.base].Image(), width, height)
	if err != nil {
		return nil, err
	}
	result.Type, c.result = raster.TypeUnknown, result
	return c, nil
}
