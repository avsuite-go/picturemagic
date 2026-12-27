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

// Changed: ported to Go from coders/fits.c in ImageMagick 7.1.2-39.

package fits

import (
	"bytes"
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes all images. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		if err := write(w, m, o); err != nil {
			return err
		}
	}
	return nil
}

// fileDepth returns the number of bits of a sample in the file.
//
// Parameters:
//   - depth: the number of bits of a sample of the image.
func fileDepth(depth int) int {
	for _, possible := range []int{8, 16, 32} {
		if depth <= possible {
			return possible
		}
	}
	return 64
}

// write writes one image. A gray image has one plane, and the others have three.
//
// Parameters:
//   - w: the file.
//   - m: the image.
//   - o: the options with the settings.
func write(w io.Writer, m *raster.Image, o *format.EncodeOptions) error {
	depth := fileDepth(m.Depth)
	e := samples.NewEncoding(&o.Defines, depth, false)
	e.LittleEndian = false
	components := []samples.Component{samples.Gray}
	if !rows.IsGray(m) {
		components = []samples.Component{samples.Red, samples.Green, samples.Blue}
	}
	if _, err := w.Write(records(m, depth, e.Float, len(components))); err != nil {
		return err
	}
	total := 0
	for _, c := range components {
		data, stride := e.WriteRows(m, c), e.RowSize(m.Width())
		if depth == 16 || depth > 16 && !e.Float {
			// The integers in a file have a sign, thus the smallest one is black.
			for i := 0; i < len(data); i += depth / 8 {
				data[i] ^= 0x80
			}
		}
		for y := m.Height() - 1; y >= 0; y-- {
			if _, err := w.Write(data[y*stride : (y+1)*stride]); err != nil {
				return err
			}
		}
		total += len(data)
	}
	_, err := w.Write(make([]byte, (blockSize-total%blockSize)%blockSize))
	return err
}

// records returns the block with the text records.
//
// Parameters:
//   - m: the image.
//   - depth: the number of bits of a sample in the file.
//   - float: the samples are floating-point numbers.
//   - planes: the number of planes.
func records(m *raster.Image, depth int, float bool, planes int) []byte {
	b := bytes.NewBuffer(make([]byte, 0, blockSize))
	add := func(pattern string, value any) { fmt.Fprintf(b, "%-*s", recordSize, fmt.Sprintf(pattern, value)) }
	bits, zero := depth, 0.0
	if float {
		bits = -depth
	}
	if depth > 8 {
		zero = (highest(depth) + 1) / 2
	}
	add("SIMPLE  =                    %s", "T")
	add("BITPIX  =           %10d", bits)
	if planes == 1 {
		add("NAXIS   =           %10d", 2)
	} else {
		add("NAXIS   =           %10d", 3)
	}
	add("NAXIS1  =           %10d", m.Width())
	add("NAXIS2  =           %10d", m.Height())
	if planes > 1 {
		add("NAXIS3  =           %10d", planes)
	}
	add("BSCALE  =         %E", 1.0)
	add("BZERO   =         %E", zero)
	add("DATAMAX =         %E", highest(depth))
	add("DATAMIN =         %E", 0.0)
	add("HISTORY %s", "https://imagemagick.org")
	add("%s", "END")
	b.Write(bytes.Repeat([]byte(" "), blockSize-b.Len()))
	return b.Bytes()
}
