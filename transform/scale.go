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

// Changed: ported to Go from MagickCore/resize.c in ImageMagick 7.1.2-39.

package transform

import (
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// Sample changes the number of pixels and calculates no new colors. Each new pixel is a copy of a pixel of the input.
//
// Parameters:
//   - width, height: the new size in pixels.
//   - offsetX, offsetY: the position in the area of each new pixel where the function gets the color, from 0 to 1. The usual value
//     is 0.5.
func Sample(m *raster.Image, width, height int, offsetX, offsetY float64) (*raster.Image, error) {
	return m.Together(func(m *raster.Image) (*raster.Image, error) { return sampled(m, width, height, offsetX, offsetY) })
}

// sampled does the work of [Sample] for an image without separate masks.
func sampled(m *raster.Image, width, height int, offsetX, offsetY float64) (*raster.Image, error) {
	if width == m.Width() && height == m.Height() {
		return Quarter(m, 0)
	}
	result, err := NewScaled(m, width, height)
	if err != nil {
		return nil, err
	}
	n := len(m.Channels())
	columns, rows := samples(m.Width(), width, offsetX), samples(m.Height(), height, offsetY)
	parallel.Rows(height, func(first, last int) {
		for y := first; y < last; y++ {
			target, source := result.Row(y), m.Row(rows[y])
			for x, from := range columns {
				copy(target[x*n:x*n+n], source[from*n:])
			}
		}
	})
	return result, nil
}

// samples returns the column or the row of the input for each position of [Sample].
//
// Parameters:
//   - from, to: the number of columns or rows of the input and of the result.
//   - offset: refer to [Sample].
func samples(from, to int, offset float64) []int {
	positions := make([]int, to)
	for i := range positions {
		position := (float64(i) + (offset - epsilon)) * float64(from) / float64(to)
		positions[i] = min(max(int(position), 0), from-1)
	}
	return positions
}

// Scale changes the number of pixels. The color of each new pixel is the average of the area that it covers in the input.
//
// Parameters:
//   - width, height: the new size in pixels.
func Scale(m *raster.Image, width, height int) (*raster.Image, error) {
	return m.Together(func(m *raster.Image) (*raster.Image, error) { return scale(m, width, height) })
}

// scale does the work of [Scale] for an image without separate masks.
func scale(m *raster.Image, width, height int) (*raster.Image, error) {
	if width == m.Width() && height == m.Height() {
		return Quarter(m, 0)
	}
	page := ScalePage(m, width, height)
	m, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	result, err := m.NewLike(width, height)
	if err != nil {
		return nil, err
	}
	result.Page = page
	rows, columns := scaleRows(m.Height(), height), scaleColumns(m.Width(), width)
	n, alpha, colors := len(m.Channels()), m.Offset(raster.Alpha), len(m.Space.Channels())
	parallel.Rows(height, func(first, last int) {
		// ImageMagick does not round between the two directions, thus the sums of a row stay in this buffer.
		line, sums := make([]float64, m.Width()*n), make([]float64, n)
		for y := first; y < last; y++ {
			clear(line)
			for _, t := range rows[y] {
				addRow(line, m.Row(t.pixel), t.weight, n, colors, alpha)
			}
			for x, target := 0, result.Row(y); x < width; x++ {
				clear(sums)
				for _, t := range columns[x] {
					for i, v := range line[t.pixel*n : t.pixel*n+n] {
						sums[i] += float64(t.weight * v)
					}
				}
				gamma := 0.0
				if alpha >= 0 {
					gamma = unit * sums[alpha]
				}
				store(target[x*n:x*n+n], sums, gamma, colors, alpha)
				for i := max(colors, alpha+1); i < n; i++ { // These are the masks.
					target[x*n+i] = sample(sums[i])
				}
			}
		}
	})
	return result, nil
}

// addRow adds a row of the input to the sums of a row for [Scale]. It multiplies the colors by alpha.
//
// Parameters:
//   - line: the sums.
//   - row: the row.
//   - weight: the weight of the row.
//   - n: the number of channels.
//   - colors: the number of color channels.
//   - alpha: the position of the alpha channel, or a negative number.
func addRow(line []float64, row []float32, weight float64, n, colors, alpha int) {
	if alpha < 0 {
		for i, v := range row {
			line[i] += float64(weight * float64(v))
		}
		return
	}
	for ; len(row) >= n; row, line = row[n:], line[n:] {
		opacity := unit * float64(row[alpha])
		for i, v := range row[:colors] {
			line[i] += float64(weight * (opacity * float64(v)))
		}
		for i, v := range row[alpha:n] { // The masks are after the alpha channel.
			line[alpha+i] += float64(weight * float64(v))
		}
	}
}

// tap is one pixel of the input that has an effect on a pixel of the result.
type tap struct {
	pixel  int
	weight float64
}

// scaleRows calculates the rows of the input for each row of [Scale].
//
// The method of ImageMagick goes through the two images at the same time and subtracts the parts that are complete. The rounding of
// these subtractions has an effect on the result, thus the port does the same steps.
//
// Parameters:
//   - from, to: the number of rows of the input and of the result.
func scaleRows(from, to int) [][]tap {
	rows := make([][]tap, to)
	if from == to {
		for i := range rows {
			rows[i] = []tap{{i, 1}}
		}
		return rows
	}
	factor := float64(to) / float64(from)
	row, next, rest := -1, true, factor // The rest is the part of the row that has no place yet.
	advance := func() bool {
		if next && row < from-1 {
			row++
			return true
		}
		return false
	}
	for i := range rows {
		space := 1.0
		for rest < space {
			advance()
			rows[i] = append(rows[i], tap{row, rest})
			space -= rest
			rest = factor
			next = true
		}
		if advance() {
			next = false
		}
		rows[i] = append(rows[i], tap{row, space})
		rest -= space
		if rest <= 0 {
			rest = factor
			next = true
		}
	}
	return rows
}

// scaleColumns calculates the columns of the input for each column of [Scale]. Refer to [scaleRows].
//
// Parameters:
//   - from, to: the number of columns of the input and of the result.
func scaleColumns(from, to int) [][]tap {
	columns := make([][]tap, to)
	if from == to {
		for i := range columns {
			columns[i] = []tap{{i, 1}}
		}
		return columns
	}
	column, full, space := 0, false, 1.0
	var taps []tap
	advance := func() {
		if full { // The column of the result is complete.
			taps = nil
			column++
		}
	}
	for x := range from {
		rest := float64(to) / float64(from)
		for rest >= space {
			advance()
			taps = append(taps, tap{x, space})
			if column < to {
				columns[column] = taps
			}
			rest -= space
			space = 1
			full = true
		}
		if rest > 0 {
			advance()
			full = false
			taps = append(taps, tap{x, rest})
			space -= rest
		}
	}
	if space > 0 {
		taps = append(taps, tap{from - 1, space})
	}
	if !full && column < to {
		columns[column] = taps
	}
	return columns
}

// Thumbnail makes a small version of an image. It is faster than [Resize] for a large image.
//
// The result has no page and no comment. It has only the profiles for the color, and its depth is 8.
//
// Parameters:
//   - width, height: the new size in pixels.
//   - options: the filter and its settings. The filter [FilterUnknown] is the same as [FilterLanczosSharp].
func Thumbnail(m *raster.Image, width, height int, options FilterOptions) (*raster.Image, error) {
	if width <= 0 || height <= 0 {
		return nil, raster.ErrSize
	}
	small := min(int(float64(m.Width())*number.Reciprocal(float64(width))), int(float64(m.Height())*number.Reciprocal(float64(height))))
	var err error
	if small > 4 {
		if m, err = Sample(m, 4*width, 4*height, 0.5, 0.5); err != nil {
			return nil, err
		}
	}
	if small > 2 {
		box := options
		box.Filter = FilterBox
		if m, err = Resize(m, 2*width, 2*height, box); err != nil {
			return nil, err
		}
	}
	if options.Filter == FilterUnknown {
		options.Filter = FilterLanczosSharp
	}
	if width == m.Width() && height == m.Height() && small <= 2 {
		m, err = Quarter(m, 0)
	} else {
		m, err = Resize(m, width, height, options)
	}
	if err != nil {
		return nil, err
	}
	m.Page, m.Depth, m.Interlace = raster.Page{}, 8, raster.InterlaceNone
	var profiles raster.Profiles
	for name, data := range m.Profiles.All {
		if strings.EqualFold(name, "icc") || strings.EqualFold(name, "icm") {
			profiles.Set(name, data)
		}
	}
	m.Profiles = profiles
	m.Properties.Delete("comment")
	return m, nil
}
