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

// Changed: ported to Go from coders/tga.c in ImageMagick 7.1.2-39.

// Package tga reads and writes the format Targa of Truevision. The names ICB, VDA and VST are for the same files.
package tga

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names. The files have no mark, thus only the name can select the format.
func init() {
	for _, name := range []string{"ICB", "TGA", "VDA", "VST"} {
		format.Register(&format.Format{Name: name, Module: "TGA", Description: "Truevision Targa image", Single: true,
			Decode: decode, Encode: encode})
	}
}

// These are the types of images.
const (
	typeNumbers = 1 // Color numbers and a palette.
	typeColor   = 2
	typeGray    = 3
	typeRuns    = 8 // The compressed images have this bit.
)

// These are the bits of the field for the attributes.
const (
	bitsAlpha     = 0x0f // The number of alpha bits.
	bitRight      = 0x10 // The first pixel of a row is on the right side.
	bitTop        = 0x20 // The first row is at the top.
	bitsInterlace = 0xc0
	interlace     = 0x80 // First the rows 0, 2, 4, and then the others.
)

// orientations has the position of the first pixel for the bits [bitRight] and [bitTop].
var orientations = [4]raster.Orientation{raster.BottomLeft, raster.BottomRight, raster.TopLeft, raster.TopRight}

// header has the numbers at the start of a file.
type header struct {
	Comment      uint8 // The length of the comment after the header.
	HasPalette   uint8
	Type         uint8
	PaletteStart uint16 // The number of the first color in the file.
	PaletteCount uint16
	PaletteBits  uint8
	X, Y         uint16
	Width        uint16
	Height       uint16
	Bits         uint8
	Attributes   uint8
}

// headerSize is the number of bytes of the header.
const headerSize = 18

// kind returns the type without the compression.
func (h *header) kind() uint8 { return h.Type &^ typeRuns }

// These describe the end of a file. It is optional, and it tells the position of more data.
const (
	footer     = "TRUEVISION-XFILE."
	footerSize = 26  // Two numbers, the text and a byte with the value 0.
	extension  = 495 // The number of bytes of the additional data.
)

// limit5 is the largest component of a color with 15 or 16 bits.
const limit5 = 31

// color5 returns the color of a number with 15 or 16 bits. The highest bit is for alpha, and the function ignores it.
func color5(v uint16) (red, green, blue float32) {
	return raster.FromRange(uint64(v>>10&limit5), limit5), raster.FromRange(uint64(v>>5&limit5), limit5),
		raster.FromRange(uint64(v&limit5), limit5)
}

// number5 returns the number with 16 bits for a color.
//
// Parameters:
//   - red, green, blue: the samples.
//   - opaque: sets the bit for alpha.
func number5(red, green, blue float32, opaque bool) uint16 {
	v := uint16(raster.ToRange(red, limit5)<<10 | raster.ToRange(green, limit5)<<5 | raster.ToRange(blue, limit5))
	if opaque {
		v |= 0x8000
	}
	return v
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }
