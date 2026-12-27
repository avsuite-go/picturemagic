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

// Changed: ported to Go from rgb2yuv.cc and chroma_sampling.cc in libheif 1.23.7.

package heif

import "github.com/avsuite-go/picturemagic/internal/parallel"

// Kind tells what the planes of a new picture contain.
type Kind = model

// These are the values of [Kind].
const (
	Gray  Kind = gray
	YCbCr Kind = ycbcr // The brightness and two color differences, with all samples.
	RGB   Kind = rgb
)

// NewPicture returns a black picture. The caller must set the samples.
//
// Parameters:
//   - kind: the contents of the planes.
//   - width, height: the size.
//   - bits: the number of bits of a sample.
//   - alpha: the picture has an alpha plane.
//   - meaning: the meaning of the colors, or nil if it is not known.
func NewPicture(kind Kind, width, height, bits int, alpha bool, meaning *Color) *Picture {
	p := &Picture{Width: width, Height: height, model: kind, meaning: unknownColor}
	if meaning != nil {
		p.meaning = *meaning
	}
	count := 3
	if kind == Gray {
		count = 1
	}
	for range count {
		p.Color = append(p.Color, newPlane(width, height, bits))
	}
	if alpha {
		p.Alpha = newPlane(width, height, bits)
	}
	return p
}

// WithColors returns a picture that is not gray. A gray picture becomes an RGB picture with the same three planes.
func (p *Picture) WithColors() *Picture {
	if p.model != gray {
		return p
	}
	result := *p
	result.model, result.Color = rgb, []*Plane{p.Color[0], p.Color[0], p.Color[0]}
	return &result
}

// Downsampling is a method that decreases the number of samples of the color differences.
type Downsampling uint8

// These are the values of [Downsampling].
const (
	// AverageColor calculates the average of the RGB colors, and then the color differences.
	AverageColor Downsampling = iota
	// AverageDifference calculates the color differences of each pixel, and then their average.
	AverageDifference
	// Nearest uses one pixel of an area. It is only for pictures that have color differences. For the others, it is AverageColor.
	Nearest
)

// Sampling tells how many samples the color differences have. The values are the logarithms of the factors for the columns and the
// rows.
type Sampling struct{ x, y int }

// These are the usual values of [Sampling].
var (
	Sampling420 = Sampling{1, 1} // Half of the columns and the rows.
	Sampling422 = Sampling{1, 0} // Half of the columns.
	Sampling444 = Sampling{0, 0} // All samples.
)

// Converted returns a picture that has color differences. It does not change a gray picture. If the matrix keeps the RGB components, the
// picture has all samples.
//
// Parameters:
//   - to: the number of samples of the color differences.
//   - method: the method for the color differences.
func (p *Picture) Converted(to Sampling, method Downsampling) *Picture {
	if p.model == gray {
		return p
	}
	result := &Picture{Width: p.Width, Height: p.Height, Alpha: p.Alpha, model: ycbcr, shiftX: to.x, shiftY: to.y, meaning: p.meaning}
	source := p.Color
	if p.model == rgb {
		result.meaning = p.meaning.orUsual()
		c := newConverter(result.meaning, p.Color[0].Bits)
		if to == Sampling444 || c.Matrix == matrixRGB {
			result.Color, result.shiftX, result.shiftY = c.convert(source), 0, 0
			return result
		}
		c.precise = c.precise || method == AverageDifference
		if method != AverageDifference {
			// The usual pictures have 8 bits. For them, the average is an integer.
			filter, scale := average, float32(1)
			switch {
			case to == Sampling422:
				filter = nearest // The position of the color differences is that of the first pixel.
			case c.bits > 8:
				filter, scale = sumOfFour, 0.25
			}
			small := make([]*Plane, len(source))
			for i, plane := range source {
				small[i] = plane.reduced(to, filter)
			}
			blue, red := c.differences(small, scale)
			result.Color = []*Plane{c.luma(source), blue, red}
			return result
		}
		source = c.convert(source)
	}
	filter := roundedAverage
	if method == Nearest {
		filter = nearest
	}
	result.Color = []*Plane{source[0], source[1].reduced(to, filter), source[2].reduced(to, filter)}
	return result
}

// These functions change up to four adjacent samples to one sample. The parameters are the first sample, the sum of all samples, and
// their number.
func average(_, sum, count uint32) uint32        { return sum / count }
func roundedAverage(_, sum, count uint32) uint32 { return (sum + count/2) / count }
func sumOfFour(_, sum, count uint32) uint32      { return sum * 4 / count }
func nearest(first, _, _ uint32) uint32          { return first }

// reduced returns a plane with fewer samples.
//
// Parameters:
//   - to: the number of samples.
//   - filter: the function that calculates one sample.
func (p *Plane) reduced(to Sampling, filter func(first, sum, count uint32) uint32) *Plane {
	if to == Sampling444 {
		return p
	}
	result := newPlane((p.Width+1)/2, (p.Height+to.y)>>to.y, p.Bits)
	parallel.Rows(result.Height, func(first, end int) {
		for y := first; y < end; y++ {
			top := p.Row(y << to.y)
			bottom, rows := top, uint32(1)
			if next := y<<to.y + 1; to.y > 0 && next < p.Height {
				bottom, rows = p.Row(next), 2
			}
			row := result.Row(y)
			for x := range p.Width / 2 {
				a, b, c, d := top[2*x], top[2*x+1], bottom[2*x], bottom[2*x+1]
				sum := uint32(a) + uint32(b)
				if rows == 2 {
					sum += uint32(c) + uint32(d)
				}
				row[x] = uint16(filter(uint32(a), sum, 2*rows))
			}
			if x := p.Width - 1; x&1 == 0 {
				sum := uint32(top[x])
				if rows == 2 {
					sum += uint32(bottom[x])
				}
				row[x/2] = uint16(filter(uint32(top[x]), sum, rows))
			}
		}
	})
	return result
}

