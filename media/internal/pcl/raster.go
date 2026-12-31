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

package pcl

import (
	"bytes"
	"math"

	"github.com/avsuite-go/picturemagic/media/internal/samples"
	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// rasterSettings has the settings for the next picture.
type rasterSettings struct {
	resolution    float64 // The number of pixels in an inch.
	method        int     // The method that compresses the rows.
	width, height int     // The size of the picture in pixels, or 0 if the rows give it.
	turned        bool    // The rows have the direction of the page. If it is false, they always have the direction of the paper.
	left          float64 // The horizontal position.
	scaled        bool    // The picture has the size below.
	size          shape.Point
}

// newRasterSettings returns the settings at the start of a document.
func newRasterSettings() rasterSettings { return rasterSettings{resolution: 75, turned: true} }

// rasterPicture is a picture that is not complete.
type rasterPicture struct {
	rasterSettings
	matrix  shape.Matrix // Changes positions relative to the first pixel to those on the PDF page. The unit is a point.
	colors  palette
	planes  [][]byte // The planes of the current row.
	before  [][]byte // The planes of the row before it.
	rows    [][]byte // A number for each pixel, or the three colors of each pixel. An empty row is transparent.
	most    int      // The largest number of rows that can be visible.
	widest  int      // The largest number of pixels in a row that can be visible.
	skipped int      // The number of rows after the last visible one.
	bytes   int
}

// rasterCommands has the commands that do not end a picture.
var rasterCommands = map[string]func(p *printer, c command) error{
	"*tR": func(p *printer, c command) error {
		if p.picture == nil && c.value != 0 {
			p.raster.resolution = min(max(math.Abs(c.value), 1), 2400)
		}
		return nil
	},
	"*rF": func(p *printer, c command) error { p.raster.turned = c.value != 0; return nil },
	"*rS": func(p *printer, c command) error {
		if p.picture == nil {
			p.raster.width = min(c.integer(), 8*maxRow)
		}
		return nil
	},
	"*rT": func(p *printer, c command) error {
		if p.picture == nil {
			p.raster.height = c.integer()
		}
		return nil
	},
	"*tH": func(p *printer, c command) error { p.raster.size.X = math.Abs(c.value) * decipoint; return nil },
	"*tV": func(p *printer, c command) error { p.raster.size.Y = math.Abs(c.value) * decipoint; return nil },
	"*rA": func(p *printer, c command) error {
		if err := p.endPicture(); err != nil {
			return err
		}
		p.raster.left = 0
		if c.integer()&1 != 0 {
			p.raster.left = p.at.X
		}
		p.raster.scaled = c.integer()&2 != 0
		p.startPicture()
		return nil
	},
	"*rB": func(p *printer, _ command) error { return p.stopPicture() },
	"*rC": func(p *printer, _ command) error { p.raster.method = methodNone; return p.stopPicture() },
	"*bM": func(p *printer, c command) error { p.raster.method = c.integer(); return nil },
	"*bY": func(p *printer, c command) error {
		if p.picture == nil {
			p.startPicture()
		}
		p.picture.skip(c.integer())
		return nil
	},
	"*bV": func(p *printer, c command) error {
		if p.picture == nil {
			p.startPicture()
		}
		p.picture.plane(p.raster.method, c.data)
		return nil
	},
	"*bW": func(p *printer, c command) error {
		if p.picture == nil {
			p.startPicture()
		}
		r := p.picture
		if p.raster.method != methodBlock {
			r.plane(p.raster.method, c.data)
			r.finishRow()
		} else {
			unpackBlock(c.data, r.last(0), func(row []byte) bool {
				r.planes = append(r.planes[:0], row)
				r.finishRow()
				return r.bytes < maxOutput
			})
		}
		if r.bytes > maxOutput {
			return ErrSize
		}
		return nil
	},
}

// startPicture starts a picture at the cursor.
func (p *printer) startPicture() {
	r := &rasterPicture{rasterSettings: p.raster, colors: p.colors}
	width, height, m := p.frame()
	start := shape.Pt(r.left, p.at.Y)
	origin := m.Apply(start)
	dot := points / max(300, r.resolution) // A printer starts a picture at a full dot.
	const correction = 1e-3                // Removes the errors of the calculation.
	origin.X = math.Floor(origin.X/dot+correction) * dot
	origin.Y = p.height - math.Floor((p.height-origin.Y)/dot+correction)*dot
	r.matrix = m.At(origin)
	if !r.turned && (p.orientation+p.direction)%2 != 0 {
		r.matrix = shape.Matrix{1, 0, 0, -1, origin.X, origin.Y}
		start, width, height = shape.Pt(origin.X, p.height-origin.Y), p.width, p.height
	}
	r.most = int(math.Ceil((height - start.Y) / points * r.resolution))
	r.widest = int(math.Ceil((width - start.X) / points * r.resolution))
	if r.scaled {
		r.most, r.widest = 1<<16, 1<<16
	}
	if r.height > 0 {
		r.most = min(r.most, r.height)
	}
	if r.width > 0 {
		r.widest = min(r.widest, r.width)
	}
	p.picture = r
}

// last returns a plane of the last row.
func (r *rasterPicture) last(plane int) []byte {
	if plane < len(r.before) {
		return r.before[plane]
	}
	return nil
}

// plane adds a plane to the current row.
//
// Parameters:
//   - method: the method that compresses the data.
//   - data: the plane.
func (r *rasterPicture) plane(method int, data []byte) {
	if n := len(r.planes); n < 8 {
		r.planes = append(r.planes, unpackRow(method, data, r.last(n)))
	}
}

// skip adds transparent rows.
//
// Parameters:
//   - count: the number of rows.
func (r *rasterPicture) skip(count int) {
	r.before = nil
	visible := min(count, max(r.most-len(r.rows), 0))
	r.rows = append(r.rows, make([][]byte, visible)...)
	r.skipped += count - visible
}

// finishRow adds the current row to the picture.
func (r *rasterPicture) finishRow() {
	planes := r.planes
	r.planes, r.before = nil, planes
	if len(r.rows) >= r.most {
		r.skipped++
		return
	}
	bits := r.colors.bits
	if r.colors.encoding == colorByPixel {
		bits = 24
	} else if r.colors.encoding != indexByPixel {
		bits = 1
	}
	width := r.widest
	if r.width == 0 { // The data gives the width. The other pixels are transparent.
		longest := 0
		for _, q := range planes {
			longest = max(longest, len(q))
		}
		width = min(width, longest*8/bits)
	}
	// sample returns a byte of a plane. The bytes that are not in the document have the value 0.
	sample := func(plane, at int) byte {
		if plane < len(planes) && at < len(planes[plane]) {
			return planes[plane][at]
		}
		return 0
	}
	var row []byte
	switch r.colors.encoding {
	case colorByPixel:
		row = make([]byte, 3*width)
		for i := range row {
			row[i] = r.level(i%3, sample(0, i))
		}
	case indexByPixel:
		row = make([]byte, width)
		for x := range row {
			row[x] = sample(0, x*bits/8) >> (8 - bits - x*bits%8) & (1<<bits - 1)
		}
	default:
		row = make([]byte, width)
		for plane := range planes {
			for x := range row {
				row[x] |= sample(plane, x/8) >> (7 - x%8) & 1 << plane
			}
		}
	}
	r.bytes += len(row) + 24
	r.rows = append(r.rows, row)
}

// level returns the intensity of a color.
//
// Parameters:
//   - component: the number of the component.
//   - v: its value in the document.
func (r *rasterPicture) level(component int, v byte) byte {
	low, high := r.colors.low[component], r.colors.high[component]
	if low == 0 && high == math.MaxUint8 {
		if r.colors.space == spaceCMY {
			return ^v
		}
		return v
	}
	x := min(max((float64(v)-low)/(high-low), 0), 1)
	if r.colors.space == spaceCMY {
		x = 1 - x
	}
	return byte(math.Round(x * math.MaxUint8))
}

// stopPicture draws the current picture. The commands that end a picture also remove some settings.
func (p *printer) stopPicture() error {
	err := p.endPicture()
	p.raster.left = 0
	return err
}

// endPicture draws the current picture.
func (p *printer) endPicture() error {
	r := p.picture
	if r == nil {
		return nil
	}
	p.picture = nil
	count := len(r.rows)
	if r.width > 0 && r.height > count && r.scaled { // The missing rows are a part of the size.
		r.rows = append(r.rows, make([][]byte, min(r.height, r.most)-count)...)
	}
	width, height := r.widest, len(r.rows)
	if r.width == 0 {
		width = 0
		for _, row := range r.rows {
			n := len(row)
			if r.colors.encoding == colorByPixel {
				n /= 3
			}
			width = max(width, n)
		}
	}
	step := points / r.resolution
	size := shape.Pt(float64(width)*step, float64(height)*step)
	if r.scaled && width > 0 && height > 0 {
		size = r.scale(p, size)
		step = size.Y / float64(height)
	}
	if width > 0 && height > 0 {
		if err := p.drawPicture(r, width, height, size); err != nil {
			return err
		}
	}
	end := r.matrix.Distance(shape.Pt(0, float64(count+r.skipped)*step))
	_, limit, m := p.frame()
	inverse, _ := m.Invert()
	down := inverse.Distance(end)
	if count+r.skipped > 0 {
		p.at, p.moved = shape.Pt(r.left+down.X, min(max(p.at.Y+down.Y, 0), limit)), true
	}
	return nil
}

// scale returns the size of a picture that the document makes larger or smaller.
//
// Parameters:
//   - size: the usual size.
func (r *rasterPicture) scale(p *printer, size shape.Point) shape.Point {
	switch wanted := r.size; {
	case wanted.X > 0 && wanted.Y > 0:
		return wanted
	case wanted.X > 0:
		return shape.Pt(wanted.X, wanted.X/size.X*size.Y)
	case wanted.Y > 0:
		return shape.Pt(wanted.Y/size.Y*size.X, wanted.Y)
	}
	width, height, _ := p.frame()
	factor := min((width-r.left)/size.X, (height-p.at.Y)/size.Y)
	return shape.Pt(size.X*factor, size.Y*factor)
}

// drawPicture draws the pixels of a picture.
//
// Parameters:
//   - r: the picture.
//   - width, height: its size in pixels.
//   - size: its size on the page.
func (p *printer) drawPicture(r *rasterPicture, width, height int, size shape.Point) error {
	i, visible := operate(p.operation, p.ink(p.pattern, true))
	if !visible || size.X <= 0 || size.Y <= 0 {
		return nil
	}
	if i.tile != nil {
		i = p.average(i.tile, i, i.opaque)
	}
	alpha := byte(math.Round(min(i.alpha, 1) * math.MaxUint8))
	masks := &samples.Picture{Width: width, Height: height, Components: 1, Pix: make([]byte, width*height)}
	list := make([][3]byte, len(r.colors.list))
	for k := range list {
		list[k] = r.colors.at(k)
	}
	var colors *samples.Picture
	stencil := r.colors.encoding != colorByPixel && len(list) == 2 && list[0] == white && list[1] == black && !p.sourceOpaque
	if stencil { // The picture has only the color of the pattern.
		colors = &samples.Picture{Width: 1, Height: 1, Components: 3, Pix: i.color[:]}
		for y, row := range r.rows {
			for x, v := range row {
				masks.Pix[y*width+x] = v * alpha
			}
		}
	} else {
		colors = &samples.Picture{Width: width, Height: height, Components: 3, Pix: bytes.Repeat([]byte{math.MaxUint8}, 3*width*height)}
		for y, row := range r.rows {
			out, mask := colors.Pix[3*y*width:][:3*width], masks.Pix[y*width:][:width]
			for x := range width {
				var c [3]byte
				if r.colors.encoding == colorByPixel {
					if 3*x >= len(row) {
						break
					}
					c = r.colors.shown([3]byte(row[3*x:]))
				} else if x >= len(row) {
					break
				} else {
					c = list[int(row[x])&(len(list)-1)]
				}
				if c == white && !p.sourceOpaque {
					continue
				}
				copy(out[3*x:], c[:])
				mask[x] = math.MaxUint8
			}
		}
	}
	// The first row of a picture in a PDF file is at the top of the square.
	m := shape.Matrix{size.X, 0, 0, -size.Y, 0, size.Y}.Then(r.matrix)
	return p.sheet.picture(colors, masks, m)
}
