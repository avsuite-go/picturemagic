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

// Changed: ported to Go from coders/pes.c in ImageMagick 7.1.2-39.

// Package pes reads the files for the embroidery machines of Brother. The reader draws the threads as lines, with the colors of the threads.
package pes

import (
	"bytes"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// signature is the start of each file.
const signature = "#PES"

// These are the positions in the section with the stitches. The header of the file has the position of the section.
const (
	colorsOffset   = 48  // The number of colors minus one, and then the number of each color.
	stitchesOffset = 560 // The stitches.
)

// maxBlocks is the largest number of parts with their own color.
const maxBlocks = 255

// These are the first bytes of the special instructions.
const (
	endOfStitches = 0xff00
	nextColor     = 0xfeb0
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "PES", Description: "Brother PES Embroidery Format", Decode: decode,
		Detect: func(start []byte) bool {
			return len(start) >= len(signature) && bytes.EqualFold(start[:len(signature)], []byte(signature))
		}})
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// point is the position of a stitch.
type point struct{ x, y int }

// pattern has the stitches of a file.
type pattern struct {
	stitches []point
	starts   []int // The number of the first stitch of each block.
	low      point // The smallest position in each direction.
	high     point // The largest position in each direction.
}

// add adds a stitch.
func (p *pattern) add(at point) {
	if len(p.stitches) == 0 {
		p.low, p.high = at, at
	}
	p.stitches = append(p.stitches, at)
	p.low = point{min(p.low.x, at.x), min(p.low.y, at.y)}
	p.high = point{max(p.high.x, at.x), max(p.high.y, at.y)}
}

// distance reads the change of a coordinate. A short distance has 7 bits, and a long distance has 12 bits in two bytes.
//
// Parameters:
//   - s: the file.
//   - first: the first byte.
func distance(s *format.Source, first byte) int {
	if first < 0x80 {
		return int(int8(first<<1) >> 1)
	}
	second, _ := s.Byte()
	return int(int16(uint16(first)<<12|uint16(second)<<4) >> 4)
}

// readPattern reads the stitches. A file that ends too early gives the stitches before its end.
//
// Parameters:
//   - s: the file, at the first stitch.
func readPattern(s *format.Source) (*pattern, error) {
	p, at := &pattern{starts: []int{0}}, point{}
	for {
		first, _ := s.Byte()
		second, found := s.Byte()
		if !found || int(first)<<8|int(second) == endOfStitches {
			return p, nil
		}
		if int(first)<<8|int(second) == nextColor {
			if p.starts = append(p.starts, len(p.stitches)); len(p.starts) > maxBlocks {
				return nil, invalid("colors")
			}
			s.Byte()
			continue
		}
		s.Seek(s.Position() - 1)
		at.x += distance(s, first)
		first, _ = s.Byte()
		at.y += distance(s, first)
		if s.Short() {
			return p, nil
		}
		p.add(at)
	}
}

// decode reads the stitches and draws them. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	start := s.Next(8) // The signature and the version.
	section := int(int32(s.Little32()))
	if start == nil || !bytes.EqualFold(start[:len(signature)], []byte(signature)) || section < s.Position() {
		return nil, invalid("header")
	}
	if !s.Seek(section + colorsOffset) {
		return nil, invalid("position")
	}
	count, _ := s.Byte()
	numbers := s.Next(int(count) + 1)
	if numbers == nil || !s.Seek(section+stitchesOffset) {
		return nil, invalid("colors")
	}
	p, err := readPattern(s)
	if err != nil {
		return nil, err
	}
	if p.low.x == p.high.x || p.low.y == p.high.y {
		return nil, invalid("stitches")
	}
	return format.Decode(p.draw(numbers), "SVG", o)
}

// draw makes an SVG file with one line for each block.
//
// Parameters:
//   - numbers: the number of the color of each block.
func (p *pattern) draw(numbers []byte) []byte {
	out := fmt.Appendf(nil, "<?xml version=\"1.0\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\" version=\"1.1\" width=\"%d\" height=\"%d\">\n",
		p.high.x-p.low.x, p.high.y-p.low.y)
	for i, start := range p.starts {
		end := len(p.stitches)
		if i+1 < len(p.starts) {
			end = p.starts[i+1]
		}
		if start == end {
			continue
		}
		color := 0
		if i < len(numbers) && int(numbers[i]) < len(threads) {
			color = threads[numbers[i]]
		}
		out = fmt.Appendf(out, "  <path stroke=\"#%06x\" fill=\"none\" d=\"", color)
		command := 'M'
		for _, at := range p.stitches[start:end] {
			out = fmt.Appendf(out, "%c %d %d ", command, at.x-p.low.x, at.y-p.low.y)
			command = 'L'
		}
		out = append(out, "\"/>\n"...)
	}
	return append(out, "</svg>\n"...)
}

// threads has the colors of the threads. The other numbers are black.
var threads = [...]int{
	0x000000, 0x0e1f7c, 0x0a55a3, 0x308777, 0x4b6baf, 0xed171f, 0xd15c00, 0x913697, 0xe49acb, 0x915fac, 0x9dd67d, 0xe8a900, 0xfeba35,
	0xffff00, 0x70bc1f, 0xc09400, 0xa8a8a8, 0x7b6f00, 0xffffb3, 0x4f5556, 0x000000, 0x0b3d91, 0x770176, 0x293133, 0x2a1301, 0xf64a8a,
	0xb27624, 0xfcbbc4, 0xfe370f, 0xf0f0f0, 0x6a1c8a, 0xa8ddc4, 0x2584bb, 0xfeb343, 0xfff08d, 0xd0a660, 0xd15400, 0x66ba49, 0x134a46,
	0x878787, 0xd8cac6, 0x435607, 0xfee3c5, 0xf993bc, 0x003822, 0xb2afd4, 0x686ab0, 0xefe3b9, 0xf73866, 0xb54c64, 0x132b1a, 0xc70155,
	0xfe9e32, 0xa8deeb, 0x00671a, 0x4e2990, 0x2f7e20, 0xfdd9de, 0xffd911, 0x095ba6, 0xf0f970, 0xe3f35b, 0xffc864, 0xffc896, 0xffc8c8,
}
