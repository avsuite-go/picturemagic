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

// Changed: ported to Go from coders/viff.c in ImageMagick 7.1.2-39.

// Package viff reads and writes the images of the program Khoros. The names are VIFF and XV.
//
// A file has a header with 1024 bytes, then an optional palette, and then one plane of samples for each component. There can be
// several images, one after the other.
package viff

import (
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the names. Only one of them can recognize a file, as in ImageMagick.
func init() {
	viff := format.Format{Name: "VIFF", Description: "Khoros Visualization image", Decode: decode, Encode: encode}
	xv := viff
	viff.Detect = isVIFF
	xv.Name, xv.Module = "XV", "VIFF"
	format.Register(&viff, &xv)
}

// mark is the first byte of each image.
const mark = 0xab

// isVIFF tells if a file has this format.
func isVIFF(start []byte) bool { return len(start) >= 2 && start[0] == mark && start[1] == 1 }

const (
	commentSize = 512
	paddingSize = 420 // The number of bytes after the numbers of the header.
)

// numbers has the numbers in the header. All of them have 32 bits.
type numbers struct {
	Width, Height, SubRow       uint32
	X, Y                        uint32
	PixelWidth, PixelHeight     uint32
	LocationType, LocationSize  uint32
	Images, Bands               uint32
	Storage                     storage
	Compression                 uint32
	MapScheme                   uint32
	MapStorage                  storage
	MapRows, MapColumns, MapSub uint32
	MapEnable, MapCycle         uint32
	Colors                      uint32
}

// These are the values of [numbers.MapScheme]. The effect of the last two is the same.
const (
	mapNone   = 0
	mapPlanes = 1 // The palette has the red values, then the green values, then the blue values.
	mapShared = 3
)

// These are the values of [numbers.Colors].
const (
	colorsNone = 0
	colorsNTSC = 1
	colorsRGB  = 15
)

// locationImplicit tells that the file has all pixels, without their positions.
const locationImplicit = 1

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// toByte removes the fraction of a number and limits it to a byte. A number without a value becomes 0.
func toByte(v float64) byte {
	if !(v > 0) {
		return 0
	}
	return byte(min(v, math.MaxUint8))
}

// check finds the values that ImageMagick does not accept.
func (n *numbers) check() error {
	switch {
	case n.Width == 0 || n.Height == 0:
		return invalid("size")
	case n.Bands < 1 || n.Bands > 4:
		return invalid("number of components")
	case !n.Storage.isSample():
		return invalid("type of the samples")
	case n.MapStorage != 0 && !n.MapStorage.isColor():
		return invalid("type of the palette")
	case n.Compression != 0:
		return invalid("compression")
	case n.Colors != colorsNone && n.Colors != colorsNTSC && n.Colors != colorsRGB:
		return invalid("color space")
	case n.LocationType != locationImplicit:
		return invalid("type of the positions")
	case n.Images != 1:
		return invalid("number of images")
	case n.MapRows > 0 && n.MapScheme != mapNone && n.MapScheme != mapPlanes && n.MapScheme != mapShared:
		return invalid("type of the map")
	}
	return nil
}

// hasPalette tells if the file has the colors of a palette.
func (n *numbers) hasPalette() bool { return n.MapRows > 0 && n.MapScheme != mapNone }

// depth returns the number of bits of a sample that ImageMagick tells to the user.
func (n *numbers) depth() int {
	if n.PixelWidth <= 8 {
		return 8
	}
	return 16
}

// space returns the color space of the image.
func (n *numbers) space() raster.Colorspace {
	if n.Storage == storageBit {
		return raster.GRAY
	}
	return raster.SRGB
}
