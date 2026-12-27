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

// Changed: ported to Go from MagickCore/quantum-private.h, MagickCore/attribute.c and coders/coders-private.h in ImageMagick 7.1.2-39.

// Package rows changes the rows of an image to bytes and back, for the simple formats that have one byte for each component.
package rows

import (
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/raster"
)

// Order has a letter for each byte of a pixel in a file, such as "BGRA". The letters are R, G, B and A for alpha.
type Order string

// These are the orders of the bytes in the usual formats.
const (
	RGB  Order = "RGB"
	BGR  Order = "BGR"
	RGBA Order = "RGBA"
	BGRA Order = "BGRA"
	ARGB Order = "ARGB"
	ABGR Order = "ABGR"
)

// at returns the position of the bytes in a pixel of the file. The position of alpha is negative if there is no alpha.
func (o Order) at() (red, green, blue, alpha int) {
	find := func(letter byte) int { return strings.IndexByte(string(o), letter) }
	return find('R'), find('G'), find('B'), find('A')
}

// samples has the sample for each value of a byte.
var samples = func() (table [256]float32) {
	for i := range table {
		table[i] = raster.From8(uint8(i))
	}
	return table
}()

// Read changes the bytes of a row to samples. A gray image gets the byte of blue, as in ImageMagick.
//
// If only the image has an alpha channel, the pixels are opaque. If only the file has alpha, the function ignores it.
//
// Parameters:
//   - m: the image that receives the samples.
//   - y: the number of the row in the image.
//   - src: the bytes of the row.
func (o Order) Read(m *raster.Image, y int, src []byte) {
	row, n, size := m.Row(y), len(m.Channels()), len(o)
	r, g, b := m.ColorOffsets()
	fromR, fromG, fromB, fromA := o.at()
	alpha := m.Offset(raster.Alpha)
	for ; len(row) >= n; row, src = row[n:], src[size:] {
		p := src[:size]
		row[r] = samples[p[fromR]]
		row[g] = samples[p[fromG]]
		row[b] = samples[p[fromB]]
		switch {
		case alpha < 0:
		case fromA < 0:
			row[alpha] = raster.Max
		default:
			row[alpha] = samples[p[fromA]]
		}
	}
}

// Write changes the samples of a row to bytes. The byte of alpha is 255 if the image has no alpha channel.
//
// Parameters:
//   - dst: the bytes of the row.
//   - m: the image.
//   - y: the number of the row in the image.
func (o Order) Write(dst []byte, m *raster.Image, y int) {
	row, n, size := m.Row(y), len(m.Channels()), len(o)
	r, g, b := m.ColorOffsets()
	toR, toG, toB, toA := o.at()
	alpha := m.Offset(raster.Alpha)
	for ; len(row) >= n; row, dst = row[n:], dst[size:] {
		p := dst[:size]
		p[toR], p[toG], p[toB] = raster.To8(row[r]), raster.To8(row[g]), raster.To8(row[b])
		switch {
		case toA < 0:
		case alpha < 0:
			p[toA] = 255
		default:
			p[toA] = raster.To8(row[alpha])
		}
	}
}

// ReadPlane changes bytes to the samples of one channel.
//
// Parameters:
//   - m: the image that receives the samples.
//   - y: the number of the row in the image.
//   - offset: the position of the channel in a pixel.
//   - src: one byte for each pixel of the row.
func ReadPlane(m *raster.Image, y, offset int, src []byte) {
	row, n := m.Row(y), len(m.Channels())
	for x, v := range src[:m.Width()] {
		row[x*n+offset] = samples[v]
	}
}

// WritePlane changes the samples of one channel to bytes.
//
// Parameters:
//   - dst: receives one byte for each pixel of the row.
//   - m: the image.
//   - y: the number of the row in the image.
//   - offset: the position of the channel in a pixel.
func WritePlane(dst []byte, m *raster.Image, y, offset int) {
	row, n := m.Row(y), len(m.Channels())
	for x := range dst[:m.Width()] {
		dst[x] = raster.To8(row[x*n+offset])
	}
}

// Bits writes one bit for each pixel. The first pixel is in the highest bit of a byte.
//
// Parameters:
//   - dst: the bytes of the row. The function changes all of them.
//   - m: the image.
//   - y: the number of the row in the image.
//   - dark: a dark pixel has the value 1. If it is false, a bright pixel has the value 1.
func Bits(dst []byte, m *raster.Image, y int, dark bool) {
	row, n := m.Row(y), len(m.Channels())
	r, g, b := m.ColorOffsets()
	clear(dst)
	for x := range m.Width() {
		p := row[x*n:]
		if (raster.Luma(p[r], p[g], p[b]) < raster.Max/2.0) == dark {
			dst[x/8] |= 0x80 >> (x % 8)
		}
	}
}

// Color returns the image with the colors red, green and blue, or gray. It converts only the images with other color spaces.
func Color(m *raster.Image) (*raster.Image, error) {
	if m.Space.IsSRGBCompatible() {
		return m, nil
	}
	return colors.Convert(m, raster.SRGB, colors.Options{})
}

// IsGray tells if all pixels are gray. The property "colorspace:auto-grayscale" with the value "false" prevents this.
func IsGray(m *raster.Image) bool {
	switch value, _ := m.Properties.Get("colorspace:auto-grayscale"); strings.ToLower(value) {
	case "false", "off", "no", "0":
		return false
	}
	return m.GrayType() != raster.TypeUnknown
}

// IsBlackWhite tells if all pixels are black or white.
func IsBlackWhite(m *raster.Image) bool {
	examined := *m
	if examined.Type != raster.Bilevel {
		examined.Type = raster.TypeUnknown // Then the function GrayType examines the pixels.
	}
	return examined.GrayType() == raster.Bilevel
}
