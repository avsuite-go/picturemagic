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

// Changed: ported to Go from coders/pnm.c in ImageMagick 7.1.2-39.

package pnm

import (
	"bufio"
	"fmt"
	"io"
	"strconv"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// lineSize is the highest number of characters in a line of a text variant, with the line end.
const lineSize = 70

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	b := bufio.NewWriter(w)
	for _, m := range images {
		e := encoder{Writer: b, m: m, depth: min(m.Depth, 32), variant: variant(m, o)}
		if err := e.image(); err != nil {
			return err
		}
	}
	return b.Flush()
}

// variant returns the character after the letter P.
//
// Parameters:
//   - m: the image. The names PNM, PFM and PHM select a gray variant if all pixels are gray.
//   - o: the options with the name of the format.
func variant(m *raster.Image, o *format.EncodeOptions) byte {
	result := byte('6')
	switch o.Name {
	case "PAM":
		return '7'
	case "PBM":
		result = '4'
	case "PGM":
		result = '5'
	case "PFM", "PHM":
		if m.GrayType().IsGray() {
			return o.Name[1] | 0x20 // The small letter.
		}
		return o.Name[1]
	case "PNM":
		switch t := m.GrayType(); {
		case t == raster.Bilevel:
			result = '4'
		case t.IsGray():
			result = '5'
		default:
			return result // ImageMagick has no text variant here.
		}
	}
	if o.Compression == raster.CompressionNone {
		result -= 3
	}
	return result
}

// encoder writes one image.
type encoder struct {
	*bufio.Writer
	m       *raster.Image
	depth   int
	variant byte
}

// gray tells if the variant has one color channel.
func (e *encoder) gray() bool {
	switch e.variant {
	case '1', '2', '4', '5', 'f', 'h':
		return true
	case '7':
		// As in ImageMagick, an image with a palette and alpha has three color channels in the file.
		return !e.m.Has(raster.Green) && !(e.m.Has(raster.Index) && e.m.Has(raster.Alpha))
	default:
		return false
	}
}

