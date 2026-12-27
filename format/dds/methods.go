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

// Changed: ported to Go from coders/dds.c in ImageMagick 7.1.2-39.

package dds

import (
	"math/bits"

	"github.com/avsuite-go/picturemagic/raster"
)

// opaque is the alpha value of an opaque pixel.
const opaque = raster.Max

// pixel has the samples for red, green, blue and alpha.
type pixel [4]uint16

// bytePixel returns a pixel from samples with 8 bits.
func bytePixel(red, green, blue, alpha uint8) pixel {
	return pixel{257 * uint16(red), 257 * uint16(green), 257 * uint16(blue), 257 * uint16(alpha)}
}

// method is a method to store pixels in blocks.
type method struct {
	side        int // The number of columns and rows of a block.
	bytes       int // The size of a block.
	compression raster.Compression
	decode      func(pixels *[16]pixel, block []byte)
	alpha       bool // The images have an alpha channel.
	maybe       bool // The images have an alpha channel only if they have transparent pixels.
	gray        bool
	onlyAlpha   bool // The images have no colors.
}

// size returns the number of bytes for an image.
func (m *method) size(width, height int) int {
	return (width + m.side - 1) / m.side * ((height + m.side - 1) / m.side) * m.bytes
}

// These are the methods with compression.
var (
	bc1 = &method{side: 4, bytes: 8, compression: raster.CompressionDXT1, decode: decodeBC1, maybe: true}
	bc2 = &method{side: 4, bytes: 16, compression: raster.CompressionDXT3, decode: decodeBC2, alpha: true}
	bc3 = &method{side: 4, bytes: 16, compression: raster.CompressionDXT5, decode: decodeBC3, alpha: true}
	bc5 = &method{side: 4, bytes: 16, compression: raster.CompressionBC5, decode: decodeBC5}
	bc7 = &method{side: 4, bytes: 16, compression: raster.CompressionBC7, decode: decodeBC7, alpha: true}
)

// simple returns a method without compression.
//
// Parameters:
//   - bytes: the number of bytes of a pixel.
//   - alpha: tells if the pixels have alpha.
//   - decode: changes one pixel.
func simple(bytes int, alpha bool, decode func(block []byte) pixel) *method {
	return &method{side: 1, bytes: bytes, alpha: alpha, compression: raster.CompressionNone,
		decode: func(pixels *[16]pixel, block []byte) { pixels[0] = decode(block) }}
}

// These are the values of extension.Method that ImageMagick knows. The second number is for the space SRGB, which the reader always uses.
const (
	formatRGB10A2 = 24
	formatRGBA8   = 28
	formatRGBA8S  = 29
	formatR8      = 61
	formatBC1     = 71
	formatBC1S    = 72
	formatBC2     = 74
	formatBC2S    = 75
	formatBC3     = 77
	formatBC3S    = 78
	formatBC5     = 83
	formatB5G6R5  = 85
	formatBGR5A1  = 86
	formatBGRA8   = 87
	formatBGRX8   = 88
	formatBGRA8S  = 91
	formatBGRX8S  = 93
	formatBC7     = 98
	formatBC7S    = 99
)

// findMethod returns the method that the header selects.
func (r *reader) findMethod() (*method, error) {
	switch {
	case r.PixelFlags&pixelRGB != 0 || r.PixelFlags&(pixelAlpha|pixelLuminance) == pixelLuminance:
		if r.PixelFlags&pixelHasAlpha != 0 {
			return r.withAlpha(), nil
		}
		return r.withoutAlpha()
	case r.PixelFlags&pixelAlpha != 0:
		if r.Bits != 8 {
			return nil, errMethod
		}
		m := simple(1, true, func(b []byte) pixel { return bytePixel(0, 0, 0, b[0]) })
		m.onlyAlpha = true
		return m, nil
	case r.PixelFlags&pixelCode == 0:
		return nil, errMethod
	}
	switch r.FourCC {
	case codeATI2, codeBC5U:
		return bc5, nil
	case codeDXT1:
		return bc1, nil
	case codeDXT3:
		return bc2, nil
	case codeDXT5:
		return bc3, nil
	case codeDX10:
		if r.Dimension == flatTexture {
			return r.findExtension()
		}
	}
	return nil, errMethod
}

