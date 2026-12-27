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

// Changed: ported to Go from MorphologyPrimitive in MagickCore/morphology.c in ImageMagick 7.1.2-39.

package morphology

import (
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// primitive prepares one pass over the image. The result is a function that makes a worker. Each goroutine uses its own worker, thus a
// worker can have its own memory.
type primitive func(p *pass) func() worker

// worker calculates some rows of the result. The parameters are the first row, and the row after the last one. A worker can also write to
// the channels that are not selected, because the pass copies them later.
type worker func(from, to int)

// pass is one calculation of a new image from an image and a kernel.
type pass struct {
	in, out *raster.Image
	view    *transform.View // The pixels of the image and those outside of it.
	kernel  *Kernel
	o       *Options

	n     int // The number of samples in a pixel.
	left  int // The first column that the kernel needs.
	above int // The first row that the kernel needs for the row 0.
	width int // The number of pixels in a row that the kernel needs.
}

// cell is a value of a kernel that a calculation uses.
type cell struct {
	x, y  int // The distance from the pixel.
	value float64
}

// step makes a new image with one primitive. The second result tells if the new image is different. If no more iterations are possible,
// the result can be true for an equal image.
//
// Parameters:
//   - m: the image.
//   - run: the calculation.
//   - k: the kernel.
func (e *engine) step(m *raster.Image, run primitive, k *Kernel) (*raster.Image, bool, error) {
	view, err := transform.NewView(m, e.o.Virtual)
	if err != nil {
		return nil, false, err
	}
	m = view.Image()
	out, before := e.spare, e.spare
	if e.spare = nil; out == nil || out == m || e.original.WriteMask != nil {
		if out, err = m.NewLike(m.Width(), m.Height()); err != nil {
			return nil, false, err
		}
	}
	p := &pass{in: m, out: out, view: view, kernel: k, o: e.o, n: len(m.Channels())}
	p.width = m.Width() + k.Width - 1
	var fixed []int
	for i, channel := range m.Channels() {
		if !m.Changes(e.o.Channels, channel) {
			fixed = append(fixed, i)
		}
	}
	var changed atomic.Bool
	factory := run(p)
	workers := sync.Pool{New: func() any { return factory() }}
	parallel.Rows(m.Height(), func(from, to int) {
		work := workers.Get().(worker)
		work(from, to)
		workers.Put(work)
		for y := from; y < to; y++ {
			in, out := p.in.Row(y), p.out.Row(y)
			for _, c := range fixed {
				for i := c; i < len(in); i += p.n {
					out[i] = in[i]
				}
			}
			if !changed.Load() && !slices.Equal(in, out) {
				changed.Store(true)
			}
		}
	})
	if before == nil {
		before = e.original
	}
	// ImageMagick writes to an old image, which is the original or the result of an earlier step. The mask thus shows this image.
	out, err = out.Protect(before.SetMasks(e.original.ReadMask, e.original.WriteMask), e.o.Channels)
	return out, changed.Load(), err
}

// cells returns the values of the kernel in the order of the calculation, and sets the area that the kernel needs.
//
// Parameters:
//   - turned: turn the kernel by 180 degrees. This is necessary for a convolution.
//   - keep: a function that selects the values. No value is NaN.
func (p *pass) cells(turned bool, keep func(float64) bool) []cell {
	k := p.kernel
	list := k.cells(turned, keep)
	p.left, p.above = -k.X, -k.Y
	if turned {
		p.left, p.above = k.X+1-k.Width, k.Y+1-k.Height
	}
	return list
}

// cells returns the values of a kernel. Refer to [pass.cells].
func (k *Kernel) cells(turned bool, keep func(float64) bool) []cell {
	var list []cell
	for i, v := range k.Values {
		if v == v && keep(v) {
			list = append(list, cell{i%k.Width - k.X, i/k.Width - k.Y, v})
		}
	}
	if turned {
		slices.Reverse(list)
		for i := range list {
			list[i].x, list[i].y = -list[i].x, -list[i].y
		}
	}
	return list
}

// eachRow makes a worker from a function that calculates one row.
//
// Parameters:
//   - calculate: the function. It gets the number of the row, and the samples of the result.
func (p *pass) eachRow(calculate func(y int, out []float32)) worker {
	return func(from, to int) {
		for y := from; y < to; y++ {
			calculate(y, p.out.Row(y))
		}
	}
}

// feed keeps the rows that the kernel needs for one row of the result. Thus each row occurs only once in the preparation.
type feed[T any] struct {
	rows [][]T
	y    []int // The number of the image row in each row.
	load func(row []T, y int)
}

// newFeed makes a [feed].
//
// Parameters:
//   - height: the number of adjacent rows that the kernel needs.
//   - length: the number of values in a row.
//   - load: the function that prepares a row. It gets the memory and the number of the row, which can be outside of the image.
func newFeed[T any](height, length int, load func(row []T, y int)) *feed[T] {
	f := &feed[T]{make([][]T, height), make([]int, height), load}
	values := make([]T, height*length)
	for i := range f.rows {
		f.rows[i] = values[i*length : (i+1)*length : (i+1)*length]
	}
	f.forget()
	return f
}

// forget makes the feed prepare all rows again. This is necessary if the image changed.
func (f *feed[T]) forget() {
	for i := range f.y {
		f.y[i] = math.MinInt
	}
}

// at returns the prepared row of the image. It is correct until the caller needs a row that is one kernel height away.
//
// Parameters:
//   - y: the number of the row.
func (f *feed[T]) at(y int) []T {
	n := len(f.rows)
	i := y % n
	if i < 0 {
		i += n
	}
	if f.y[i] != y {
		f.load(f.rows[i], y)
		f.y[i] = y
	}
	return f.rows[i]
}

// samples returns a feed with the samples of the image.
func (p *pass) samples() *feed[float32] {
	return newFeed(p.kernel.Height, p.width*p.n, func(row []float32, y int) { p.view.Read(row, p.left, y) })
}

// numbers returns a feed with the samples of the image as float64. The calculations with them are faster.
func (p *pass) numbers() *feed[float64] {
	raw := make([]float32, p.width*p.n)
	return newFeed(p.kernel.Height, len(raw), func(row []float64, y int) {
		p.view.Read(raw, p.left, y)
		for i, v := range raw {
			row[i] = float64(v)
		}
	})
}

// find returns the samples that a value of the kernel needs for a row of the result.
//
// Parameters:
//   - f: the rows.
//   - y: the number of the row of the result.
//   - c: the value of the kernel.
//   - n: the number of samples in a pixel.
func find[T any](p *pass, f *feed[T], y int, c cell, n int) []T {
	first := (c.x - p.left) * n
	return f.at(y + c.y)[first : first+p.in.Width()*n]
}

// sample is the same as [raster.Sample].
func sample(v float64) float32 { return raster.Sample(v) }
