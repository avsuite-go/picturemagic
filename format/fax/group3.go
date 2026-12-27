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

// Changed: ported to Go from HuffmanDecodeImage and HuffmanEncodeImage of MagickCore/compress.c in ImageMagick 7.1.2-39.

package fax

import (
	"fmt"
	"sync"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/faxcode"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the sizes in pixels.
const (
	usualWidth  = 2592 // Of an image without the setting "size".
	usualHeight = 3508
	pageWidth   = 1728 // The smallest width of a row in a new file.
)

// These numbers are from the recommendation ITU-T T.4.
const (
	markZeros   = 11 // The mark at the end of a row has this number of zeros, and then a one.
	longestCode = 13
	lastMarks   = 3 // This number of marks without pixels between them ends the page.
)

// palette has the colors of the bits 0 and 1.
var palette = []raster.Color{raster.White, {Alpha: raster.Max}}

// runTables gives the length of a run for each code, for white and for black.
var runTables = sync.OnceValue(func() (tables [2]map[faxcode.Code]int) {
	for color := range tables {
		tables[color] = map[faxcode.Code]int{}
		for i, c := range faxcode.Runs[color] {
			if i >= 64 {
				i = 64 * (i - 63)
			}
			tables[color][c] = i
		}
	}
	return tables
})

// scanner reads single bits.
type scanner struct {
	data   []byte
	bits   int  // The number of bits that the scanner has read.
	zeros  int  // The number of zeros since the last one.
	atEnd  bool // The scanner tried to read a bit after the end of the data.
	tables [2]map[faxcode.Code]int
}

// bit reads the next bit. The second result is false at the end of the data.
func (s *scanner) bit() (uint16, bool) {
	if s.bits >= 8*len(s.data) {
		s.atEnd = true
		return 0, false
	}
	v := uint16(s.data[s.bits/8]>>(7-s.bits%8)) & 1
	s.bits++
	s.zeros++
	if v != 0 {
		s.zeros = 0
	}
	return v, true
}

// skipMark goes to the position after the next mark for the end of a row.
func (s *scanner) skipMark() {
	for s.zeros < markZeros {
		if _, more := s.bit(); !more {
			return
		}
	}
	for v, more := s.bit(); v == 0 && more; {
		v, more = s.bit()
	}
}

// row reads one row. The first result tells if the row ends with a mark before its last pixel. The second result tells if the row has no pixels
// at all.
//
// Parameters:
//   - row: receives 1 for each black pixel. All its values must be 0.
func (s *scanner) row(row []uint8) (short, empty bool) {
	var code faxcode.Code
	x, run, color := 0, 0, 0
	s.zeros = 0
	for !s.atEnd {
		if x >= len(row) {
			s.skipMark()
			return false, false
		}
		for {
			mark := s.zeros >= markZeros
			v, more := s.bit()
			if !more {
				return false, false
			}
			if mark && v != 0 {
				return true, x == 0
			}
			code.Bits, code.Length = code.Bits<<1|v, code.Length+1
			if code.Bits != 0 {
				break
			}
		}
		if code.Length > longestCode {
			s.skipMark()
			return false, false
		}
		length, known := s.tables[color][code]
		if !known {
			continue
		}
		code = faxcode.Code{}
		run += length
		if length >= 64 {
			continue // The next code has the remaining part of the run.
		}
		end := min(x+run, len(row))
		if color == 1 {
			for i := range row[x:end] {
				row[x+i] = 1
			}
		}
		x, run, color = end, 0, color^1
	}
	return false, false
}

// decode reads one image of the method Group 3. It is the function [format.Format.Decode]. The setting "size" gives the width and the
// largest height.
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	size := geometry.Rect{Width: usualWidth, Height: usualHeight}
	if text, found := o.Defines.Get("size"); found {
		size = geometry.Rect{}
		geometry.Absolute(text, &size)
		if size.Width == 0 {
			size.Width = usualWidth
		}
		if size.Height == 0 {
			size.Height = usualHeight
		}
	}
	m, err := o.NewImage(size.Width, size.Height, raster.SRGB, raster.Index)
	if err != nil {
		return nil, err
	}
	scan := &scanner{data: s.Next(s.Left()), tables: runTables()}
	painter, row := indexed.NewPainter(m, palette), make([]uint8, size.Width)
	scan.skipMark()
	y := 0
	for marks := 0; y < size.Height && marks < lastMarks; y++ {
		clear(row)
		switch short, empty := scan.row(row); {
		case empty:
			marks++
		case short:
			marks = 0
		}
		indexed.Paint(painter, m.Row(y), row)
	}
	if scan.atEnd {
		return nil, fmt.Errorf("the end of the page is missing: %w", format.ErrCorrupt)
	}
	// As in ImageMagick, a file without the marks at its end loses three rows.
	result, err := m.NewLike(size.Width, max(y-lastMarks, 1))
	if err != nil {
		return nil, err
	}
	copy(result.Pix, m.Pix)
	result.Depth, result.Compression = 8, raster.CompressionFax
	result.Resolution = raster.Resolution{X: 204, Y: 196, Unit: raster.PixelsPerInch}
	return []*raster.Image{result}, nil
}

// encodePage returns the data of one page. White pixels fill the rows of a narrow image.
//
// Parameters:
//   - m: the image. It must have only black and white pixels.
func encodePage(m *raster.Image) []byte {
	var w faxcode.Writer
	width, step := max(m.Width(), pageWidth), len(m.Channels())
	w.Code(faxcode.EOL)
	for y := range m.Height() {
		row := m.Row(y)
		run, color := 0, 0
		for x := range width {
			v := 0
			if x < m.Width() && row[x*step] < raster.Max/2 {
				v = 1
			}
			if v != color {
				w.Run(run, color)
				run, color = 0, v
			}
			run++
		}
		w.Run(run, color)
		w.Code(faxcode.EOL)
	}
	for range 2 * lastMarks {
		w.Code(faxcode.EOL)
	}
	w.Align(8)
	return w.Out
}
