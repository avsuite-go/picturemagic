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

// Changed: ported to Go from coders/sgi.c in ImageMagick 7.1.2-39.

package sgi

import (
	"cmp"
	"encoding/binary"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// encode writes all images to one file. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		if m.Width() > math.MaxUint16 || m.Height() > math.MaxUint16 {
			return format.ErrLimit
		}
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		e := encoder{Writer: w, m: m}
		e.start(o)
		start, err := binary.Append(nil, binary.BigEndian, e.header)
		if err != nil {
			return err
		}
		if _, err := w.Write(start); err != nil {
			return err
		}
		if e.Compressed == 1 {
			err = e.runs()
		} else {
			err = e.rows()
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// encoder writes an image.
type encoder struct {
	io.Writer
	header
	m *raster.Image
}

// start selects the numbers of the header.
func (e *encoder) start(o *format.EncodeOptions) {
	m := e.m
	e.header = header{Mark: mark, Bytes: 1, Dimension: 3, Width: uint16(m.Width()), Height: uint16(m.Height()), Planes: 3}
	if m.Depth > 8 {
		e.Bytes = 2
	} else if cmp.Or(o.Compression, m.Compression) != raster.CompressionNone {
		e.Compressed = 1
	}
	if m.Has(raster.Alpha) {
		e.Planes = 4
	} else if o.Type() != raster.TrueColor && rows.IsGray(m) {
		e.Dimension, e.Planes = 2, 1
	}
	e.High = limitOf(int(e.Bytes))
	label, _ := m.Properties.Get("label")
	copy(e.Name[:len(e.Name)-1], label)
}

// offset returns the position of a component in the samples of a pixel.
func (e *encoder) offset(plane int) int {
	r, g, b := e.m.ColorOffsets()
	return [...]int{r, g, b, e.m.Offset(raster.Alpha)}[plane]
}

// rows writes the pixels without compression.
func (e *encoder) rows() error {
	row := make([]byte, e.m.Width()*int(e.Bytes))
	n := len(e.m.Channels())
	for plane := range int(e.Planes) {
		offset := e.offset(plane)
		for y := e.m.Height() - 1; y >= 0; y-- {
			if e.Bytes == 1 {
				rows.WritePlane(row, e.m, y, offset)
			} else {
				src := e.m.Row(y)
				for x := range e.m.Width() {
					binary.BigEndian.PutUint16(row[2*x:], raster.To16(src[x*n+offset]))
				}
			}
			if _, err := e.Write(row); err != nil {
				return err
			}
		}
	}
	return nil
}

// runs writes the compressed pixels, after the tables with their positions and lengths.
func (e *encoder) runs() error {
	height, planes := e.m.Height(), int(e.Planes)
	count := height * planes
	tables := make([]byte, 8*count)
	row, data := make([]byte, e.m.Width()), []byte(nil)
	for i := range height {
		for plane := range planes {
			rows.WritePlane(row, e.m, height-1-i, e.offset(plane))
			start := len(data)
			data = appendRuns(data, row)
			at := 4 * (i + plane*height)
			position := headerSize + len(tables) + start
			if position > math.MaxUint32 {
				return format.ErrLimit
			}
			binary.BigEndian.PutUint32(tables[at:], uint32(position))
			binary.BigEndian.PutUint32(tables[4*count+at:], uint32(len(data)-start))
		}
	}
	if _, err := e.Write(tables); err != nil {
		return err
	}
	_, err := e.Write(data)
	return err
}

// maxRun is the largest number of pixels in one part of the compressed data.
const maxRun = 126

// appendRuns compresses the bytes of a row, and adds them to the data. The byte 0 is the end of a row.
func appendRuns(dst, src []byte) []byte {
	for len(src) > 0 {
		// Find three equal bytes. The bytes before them are different.
		end := 2
		for end < len(src) && (src[end-2] != src[end-1] || src[end-1] != src[end]) {
			end++
		}
		different := src[:end-2]
		src = src[end-2:]
		for len(different) > 0 {
			count := min(len(different), maxRun)
			dst = append(dst, 0x80|byte(count))
			dst = append(dst, different[:count]...)
			different = different[count:]
		}
		equal := 1
		for equal < len(src) && src[equal] == src[0] {
			equal++
		}
		for count := equal; count > 0; count -= maxRun {
			dst = append(dst, byte(min(count, maxRun)), src[0])
		}
		src = src[equal:]
	}
	return append(dst, 0)
}
