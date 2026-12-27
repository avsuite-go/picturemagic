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

package transform

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// The method in this file is from the article "Seam Carving for Content-Aware Image Resizing" by S. Avidan and A. Shamir (2007). The file has no
// code from ImageMagick or from the library that ImageMagick uses.

// CarveOptions has the settings of [Carve].
type CarveOptions struct {
	Step     int     // The largest number of columns between the pixels of a seam in two adjacent rows. The value 0 gives straight seams.
	Rigidity float64 // Adds this cost for each column of a step. Large numbers make the seams more straight.
}

// Carve changes the size, and keeps the important parts of the image. It removes seams where the brightness changes only a little, or adds
// pixels there. A seam is a line with one pixel in each row, or in each column.
//
// Parameters:
//   - m: the image. It does not change.
//   - width, height: the new size in pixels. The function changes the width first.
func Carve(m *raster.Image, width, height int, o CarveOptions) (*raster.Image, error) {
	page := ScalePage(m, width, height)
	if width < 1 || height < 1 {
		return nil, raster.ErrSize
	}
	result, err := m.Direct(false, false)
	if err != nil {
		return nil, err
	}
	if result, err = carveWidth(result, width, o); err != nil {
		return nil, err
	}
	if height != m.Height() {
		if result, err = Transpose(result); err != nil {
			return nil, err
		}
		if result, err = carveWidth(result, height, o); err != nil {
			return nil, err
		}
		if result, err = Transpose(result); err != nil {
			return nil, err
		}
	}
	if result == m {
		result = m.Clone()
	}
	result.Page = page
	return result, nil
}

