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

// Changed: ported to Go from MagickCore/image.h, layer.h, compress.h and profile.h in ImageMagick 7.1.2-39.

package raster

import (
	"slices"
	"strconv"
	"strings"
)

// Metadata has the information of an image that is not in its samples. [Image] includes it.
type Metadata struct {
	Properties Properties
	Profiles   Profiles

	Page        Page
	Resolution  Resolution
	Orientation Orientation
	Intensity   Intensity // The method for operations that use the brightness of a color.
	Animation   Animation
	Layer       *Layer // The information of a layer, or nil for other images.
	Vectors     string // The drawing in the language MVG that made the image, or an empty text.

	Gamma          float64    // The exponent of the samples. The usual value for SRGB is 1/2.2.
	Chromaticities *Primaries // The colors of the components, or nil for the usual colors of SRGB.
	Intent         Intent     // The method to change colors that the destination cannot show.
	AlphaMode      AlphaMode  // The effect of operations on the alpha channel.
	Background     Color      // The color behind transparent pixels.
	Transparent    *Color     // The color that a format without alpha uses for transparent pixels, or nil.

	Compression  Compression // The compression of the file.
	Quality      int         // The quality of the file, usually from 1 to 100. The value 0 tells that it is not known.
	Interlace    Interlace   // The order of the rows in the file.
	LittleEndian bool        // The first byte of a number in the file has the low bits.
	File         *File       // The file that the image comes from, or nil. All images of a file have the same pointer.
	Montage      *Montage    // The small images on this image, or nil if it is not an overview of other images. It does not change.
}

// Montage describes an image that shows small versions of other images.
type Montage struct {
	Geometry string   // The size of the area for each small image, and the position of the first area, such as "128x126+0+0".
	Names    []string // The names of the files.
}

// File describes a file with one or more images. It does not change after the program reads the file.
type File struct {
	Format string // The name of the format, such as "PNG".
	Size   int64  // The number of bytes.
}

// Clone returns a separate copy.
func (m *Metadata) Clone() Metadata {
	c := *m
	c.Properties, c.Profiles = m.Properties.Clone(), m.Profiles.Clone()
	return c
}

// Page is the area behind an image. The image can be smaller than the page, for example in an animation.
type Page struct {
	Width, Height int // The size of the page. The values 0 select the size of the image.
	X, Y          int // The position of the image on the page. It can be negative.
}

// Unit is the unit of [Resolution].
type Unit uint8

// These are the values of [Unit].
const (
	UnitUnknown Unit = iota
	PixelsPerInch
	PixelsPerCentimeter
)

// String returns the name that ImageMagick uses.
func (u Unit) String() string { return name(u, "Undefined", "PixelsPerInch", "PixelsPerCentimeter") }

// Resolution is the number of pixels in a unit of length. The values X and Y are 0 if the file does not give them.
type Resolution struct {
	X, Y float64
	Unit Unit
}

// Orientation tells where the first row and the first column of the samples are in the correct view. The numbers are the same as in
// Exif.
type Orientation uint8

// These are the values of [Orientation]. The first word is the side of the first row, and the second word that of the first column.
const (
	OrientationUnknown Orientation = iota
	TopLeft
	TopRight
	BottomRight
	BottomLeft
	LeftTop
	RightTop
	RightBottom
	LeftBottom
)

// String returns the name that ImageMagick uses.
func (o Orientation) String() string {
	return name(o, "Undefined", "TopLeft", "TopRight", "BottomRight", "BottomLeft", "LeftTop", "RightTop", "RightBottom", "LeftBottom")
}

// Dispose tells what occurs with an image of an animation before the next image comes. The numbers are the same as in GIF.
type Dispose uint8

// These are the values of [Dispose].
const (
	DisposeUnknown    Dispose = iota
	DisposeNone               // The image stays.
	DisposeBackground         // The area becomes transparent.
	DisposePrevious           // The area gets the contents from before the image.
)

// String returns the name that ImageMagick uses.
func (d Dispose) String() string { return name(d, "Undefined", "None", "Background", "Previous") }

// Animation has the time information of one image in an animation.
type Animation struct {
	Delay      int // The time before the next image, in ticks.
	Ticks      int // The number of ticks in a second, usually 100.
	Dispose    Dispose
	Iterations int // The number of times that the animation plays. The value 0 is without an end.
}

// Point is a position on the chromaticity diagram.
type Point struct{ X, Y float64 }

