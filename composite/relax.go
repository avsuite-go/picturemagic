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

// Changed: ported to Go from MagickCore/composite.c in ImageMagick 7.1.2-39.

package composite

import (
	"math"

	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// relaxer has the steps of [SaliencyBlend] and [SeamlessBlend]. The two methods find colors that have small differences to their
// neighbors, but are fixed at the edge of the source. They start with the mean color, and then calculate the mean of the four
// neighbors of each pixel many times.
type relaxer struct {
	selected raster.Selection       // The channels that change.
	virtual  transform.VirtualPixel // The method for the neighbors outside of the image.
}

// relax makes the image that [SaliencyBlend] and [SeamlessBlend] put on the canvas with [Over]. If this image has no black, the
// function also removes it from the settings.
//
// Parameters:
//   - canvas, source, method: refer to [Draw].
//   - o: the settings with a position on the canvas. The arguments are the largest number of steps, and the change of a
//     step that is sufficiently small.
func relax(canvas, source *raster.Image, method Method, o *Options) (*raster.Image, error) {
	steps, limit := 400.0, 0.0002
	if args, flags := geometry.Parse(o.Args); o.Args != "" {
		steps = args.Rho
		if flags.Has(geometry.HasHeight) {
			limit = args.Sigma
		}
	}
	r := relaxer{selected: o.Channels, virtual: o.Virtual}
	area, err := transform.Crop(canvas, source.Width(), source.Height(), o.X, o.Y)
	if err != nil {
		return nil, err
	}
	var guide *raster.Image // The differences between the neighbors that the result must have. If nil, they are 0.
	if method == SaliencyBlend {
		if guide, err = r.divergence(area, source); err != nil {
			return nil, err
		}
	} else {
		area = r.add(area, source, 1, -1)
	}
	result := r.start(area, source)
	border, err := border(area, source)
	if err != nil {
		return nil, err
	}
	free := Options{Channels: o.Channels, NoClamp: true}
	for i := 0; float64(i) < steps; i++ {
		next, err := r.convolve(result, []neighbor{{0, -1, 0.25}, {-1, 0, 0.25}, {1, 0, 0.25}, {0, 1, 0.25}})
		if err != nil {
			return nil, err
		}
		if guide != nil {
			next = r.add(next, guide, 1, -1)
		}
		drawOver(next, border, &free)
		change := r.change(next, result)
		result = next
		if change < limit {
			break
		}
	}
	if method == SeamlessBlend {
		if result, err = r.resize(result, source.Width(), source.Height()); err != nil {
			return nil, err
		}
		result = r.add(source, result, 1, 1)
	}
	if canvas.Has(raster.Black) && !result.Has(raster.Black) { // Then the black of the canvas does not change.
		kept := []raster.Channel{raster.Index} // This one has no effect, but an empty selection has all channels.
		for _, c := range []raster.Channel{raster.Red, raster.Green, raster.Blue, raster.Alpha} {
			if o.Channels.Has(c) {
				kept = append(kept, c)
			}
		}
		o.Channels = raster.Select(kept...)
	}
	return result, nil
}

// resize returns an image with a different size. The virtual pixels fill the new area at the right and below.
//
// Parameters:
//   - m: the image.
//   - width, height: the new size in pixels.
func (r relaxer) resize(m *raster.Image, width, height int) (*raster.Image, error) {
	if m.Width() == width && m.Height() == height {
		return m, nil
	}
	view, err := transform.NewView(m, r.virtual)
	if err != nil {
		return nil, err
	}
	result, err := view.Image().NewLike(width, height)
	if err != nil {
		return nil, err
	}
	for y := range height {
		view.Read(result.Row(y), 0, y)
	}
	return result, nil
}

// start makes the first image: the mean color where the source is, and the unchanged image at the other positions.
//
// Parameters:
//   - m: the image.
//   - source: the image that selects the pixels with its alpha values.
func (r relaxer) start(m, source *raster.Image) *raster.Image {
	n := len(m.Channels())
	mean := make([]float64, n)
	for i, v := range m.Pix {
		mean[i%n] += float64(unit * float64(v))
	}
	for i, v := range mean {
		mean[i] = raster.Max * v / float64(m.Width()) / float64(m.Height())
	}
	return combine(m, source, func(dst, _, src []float32) {
		if visible(source, src) {
			for i, v := range mean {
				dst[i] = float32(v)
			}
		}
	})
}

// border returns the pixels that do not change. It is transparent where the source is.
//
// Parameters:
//   - m, source: refer to [relaxer.start].
func border(m, source *raster.Image) (*raster.Image, error) {
	m, err := m.Direct(true, false)
	if err != nil {
		return nil, err
	}
	alpha := m.Offset(raster.Alpha)
	return combine(m, source, func(dst, _, src []float32) {
		dst[alpha] = raster.Max
		if visible(source, src) {
			dst[alpha] = 0
		}
	}), nil
}

// visible tells if a pixel is not transparent.
//
// Parameters:
//   - m: the image.
//   - p: the pixel.
func visible(m *raster.Image, p []float32) bool {
	alpha := m.Offset(raster.Alpha)
	return alpha < 0 || math.Abs(float64(p[alpha])) >= epsilon
}

// combine makes an image from the pixels of two images. The second image must not be smaller than the first one.
//
// Parameters:
//   - a, b: the images.
//   - f: calculates one pixel. At the start, the first argument is the same as the pixel of a.
func combine(a, b *raster.Image, f func(dst, a, b []float32)) *raster.Image {
	result := a.Clone()
	n, size := len(a.Channels()), len(b.Channels())
	parallel.Rows(a.Height(), func(first, end int) {
		for y := first; y < end; y++ {
			dst, p, q := result.Row(y), a.Row(y), b.Row(y)
			for ; len(dst) >= n; dst, p, q = dst[n:], p[n:], q[size:] {
				f(dst[:n], p[:n], q[:size])
			}
		}
	})
	return result
}

// pairs returns the positions of the channels that change and that both images have. The positions are for the first image, and then
// for the second one.
//
// Parameters:
//   - a, b: the images.
func (r relaxer) pairs(a, b *raster.Image) (list [][2]int) {
	offsets := offsets(b)
	for i, c := range a.Channels() {
		if r.selected.Has(c) && offsets[c] >= 0 {
			list = append(list, [2]int{i, offsets[c]})
		}
	}
	return list
}

// add returns factor·(a+sign·b).
func (r relaxer) add(a, b *raster.Image, factor, sign float64) *raster.Image {
	pairs := r.pairs(a, b)
	return combine(a, b, func(dst, p, q []float32) {
		for _, i := range pairs {
			dst[i[0]] = float32(factor * (float64(p[i[0]]) + float64(sign*float64(q[i[1]]))))
		}
	})
}

// change returns the root of the mean square of the differences between two images with the same channels.
func (r relaxer) change(a, b *raster.Image) float64 {
	alpha, n := a.Offset(raster.Alpha), len(a.Channels())
	pairs := r.pairs(a, b)
	rows := make([]float64, a.Height()) // Separate sums, so that the result does not depend on the number of processors.
	parallel.Rows(a.Height(), func(first, end int) {
		for y := first; y < end; y++ {
			sum := 0.0
			for p, q := a.Row(y), b.Row(y); len(p) >= n; p, q = p[n:], q[n:] {
				sa, da := 1.0, 1.0
				if alpha >= 0 {
					sa, da = unit*float64(p[alpha]), unit*float64(q[alpha])
				}
				for _, i := range pairs {
					d := unit * (float64(sa*float64(p[i[0]])) - float64(da*float64(q[i[0]])))
					if i[0] == alpha {
						d = unit * (float64(p[alpha]) - float64(q[alpha]))
					}
					sum += float64(d * d)
				}
			}
			rows[y] = sum
		}
	})
	sum := 0.0
	for _, v := range rows {
		sum += v
	}
	return math.Sqrt(number.Reciprocal(float64(a.Width()*a.Height())) * sum / float64(max(len(pairs), 1)))
}

// neighbor is a pixel near a different pixel, with its weight.
type neighbor struct {
	x, y   int
	weight float64
}

// These are the neighbors for the slope of an image in the two directions.
var (
	slopeX = []neighbor{{-1, 0, 0.5}, {1, 0, -0.5}}
	slopeY = []neighbor{{0, -1, 0.5}, {0, 1, -0.5}}
)

// convolve calculates the sum of some neighbors for each pixel. The alpha value of a neighbor is a part of its weight.
//
// Parameters:
//   - m: the image.
//   - neighbors: the neighbors. They must be adjacent to the pixel.
func (r relaxer) convolve(m *raster.Image, neighbors []neighbor) (*raster.Image, error) {
	view, err := transform.NewView(m, r.virtual)
	if err != nil {
		return nil, err
	}
	m = view.Image()
	result, err := m.NewLike(m.Width(), m.Height())
	if err != nil {
		return nil, err
	}
	alpha, n := m.Offset(raster.Alpha), len(m.Channels())
	selected := r.pairs(m, m)
	copies := len(selected) < n
	parallel.Rows(m.Height(), func(first, end int) {
		window := view.Window(-1, m.Width()+2, 3)
		for y := first; y < end; y++ {
			rows, dst := window.Rows(y-1), result.Row(y)
			if copies {
				copy(dst, m.Row(y))
			}
			for x := range m.Width() {
				var sums [raster.Alpha + 1]float64
				gamma := 0.0
				for _, near := range neighbors {
					p := rows[near.y+1][(x+near.x+1)*n:][:n]
					weight := near.weight
					if alpha >= 0 {
						sums[alpha] += float64(weight * float64(p[alpha]))
						weight *= unit * float64(p[alpha])
					}
					gamma += weight
					for i, v := range p {
						if i != alpha {
							sums[i] += float64(weight * float64(v))
						}
					}
				}
				scale := 1.0
				if alpha >= 0 && math.Abs(gamma) >= epsilon {
					scale = number.Reciprocal(gamma)
				}
				for _, i := range selected {
					v := sums[i[0]]
					if i[0] != alpha {
						v *= scale
					}
					dst[x*n+i[0]] = float32(v)
				}
			}
		}
	})
	return result, nil
}

// slopes has the slope of an image in the two directions, and its length.
type slopes struct{ x, y, length *raster.Image }

// slopes calculates the slopes of an image. It ignores the alpha channel.
//
// Parameters:
//   - m: the image.
func (r relaxer) slopes(m *raster.Image) (s slopes, err error) {
	opaque, err := raster.New(m.Width(), m.Height(), m.Space)
	if err != nil {
		return s, err
	}
	n, size := len(opaque.Channels()), len(m.Channels())
	for i := range m.Width() * m.Height() {
		copy(opaque.Pix[i*n:(i+1)*n], m.Pix[i*size:])
	}
	if s.x, err = r.convolve(opaque, slopeX); err != nil {
		return s, err
	}
	if s.y, err = r.convolve(opaque, slopeY); err != nil {
		return s, err
	}
	pairs := r.pairs(s.x, s.y)
	s.length = combine(s.x, s.y, func(dst, x, y []float32) {
		for _, i := range pairs {
			dst[i[0]] = float32(math.Hypot(float64(x[i[0]]), float64(y[i[1]])))
		}
	})
	return s, nil
}

// divergence returns the sum of the second derivatives of the image with the stronger edges, divided by 4.
//
// Parameters:
//   - a, b: the images. The function ignores their alpha channels.
func (r relaxer) divergence(a, b *raster.Image) (*raster.Image, error) {
	first, err := r.slopes(a)
	if err != nil {
		return nil, err
	}
	second, err := r.slopes(b)
	if err != nil {
		return nil, err
	}
	x, err := r.convolve(r.steeper(first, second, first.x, second.x), slopeX)
	if err != nil {
		return nil, err
	}
	y, err := r.convolve(r.steeper(first, second, first.y, second.y), slopeY)
	if err != nil {
		return nil, err
	}
	return r.add(x, y, 0.25, 1), nil
}

// steeper selects the samples of one direction from the image with the longer slope.
//
// Parameters:
//   - a, b: the slopes of the images.
//   - fromA, fromB: the slopes in the direction.
func (r relaxer) steeper(a, b slopes, fromA, fromB *raster.Image) *raster.Image {
	result, pairs := a.length.Clone(), r.pairs(a.length, b.length)
	n, size := len(fromA.Channels()), len(fromB.Channels())
	parallel.Rows(result.Height(), func(first, end int) {
		for y := first; y < end; y++ {
			dst, lengthA, lengthB, p, q := result.Row(y), a.length.Row(y), b.length.Row(y), fromA.Row(y), fromB.Row(y)
			for x := range result.Width() {
				for _, i := range pairs {
					i, j := x*n+i[0], x*size+i[1]
					if dst[i] = q[j]; lengthA[i] > lengthB[j] {
						dst[i] = p[i]
					}
				}
			}
		}
	})
	return result
}
