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

// Changed: ported to Go from coders/dpx.c in ImageMagick 7.1.2-39.

// Package dpx reads and writes the files of the Digital Picture Exchange, a format for the scanners and the computers that make films.
package dpx

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/film"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{
		Name: "DPX", Description: "SMPTE 268M-2003 (DPX 2.0)", Single: true, Detect: isDPX, Decode: decode, Encode: encode,
	})
}

// These are the positions of the parts in the header.
const (
	atSamples       = 4
	atVersion       = 8
	atFileSize      = 16
	atDitto         = 20
	atGeneric       = 24
	atIndustry      = 28
	atUserSize      = 32
	atTime          = 136
	atCreator       = 160
	atEncryption    = 660
	atOrientation   = 768
	atElementCount  = 770
	atWidth         = 772
	atHeight        = 776
	atElements      = 780
	atSource        = 1408 // The part about the image from which this image comes.
	atFilm          = 1664
	atTelevision    = 1920
	atUser          = 2048
	atProfile       = 2080
	elementSize     = 72
	greatestElement = 8 // The number of descriptions in the header.
)

// These are the positions in the description of an element.
const (
	atDescriptor = 20
	atTransfer   = 21
	atPrimaries  = 22
	atDepth      = 23
	atPacking    = 24
	atPosition   = 28
)

// These are the components of an element.
const (
	luma             = 6
	rgb              = 50
	rgba             = 51
	abgr             = 52
	sharedYCbCr      = 100
	sharedYCbCrA     = 101
	ycbcr            = 102
	ycbcra           = 103
	density          = 1 // The samples are the density of a printed film.
	logarithm        = 3 // The samples are the logarithm of the light.
	ntscPrimaries    = 9
	palPrimaries     = 10
	bigEndianMark    = "SDPX" // The start of a file that has the high byte of a number first.
	littleEndianMark = "XPDS"
)

// profileName is the name of the profile for the data of the user.
const profileName = "dpx:user-data"

// transfers has the names of the relations between the samples and the light.
var transfers = []string{
	"UserDefined", "PrintingDensity", "Linear", "Logarithmic", "UnspecifiedVideo", "SMTPE274M", "ITU-R709", "ITU-R601-625L",
	"ITU-R601-525L", "NTSCCompositeVideo", "PALCompositeVideo", "ZDepthLinear", "ZDepthHomogeneous",
}

// primaries has the colors of the components for the types of composite video. ImageMagick uses them only from the second element.
var primaries = map[byte]raster.Primaries{
	ntscPrimaries: {
		Red: raster.Point{X: 0.67, Y: 0.33}, Green: raster.Point{X: 0.21, Y: 0.71}, Blue: raster.Point{X: 0.14, Y: 0.08},
		White: raster.Point{X: 0.310, Y: 0.316},
	},
	palPrimaries: {
		Red: raster.Point{X: 0.64, Y: 0.33}, Green: raster.Point{X: 0.29, Y: 0.60}, Blue: raster.Point{X: 0.15, Y: 0.06},
		White: raster.Point{X: 0.3127, Y: 0.3290},
	},
}

// text returns the type of a field with a text.
//
// Parameters:
//   - size: the number of bytes.
func text(size int) film.Text { return film.Text{Size: size, Limit: size} }

// known tells if a floating-point number is a value. A field without a value has only bits with the value 1.
func known(v float32) bool { return math.Float32bits(v) != math.MaxUint32 }

// These are the types of the fields with a number.
var (
	number = film.Integer{Size: 4, Unknown: math.MaxUint32}
	small  = film.Integer{Size: 1}
	real   = film.Float{Known: known}
)