// image writes the header and the pixels. The writer keeps the first error, thus only the end examines it.
func (e *encoder) image() error {
	var err error
	switch e.variant {
	case '1', '4':
		if e.m.GrayType() != raster.Bilevel {
			e.m, err = colors.SetType(e.m, raster.Bilevel, colors.Riemersma)
		}
	case '3', '6':
		if !e.m.Space.IsSRGBCompatible() {
			// The other variants contain the samples of the image without a change, as in ImageMagick.
			e.m, err = colors.Convert(e.m, raster.SRGB, colors.Options{})
		}
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(e, "P%c\n", e.variant)
	e.comment()
	if e.variant == '7' {
		e.named()
	} else {
		fmt.Fprintf(e, "%d %d\n", e.m.Width(), e.m.Height())
	}
	switch e.variant {
	case '1':
		e.text(1, func(line []byte, pixel []float32) []byte { return append(line, '0'+blackBit(pixel[0])) })
	case '2', '3':
		e.integers()
	case '4':
		e.packedBits()
	case 'f', 'F':
		e.floats(32)
	case 'h', 'H':
		e.floats(16)
	default:
		if e.variant != '7' {
			fmt.Fprintf(e, "%d\n", raster.DepthMax(e.depth))
		}
		e.rows(raster.Layout{Depth: e.depth}, false)
	}
	return e.Flush()
}

// comment writes the comment of the image, with the character "#" at the start of each line.
func (e *encoder) comment() {
	text, ok := e.m.Properties.Get(commentProperty)
	if !ok {
		return
	}
	e.WriteByte('#')
	for _, c := range []byte(text) {
		e.WriteByte(c)
		if c == '\n' || c == '\r' {
			e.WriteByte('#')
		}
	}
	e.WriteByte('\n')
}

// named writes the fields of the variant 7.
func (e *encoder) named() {
	tuple, limit := "RGB", raster.DepthMax(e.depth)
	switch {
	case e.m.Space == raster.CMYK:
		tuple = "CMYK"
	case e.gray() && limit == 1:
		tuple = "BLACKANDWHITE"
	case e.gray():
		tuple = "GRAYSCALE"
	}
	if e.m.Has(raster.Alpha) {
		tuple += "_ALPHA"
	}
	fmt.Fprintf(e, "WIDTH %d\nHEIGHT %d\nDEPTH %d\nMAXVAL %d\nTUPLTYPE %s\nENDHDR\n",
		e.m.Width(), e.m.Height(), len(e.selection()), limit, tuple)
}

// selection returns the channels that the variant contains.
func (e *encoder) selection() []raster.Channel {
	channels := raster.SRGB.Channels()
	switch {
	case e.gray():
		channels = raster.GRAY.Channels()
	case e.variant == '7' && e.m.Space == raster.CMYK:
		channels = e.m.Space.Channels()
	}
	if e.variant == '7' && e.m.Has(raster.Alpha) {
		return append(channels[:len(channels):len(channels)], raster.Alpha)
	}
	return channels
}

// samples returns a function that gives the samples of a row for the file. The function uses the same memory for each row.
func (e *encoder) samples() func(y int) []float32 {
	from, to := e.m.Channels(), e.selection()
	r, g, b := e.m.ColorOffsets()
	offsets := make([]int, len(to))
	for i, c := range to {
		if offsets[i] = e.m.Offset(c); offsets[i] < 0 {
			offsets[i] = 0 // A gray image in a color variant.
		}
	}
	row := make([]float32, e.m.Width()*len(to))
	luma := e.gray() && g != r
	return func(y int) []float32 {
		src := e.m.Row(y)
		if len(from) == len(to) {
			return src
		}
		for d := row; len(d) >= len(to); d, src = d[len(to):], src[len(from):] {
			for i, o := range offsets {
				d[i] = src[o]
			}
			if luma {
				d[0] = float32(raster.Luma(src[r], src[g], src[b]))
			}
		}
		return row
	}
}

// blackBit returns 1 for a dark sample and 0 for a bright sample.
func blackBit(v float32) byte {
	if v >= raster.Max/2.0 {
		return 0
	}
	return 1
}

// packedBits writes one bit for each pixel. Each row starts with a new byte.
func (e *encoder) packedBits() {
	samples := e.samples()
	row := make([]byte, (e.m.Width()+7)/8)
	for y := range e.m.Height() {
		clear(row)
		for x, v := range samples(y) {
			row[x/8] |= blackBit(v) << (7 - x%8)
		}
		e.Write(row)
	}
}

// floats writes the scale and the pixels of the floating-point variants. The first row in the file is at the bottom of the image.
//
// Parameters:
//   - depth: the number of bits of a sample.
func (e *encoder) floats(depth int) {
	scale := "1.0"
	if e.m.LittleEndian {
		scale = "-1.0"
	}
	fmt.Fprintln(e, scale)
	e.rows(raster.Layout{Depth: depth, Float: true, LittleEndian: e.m.LittleEndian}, true)
}

// rows writes pixels that use full bytes.
//
// Parameters:
//   - layout: the layout of the samples.
//   - upward: tells that the first row in the file is at the bottom of the image.
func (e *encoder) rows(layout raster.Layout, upward bool) {
	pack, height := layout.Packer(), e.m.Height()
	size := layout.Size() * e.m.Width() * len(e.selection())
	data := make([]byte, size*height)
	parallel.Rows(height, func(from, to int) {
		samples := e.samples()
		for y := from; y < to; y++ {
			row := y
			if upward {
				row = height - 1 - y
			}
			pack(data[y*size:(y+1)*size], samples(row))
		}
	})
	e.Write(data)
}

// integers writes decimal numbers. The highest number has 8, 16 or 32 bits.
func (e *encoder) integers() {
	convert, limit := raster.To32, 32
	switch {
	case e.depth <= 8:
		convert, limit = func(v float32) uint32 { return uint32(raster.To8(v)) }, 8
	case e.depth <= 16:
		convert, limit = func(v float32) uint32 { return uint32(raster.To16(v)) }, 16
	}
	fmt.Fprintf(e, "%d\n", raster.DepthMax(limit))
	e.text(len(e.selection()), func(line []byte, pixel []float32) []byte {
		for i, v := range pixel {
			if i > 0 {
				line = append(line, ' ')
			}
			line = strconv.AppendUint(line, uint64(convert(v)), 10)
		}
		return line
	})
}

// text writes the pixels of a text variant. Each row of a small image has its own line. When a row does not fit into a line, the
// lines from there have as many pixels as possible, and do not stop at the end of a row. This is the same as in ImageMagick.
//
// Parameters:
//   - n: the number of samples of a pixel.
//   - add: the function that adds the text of a pixel to a line.
func (e *encoder) text(n int, add func(line []byte, pixel []float32) []byte) {
	var line, word []byte
	samples, continuous := e.samples(), false
	flush := func() {
		if len(line) > 0 {
			e.Write(append(line, '\n'))
			line = line[:0]
		}
	}
	for y := range e.m.Height() {
		for row := samples(y); len(row) >= n; row = row[n:] {
			word = add(word[:0], row[:n])
			if len(line)+len(word)+1 >= lineSize {
				flush()
				continuous = true
			} else if len(line) > 0 {
				line = append(line, ' ')
			}
			line = append(line, word...)
		}
		if !continuous {
			flush()
		}
	}
	flush()
}
