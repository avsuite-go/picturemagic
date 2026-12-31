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

// Changed: ported to Go from coders/mtv.c in ImageMagick 7.1.2-39.

// Package mtv reads and writes the images of the MTV ray tracer. An image has a line with its width and height, and then the bytes red,
// green and blue of each pixel. A file can have several images.
package mtv

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "MTV", Description: "MTV Raytracing image format", Decode: decode, Encode: encode})
}

// pixelSize is the number of bytes of a pixel.
const pixelSize = 3

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// readLine reads the bytes to the end of a line.
func readLine(s *format.Source) string {
	var line []byte
	for b, found := s.Byte(); found && b != '\n'; b, found = s.Byte() {
		line = append(line, b)
	}
	return string(line)
}

// numbers returns the numbers at the start of a line. There can be other text after them.
func numbers(line string) []int {
	var result []int
	for _, word := range strings.Fields(line) {
		digits := word[:len(word)-len(strings.TrimLeft(word, "0123456789"))]
		value, err := strconv.Atoi(digits)
		if err != nil {
			break
		}
		if result = append(result, value); digits != word {
			break
		}
	}
	return result
}

// decode reads all images. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var images []*raster.Image
	for {
		size := numbers(readLine(s))
		if len(size) == 0 && len(images) > 0 { // After the last image, there can be other bytes.
			return images, nil
		}
		if len(size) < 2 || size[0] == 0 || size[1] == 0 {
			return nil, invalid("header")
		}
		width, height := size[0], size[1]
		if height > s.Left()/pixelSize/width {
			return nil, invalid("size")
		}
		m, err := o.NewImage(width, height, raster.SRGB)
		if err != nil {
			return nil, err
		}
		m.Depth = 8
		for y := range height {
			rows.RGB.Read(m, y, s.Next(pixelSize*width))
		}
		images = append(images, m)
	}
}

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	out := bufio.NewWriter(w)
	for _, m := range images {
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%d %d\n", m.Width(), m.Height())
		row := make([]byte, pixelSize*m.Width())
		for y := range m.Height() {
			rows.RGB.Write(row, m, y)
			out.Write(row)
		}
	}
	return out.Flush()
}