// carveWidth changes the width of an image.
//
// Parameters:
//   - m: the image.
//   - width: the new width.
//   - o: the settings.
func carveWidth(m *raster.Image, width int, o CarveOptions) (*raster.Image, error) {
	if width < m.Width() {
		c := newCarver(m, o)
		c.remove(m.Width() - width)
		return c.smaller(m, width)
	}
	// Many new pixels in one step would make wide areas with one color. Thus each step adds at most half of the width.
	for m.Width() < width {
		more := min(width-m.Width(), max(m.Width()/2, 1))
		c := newCarver(m, o)
		c.remove(more)
		var err error
		if m, err = c.larger(m, more); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// carver finds seams from the top to the bottom. Its rows get shorter with each seam.
type carver struct {
	CarveOptions
	stride, width, height int       // The width of the image, the width that is left, and the height.
	light                 []float32 // The brightness of the pixels that are left, from 0 to 1.
	cost                  []float32 // The smallest sum of the energy on a path from the first row to a pixel.
	column                []int32   // The column in the image of each pixel that is left.
	removed               []bool    // Tells for each pixel of the image if it is in a seam.
	seam                  []int     // The columns of the last seam.
}

// newCarver calculates the values of all pixels.
//
// Parameters:
//   - m: the image. Its pixels must not come from a palette.
//   - o: the settings.
func newCarver(m *raster.Image, o CarveOptions) *carver {
	w, h := m.Width(), m.Height()
	c := &carver{
		CarveOptions: o, stride: w, width: w, height: h, light: make([]float32, w*h), cost: make([]float32, w*h),
		column: make([]int32, w*h), removed: make([]bool, w*h), seam: make([]int, h),
	}
	c.Step = min(max(c.Step, 0), w)
	red, green, blue := m.ColorOffsets()
	alpha, step := m.Offset(raster.Alpha), len(m.Channels())
	parallel.Rows(h, func(from, to int) {
		for y := from; y < to; y++ {
			row, light, column := m.Row(y), c.light[y*w:][:w], c.column[y*w:][:w]
			for x := range light {
				p := row[x*step:][:step]
				v := (p[red] + p[green] + p[blue]) / (3 * raster.Max)
				if alpha >= 0 {
					v *= p[alpha] / raster.Max // The color of a transparent pixel has no importance.
				}
				light[x], column[x] = v, int32(x)
			}
		}
	})
	for y := range h {
		c.update(y, 0, w)
	}
	return c
}

// energy returns the change of the brightness at a pixel.
func (c *carver) energy(x, y int) float32 {
	row := c.light[y*c.stride:][:c.width]
	above, below := c.light[max(y-1, 0)*c.stride:], c.light[min(y+1, c.height-1)*c.stride:]
	across, down := row[min(x+1, c.width-1)]-row[max(x-1, 0)], below[x]-above[x]
	return float32(math.Abs(float64(across)) + math.Abs(float64(down)))
}

// best returns the column of the pixel in a row that continues a seam with the smallest cost, and the cost. If the costs are equal, it
// selects the nearest pixel.
//
// Parameters:
//   - y: the row.
//   - x: the column of the pixel in the row below.
func (c *carver) best(x, y int) (int, float32) {
	row := c.cost[y*c.stride:][:c.width]
	column, lowest := x, row[x]
	for d := 1; d <= c.Step; d++ {
		more := float32(c.Rigidity * float64(d))
		if x >= d && row[x-d]+more < lowest {
			column, lowest = x-d, row[x-d]+more
		}
		if x+d < c.width && row[x+d]+more < lowest {
			column, lowest = x+d, row[x+d]+more
		}
	}
	return column, lowest
}

// update calculates the costs in a part of a row. It returns the smallest part that contains all changes.
//
// Parameters:
//   - y: the row.
//   - from, to: the part.
func (c *carver) update(y, from, to int) (first, last int) {
	row := c.cost[y*c.stride:][:c.width]
	first, last = to, from
	for x := from; x < to; x++ {
		v := c.energy(x, y)
		if y > 0 {
			_, lowest := c.best(x, y-1)
			v += lowest
		}
		if v != row[x] {
			row[x] = v
			first, last = min(first, x), x+1
		}
	}
	return first, last
}

// remove removes the seams with the smallest costs.
//
// Parameters:
//   - n: the number of seams. It must be smaller than the width.
func (c *carver) remove(n int) {
	for range n {
		c.find()
		c.cut()
		// Only the pixels near the seam have a new energy. Below a pixel with a new cost, more pixels can have a new cost.
		first, last := c.width, 0
		for y, x := range c.seam {
			before, after := c.seam[max(y-1, 0)], c.seam[min(y+1, c.height-1)]
			from := min(x, before, after, first) - c.Step - 1
			to := max(x, before, after, last) + c.Step + 1
			first, last = c.update(y, max(from, 0), min(to, c.width))
		}
	}
}

// find writes the seam with the smallest cost to c.seam.
func (c *carver) find() {
	last := c.height - 1
	x, row := 0, c.cost[last*c.stride:][:c.width]
	for i, v := range row {
		if v < row[x] {
			x = i
		}
	}
	c.seam[last] = x
	for y := last - 1; y >= 0; y-- {
		x, _ = c.best(x, y)
		c.seam[y] = x
	}
}

// cut removes the pixels of the seam from the rows.
func (c *carver) cut() {
	parallel.Rows(c.height, func(from, to int) {
		for y := from; y < to; y++ {
			x, start := c.seam[y], y*c.stride
			c.removed[start+int(c.column[start+x])] = true
			end := start + c.width
			copy(c.light[start+x:end], c.light[start+x+1:end])
			copy(c.cost[start+x:end], c.cost[start+x+1:end])
			copy(c.column[start+x:end], c.column[start+x+1:end])
		}
	})
	c.width--
}

// smaller returns the image without the pixels of the seams.
//
// Parameters:
//   - m: the image.
//   - width: the new width.
func (c *carver) smaller(m *raster.Image, width int) (*raster.Image, error) {
	result, err := m.NewLike(width, c.height)
	if err != nil {
		return nil, err
	}
	n := len(m.Channels())
	for y := range c.height {
		from, to := m.Row(y), result.Row(y)
		for i, x := range c.column[y*c.stride:][:c.width] {
			copy(to[i*n:][:n], from[int(x)*n:])
		}
	}
	return result, nil
}

// larger returns the image with one more pixel after each pixel of the seams. The new pixel is the mean of its neighbors.
//
// Parameters:
//   - m: the image.
//   - more: the number of seams.
func (c *carver) larger(m *raster.Image, more int) (*raster.Image, error) {
	result, err := m.NewLike(m.Width()+more, c.height)
	if err != nil {
		return nil, err
	}
	n := len(m.Channels())
	for y := range c.height {
		from, to := m.Row(y), result.Row(y)
		for x, twice := range c.removed[y*c.stride:][:c.stride] {
			pixel := from[x*n:][:n]
			to = to[copy(to, pixel):]
			if !twice {
				continue
			}
			next := from[min(x+1, c.stride-1)*n:][:n]
			for i, v := range pixel {
				to[i] = (v + next[i]) / 2
			}
			to = to[n:]
		}
	}
	return result, nil
}