// fields has the properties that the reader and the writer use.
var fields = []film.Field{
	{At: 36, Name: "file.filename", Kind: film.Text{Size: 100, Limit: 100, Always: true}},
	{At: atCreator, Name: "file.creator", Kind: text(100)},
	{At: 260, Name: "file.project", Kind: text(200)},
	{At: 460, Name: "file.copyright", Kind: text(200)},

	{At: atSource, Name: "orientation.x_offset", Kind: number},
	{At: 1412, Name: "orientation.y_offset", Kind: number},
	{At: 1416, Name: "orientation.x_center", Kind: real},
	{At: 1420, Name: "orientation.y_center", Kind: real},
	{At: 1424, Name: "orientation.x_size", Kind: number},
	{At: 1428, Name: "orientation.y_size", Kind: number},
	{At: 1432, Name: "orientation.filename", Kind: text(100)},
	{At: 1556, Name: "orientation.device", Kind: text(32)},
	{At: 1588, Name: "orientation.serial", Kind: text(32)},
	{At: 1620, Name: "orientation.border", Kind: border{}},
	{At: 1628, Name: "orientation.aspect_ratio", Kind: ratio{}},

	{At: atFilm, Name: "film.id", Kind: text(2)},
	{At: 1666, Name: "film.type", Kind: text(2)},
	{At: 1668, Name: "film.offset", Kind: text(2)},
	{At: 1670, Name: "film.prefix", Kind: text(6)},
	{At: 1676, Name: "film.count", Kind: text(4)},
	{At: 1680, Name: "film.format", Kind: film.Text{Size: 32, Limit: 4}},
	{At: 1712, Name: "film.frame_position", Kind: number},
	{At: 1716, Name: "film.sequence_extent", Kind: number},
	{At: 1720, Name: "film.held_count", Kind: number},
	{At: 1724, Name: "film.frame_rate", Kind: real},
	{At: 1728, Name: "film.shutter_angle", Kind: real},
	{At: 1732, Name: "film.frame_id", Kind: text(32)},
	{At: 1764, Name: "film.slate", Kind: text(100)},

	{At: atTelevision, Name: "television.time.code", Kind: film.TimeCode{}},
	{At: 1924, Name: "television.user.bits", Kind: film.TimeCode{}},
	{At: 1928, Name: "television.interlace", Kind: small},
	{At: 1929, Name: "television.field_number", Kind: small},
	{At: 1930, Name: "television.video_signal", Kind: small},
	{At: 1931, Name: "television.padding", Kind: small},
	{At: 1932, Name: "television.horizontal_sample_rate", Kind: real},
	{At: 1936, Name: "television.vertical_sample_rate", Kind: real},
	{At: 1940, Name: "television.frame_rate", Kind: real},
	{At: 1944, Name: "television.time_offset", Kind: real},
	{At: 1948, Name: "television.gamma", Kind: real},
	{At: 1952, Name: "television.black_level", Kind: real},
	{At: 1956, Name: "television.black_gain", Kind: real},
	{At: 1960, Name: "television.break_point", Kind: real},
	{At: 1964, Name: "television.white_level", Kind: real},
	{At: 1968, Name: "television.integration_times", Kind: real},

	{At: atUser, Name: "user.id", Kind: text(32)},
}

// readFields has the properties that the writer replaces.
var readFields = []film.Field{
	{At: atVersion, Name: "file.version", Kind: film.Text{Size: 8, Limit: 8, Always: true}},
	{At: atDitto, Name: "file.ditto.key", Kind: number},
	{At: atTime, Name: "file.timestamp", Kind: text(24)},
	{At: atEncryption, Name: "file.encrypt_key", Kind: number},
	{At: 1532, Name: "orientation.timestamp", Kind: text(24)},
}

// aliases has the properties with a usual name that get the first 100 characters of a field.
var aliases = map[string]string{
	"document": "dpx:file.filename", "software": "dpx:file.creator", "comment": "dpx:file.project", "copyright": "dpx:file.copyright",
}

// element is the description of the samples of one image.
type element struct {
	descriptor, transfer, primaries byte
	depth                           int
	filled                          bool  // See the field [film.Rows.Filled].
	position                        int64 // The position of the samples. It is 0 or all bits are 1 if the file does not give it.
}

// isDPX tells if a file has this format.
func isDPX(start []byte) bool {
	return len(start) >= 4 && (string(start[:4]) == bigEndianMark || string(start[:4]) == littleEndianMark)
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// components returns the components of a pixel. The second result tells if two pixels have the same colors.
//
// Parameters:
//   - descriptor: the number for the components.
func components(descriptor byte) ([]samples.Component, bool) {
	// The brightness is in the channel for red, and the two colors are in green and blue.
	switch descriptor {
	case sharedYCbCr:
		return []samples.Component{samples.Red, samples.Green, samples.Blue}, true
	case sharedYCbCrA, ycbcr:
		return []samples.Component{samples.Green, samples.Red, samples.Blue}, false
	case rgb:
		return []samples.Component{samples.Red, samples.Green, samples.Blue}, false
	case rgba, abgr:
		return []samples.Component{samples.Red, samples.Green, samples.Blue, samples.Alpha}, false
	}
	return []samples.Component{samples.Gray}, false
}

// order returns the order of the bytes in a number.
func order(littleEndian bool) binary.ByteOrder {
	if littleEndian {
		return binary.LittleEndian
	}
	return binary.BigEndian
}
