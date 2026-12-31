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

// Changed: ported to Go from coders/rgb.c, bgr.c, gray.c, cmyk.c, ycbcr.c and raw.c in ImageMagick 7.1.2-39.

// Package raw reads and writes files that have only samples, without a header.
//
// The caller must give the size of the image with the setting "size", such as "640x480+100". The number after the plus sign is the
// number of bytes to skip. The setting "depth" is the number of bits of a sample, and "endian" is the order of the bytes.
package raw

import (
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the components of a file.
const (
	red     = samples.Red
	green   = samples.Green
	blue    = samples.Blue
	black   = samples.Black
	alpha   = samples.Alpha
	gray    = samples.Gray
	opacity = samples.Opacity
)

// layout has the components of a format and their order. Its methods read and write files.
type layout struct {
	space raster.Colorspace   // The color space of the samples. The value zero is SRGB.
	kind  raster.Type         // The type of the images from a file.
	pixel []samples.Component // The components of a pixel, if the samples of a pixel are adjacent.
	// lines and planes have the components in the order that a file has if each row or each plane has only one component. The value
	// nil selects the order of pixel.
	lines, planes []samples.Component
}

// hasAlpha tells if a file has transparency.
func (l *layout) hasAlpha() bool {
	last := l.pixel[len(l.pixel)-1]
	return last == alpha || last == opacity
}

// init registers the names.
func init() {
	for _, v := range []struct {
		name, description string
		layout
	}{
		{"BGR", "Raw blue, green, and red samples", layout{pixel: []samples.Component{blue, green, red}, planes: []samples.Component{red, green, blue}}},
		{"BGRA", "Raw blue, green, red, and alpha samples", layout{pixel: []samples.Component{blue, green, red, alpha},
			planes: []samples.Component{red, green, blue, alpha}}},
		{"BGRO", "Raw blue, green, red, and opacity samples", layout{pixel: []samples.Component{blue, green, red, opacity},
			lines: []samples.Component{blue, green, red, alpha}, planes: []samples.Component{red, green, blue, alpha}}},
		{"CMYK", "Raw cyan, magenta, yellow, and black samples", layout{space: raster.CMYK, kind: raster.ColorSeparation,
			pixel: []samples.Component{red, green, blue, black}}},
		{"CMYKA", "Raw cyan, magenta, yellow, black, and alpha samples", layout{space: raster.CMYK, kind: raster.ColorSeparation,
			pixel: []samples.Component{red, green, blue, black, alpha}}},
		{"GRAY", "Raw gray samples", grays},
		{"GRAYA", "Raw gray and alpha samples", layout{space: raster.GRAY, kind: raster.Grayscale, pixel: []samples.Component{gray, alpha}}},
		{"RGB", "Raw red, green, and blue samples", layout{pixel: []samples.Component{red, green, blue}}},
		{"RGBA", "Raw red, green, blue, and alpha samples", layout{pixel: []samples.Component{red, green, blue, alpha}}},
		{"RGBO", "Raw red, green, blue, and opacity samples", layout{pixel: []samples.Component{red, green, blue, opacity}}},
		// The file has Y before Cb and Cr. In an image, these are the channels red, green and blue.
		{"YCBCR", "Raw Y, Cb, and Cr samples", layout{space: raster.YCbCr, pixel: []samples.Component{red, green, blue}}},
		{"YCBCRA", "Raw Y, Cb, Cr, and alpha samples", layout{space: raster.YCbCr, pixel: []samples.Component{red, green, blue, alpha}}},
	} {
		if v.kind == raster.TypeUnknown {
			v.kind = raster.TrueColor
		}
		// The group has the name without alpha or opacity, such as RGB for RGBA.
		format.Register(&format.Format{HostOrder: true, Name: v.name, Module: strings.TrimRight(v.name, "AO"), Description: v.description,
			Decode: v.decode, Encode: v.encode})
	}
	for _, v := range []struct {
		name, description string
		component         samples.Component
		inks              bool
	}{
		{"A", "Raw alpha samples", alpha, false}, {"B", "Raw blue samples", blue, false}, {"C", "Raw cyan samples", red, true},
		{"G", "Raw green samples", green, false}, {"K", "Raw black samples", black, true}, {"M", "Raw magenta samples", green, true},
		{"O", "Raw opacity samples", opacity, false}, {"R", "Raw red samples", red, false}, {"Y", "Raw yellow samples", blue, true},
	} {
		s := single{v.component, v.inks}
		format.Register(&format.Format{HostOrder: true, Name: v.name, Module: "RAW", Description: v.description, PrefixOnly: true, Decode: s.decode, Encode: s.encode})
	}
	format.Register(
		&format.Format{HostOrder: true, Name: "BAYER", Description: "Raw mosaiced samples", Decode: decodeBayer, Encode: encodeBayer},
		&format.Format{HostOrder: true, Name: "BAYERA", Module: "BAYER", Description: "Raw mosaiced and alpha samples", Decode: decodeBayer, Encode: encodeBayer},
		&format.Format{HostOrder: true, Name: "MAP", Explicit: true, Description: "Colormap intensities and indices", Single: true, Decode: decodeMap, Encode: encodeMap},
		&format.Format{HostOrder: true, Name: "MONO", Description: "Raw bi-level bitmap", Single: true, Decode: decodeMono, Encode: encodeMono},
		&format.Format{HostOrder: true, Name: "PAL", Module: "UYVY", Description: "16bit/pixel interleaved YUV", Single: true, Decode: decodeUYVY, Encode: encodeUYVY},
		&format.Format{HostOrder: true, Name: "RGB565", Module: "RGB", Description: "Raw red, green, blue samples in 565 format", Decode: decode565},
		&format.Format{HostOrder: true, Name: "UYVY", Description: "16bit/pixel interleaved YUV", Single: true, Decode: decodeUYVY, Encode: encodeUYVY},
		&format.Format{Name: "YUV", Description: "CCIR 601 4:1:1 or 4:2:2", Single: true, Decode: decodeYUV, Encode: encodeYUV},
	)
}

// These are the layouts of files with one sample for each pixel. The images of the second layout have three equal color channels.
var (
	grays      = layout{space: raster.GRAY, kind: raster.Grayscale, pixel: []samples.Component{gray}}
	colorGrays = layout{kind: raster.Grayscale, pixel: []samples.Component{gray}}
)
