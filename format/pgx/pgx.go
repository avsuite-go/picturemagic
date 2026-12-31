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

// Changed: ported to Go from coders/pgx.c in ImageMagick 7.1.2-39.

// Package pgx reads and writes the test images of JPEG 2000. An image has a line with its values, and then one gray sample for each
// pixel.
package pgx

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the start of a file with the high bits first, and the start of a file with the low bits first.
const (
	bigEndian    = "PG ML"
	littleEndian = "PG LM"
)

// These are the longest first line, and the largest number of bits of a sample.
const (
	longestLine = 4096
	maxDepth    = 32
)

// line is the first line of a file: the order of the bytes, the sign, the number of bits, the width and the height.
var line = regexp.MustCompile(`^PG[ \t]+(\S\S)[ \t]*([+-]?)[ \t]*(\d+)[ \t]+(\d+)[ \t]+(\d+)`)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "PGX", Description: "JPEG 2000 uncompressed format", Single: true, Decode: decode, Encode: encode,
		Detect: func(start []byte) bool {
			return bytes.HasPrefix(start, []byte(bigEndian)) || bytes.HasPrefix(start, []byte(littleEndian))
		}})
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// sampleSize returns the number of bytes of a sample.
//
// Parameters:
//   - depth: the number of bits.
func sampleSize(depth int) int { return (depth + 7) / 8 }

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	first, _, _ := bytes.Cut(data[:min(len(data), longestLine)], []byte("\n"))
	parts := line.FindSubmatch(first)
	if parts == nil || len(first) == len(data) {
		return nil, invalid("header")
	}
	var size [3]int
	for i := range size {
		size[i], _ = strconv.Atoi(string(parts[3+i])) // A number that is too large gives the largest number.
	}
	depth, width, height := size[0], size[1], size[2]
	if depth == 0 || width == 0 || height == 0 {
		return nil, invalid("header")
	}
	if depth > maxDepth {
		return nil, fmt.Errorf("samples of %d bits: %w", depth, format.ErrUnsupported)
	}
	data = data[len(first)+1:]
	n := sampleSize(depth)
	if height > len(data)/n/width {
		return nil, invalid("size")
	}
	m, err := o.NewImage(width, height, raster.GRAY)
	if err != nil {
		return nil, err
	}
	m.Depth, m.Type = depth, raster.Grayscale
	little, largest := string(parts[1]) == "LM", uint64(1)<<depth-1
	sign := uint64(0) // The lowest signed number is black.
	if string(parts[2]) == "-" {
		sign = 1 << (depth - 1)
	}
	for i := range m.Pix {
		value := uint64(0)
		for j, b := range data[i*n : (i+1)*n] {
			if little {
				value |= uint64(b) << (8 * j)
			} else {
				value = value<<8 | uint64(b)
			}
		}
		m.Pix[i] = float32(float64((value^sign)&largest) * (raster.Max / float64(largest)))
	}
	return []*raster.Image{m}, nil
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	m, err := rows.Color(images[0])
	if err != nil {
		return err
	}
	depth := min(max(images[0].Depth, 1), maxDepth)
	n, largest := sampleSize(depth), float64(uint64(1)<<depth-1)
	out := bufio.NewWriter(w)
	fmt.Fprintf(out, "%s + %d %d %d\n", bigEndian, depth, m.Width(), m.Height())
	encoding := samples.Encoding{}
	row, data := make([]float32, m.Width()), make([]byte, n*m.Width())
	for y := range m.Height() {
		encoding.Gather(row, m, y, samples.Gray, 1)
		for x, v := range row {
			value := uint64(math.Round(min(max(float64(v), 0), raster.Max) * (largest / raster.Max)))
			for j := range n {
				data[x*n+j] = byte(value >> (8 * (n - 1 - j)))
			}
		}
		out.Write(data)
	}
	return out.Flush()
}
