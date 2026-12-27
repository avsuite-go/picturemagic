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

// Changed: ported to Go from CLAHEImage in MagickCore/enhance.c in ImageMagick 7.1.2-39.

// Package adaptive has operations that use a different calculation for each area of an image.
package adaptive

import (
	"errors"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// ErrPosition tells that the program cannot calculate a color outside of the image.
var ErrPosition = errors.New("the position is too far from the image")

// ContrastOptions has the settings of [Contrast].
type ContrastOptions struct {
	Width, Height int     // The size of a tile. The value 0 selects 1/8 of the size of the image.
	Bins          int     // The number of brightness groups, not more than 256. The value 0 selects 128.
	Limit         float64 // The largest increase of the contrast. The value 1 does not change the contrast.
	Virtual       transform.VirtualPixel
}

// Contrast increases the contrast in each part of an image, but limits the increase, so that the noise stays small (CLAHE). It divides
// the image into tiles, and changes only the lightness of the color space Lab.
//
// Parameters:
//   - m: the image. It does not change.
//   - o: the settings.
func Contrast(m *raster.Image, o ContrastOptions) (*raster.Image, error) {
	g := newGrid(m, &o)
	if g.width*g.height > 4*(1<<20+m.Width()*m.Height()) || g.columns*g.rows > 1<<22 { // Large tiles or many tiles.
		return nil, raster.ErrSize
	}
	lab, err := colors.Convert(m, raster.Lab, colors.Options{})
	if err != nil {
		return nil, err
	}
	left, top := (g.columns*g.width-m.Width())/2, (g.rows*g.height-m.Height())/2
	if err := g.load(lab, left, top, o.Virtual); err != nil {
		return nil, err
	}
	if o.Limit != 1 {
		g.equalize(o.Limit)
	}
	before := lab
	if m.WriteMask != nil {
		lab = lab.Clone()
	}
	light, n := lab.Offset(raster.Red), len(lab.Channels())
	for y := range lab.Height() {
		row := lab.Row(y)
		for x, v := range g.line(top + y)[left : left+lab.Width()] {
			row[x*n+light] = float32(v)
		}
	}
	if lab, err = lab.Protect(before, 0); err != nil {
		return nil, err
	}
	return colors.Convert(lab, m.Space, colors.Options{})
}

// grid is the lightness of an image with a border, so that all tiles have the same size.
type grid struct {
	width, height int      // The size of a tile.
	columns, rows int      // The number of tiles.
	bins          int      // The number of brightness groups.
	pixels        []uint16 // The lightness, one row after the other.
}

// newGrid calculates the size of the tiles.
//
// Parameters:
//   - m: the image.
//   - o: the settings.
func newGrid(m *raster.Image, o *ContrastOptions) *grid {
	size := func(option, all int) int {
		if option == 0 {
			option = all / 8
		}
		return max(option, 2)
	}
	g := &grid{width: size(o.Width, m.Width()), height: size(o.Height, m.Height()), bins: 256}
	g.columns, g.rows = (m.Width()-1)/g.width+1, (m.Height()-1)/g.height+1
	switch {
	case o.Bins == 0:
		g.bins = 128
	case o.Bins > 0:
		g.bins = min(o.Bins, g.bins)
	}
	return g
}

// line returns one row of pixels.
func (g *grid) line(y int) []uint16 {
	n := g.columns * g.width
	return g.pixels[y*n : (y+1)*n]
}

// load reads the lightness.
//
// Parameters:
//   - lab: the image.
//   - left, top: the size of the border.
//   - virtual: the method for the colors in the border.
func (g *grid) load(lab *raster.Image, left, top int, virtual transform.VirtualPixel) error {
	source, err := transform.NewSampler(lab, virtual, transform.InterpolateInteger)
	if err != nil {
		return err
	}
	g.pixels = make([]uint16, g.columns*g.width*g.rows*g.height)
	for y := range g.rows * g.height {
		for x, line := 0, g.line(y); x < len(line); x++ {
			color, ok := source.At(float64(x-left), float64(y-top))
			if !ok {
				return ErrPosition
			}
			line[x] = raster.To16(float32(color[raster.Red]))
		}
	}
	return nil
}

// equalize changes the lightness of all pixels.
//
// Parameters:
//   - contrast: refer to [ContrastOptions].
func (g *grid) equalize(contrast float64) {
	limit := max(int(contrast*(float64(g.width)*float64(g.height))/float64(g.bins)), 1)
	step := raster.Max/g.bins + 1 // The size of a brightness group.
	tiles := make([]int, g.columns*g.rows*g.bins)
	tile := func(column, row int) []int {
		i := min(max(row, 0), g.rows-1)*g.columns + min(max(column, 0), g.columns-1)
		return tiles[i*g.bins : (i+1)*g.bins]
	}
	parallel.Tasks(g.rows, func(row int) {
		for column := range g.columns {
			counts := tile(column, row)
			for y := range g.height {
				for _, v := range g.line(row*g.height + y)[column*g.width : (column+1)*g.width] {
					counts[int(v)/step]++
				}
			}
			clip(counts, limit)
			accumulate(counts, g.width*g.height)
		}
	})
	// Each pixel gets the mean of the four nearest tiles. The areas between the middle points of the tiles have an additional row and
	// an additional column.
	parallel.Tasks(g.rows+1, func(row int) {
		top, bottom := g.span(row, g.rows, g.height)
		for column := range g.columns + 1 {
			left, right := g.span(column, g.columns, g.width)
			a, b, c, d := tile(column-1, row-1), tile(column, row-1), tile(column-1, row), tile(column, row)
			width, height := float64(right-left), float64(bottom-top)
			factor := number.Reciprocal(width * height)
			for y := top; y < bottom; y++ {
				down := float64(bottom - y)
				line := g.line(y)[left:right]
				for x, v := range line {
					bin, across := int(v)/step, float64(len(line)-x)
					above := float64(across*float64(a[bin])) + float64((width-across)*float64(b[bin]))
					below := float64(across*float64(c[bin])) + float64((width-across)*float64(d[bin]))
					line[x] = uint16(factor * (float64(down*above) + float64((height-down)*below)))
				}
			}
		}
	})
}

// span returns the first position, and the position after the last one, of an area between the middle points of two tiles.
//
// Parameters:
//   - i: the number of the area.
//   - count: the number of tiles.
//   - size: the size of a tile.
func (g *grid) span(i, count, size int) (from, to int) {
	if i > 0 {
		from = size/2 + (i-1)*size
	}
	if i == count {
		return from, count * size
	}
	return from, size/2 + i*size
}

// clip limits the counts of a histogram and gives the remaining pixels to the other groups.
//
// Parameters:
//   - counts: the histogram. The function changes it.
//   - limit: the largest count.
func clip(counts []int, limit int) {
	excess := 0
	for _, count := range counts {
		excess += max(count-limit, 0)
	}
	step := excess / len(counts)
	for i, count := range counts {
		switch {
		case count > limit:
			counts[i] = limit
		case count > limit-step:
			excess -= count - (limit - step)
			counts[i] = limit
		default:
			excess -= step
			counts[i] += step
		}
	}
	for before := excess + 1; excess != 0 && excess < before; {
		before = excess
		for i, distance := 0, max(len(counts)/excess, 1); i < len(counts) && excess != 0; i += distance {
			if counts[i] < limit {
				counts[i]++
				excess--
			}
		}
	}
}

// accumulate changes a histogram to a table with the new brightness of each group.
//
// Parameters:
//   - counts: the histogram. The function changes it.
//   - pixels: the number of pixels in the histogram.
func accumulate(counts []int, pixels int) {
	factor, sum := raster.Max/float64(pixels), 0.0
	for i, count := range counts {
		sum += float64(count)
		counts[i] = min(int(factor*sum), raster.Max)
	}
}