// converter changes RGB samples to the brightness and to color differences.
type converter struct {
	Color
	factors [3][3]float32
	bits    int
	// precise selects the calculation of the C program for planes with a limited range. The one for the usual pictures with 8 bits has
	// a rounded factor.
	precise bool
}

// newConverter returns a converter.
//
// Parameters:
//   - to: the meaning of the result.
//   - bits: the number of bits of a sample.
func newConverter(to Color, bits int) converter {
	return converter{Color: to, factors: to.fromRGB(), bits: bits, precise: bits > 8}
}

// convert calculates the brightness and the color differences of all pixels.
//
// Parameters:
//   - from: the planes with red, green and blue.
func (c converter) convert(from []*Plane) []*Plane {
	red, green, blue := from[0], from[1], from[2]
	switch {
	case c.Matrix == matrixRGB && c.Full:
		return []*Plane{green, blue, red}
	case c.Matrix == matrixRGB:
		const luma, chroma = 219, 224
		return []*Plane{c.limited(green, luma), c.limited(blue, chroma), c.limited(red, chroma)}
	case c.Matrix == matrixYCgCo:
		luma, first, second := newPlane(red.Width, red.Height, c.bits), newPlane(red.Width, red.Height, c.bits), newPlane(red.Width, red.Height, c.bits)
		half, top := int32(1)<<(c.bits-1), int32(red.top())
		for i := range luma.Pix {
			r, g, b := int32(red.Pix[i]), int32(green.Pix[i]), int32(blue.Pix[i])
			luma.Pix[i] = uint16(g/2 + (r+b)/4)
			first.Pix[i], second.Pix[i] = clip(g/2-(r+b)/4+half, top), clip((r-b)/2+half, top)
		}
		return []*Plane{luma, first, second}
	}
	first, second := c.differences(from, 1)
	return []*Plane{c.luma(from), first, second}
}

// limited changes a plane from the full range to the limited range.
//
// Parameters:
//   - p: the plane.
//   - size: the size of the limited range for samples with 8 bits.
func (c converter) limited(p *Plane, size float32) *Plane {
	result, lowest := newPlane(p.Width, p.Height, p.Bits), float32(int32(16)<<(c.bits-8))
	for i, v := range p.Pix {
		result.Pix[i] = toSample(float32(float32(v)*size)/256+lowest, int32(p.top()))
	}
	return result
}

// luma calculates the brightness.
//
// Parameters:
//   - from: the planes with red, green and blue.
func (c converter) luma(from []*Plane) *Plane {
	const roundedRange, highest, lowest = 0.85547, 219, 16 // These values are for 8 bits.
	result, f := newPlane(from[0].Width, from[0].Height, c.bits), c.factors[0]
	top, start := int32(result.top()), float32(int32(lowest)<<(c.bits-8))
	parallel.Rows(result.Height, func(first, end int) {
		for y := first; y < end; y++ {
			to := result.Row(y)
			red, green, blue := from[0].Row(y)[:len(to)], from[1].Row(y)[:len(to)], from[2].Row(y)[:len(to)]
			for x := range to {
				v := weighted(f, float32(red[x]), float32(green[x]), float32(blue[x]))
				switch {
				case c.Full:
					to[x] = toSample(v, top)
				case c.precise:
					to[x] = toSample(float32(v*highest)/256+start, top)
				default:
					to[x] = toSample(float32(v*roundedRange), highest) + lowest
				}
			}
		}
	})
	return result
}

// weighted returns the sum of three samples with factors. The conversions prevent a different result on processors that can add and
// multiply in one step.
//
// Parameters:
//   - f: the factors.
//   - red, green, blue: the samples.
func weighted(f [3]float32, red, green, blue float32) float32 {
	return float32(red*f[0]) + float32(green*f[1]) + float32(blue*f[2])
}

// differences calculates the color differences.
//
// Parameters:
//   - from: the planes with red, green and blue.
//   - scale: the factor for the samples of these planes.
func (c converter) differences(from []*Plane, scale float32) (blue, red *Plane) {
	const limitedRange = 0.875
	size := from[0]
	blue, red = newPlane(size.Width, size.Height, c.bits), newPlane(size.Width, size.Height, c.bits)
	top, middle := int32(blue.top()), float32(int32(1)<<(c.bits-1))
	parallel.Rows(size.Height, func(start, end int) {
		for y := start; y < end; y++ {
			b, r := blue.Row(y), red.Row(y)
			rows := [3][]uint16{from[0].Row(y)[:len(b)], from[1].Row(y)[:len(b)], from[2].Row(y)[:len(b)]}
			for x := range b {
				v0, v1, v2 := float32(rows[0][x])*scale, float32(rows[1][x])*scale, float32(rows[2][x])*scale
				cb, cr := weighted(c.factors[1], v0, v1, v2), weighted(c.factors[2], v0, v1, v2)
				if !c.Full {
					cb, cr = float32(cb*limitedRange), float32(cr*limitedRange)
				}
				b[x], r[x] = toSample(cb+middle, top), toSample(cr+middle, top)
			}
		}
	})
	return blue, red
}
