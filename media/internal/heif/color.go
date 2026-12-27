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

// Changed: ported to Go from nclx.cc and the files in color-conversion in libheif 1.23.7.

package heif

import (
	"math"

	"github.com/avsuite-go/picturemagic/internal/parallel"
)

// Color tells how the components of a picture give colors. The numbers are those of the standard H.273.
type Color struct {
	Primaries, Transfer, Matrix uint16
	Full                        bool // The samples use the full range of their bits.
}

// These are the matrices with a special calculation.
const (
	matrixRGB         = 0
	matrixUnknown     = 2
	matrixYCgCo       = 8
	matrixSMPTE2085   = 11
	matrixDerived     = 12
	matrixDerivedToo  = 13
	matrixICtCp       = 14
	matrixYCgCoEven   = 16
	matrixYCgCoOdd    = 17
	matrixRec601      = 6
	primariesSRGB     = 1
	transferSRGB      = 13
	limitedLuma       = 1.1689 // The factors for samples with a limited range.
	limitedChroma     = 1.1429
	unknownColorValue = 2
)

// IsKnown tells if at least one of the numbers has information.
func (c Color) IsKnown() bool { return c != unknownColor }

// orUsual returns the values with the usual numbers in place of the unknown ones.
func (c Color) orUsual() Color {
	if c.Matrix == matrixUnknown {
		c.Matrix = matrixRec601
	}
	if c.Primaries == unknownColorValue {
		c.Primaries = primariesSRGB
	}
	if c.Transfer == unknownColorValue {
		c.Transfer = transferSRGB
	}
	return c
}

// unknownColor is the value of a file or a decoder that does not give the meaning of the colors.
var unknownColor = Color{unknownColorValue, unknownColorValue, unknownColorValue, true}

// primaries has the positions of the green, blue, red and white colors for each number.
var primaries = map[uint16][8]float32{
	1:  {0.300, 0.600, 0.150, 0.060, 0.640, 0.330, 0.3127, 0.3290},
	4:  {0.21, 0.71, 0.14, 0.08, 0.67, 0.33, 0.310, 0.316},
	5:  {0.29, 0.60, 0.15, 0.06, 0.64, 0.33, 0.3127, 0.3290},
	6:  {0.310, 0.595, 0.155, 0.070, 0.630, 0.340, 0.3127, 0.3290},
	7:  {0.310, 0.595, 0.155, 0.070, 0.630, 0.340, 0.3127, 0.3290},
	8:  {0.243, 0.692, 0.145, 0.049, 0.681, 0.319, 0.310, 0.316},
	9:  {0.170, 0.797, 0.131, 0.046, 0.708, 0.292, 0.3127, 0.3290},
	10: {0.0, 1.0, 0.0, 0.0, 1.0, 0.0, 0.333333, 0.33333},
	11: {0.265, 0.690, 0.150, 0.060, 0.680, 0.320, 0.314, 0.351},
	12: {0.265, 0.690, 0.150, 0.060, 0.680, 0.320, 0.3127, 0.3290},
	22: {0.295, 0.605, 0.155, 0.077, 0.630, 0.340, 0.3127, 0.3290},
}

// lumaWeights has the parts of red and blue in the brightness for each matrix.
var lumaWeights = map[uint16][2]float32{
	1: {0.2126, 0.0722}, 4: {0.30, 0.11}, 5: {0.299, 0.114}, 6: {0.299, 0.114}, 7: {0.212, 0.087}, 9: {0.2627, 0.0593}, 10: {0.2627, 0.0593},
}

