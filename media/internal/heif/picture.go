// HEIF codec.
// Copyright (c) 2017 Dirk Farin <dirk.farin@gmail.com>
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public License as
// published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License along with this file. If not, see
// <http://www.gnu.org/licenses/>.

// Changed: ported to Go from pixelimage.cc in libheif 1.23.7.

package heif

import "github.com/avsuite-go/picturemagic/internal/parallel"

// Plane has the samples of one component of a picture.
type Plane struct {
	Width, Height int
	Bits          int // The number of bits of a sample.
	Pix           []uint16
}

// newPlane returns a plane with black samples.
//
// Parameters:
//   - width, height: the size.
//   - bits: the number of bits of a sample.
func newPlane(width, height, bits int) *Plane {
	return &Plane{Width: width, Height: height, Bits: bits, Pix: make([]uint16, width*height)}
}

// Row returns the samples of a row.
func (p *Plane) Row(y int) []uint16 { return p.Pix[y*p.Width:][:p.Width] }

// top returns the highest sample.
func (p *Plane) top() uint16 { return uint16(1<<p.Bits - 1) }

// fill sets all samples to a value, and returns the plane.
func (p *Plane) fill(v uint16) *Plane {
	for i := range p.Pix {
		p.Pix[i] = v
	}
	return p
}

// mapped returns a plane with the samples from different positions.
//
// Parameters:
//   - width, height: the size of the result.
//   - at: returns the position of the first sample for a row, and the distance to the sample for the next column.
func (p *Plane) mapped(width, height int, at func(y int) (start, step int)) *Plane {
	result := newPlane(width, height, p.Bits)
	parallel.Rows(height, func(from, to int) {
		for y := from; y < to; y++ {
			i, step := at(y)
			row := result.Row(y)
			for x := range row {
				row[x] = p.Pix[i]
				i += step
			}
		}
	})
	return result
}

// rotated returns the plane after a rotation against the direction of a clock.
//
// Parameters:
//   - angle: 90, 180 or 270.
func (p *Plane) rotated(angle Rotation) *Plane {
	w, h := p.Width, p.Height
	switch angle {
	case 90:
		return p.mapped(h, w, func(y int) (int, int) { return w - 1 - y, w })
	case 180:
		return p.mapped(w, h, func(y int) (int, int) { return (h-y)*w - 1, -1 })
	}
	return p.mapped(h, w, func(y int) (int, int) { return (h-1)*w + y, -w })
}

// mirrored returns the plane with the opposite direction.
//
// Parameters:
//   - m: selects the direction.
func (p *Plane) mirrored(m Mirror) *Plane {
	w, h := p.Width, p.Height
	if m {
		return p.mapped(w, h, func(y int) (int, int) { return (y+1)*w - 1, -1 })
	}
	return p.mapped(w, h, func(y int) (int, int) { return (h - 1 - y) * w, 1 })
}

// cropped returns a part of the plane.
//
// Parameters:
//   - left, top, right, bottom: the first and the last column and row.
func (p *Plane) cropped(left, top, right, bottom int) *Plane {
	return p.mapped(right-left+1, bottom-top+1, func(y int) (int, int) { return (top+y)*p.Width + left, 1 })
}

// scaled returns the plane with a different size. Each sample comes from the nearest position.
//
// Parameters:
//   - width, height: the size of the result.
func (p *Plane) scaled(width, height int) *Plane {
	result := newPlane(width, height, p.Bits)
	for y := range height {
		source, row := p.Row(y*p.Height/height), result.Row(y)
		for x := range row {
			row[x] = source[x*p.Width/width]
		}
	}
	return result
}

// paste copies the samples of a different plane to a position. It ignores the samples outside of the plane.
//
// Parameters:
//   - part: the other plane.
//   - x, y: the position, which must not be negative.
func (p *Plane) paste(part *Plane, x, y int) {
	if x >= p.Width {
		return
	}
	for i := range min(part.Height, p.Height-y) {
		copy(p.Row(y + i)[x:], part.Row(i))
	}
}

