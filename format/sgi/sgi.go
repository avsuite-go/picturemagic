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

// Changed: ported to Go from coders/sgi.c in ImageMagick 7.1.2-39.

// Package sgi reads and writes the image files of Silicon Graphics. The rows go from the bottom to the top, and each component has
// its own rows.
package sgi

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "SGI", Description: "Irix RGB image", Detect: isSGI, Decode: decode, Encode: encode})
}

// mark is the first number of each image in a file.
const mark = 0x01da

// headerSize is the number of bytes before the pixels, or before the tables of compressed images.
const headerSize = 512

// header has the numbers at the start of an image.
type header struct {
	Mark          uint16
	Compressed    uint8
	Bytes         uint8 // The number of bytes of a sample.
	Dimension     uint16
	Width, Height uint16
	Planes        uint16 // The number of components.
	Low, High     uint32 // The smallest and the largest sample.
	_             uint32
	Name          [80]byte
	Palette       uint32 // The type of the palette. All types other than 0 are for old programs.
	_             [404]byte
}

// isSGI tells if a file has this format.
func isSGI(start []byte) bool { return len(start) >= 2 && binary.BigEndian.Uint16(start) == mark }

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// check finds errors in the numbers.
//
// Parameters:
//   - size: the number of bytes in the file.
func (h *header) check(size int) error {
	if h.Mark != mark || h.Compressed > 1 || h.Bytes < 1 || h.Bytes > 2 || h.Dimension < 1 || h.Dimension > 3 ||
		h.Planes < 1 || h.Planes > 4 || h.Palette != 0 || h.Width == 0 || h.Height == 0 {
		return invalid("header")
	}
	if int(h.Width)*int(h.Height)/255 > size {
		return invalid("size")
	}
	return nil
}

// samplesOf returns the sample for each number of a file.
//
// Parameters:
//   - size: the number of bytes of a number.
func samplesOf(size int) func(src []byte) float32 {
	if size == 2 {
		return func(src []byte) float32 { return raster.From16(binary.BigEndian.Uint16(src)) }
	}
	return func(src []byte) float32 { return raster.From8(src[0]) }
}

// limitOf returns the largest number.
//
// Parameters:
//   - size: the number of bytes of a number.
func limitOf(size int) uint32 {
	if size == 2 {
		return math.MaxUint16
	}
	return math.MaxUint8
}