// weights returns the parts of red and blue in the brightness. Both are 0 if they are not known.
func (c Color) weights() (red, blue float32) {
	if c.Matrix != matrixDerived && c.Matrix != matrixDerivedToo {
		w := lumaWeights[c.Matrix]
		return w[0], w[1]
	}
	p, found := primaries[c.Primaries]
	if !found {
		return 0, 0
	}
	gx, gy, bx, by, rx, ry, wx, wy := p[0], p[1], p[2], p[3], p[4], p[5], p[6], p[7]
	zr, zg, zb, zw := 1-(rx+ry), 1-(gx+gy), 1-(bx+by), 1-(wx+wy)
	// cross returns a×d − b×c. The conversions prevent a different result on processors that can add and multiply in one step.
	cross := func(a, d, b, c float32) float32 { return float32(a*d) - float32(b*c) }
	sum := func(a, x, b, y, c, z float32) float32 { return float32(a*x) + float32(b*y) + float32(c*z) }
	whole := wy * sum(rx, cross(gy, zb, by, zg), gx, cross(by, zr, ry, zb), bx, cross(ry, zg, gy, zr))
	if whole == 0 {
		return 0, 0
	}
	red = float32(ry*sum(wx, cross(gy, zb, by, zg), wy, cross(bx, zg, gx, zb), zw, cross(gx, by, bx, gy))) / whole
	blue = float32(by*sum(wx, cross(ry, zg, gy, zr), wy, cross(gx, zr, rx, zg), zw, cross(rx, gy, gx, ry))) / whole
	return red, blue
}

// factors has the factors that change color differences to RGB.
type factors struct{ redCr, greenCb, greenCr, blueCb float32 }

// toRGB returns the factors that change color differences to RGB.
func (c Color) toRGB() factors {
	red, blue := c.weights()
	if red == 0 && blue == 0 {
		return factors{1.402, -0.344136, -0.714136, 1.772}
	}
	return factors{
		redCr:   2 * (-red + 1),
		greenCb: float32(2*blue*(-blue+1)) / (blue + red - 1),
		greenCr: float32(2*red*(-red+1)) / (blue + red - 1),
		blueCb:  2 * (-blue + 1),
	}
}

// fromRGB returns the factors that change RGB to brightness and color differences.
func (c Color) fromRGB() [3][3]float32 {
	red, blue := c.weights()
	if red == 0 && blue == 0 {
		return [3][3]float32{{0.299, 0.587, 0.114}, {-0.168735, -0.331264, 0.5}, {0.5, -0.418688, -0.081312}}
	}
	green := 1 - red - blue
	return [3][3]float32{
		{red, green, blue},
		{-red / (1 - blue) / 2, -green / (1 - blue) / 2, 0.5},
		{0.5, -green / (1 - red) / 2, -blue / (1 - red) / 2},
	}
}

// toSample changes a number to a sample.
//
// Parameters:
//   - v: the number.
//   - top: the highest sample.
func toSample(v float32, top int32) uint16 { return clip(int32(v+0.5), top) }

// clip limits a number to the range of a sample.
//
// Parameters:
//   - v: the number.
//   - top: the highest sample.
func clip(v, top int32) uint16 { return uint16(min(max(v, 0), top)) }

// Options selects the method to make color planes with all samples.
type Options struct {
	Bilinear    bool // Calculate the missing color samples from their neighbors. If false, copy the nearest one.
	Interleaved bool // Select the rules of libheif for pixels with adjacent samples. The rules for separate planes are different.
}

// RGB returns the picture with red, green and blue planes. All planes of the result have the same number of bits.
func (p *Picture) RGB(o Options) (*Picture, error) {
	bits := p.Color[0].Bits
	alpha := p.Alpha.withBits(bits)
	if p.model == rgb {
		result := *p
		result.Alpha = alpha
		return &result, nil
	}
	if p.model == gray {
		if bits == 8 && o.Interleaved {
			y := p.Color[0]
			return &Picture{Width: p.Width, Height: p.Height, Color: []*Plane{y, y, y}, Alpha: alpha, model: rgb}, nil
		}
		p = p.withNeutralColor()
	}
	if p.Color[1].Bits != bits || p.Color[2].Bits != bits {
		return nil, unsupported("components with different numbers of bits")
	}
	if o.Bilinear {
		p = p.upsample()
	}
	row, err := p.converter(o.Interleaved)
	if err != nil {
		return nil, err
	}
	result := &Picture{Width: p.Width, Height: p.Height, Alpha: alpha, model: rgb, meaning: p.meaning}
	for range 3 {
		result.Color = append(result.Color, newPlane(p.Width, p.Height, bits))
	}
	parallel.Rows(p.Height, func(from, to int) {
		cb, cr := make([]uint16, p.Width), make([]uint16, p.Width)
		for y := from; y < to; y++ {
			expandRow(cb, p.Color[1].Row(y>>p.shiftY), p.shiftX)
			expandRow(cr, p.Color[2].Row(y>>p.shiftY), p.shiftX)
			row(p.Color[0].Row(y), cb, cr, [3][]uint16{result.Color[0].Row(y), result.Color[1].Row(y), result.Color[2].Row(y)})
		}
	})
	return result, nil
}

// expandRow makes a row with a sample for each pixel.
//
// Parameters:
//   - row: the result.
//   - source: the row with the samples.
//   - shift: 1 if each sample is for two pixels, or else 0.
func expandRow(row, source []uint16, shift int) {
	if shift == 0 {
		copy(row, source)
		return
	}
	for x := range row {
		row[x] = source[x>>1]
	}
}

// withBits returns the plane with a different number of bits for each sample. A nil plane stays nil.
//
// Parameters:
//   - bits: the number of bits.
func (p *Plane) withBits(bits int) *Plane {
	if p == nil || p.Bits == bits {
		return p
	}
	result := newPlane(p.Width, p.Height, bits)
	for i, v := range p.Pix {
		if bits < p.Bits {
			v >>= p.Bits - bits
		} else {
			v = v<<(bits-p.Bits) | v>>(2*p.Bits-bits)
		}
		result.Pix[i] = v
	}
	return result
}

// withNeutralColor returns a gray picture with planes for the color differences. libheif ignores the meaning of the colors here, thus
// the samples do not change.
func (p *Picture) withNeutralColor() *Picture {
	result, bits := *p, p.Color[0].Bits
	result.meaning = unknownColor
	plane := newPlane((p.Width+1)/2, (p.Height+1)/2, bits).fill(1 << (bits - 1))
	result.Color, result.model, result.shiftX, result.shiftY = []*Plane{p.Color[0], plane, plane}, ycbcr, 1, 1
	return &result
}

// rowConverter changes one row of a picture to RGB.
//
// Parameters:
//   - y, cb, cr: the samples of the picture, with one for each pixel.
//   - to: the red, green and blue rows of the result.
type rowConverter func(y, cb, cr []uint16, to [3][]uint16)

// converter returns the function that changes a row of the picture to RGB. libheif has several methods with different precision.
//
// Parameters:
//   - fast: permit the methods for pixels with adjacent samples.
func (p *Picture) converter(fast bool) (rowConverter, error) {
	c, bits := p.meaning, p.Color[0].Bits
	top, half := int32(1)<<bits-1, int32(1)<<(bits-1)
	special := c.Matrix == matrixRGB || c.Matrix == matrixYCgCo || c.Matrix == matrixSMPTE2085 || c.Matrix == matrixICtCp
	fast = fast && p.shiftY == 1 && !special
	switch {
	case fast && bits == 8 && c.Full:
		return integerRow(c.toRGB()), nil
	case fast && bits > 8:
	case c.Matrix == matrixSMPTE2085 || c.Matrix == matrixICtCp || c.Matrix == matrixYCgCoOdd:
		return nil, unsupported("the color matrix %d", c.Matrix)
	case c.Matrix == matrixRGB:
		return identityRow(c.Full, bits), nil
	case c.Matrix == matrixYCgCo:
		return func(y, cb, cr []uint16, to [3][]uint16) {
			for x, v := range y {
				v, u, w := int32(v), int32(cb[x])-half, int32(cr[x])-half
				to[0][x], to[1][x], to[2][x] = clip(v-u+w, top), clip(v+u, top), clip(v-u-w, top)
			}
		}, nil
	case c.Matrix == matrixYCgCoEven:
		if bits > 14 {
			return nil, unsupported("the color matrix %d with %d bits", c.Matrix, bits)
		}
		return func(y, cb, cr []uint16, to [3][]uint16) {
			for x, v := range y {
				u, w := int16(cb[x])-int16(half), int16(cr[x])-int16(half)
				t := int16(v) - u>>1
				green, blue := t+u, t-w>>1
				to[0][x], to[1][x], to[2][x] = clip(int32(blue+w)*4, top), clip(int32(green)*4, top), clip(int32(blue)*4, top)
			}
		}, nil
	}
	return floatRow(c, bits), nil
}