// model tells what the planes of a picture contain.
type model uint8

const (
	gray  model = iota // Only the brightness.
	ycbcr              // The brightness and two color differences.
	rgb
)

// Picture is a decoded image.
type Picture struct {
	Width, Height int
	// Color has the planes of the components: one for a gray picture, or else three.
	Color []*Plane
	// Alpha is the opacity, or nil.
	Alpha *Plane

	model          model
	shiftX, shiftY int // The planes with color differences have fewer samples. These are the logarithms of the factors.
	meaning        Color
}

// planes returns all planes of the picture.
func (p *Picture) planes() []*Plane {
	if p.Alpha == nil {
		return p.Color
	}
	return append(p.Color[:len(p.Color):len(p.Color)], p.Alpha)
}

// change returns a picture with the results of an operation on each plane.
//
// Parameters:
//   - width, height: the size of the result.
//   - operation: changes one plane. Its parameters shiftX and shiftY are 0 for planes with all samples.
func (p *Picture) change(width, height int, operation func(plane *Plane, shiftX, shiftY int) *Plane) *Picture {
	result := *p
	result.Width, result.Height, result.Color = width, height, make([]*Plane, len(p.Color))
	for i, plane := range p.Color {
		if i == 0 {
			result.Color[i] = operation(plane, 0, 0)
		} else {
			result.Color[i] = operation(plane, p.shiftX, p.shiftY)
		}
	}
	if p.Alpha != nil {
		result.Alpha = operation(p.Alpha, 0, 0)
	}
	return &result
}

// rotate returns the picture after a rotation against the direction of a clock.
//
// Parameters:
//   - angle: the angle in degrees.
func (p *Picture) rotate(angle Rotation) (*Picture, error) {
	if angle == 0 {
		return p, nil
	}
	oddWidth, oddHeight := p.Width&1 != 0, p.Height&1 != 0
	full := false
	switch {
	case p.shiftX == 1 && p.shiftY == 0:
		full = angle != 180 || oddHeight
	case p.shiftY == 1:
		full = angle != 270 && oddWidth || angle != 90 && oddHeight
	}
	p, err := p.withoutSubsampling(full)
	if err != nil {
		return nil, err
	}
	width, height := p.Width, p.Height
	if angle != 180 {
		width, height = height, width
	}
	return p.change(width, height, func(plane *Plane, _, _ int) *Plane { return plane.rotated(angle) }), nil
}

// mirror returns the picture with the opposite direction.
//
// Parameters:
//   - m: selects the direction.
func (p *Picture) mirror(m Mirror) (*Picture, error) {
	oddWidth, oddHeight := p.Width&1 != 0, p.Height&1 != 0
	p, err := p.withoutSubsampling(p.shiftX == 1 && oddWidth && (bool(m) || p.shiftY == 1) || p.shiftY == 1 && oddHeight)
	if err != nil {
		return nil, err
	}
	return p.change(p.Width, p.Height, func(plane *Plane, _, _ int) *Plane { return plane.mirrored(m) }), nil
}

// crop returns a part of the picture.
//
// Parameters:
//   - left, top, right, bottom: the first and the last column and row. The function limits them to the picture.
func (p *Picture) crop(left, top, right, bottom int) (*Picture, error) {
	left, top, right, bottom = max(left, 0), max(top, 0), min(right, p.Width-1), min(bottom, p.Height-1)
	if left > right || top > bottom {
		return nil, corrupt("the clean aperture is outside of the image")
	}
	p, err := p.withoutSubsampling(left&p.shiftX != 0 || top&p.shiftY != 0)
	if err != nil {
		return nil, err
	}
	return p.change(right-left+1, bottom-top+1, func(plane *Plane, shiftX, shiftY int) *Plane {
		return plane.cropped(left>>shiftX, top>>shiftY, right>>shiftX, bottom>>shiftY)
	}), nil
}