// findExtension returns the method that the extension of the header selects.
func (r *reader) findExtension() (*method, error) {
	switch r.Method {
	case formatR8, formatB5G6R5, formatBGRX8, formatBGRX8S:
		return r.withoutAlpha()
	case formatRGB10A2, formatRGBA8, formatRGBA8S, formatBGR5A1, formatBGRA8, formatBGRA8S:
		return r.withAlpha(), nil
	case formatBC1, formatBC1S:
		return bc1, nil
	case formatBC2, formatBC2S:
		return bc2, nil
	case formatBC3, formatBC3S:
		return bc3, nil
	case formatBC5:
		return bc5, nil
	case formatBC7, formatBC7S:
		return bc7, nil
	}
	return nil, errMethod
}

// withoutAlpha returns the method for pixels that have no compression and no alpha.
func (r *reader) withoutAlpha() (*method, error) {
	switch {
	case r.Bits == 8 || r.Method == formatR8:
		m := simple(1, false, func(b []byte) pixel { return bytePixel(b[0], b[0], b[0], 255) })
		m.gray = true
		return m, nil
	case r.Bits == 16 || r.Method == formatB5G6R5:
		usual := masks{Red: 0xf800, Green: 0x7e0, Blue: 0x1f}
		if r.Bits == 16 && r.Masks != usual {
			return nil, errMethod
		}
		if r.Masks.Red|r.Masks.Green|r.Masks.Blue == 0 {
			r.Masks = usual
		}
		r.Masks.Alpha = 0
		return simple(2, false, r.Masks.decoder()), nil
	}
	size := 3
	if r.Bits == 32 || r.Method == formatBGRX8 || r.Method == formatBGRX8S {
		size = 4
	}
	if (r.Masks == masks{Red: 0xff, Green: 0xff00, Blue: 0xff0000}) {
		return simple(size, false, func(b []byte) pixel { return bytePixel(b[0], b[1], b[2], 255) }), nil
	}
	return simple(size, false, func(b []byte) pixel { return bytePixel(b[2], b[1], b[0], 255) }), nil
}

// withAlpha returns the method for pixels that have alpha and no compression.
func (r *reader) withAlpha() *method {
	switch {
	case r.Bits == 16 || r.Method == formatBGR5A1:
		if (r.Masks == masks{}) {
			r.Masks = masks{Red: 0x7c00, Green: 0x3e0, Blue: 0x1f, Alpha: 0x8000}
		}
		decode := r.Masks.decoder()
		if s := r.Masks; s.Red == s.Green && s.Green == s.Blue || s.Green == 0 && s.Blue == 0 {
			m := simple(2, true, func(b []byte) pixel {
				gray := 257 * uint16(b[0])
				return pixel{gray, gray, gray, decode(b)[3]}
			})
			m.gray = true
			return m
		}
		return simple(2, true, decode)
	case r.Method == formatRGB10A2:
		return simple(4, true, func(b []byte) pixel {
			v := order.Uint32(b)
			scale := func(v, limit uint32) uint16 { return uint16(float64(v)/float64(limit)*raster.Max + 0.5) }
			return pixel{scale(v&0x3ff, 0x3ff), scale(v>>10&0x3ff, 0x3ff), scale(v>>20&0x3ff, 0x3ff), scale(v>>30, 3)}
		})
	case r.Method == formatRGBA8 || r.Method == formatRGBA8S || r.Masks == masks{Red: 0xff, Green: 0xff00, Blue: 0xff0000, Alpha: 0xff000000}:
		return simple(4, true, func(b []byte) pixel { return bytePixel(b[0], b[1], b[2], b[3]) })
	}
	return simple(4, true, func(b []byte) pixel { return bytePixel(b[2], b[1], b[0], b[3]) })
}