// identityRow returns the converter for a picture whose planes are green, blue and red.
//
// Parameters:
//   - full: the samples have the full range.
//   - bits: the number of bits of a sample.
func identityRow(full bool, bits int) rowConverter {
	if full {
		return func(y, cb, cr []uint16, to [3][]uint16) {
			copy(to[0], cr)
			copy(to[1], y)
			copy(to[2], cb)
		}
	}
	top, offset := int32(1)<<bits-1, float32(int(16)<<(bits-8))
	return func(y, cb, cr []uint16, to [3][]uint16) {
		for x, v := range y {
			to[0][x] = toSample(float32((float32(cr[x])-offset)*limitedChroma), top)
			to[1][x] = toSample(float32((float32(v)-offset)*limitedLuma), top)
			to[2][x] = toSample(float32((float32(cb[x])-offset)*limitedChroma), top)
		}
	}
}

// integerRow returns the converter for 8-bit samples with the full range. It uses integers with 8 bits after the point.
//
// Parameters:
//   - f: the factors for the color differences.
func integerRow(f factors) rowConverter {
	fixed := func(v float32) int32 { return int32(math.Round(float64(v) * 256)) }
	redCr, greenCb, greenCr, blueCb := fixed(f.redCr), fixed(f.greenCb), fixed(f.greenCr), fixed(f.blueCb)
	return func(y, cb, cr []uint16, to [3][]uint16) {
		red, green, blue := to[0][:len(y)], to[1][:len(y)], to[2][:len(y)]
		cb, cr = cb[:len(y)], cr[:len(y)]
		for x, v := range y {
			v, u, w := int32(v), int32(cb[x])-128, int32(cr[x])-128
			red[x] = clip(v+(redCr*w+128)>>8, 255)
			green[x] = clip(v+(greenCb*u+greenCr*w+128)>>8, 255)
			blue[x] = clip(v+(blueCb*u+128)>>8, 255)
		}
	}
}

// floatRow returns the converter for all other pictures.
//
// Parameters:
//   - c: the meaning of the colors.
//   - bits: the number of bits of a sample.
func floatRow(c Color, bits int) rowConverter {
	f, top, half := c.toRGB(), int32(1)<<bits-1, int32(1)<<(bits-1)
	offset, luma, chroma := float32(0), float32(1), float32(1)
	if !c.Full {
		offset, luma, chroma = float32(int(16)<<(bits-8)), limitedLuma, limitedChroma
	}
	return func(y, cb, cr []uint16, to [3][]uint16) {
		red, green, blue := to[0][:len(y)], to[1][:len(y)], to[2][:len(y)]
		cb, cr = cb[:len(y)], cr[:len(y)]
		for x, v := range y {
			v := float32((float32(v) - offset) * luma)
			u, w := float32(float32(int32(cb[x])-half)*chroma), float32(float32(int32(cr[x])-half)*chroma)
			red[x] = toSample(v+float32(f.redCr*w), top)
			green[x] = toSample(v+float32(f.greenCb*u)+float32(f.greenCr*w), top)
			blue[x] = toSample(v+float32(f.blueCb*u), top)
		}
	}
}

