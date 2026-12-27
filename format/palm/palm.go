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

// Changed: ported to Go from coders/palm.c in ImageMagick 7.1.2-39.

// Package palm reads and writes the bitmaps of the computers of Palm. A file can have the same image with several depths.
package palm

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "PALM", Description: "Palm pixmap", Decode: decode, Encode: encode})
}

// These are the bits of the field for special functions.
const (
	flagCompressed  = 0x8000
	flagPalette     = 0x4000
	flagTransparent = 0x2000
	flagColor       = 0x0400 // The pixels have components.
)

// These are the methods of the compression.
const (
	methodRows = 0 // The file has only the bytes that are different from those of the row before.
	methodRuns = 1
	methodNone = 0xff
)

// header has the numbers at the start of an image.
type header struct {
	Width, Height uint16
	Stride        uint16 // The number of bytes of a row.
	Flags         uint16
	Bits          uint8
	Version       uint8
	Next          uint16 // The distance to the next image, in units of 4 bytes. The value 0 tells that this is the last image.
	Transparent   uint8  // The number of the transparent color.
	Method        uint8
	_             uint16
}

// headerSize is the number of bytes of the header.
const headerSize = 16

// colorSize is the number of bytes after the header of an image with 16 bits. They have the number of bits of each component, and
// the transparent color.
const colorSize = 8

// These are the largest values of the components of a color with 16 bits.
const (
	limitRed   = 31
	limitGreen = 63
	limitBlue  = 31
)

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// system has the colors of an image with 8 bits that has no palette in the file.
var system = systemPalette()

// systemPalette returns the colors of the operating system.
func systemPalette() [256]raster.Color {
	var palette [256]raster.Color
	n := 0
	// add stores the next color.
	add := func(red, green, blue uint8) {
		palette[n] = raster.Color{Red: raster.From8(red), Green: raster.From8(green), Blue: raster.From8(blue), Alpha: raster.Max}
		n++
	}
	// The first colors have 6 values for each component. First come the three high values of blue, then the others.
	levels := [6]uint8{255, 204, 153, 102, 51, 0}
	for _, blues := range [2][]uint8{levels[:3], levels[3:]} {
		for _, red := range levels {
			for _, blue := range blues {
				for _, green := range levels {
					add(red, green, blue)
				}
			}
		}
	}
	n-- // The last color is black. It comes after the grays.
	for _, gray := range [10]uint8{17, 34, 68, 85, 119, 136, 170, 187, 221, 238} {
		add(gray, gray, gray)
	}
	add(192, 192, 192)
	add(128, 0, 0)
	add(128, 0, 128)
	add(0, 128, 0)
	add(0, 128, 128)
	for n < len(palette) {
		add(0, 0, 0)
	}
	return palette
}