// Primaries has the positions of the three colors and of white.
type Primaries struct{ Red, Green, Blue, White Point }

// SRGBPrimaries has the values for the color space SRGB.
var SRGBPrimaries = Primaries{Point{0.64, 0.33}, Point{0.30, 0.60}, Point{0.15, 0.06}, Point{0.3127, 0.3290}}

// Primaries returns the positions of the components. If the image has none, the result has the usual values for a color image. For an
// image with one component or with linear light, the result is then zero, as in ImageMagick.
func (m *Image) Primaries() Primaries {
	switch {
	case m.Chromaticities != nil:
		return *m.Chromaticities
	case m.Space.IsGray(), m.Space == RGB, m.Space == XYZ, m.Space == XyY:
		return Primaries{}
	}
	return SRGBPrimaries
}

// Intent is the method to change colors that the destination cannot show.
type Intent uint8

// These are the values of [Intent].
const (
	IntentUnknown Intent = iota
	Saturation
	Perceptual
	Absolute
	Relative
)

// String returns the name that ImageMagick uses.
func (i Intent) String() string {
	return name(i, "Undefined", "Saturation", "Perceptual", "Absolute", "Relative")
}

// Interlace is the order of the samples in a file.
type Interlace uint8

// These are the values of [Interlace].
const (
	InterlaceUnknown Interlace = iota
	InterlaceNone
	InterlaceLine
	InterlacePlane
	InterlacePartition
	InterlaceGIF
	InterlaceJPEG
	InterlacePNG
)

// String returns the name that ImageMagick uses.
func (i Interlace) String() string {
	return name(i, "Undefined", "None", "Line", "Plane", "Partition", "GIF", "JPEG", "PNG")
}

// name returns the name of a constant, or its number if there is no name.
//
// Parameters:
//   - value: the constant.
//   - names: the names from the constant 0.
func name[T ~uint8](value T, names ...string) string {
	if int(value) < len(names) {
		return names[value]
	}
	return strconv.Itoa(int(value))
}

// AlphaMode tells how operations use the alpha channel. An image without alpha has the value [AlphaBlend].
type AlphaMode uint8

// These are the values of [AlphaMode].
const (
	AlphaBlend  AlphaMode = iota // Alpha is the opacity of the colors. This is the usual mode.
	AlphaUpdate                  // Alpha is an independent channel, which operations change.
	AlphaCopy                    // Operations do not change alpha.
)

// String returns the name that ImageMagick uses.
func (a AlphaMode) String() string { return name(a, "Blend", "Update", "Copy") }

// Compression is the method that makes a file smaller.
type Compression uint8

// These are the values of [Compression].
const (
	CompressionUnknown Compression = iota
	CompressionB44A
	CompressionB44
	CompressionBZip
	CompressionDWAA
	CompressionDWAB
	CompressionDXT1
	CompressionDXT3
	CompressionDXT5
	CompressionBC5
	CompressionBC7
	CompressionFax
	CompressionGroup4
	CompressionJBIG1
	CompressionJBIG2
	CompressionJPEG2000
	CompressionJPEG
	CompressionLERC
	CompressionLosslessJPEG
	CompressionLZMA
	CompressionLZW
	CompressionNone
	CompressionPiz
	CompressionPxr24
	CompressionRLE
	CompressionWebP
	CompressionZipS
	CompressionZip
	CompressionZstd
)

// compressions has the names that ImageMagick uses.
var compressions = [...]string{"Undefined", "B44A", "B44", "BZip", "DWAA", "DWAB", "DXT1", "DXT3", "DXT5", "BC5", "BC7", "Fax", "Group4", "JBIG1", "JBIG2", "JPEG2000", "JPEG", "LERC", "LosslessJPEG", "LZMA", "LZW", "None", "Piz", "Pxr24", "RLE", "WebP", "ZipS", "Zip", "Zstd"}

// String returns the name that ImageMagick uses.
func (c Compression) String() string { return name(c, compressions[:]...) }

// ParseCompression returns the compression with a name. The second result tells if the name is known. The function ignores the
// case of the letters.
func ParseCompression(text string) (Compression, bool) {
	return parse[Compression](text, compressions[:])
}

// parse returns the constant with a name. The second result tells if the name is known. The function ignores the case of the
// letters.
//
// Parameters:
//   - text: the name.
//   - names: the names from the constant 0.
func parse[T ~uint8](text string, names []string) (T, bool) {
	i := slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, text) })
	return T(max(i, 0)), i >= 0
}
