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

// Changed: ported to Go from coders/miff.c in ImageMagick 7.1.2-39.

// Package miff reads and writes the formats of ImageMagick: MIFF, and MPC, which has the samples in a second file.
//
// A file has one or more images. Each image has a header with words such as "columns=640", the profiles, the palette and the
// samples. The header ends with a colon and one more byte.
package miff

import (
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// identifier is the first value in the header of each image.
const identifier = "ImageMagick"

// begins returns a function that tells if a file starts with an identifier. The case of the letters has no effect.
//
// Parameters:
//   - id: the identifier.
func begins(id string) func(start []byte) bool {
	id = "id=" + id
	return func(start []byte) bool {
		return len(start) >= len(id) && strings.EqualFold(string(start[:len(id)]), id)
	}
}

// init registers the format.
func init() {
	format.Register(&format.Format{
		Name:        "MIFF",
		Description: "Magick Image File Format",
		Detect:      begins(identifier),
		Decode:      decode,
		Encode:      encode,
	})
}

// isPseudo tells if the pixels of an image in a file are numbers of colors in a palette.
type isPseudo bool

// String returns the name in a header.
func (p isPseudo) String() string {
	if p {
		return "PseudoClass"
	}
	return "DirectClass"
}

// packet tells how a file stores the pixels of an image.
type packet struct {
	encoding samples.Encoding
	channels []raster.Channel // The channels in the file, in their order.
	runs     bool             // The file has a number of equal pixels after each pixel.
}

// newPacket returns the packet for an image.
//
// Parameters:
//   - e: the encoding of the samples.
//   - m: the image.
//   - palette: the file has the numbers of the colors.
//   - runs: the file has a number of equal pixels after each pixel.
func newPacket(e samples.Encoding, m *raster.Image, palette, runs bool) packet {
	p := packet{encoding: e, runs: runs}
	if palette {
		p.channels = append(p.channels, raster.Index)
	} else {
		p.channels = slices.Clone(m.Space.Channels())
	}
	if m.Has(raster.Alpha) {
		p.channels = append(p.channels, raster.Alpha)
	}
	if runs { // These samples are always integers that start with the high bits.
		p.encoding.LittleEndian, p.encoding.Float, p.encoding.Inverted = false, false, false
	}
	return p
}

// size returns the number of bytes of a pixel, without the number of equal pixels.
func (p *packet) size() int { return len(p.channels) * p.encoding.Depth / 8 }

// invert changes the gray samples of a row to the opposite, if the encoding needs this.
//
// Parameters:
//   - row: the samples in the order of the file.
func (p *packet) invert(row []float32) {
	if !p.encoding.Inverted || p.channels[0] != raster.Red || slices.Contains(p.channels, raster.Green) {
		return
	}
	for ; len(row) > 0; row = row[len(p.channels):] {
		row[0] = raster.Max - row[0]
	}
}

// indexStep returns the difference between the samples of two adjacent colors of the palette. The functions for samples expect that
// the largest integer is [raster.Max].
func (p *packet) indexStep() float64 { return raster.Max / float64(raster.DepthMax(p.encoding.Depth)) }
