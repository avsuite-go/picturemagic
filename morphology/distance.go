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

// Changed: ported to Go from MorphologyPrimitive and MorphologyPrimitiveDirect in MagickCore/morphology.c in ImageMagick 7.1.2-39.

package morphology

import (
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// distanceStep adds the values of the kernel to the samples in the area, and finds the smallest sum. The result is not more than the
// sample itself.
func distanceStep(p *pass) func() worker {
	cells := p.cells(true, all)
	return func() worker {
		rows := p.numbers()
		sums := make([]float64, p.in.Width()*p.n)
		return p.eachRow(func(y int, out []float32) {
			for i, v := range p.in.Row(y) {
				sums[i] = float64(v)
			}
			for _, c := range cells {
				lowerSum(sums, find(p, rows, y, c, p.n), c.value)
			}
			for i, v := range sums {
				out[i] = sample(v)
			}
		})
	}
}

// all selects each value of a kernel.
func all(float64) bool { return true }

// lowerSum calculates out = min(out, from+v).
func lowerSum(out, from []float64, v float64) {
	from = from[:len(out)]
	for i, s := range from {
		out[i] = min(out[i], s+v)
	}
}

// measureDistance calculates the distance from each pixel to the nearest black pixel. It goes down through the image, and then up. Each row uses
// the results of the rows before it, thus the function cannot use more than one goroutine.
//
// Parameters:
//   - m: the image. It does not change.
//   - k: the kernel. Its values are the distances from the pixel in the center to the others.
//   - keepAlpha: the result has the alpha channel of the image.
//   - o: the settings.
func measureDistance(m *raster.Image, k *Kernel, keepAlpha bool, o *Options) (*raster.Image, error) {
	view, err := transform.NewView(m, o.Virtual)
	if err != nil {
		return nil, err
	}
	out := view.Image().Clone()
	if view, err = transform.NewView(out, o.Virtual); err != nil {
		return nil, err
	}
	s := &sweep{pass: pass{in: out, view: view, kernel: k, n: len(out.Channels())}, channels: out.Offsets(o.Channels)}
	s.width = out.Width() + k.Width - 1
	s.rows, s.sums = s.numbers(), make([]float64, out.Width()*s.n)
	cells := s.cells(true, all)
	var above, below []cell
	for _, c := range cells {
		if c.y <= 0 {
			above = append(above, c)
		}
		if c.y >= 0 {
			below = append(below, c)
		}
	}
	for y := range out.Height() {
		s.row(y, above, 1)
	}
	for y := out.Height() - 1; y >= 0; y-- {
		s.row(y, below, -1)
	}
	if keepAlpha { // If the image has no alpha channel, its brightness becomes the alpha channel.
		// ImageMagick makes the image opaque if alpha is not the opacity of the colors, or if the user did not select it.
		if out.Has(raster.Alpha) && (out.AlphaMode != raster.AlphaBlend || !o.Channels.Has(raster.Alpha)) {
			out.Map(raster.Select(raster.Alpha), func(float32) float32 { return raster.Max })
		}
		out.AlphaMode = raster.AlphaBlend
		out, err = composite.Draw(out, m, composite.CopyAlpha, composite.Options{Area: composite.SourceArea, Channels: o.Channels})
		if err != nil {
			return nil, err
		}
		out.AlphaMode = raster.AlphaCopy
	}
	return out, nil
}

// sweep changes an image one pixel after the other.
type sweep struct {
	pass
	channels []int // The positions of the channels that change.
	rows     *feed[float64]
	sums     []float64
}

// row calculates one row.
//
// Parameters:
//   - y: the number of the row.
//   - cells: the values of the kernel for the row, and for the rows that the function changed before.
//   - step: the direction in the row, 1 or -1.
func (s *sweep) row(y int, cells []cell, step int) {
	fill(s.sums, raster.Max)
	s.rows.forget()  // The pixels outside of the image can be copies of pixels that changed.
	var ready []cell // The pixels in the same row that already have their new values.
	for _, c := range cells {
		lowerSum(s.sums, find(&s.pass, s.rows, y, c, s.n), c.value)
		if c.y == 0 && c.x*step < 0 {
			ready = append(ready, c)
		}
	}
	width, out := s.in.Width(), s.in.Row(y)
	first := 0
	if step < 0 {
		first = width - 1
	}
	for x := first; uint(x) < uint(width); x += step {
		for _, i := range s.channels {
			v := s.sums[x*s.n+i]
			for _, c := range ready {
				if from := x + c.x; uint(from) < uint(width) {
					v = min(v, float64(out[from*s.n+i])+c.value)
				}
			}
			out[x*s.n+i] = sample(v)
		}
	}
}