// decoder returns a function that gets the components from a pixel with 16 bits. A component without a mask is 0.
func (s masks) decoder() func(block []byte) pixel {
	return func(block []byte) pixel {
		v := uint32(order.Uint16(block))
		part := func(mask uint32) uint8 {
			if mask == 0 {
				return 0
			}
			shift := bits.TrailingZeros32(mask)
			highest := uint64(mask >> shift)
			return uint8((uint64(v&mask>>shift)*255 + highest/2) / highest)
		}
		return bytePixel(part(s.Red), part(s.Green), part(s.Blue), part(s.Alpha))
	}
}

// paletteBC1 calculates the four colors of a block.
//
// Parameters:
//   - block: the 8 bytes with the colors.
//   - four: always gives four opaque colors. If it is false, the order of the two colors can select black and transparent for the last one.
func paletteBC1(block []byte, four bool) (palette [4][4]uint8) {
	first, second := order.Uint16(block), order.Uint16(block[2:])
	for i, v := range []uint16{first, second} {
		red, green, blue := uint8(v>>11), uint8(v>>5&0x3f), uint8(v&0x1f)
		palette[i] = [4]uint8{red<<3 | red>>2, green<<2 | green>>4, blue<<3 | blue>>2, 255}
	}
	palette[2][3] = 255
	if four || first > second {
		palette[3][3] = 255
	}
	for i := range 3 {
		a, b := int(palette[0][i]), int(palette[1][i])
		if four || first > second {
			palette[2][i], palette[3][i] = uint8((2*a+b)/3), uint8((a+2*b)/3)
		} else {
			palette[2][i] = uint8((a + b) / 2)
		}
	}
	return palette
}

// colorsBC1 writes the colors and the alpha values of a block. For the parameters, refer to [paletteBC1].
func colorsBC1(pixels *[16]pixel, block []byte, four bool) {
	palette, numbers := paletteBC1(block, four), order.Uint32(block[4:])
	for i := range pixels {
		c := &palette[numbers>>(2*i)&3]
		pixels[i] = bytePixel(c[0], c[1], c[2], c[3])
	}
}

// decodeBC1 decodes the method DXT1.
func decodeBC1(pixels *[16]pixel, block []byte) { colorsBC1(pixels, block, false) }

// transparent tells if an image of the method DXT1 has transparent pixels.
//
// Parameters:
//   - data: the blocks.
//   - width, height: the size of the image. The pixels outside have no effect.
func transparent(data []byte, width, height int) bool {
	columns := (width + 3) / 4
	for i := range len(data) / 8 {
		block := data[8*i:]
		if order.Uint16(block) > order.Uint16(block[2:]) {
			continue
		}
		numbers := order.Uint32(block[4:])
		for y := range min(4, height-i/columns*4) {
			for x := range min(4, width-i%columns*4) {
				if numbers>>(2*(4*y+x))&3 == 3 {
					return true
				}
			}
		}
	}
	return false
}

// decodeBC2 decodes the method DXT3.
func decodeBC2(pixels *[16]pixel, block []byte) {
	colorsBC1(pixels, block[8:], true)
	alphas := order.Uint64(block)
	for i := range pixels {
		pixels[i][3] = 17 * 257 * uint16(alphas>>(4*i)&0xf)
	}
}

// decodeBC3 decodes the method DXT5.
func decodeBC3(pixels *[16]pixel, block []byte) {
	colorsBC1(pixels, block[8:], true)
	for i, v := range ramp(block) {
		pixels[i][3] = 257 * uint16(v)
	}
}

// decodeBC5 decodes a method that has only red and green.
func decodeBC5(pixels *[16]pixel, block []byte) {
	red, green := ramp(block), ramp(block[8:])
	for i := range pixels {
		pixels[i] = bytePixel(red[i], green[i], 0, 255)
	}
}

// ramp decodes 8 bytes with one component. The data have two values, and three bits for each pixel select a value between them.
func ramp(block []byte) (values [16]uint8) {
	first, second := int(block[0]), int(block[1])
	palette := [8]uint8{0: block[0], 1: block[1], 7: 255}
	steps := 5
	if first > second {
		steps = 7
	}
	for i := 1; i < steps; i++ {
		palette[i+1] = uint8(((steps-i)*first + i*second) / steps)
	}
	numbers := order.Uint64(block) >> 16
	for i := range values {
		values[i] = palette[numbers>>(3*i)&7]
	}
	return values
}
