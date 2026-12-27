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

// Changed: ported to Go from coders/bmp.c, dib.c and icon.c in ImageMagick 7.1.2-39.

// Package dib has the parts that all bitmap formats of Windows use: rows, palettes and masks.
//
// The colors have the order blue, green and red. The size of a row in the file is a multiple of 4 bytes.
package dib

import "github.com/avsuite-go/picturemagic/raster"

// Stride returns the number of bytes of a row.
//
// Parameters:
//   - width: the number of pixels.
//   - bits: the number of bits of a pixel.
func Stride(width, bits int) int { return (width*bits + 31) / 32 * 4 }

// Unpack reads the color numbers of a row.
//
// Parameters:
//   - dst: receives one number for each pixel.
//   - src: the bytes of the row.
//   - bits: the number of bits of a color number: 1, 4 or 8.
func Unpack(dst, src []byte, bits int) {
	switch bits {
	case 1:
		for x := range dst {
			dst[x] = src[x/8] >> (7 - x%8) & 1
		}
	case 4:
		for x := range dst {
			dst[x] = src[x/2] >> (4 - x%2*4) & 15
		}
	default:
		copy(dst, src)
	}
}

// Pack writes the color numbers of a row.
//
// Parameters:
//   - dst: the bytes of the row. They must be 0.
//   - src: one number for each pixel. With 1 bit, all numbers other than 0 give 1.
//   - bits: the number of bits of a color number: 1, 4 or 8.
func Pack(dst, src []byte, bits int) {
	switch bits {
	case 1:
		for x, v := range src {
			dst[x/8] |= min(v, 1) << (7 - x%8)
		}
	case 4:
		for x, v := range src {
			dst[x/2] |= v & 15 << (4 - x%2*4)
		}
	default:
		copy(dst, src)
	}
}

// Palette reads the colors of a palette. All colors are opaque.
//
// Parameters:
//   - data: the bytes of the palette.
//   - size: the number of bytes of a color, 3 or 4. The byte 4 has no meaning.
func Palette(data []byte, size int) []raster.Color {
	palette := make([]raster.Color, len(data)/size)
	for i := range palette {
		c := data[i*size:]
		palette[i] = raster.Color{Red: raster.From8(c[2]), Green: raster.From8(c[1]), Blue: raster.From8(c[0]), Alpha: raster.Max}
	}
	return palette
}

// AppendPalette adds the bytes of a palette to a file.
//
// Parameters:
//   - dst: the file.
//   - palette: the colors.
//   - count: the number of colors in the file. If the palette has fewer colors, the others are black.
//   - size: the number of bytes of a color, 3 or 4.
func AppendPalette(dst []byte, palette []raster.Color, count, size int) []byte {
	for i := range count {
		var c raster.Color
		if i < len(palette) {
			c = palette[i]
		}
		entry := [4]byte{raster.To8(c.Blue), raster.To8(c.Green), raster.To8(c.Red)}
		dst = append(dst, entry[:size]...)
	}
	return dst
}

// bytes has the sample for each value of a byte.
var bytes = func() (table [256]float32) {
	for i := range table {
		table[i] = raster.From8(uint8(i))
	}
	return table
}()

// ReadColors reads a row with 8 bits for each component.
//
// Parameters:
//   - m: the image that receives the samples. It has three color channels.
//   - y: the number of the row in the image.
//   - src: the bytes of the row.
//   - size: the number of bytes of a pixel: 3, or 4 with alpha.
func ReadColors(m *raster.Image, y int, src []byte, size int) {
	row, n, alpha := m.Row(y), len(m.Channels()), m.Offset(raster.Alpha)
	for ; len(row) >= n; row, src = row[n:], src[size:] {
		p := src[:size]
		row[2], row[1], row[0] = bytes[p[0]], bytes[p[1]], bytes[p[2]]
		switch {
		case alpha < 0:
		case size == 4:
			row[alpha] = bytes[p[3]]
		default:
			row[alpha] = raster.Max
		}
	}
}

// WriteColors writes a row with 8 bits for each component.
//
// Parameters:
//   - dst: the bytes of the row.
//   - m: the image. The alpha value is 255 if the image has no alpha channel.
//   - y: the number of the row in the image.
//   - size: the number of bytes of a pixel: 3, or 4 with alpha.
func WriteColors(dst []byte, m *raster.Image, y, size int) {
	row, n, alpha := m.Row(y), len(m.Channels()), m.Offset(raster.Alpha)
	r, g, b := m.ColorOffsets()
	for ; len(row) >= n; row, dst = row[n:], dst[size:] {
		p := dst[:size]
		p[0], p[1], p[2] = raster.To8(row[b]), raster.To8(row[g]), raster.To8(row[r])
		if size == 4 {
			if p[3] = 255; alpha >= 0 {
				p[3] = raster.To8(row[alpha])
			}
		}
	}
}

// ReadMask reads a row of a transparency mask. A bit with the value 1 is a transparent pixel.
//
// Parameters:
//   - m: the image with an alpha channel.
//   - y: the number of the row in the image.
//   - src: the bytes of the row.
func ReadMask(m *raster.Image, y int, src []byte) {
	row, n, alpha := m.Row(y), len(m.Channels()), m.Offset(raster.Alpha)
	for x := range m.Width() {
		row[x*n+alpha] = raster.Max * float32(1-src[x/8]>>(7-x%8)&1)
	}
}

// WriteMask writes a row of a transparency mask.
//
// Parameters:
//   - dst: the bytes of the row. They must be 0.
//   - m: the image. If it has no alpha channel, the function writes nothing.
//   - y: the number of the row in the image.
func WriteMask(dst []byte, m *raster.Image, y int) {
	row, n, alpha := m.Row(y), len(m.Channels()), m.Offset(raster.Alpha)
	if alpha < 0 {
		return
	}
	for x := range m.Width() {
		if row[x*n+alpha] == 0 {
			dst[x/8] |= 0x80 >> (x % 8)
		}
	}
}

// PixelsPerMeter returns the resolution as the headers have it, before the function removes the fraction.
//
// Parameters:
//   - r: the resolution of the image.
func PixelsPerMeter(r raster.Resolution) (x, y float64) {
	if r.Unit == raster.PixelsPerCentimeter {
		return 100 * r.X, 100 * r.Y
	}
	return 100 * r.X / 2.54, 100 * r.Y / 2.54
}
