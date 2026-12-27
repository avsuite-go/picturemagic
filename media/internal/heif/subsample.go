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

// NewPicture returns a black picture with 8 bits. The caller must set the samples.
//
// Parameters:
//   - kind: the contents of the planes.
//   - width, height: the size.
//   - alpha: the picture has an alpha plane.
//   - meaning: the meaning of the colors, or nil if it is not known.
func NewPicture(kind Kind, width, height int, alpha bool, meaning *Color) *Picture {
	const bits = 8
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

// Downsampling is a method that decreases the number of samples of the color differences.
type Downsampling uint8

// These are the values of [Downsampling].
const (
	// AverageColor calculates the average of four RGB colors, and then the color differences.
	AverageColor Downsampling = iota
	// AverageDifference calculates the color differences of each pixel, and then their average.
	AverageDifference
	// Nearest uses one pixel of four. It is only for pictures that have color differences. For the others, it is AverageColor.
	Nearest
)

// Subsampled returns a picture that has color differences with half of the width and the height.
//
// Parameters:
//   - method: the method for the color differences.
func (p *Picture) Subsampled(method Downsampling) *Picture {
	if p.model == gray {
		return p
	}
	result := &Picture{Width: p.Width, Height: p.Height, Alpha: p.Alpha, model: ycbcr, shiftX: 1, shiftY: 1, meaning: p.meaning}
	source := p.Color
	if p.model == rgb {
		result.meaning = p.meaning.orUsual()
		c := newConverter(result.meaning, p.Color[0].Bits)
		luma := newPlane(p.Width, p.Height, c.bits)
		parallel.Rows(p.Height, func(from, to int) {
			for y := from; y < to; y++ {
				c.luma(luma.Row(y), source[0].Row(y), source[1].Row(y), source[2].Row(y))
			}
		})
		if method != AverageDifference {
			small := make([]*Plane, len(source))
			for i, plane := range source {
				small[i] = plane.halved(average)
			}
			blue, red := c.differences(small)
			result.Color = []*Plane{luma, blue, red}
			return result
		}
		blue, red := c.differences(source)
		source = []*Plane{luma, blue, red}
	}
	filter := roundedAverage
	if method == Nearest {
		filter = nearest
	}
	result.Color = []*Plane{source[0], source[1].halved(filter), source[2].halved(filter)}
	return result
}

// These functions change up to four adjacent samples to one sample. The parameters are the first sample, the sum of all samples, and
// their number.
func average(_, sum, count uint32) uint32        { return sum / count }
func roundedAverage(_, sum, count uint32) uint32 { return (sum + count/2) / count }
func nearest(first, _, _ uint32) uint32          { return first }

// halved returns a plane with half of the width and the height.
//
// Parameters:
//   - filter: the function that calculates one sample.
func (p *Plane) halved(filter func(first, sum, count uint32) uint32) *Plane {
	result := newPlane((p.Width+1)/2, (p.Height+1)/2, p.Bits)
	parallel.Rows(result.Height, func(from, to int) {
		for y := from; y < to; y++ {
			top, bottom, rows := p.Row(2*y), []uint16(nil), uint32(1)
			if bottom = top; 2*y+1 < p.Height {
				bottom, rows = p.Row(2*y+1), 2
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
	factors [3][3]float32
	full    bool
	bits    int
}

// newConverter returns a converter.
//
// Parameters:
//   - to: the meaning of the result.
//   - bits: the number of bits of a sample.
func newConverter(to Color, bits int) converter { return converter{to.fromRGB(), to.Full, bits} }

// luma calculates the brightness of a row.
//
// Parameters:
//   - to: the result.
//   - red, green, blue: the samples.
func (c converter) luma(to, red, green, blue []uint16) {
	const limitedRange, highest, lowest = 0.85547, 219, 16 // These values are for 8 bits.
	f := c.factors[0]
	red, green, blue = red[:len(to)], green[:len(to)], blue[:len(to)]
	for x := range to {
		v := weighted(f, float32(red[x]), float32(green[x]), float32(blue[x]))
		if c.full {
			to[x] = toSample(v, 1<<c.bits-1)
		} else {
			to[x] = toSample(float32(v*limitedRange), highest) + lowest
		}
	}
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
func (c converter) differences(from []*Plane) (blue, red *Plane) {
	const limitedRange = 0.875
	first := from[0]
	blue, red = newPlane(first.Width, first.Height, c.bits), newPlane(first.Width, first.Height, c.bits)
	top, middle := int32(1)<<c.bits-1, float32(int32(1)<<(c.bits-1))
	parallel.Rows(first.Height, func(start, end int) {
		for y := start; y < end; y++ {
			b, r := blue.Row(y), red.Row(y)
			rows := [3][]uint16{from[0].Row(y)[:len(b)], from[1].Row(y)[:len(b)], from[2].Row(y)[:len(b)]}
			for x := range b {
				v0, v1, v2 := float32(rows[0][x]), float32(rows[1][x]), float32(rows[2][x])
				cb, cr := weighted(c.factors[1], v0, v1, v2), weighted(c.factors[2], v0, v1, v2)
				if !c.full {
					cb, cr = float32(cb*limitedRange), float32(cr*limitedRange)
				}
				b[x], r[x] = toSample(cb+middle, top), toSample(cr+middle, top)
			}
		}
	})
	return blue, red
}
