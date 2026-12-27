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

// Changed: ported to Go from coders/xcf.c in ImageMagick 7.1.2-39.
// Changed: ported to Go from coders/dcm.c in ImageMagick 7.1.2-39.

// Package dcm reads DICOM files, which have medical images.
//
// The pixels can have no compression, run lengths, JPEG, or JPEG 2000. The settings "dcm:display-range", "dcm:window", "dcm:rescale" and
// "dcm:fix-byte-order" change the result, as in ImageMagick. The package also has the same limits: in a file with more than one frame and
// separate color planes, only the first frame has correct colors.
package dcm

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	format.Register(&format.Format{
		Name: "DCM", Description: "Digital Imaging and Communications in Medicine image", Decode: decode,
		Detect: func(start []byte) bool {
			return len(start) >= preamble+len(signature) && strings.EqualFold(string(start[preamble:][:len(signature)]), signature)
		},
	})
}

const (
	preamble  = 128 // The number of bytes before the signature.
	signature = "DICM"
	shortest  = 10 // The reader ignores the end of the file if it has this number of bytes or less.
)

// reader reads a file.
type reader struct {
	*format.Source
	o     *format.DecodeOptions
	data  []byte
	start int // The position of the first element.

	explicit    bool // The elements have their types.
	retry       bool // The second try, which ignores the types of the first elements.
	big         bool // The first byte of a number has the high bits.
	compression raster.Compression
	frames      int
	parameters  parameters
	outer       []parameters // The parameters outside of each open sequence.
	red, green  []uint16     // The components of the palette.
	blue, gray  []uint16
	colors      int // The number of colors in the palette, or 0.
	stream      stream
	offsets     []int // The positions of the frames.
	images      []*raster.Image
	planar      bool              // The next image has one plane for each component.
	properties  raster.Properties // For the next image.
}

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// tell returns the position in the file.
func (r *reader) tell() int { return len(r.data) - r.Left() }

// seek goes to a position in the file. A position that is not in the file selects its end.
func (r *reader) seek(position int) {
	if position < 0 || position > len(r.data) {
		position = len(r.data)
	}
	r.Source = format.NewSource(r.data[position:])
	r.stream.source = r.Source
}

// tag reads the identification of an element.
func (r *reader) tag() tag {
	group := r.Little16()
	return tag(group)<<16 | tag(r.Little16())
}

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	r := &reader{Source: s, o: o, data: s.Next(s.Left()), frames: 1, parameters: newParameters()}
	if len(r.data) < preamble {
		return nil, corrupt("the header")
	}
	if rest := r.data[preamble:]; len(rest) >= len(signature) && bytes.EqualFold(rest[:len(signature)], []byte(signature)) {
		r.start = preamble + len(signature)
	}
	r.seek(r.start)
	for r.Left() > shortest {
		r.properties, r.planar = raster.Properties{}, false
		more, err := r.header()
		if err != nil {
			return nil, err
		}
		if !more {
			break
		}
		if r.parameters.width == 0 || r.parameters.height == 0 {
			return nil, corrupt("the size of the image")
		}
		if r.compression == raster.CompressionJPEG || r.compression == raster.CompressionJPEG2000 {
			err = r.files() // ImageMagick ignores all data after these frames.
			if err == nil && len(r.images) == 0 {
				err = corrupt("there is no image")
			}
			return r.images, err
		}
		if err := r.pictures(); err != nil {
			return nil, err
		}
	}
	if len(r.images) == 0 {
		return nil, corrupt("there is no image")
	}
	return r.images, nil
}

// table reads the positions of the frames, which are before the first frame.
func (r *reader) table() error {
	r.stream.skip()
	r.tag()
	length := int(r.Little32())
	if length > len(r.data) {
		return corrupt("the table of the frames")
	}
	r.offsets = make([]int, length/4)
	for i := range r.offsets {
		r.offsets[i] = int(int32(r.Little32()))
	}
	for i := range r.offsets {
		r.offsets[i] += r.tell()
	}
	return nil
}