// withoutSubsampling returns a picture that has all samples of the color differences. A transformation with an odd size needs this.
// The samples of the result have the full range, because libheif does the same.
//
// Parameters:
//   - needed: false returns the same picture.
func (p *Picture) withoutSubsampling(needed bool) (*Picture, error) {
	if !needed {
		return p, nil
	}
	c := p.meaning.orUsual()
	if c.Full && c.Matrix != matrixRGB {
		return p.upsample(), nil
	}
	colors, err := p.RGB(Options{})
	if err != nil {
		return nil, err
	}
	p = &Picture{Width: p.Width, Height: p.Height, Color: colors.Color, Alpha: p.Alpha, model: ycbcr, meaning: c}
	p.meaning.Full = true
	red, green, blue := p.Color[0], p.Color[1], p.Color[2]
	switch c.Matrix {
	case matrixRGB:
		p.Color = []*Plane{green, blue, red}
		return p, nil
	case matrixYCgCo:
		half, top := int32(1)<<(red.Bits-1), int32(red.top())
		for i := range red.Pix {
			r, g, b := int32(red.Pix[i]), int32(green.Pix[i]), int32(blue.Pix[i])
			red.Pix[i] = uint16(g/2 + (r+b)/4)
			green.Pix[i], blue.Pix[i] = clip(g/2-(r+b)/4+half, top), clip((r-b)/2+half, top)
		}
		return p, nil
	}
	m, half, top := c.fromRGB(), float32(int32(1)<<(red.Bits-1)), int32(red.top())
	mix := func(f [3]float32, r, g, b float32) float32 {
		return float32(r*f[0]) + float32(g*f[1]) + float32(b*f[2])
	}
	for i := range red.Pix {
		r, g, b := float32(red.Pix[i]), float32(green.Pix[i]), float32(blue.Pix[i])
		red.Pix[i] = toSample(mix(m[0], r, g, b), top)
		green.Pix[i], blue.Pix[i] = toSample(mix(m[1], r, g, b)+half, top), toSample(mix(m[2], r, g, b)+half, top)
	}
	return p, nil
}

// upsample returns a picture that has all samples of the color differences. It calculates the new samples from their neighbors.
func (p *Picture) upsample() *Picture {
	if p.model != ycbcr || p.shiftX == 0 && p.shiftY == 0 || p.meaning.Matrix == matrixRGB {
		return p
	}
	result := *p
	result.meaning = p.meaning.orUsual() // libheif replaces the unknown numbers in this conversion.
	result.shiftX, result.shiftY = 0, 0
	result.Color = []*Plane{p.Color[0], nil, nil}
	for i, source := range p.Color[1:] {
		plane := newPlane(p.Width, p.Height, source.Bits)
		result.Color[i+1] = plane
		parallel.Rows(p.Height, func(from, to int) {
			for y := from; y < to; y++ {
				near, far := source.Row(y>>p.shiftY), source.Row(y>>p.shiftY)
				if other := (y - 1 + 2*(y&1)) >> 1; p.shiftY == 1 && other >= 0 && other < source.Height {
					far = source.Row(other)
				}
				upsampleRow(plane.Row(y), near, far, p.shiftY == 1 && y > 0 && (y < p.Height-1 || p.Height&1 != 0))
			}
		})
	}
	return &result
}

// upsampleRow calculates one row with a sample for each pixel.
//
// Parameters:
//   - row: the result.
//   - near, far: the nearest row of the source, and the row on the other side.
//   - both: use the two rows. If false, only the nearest row is used.
func upsampleRow(row, near, far []uint16, both bool) {
	last := len(row) - 1
	for x := range row {
		i, j := x>>1, (x-1+2*(x&1))>>1
		edge := x == 0 || x == last && x&1 != 0 || j >= len(near)
		a, c := uint32(near[i]), uint32(far[i])
		switch {
		case edge && !both:
			row[x] = uint16(a)
		case edge:
			row[x] = uint16((3*a + c + 2) / 4)
		case !both:
			row[x] = uint16((3*a + uint32(near[j]) + 2) / 4)
		default:
			row[x] = uint16((9*a + 3*uint32(near[j]) + 3*c + uint32(far[j]) + 8) / 16)
		}
	}
}
