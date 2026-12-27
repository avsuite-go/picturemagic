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

// Changed: ported to Go from MagickCore/cache.c in ImageMagick 7.1.2-39.

package transform

import "github.com/avsuite-go/picturemagic/raster"

// View gives the rows of an image, also for positions outside of it. Several goroutines can use a view at the same time.
type View struct{ s *source }

// NewView makes a [View].
//
// Parameters:
//   - m: the image. Do not change it while you use the view.
//   - virtual: the method for the positions outside of the image.
func NewView(m *raster.Image, virtual VirtualPixel) (*View, error) {
	s, err := newSource(m, virtual, false, false)
	if err != nil {
		return nil, err
	}
	return &View{s}, nil
}

// Image returns the image with the channels of the rows. Some methods add an alpha channel or color channels to the image, because
// the color outside needs them.
func (v *View) Image() *raster.Image { return v.s.m }

// At returns the samples of a pixel. Do not change them.
//
// Parameters:
//   - x, y: the position. It can be outside of the image.
func (v *View) At(x, y int) []float32 { return v.s.at(x, y) }

// Read copies a part of a row.
//
// Parameters:
//   - row: the destination. Its length selects the number of pixels.
//   - x, y: the position of the first pixel. It can be outside of the image.
func (v *View) Read(row []float32, x, y int) {
	s := v.s
	end := x + len(row)/s.n
	if inside := min(end, s.width); uint(y) < uint(s.height) && inside > max(x, 0) {
		first := max(x, 0)
		copy(row[(first-x)*s.n:], s.m.Row(y)[first*s.n:inside*s.n])
		v.outside(row, x, y, x, first)
		v.outside(row, x, y, inside, end)
		return
	}
	v.outside(row, x, y, x, end)
}

// outside copies single pixels.
//
// Parameters:
//   - row, x, y: refer to [View.Read].
//   - from, to: the first column, and the column after the last one.
func (v *View) outside(row []float32, x, y, from, to int) {
	for i := from; i < to; i++ {
		copy(row[(i-x)*v.s.n:], v.s.at(i, y))
	}
}

// Window has some adjacent rows of a [View]. If it moves down, it keeps the rows that it already has. Each goroutine must have its own
// window.
type Window struct {
	view *View
	x, y int
	rows [][]float32
	full bool // The rows have pixels.
}

// Window makes a [Window].
//
// Parameters:
//   - x: the first column. It can be outside of the image.
//   - width, height: the size of the window in pixels.
func (v *View) Window(x, width, height int) *Window {
	n := width * v.s.n
	samples := make([]float32, n*height)
	w := &Window{view: v, x: x, rows: make([][]float32, height)}
	for i := range w.rows {
		w.rows[i] = samples[i*n : (i+1)*n : (i+1)*n]
	}
	return w
}

// Rows returns the rows of the window. They are correct until the next call.
//
// Parameters:
//   - y: the position of the first row. It can be outside of the image.
func (w *Window) Rows(y int) [][]float32 {
	missing := len(w.rows)
	if move := y - w.y; w.full && move >= 0 && move < missing {
		missing = move
		for range move { // The old rows at the top become the memory for the new rows.
			first := w.rows[0]
			copy(w.rows, w.rows[1:])
			w.rows[len(w.rows)-1] = first
		}
	}
	for i := len(w.rows) - missing; i < len(w.rows); i++ {
		w.view.Read(w.rows[i], w.x, y+i)
	}
	w.y, w.full = y, true
	return w.rows
}
