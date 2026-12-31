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

// Changed: ported to Go from coders/braille.c in ImageMagick 7.1.2-39.

// Package braille writes pictures as text for a Braille embosser or a Braille display. Each character has two columns of dots. A dark pixel
// is a raised dot.
package braille

import (
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// ascii has the characters of the format BRF for the 64 cells with 6 dots.
const ascii = ` A1B'K2L@CIF/MSP"E3H9O6R^DJG>NTQ,*5<-U8V.%[$+X!&;:4\0Z7(_?W]#Y)=`

// writer writes one of the formats.
type writer struct {
	rows   int  // The number of dots in a column: 3 or 4.
	binary bool // The file has no header and no line ends.
	// cell adds a character. The bits of its last parameter are the dots, as in the standard ISO/TR 11548-1.
	cell func(out []byte, dots byte) []byte
}

// addASCII, addUnicode and addISO are the functions [writer.cell].
func addASCII(out []byte, dots byte) []byte   { return append(out, ascii[dots]) }
func addUnicode(out []byte, dots byte) []byte { return append(out, 0xe2, 0xa0|dots>>6, 0x80|dots&0x3f) }
func addISO(out []byte, dots byte) []byte     { return append(out, dots) }

// dotBits has the bits of the dots in each row of a character: first the left dot, then the right dot.
var dotBits = [4][2]byte{{1 << 0, 1 << 3}, {1 << 1, 1 << 4}, {1 << 2, 1 << 5}, {1 << 6, 1 << 7}}

// init registers the names.
func init() {
	for _, f := range []struct {
		name, description string
		writer            writer
	}{
		{"BRF", "BRF ASCII Braille format", writer{rows: 3, cell: addASCII}},
		{"UBRL", "Unicode Text format", writer{rows: 4, cell: addUnicode}},
		{"UBRL6", "Unicode Text format 6dot", writer{rows: 3, cell: addUnicode}},
		{"ISOBRL", "ISO/TR 11548-1 format", writer{rows: 4, binary: true, cell: addISO}},
		{"ISOBRL6", "ISO/TR 11548-1 format 6dot", writer{rows: 3, binary: true, cell: addISO}},
	} {
		format.Register(&format.Format{Name: f.name, Module: "BRAILLE", Description: f.description, Single: true, Encode: f.writer.encode})
	}
}

// encode writes the first image. It is the function [format.Format.Encode].
func (f writer) encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	m, err := colors.SetType(images[0], raster.Bilevel, colors.Riemersma)
	if err != nil {
		return err
	}
	var out []byte
	if !f.binary {
		out = header(images[0])
	}
	dark, cells := make([]byte, (m.Width()+7)/8), make([]byte, (m.Width()+1)/2)
	for y := 0; y < m.Height(); y += f.rows {
		clear(cells)
		for i := range min(f.rows, m.Height()-y) {
			rows.Bits(dark, m, y+i, true)
			for x := range m.Width() {
				if dark[x/8]&(0x80>>(x%8)) != 0 {
					cells[x/2] |= dotBits[i][x%2]
				}
			}
		}
		for _, dots := range cells {
			out = f.cell(out, dots)
		}
		if !f.binary {
			out = append(out, '\n')
		}
	}
	_, err = w.Write(out)
	return err
}

// header returns the lines before the picture.
func header(m *raster.Image) []byte {
	var out []byte
	if label, found := m.Properties.Get("label"); found {
		out = fmt.Appendf(out, "Title: %s\n", label)
	}
	if m.Page.X != 0 {
		out = fmt.Appendf(out, "X: %d\n", m.Page.X)
	}
	if m.Page.Y != 0 {
		out = fmt.Appendf(out, "Y: %d\n", m.Page.Y)
	}
	return fmt.Appendf(out, "Width: %d\nHeight: %d\n\n", m.Width()+m.Width()%2, m.Height())
}
