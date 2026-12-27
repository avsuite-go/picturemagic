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

// Changed: ported to Go from coders/qoi.c in ImageMagick 7.1.2-39.

// Package qoi reads and writes the format "Quite OK Image". It is a fast compression without loss.
package qoi

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "QOI", Description: "Quite OK image format", MIME: "image/qoi", Single: true,
		Detect: isQOI, Decode: decode, Encode: encode})
}

// mark is the start of a file.
const mark = "qoif"

// maxPixels is the largest number of pixels in a file.
const maxPixels = 400000000

// These are the first bytes of the compressed parts. The last four have data in the lower 6 bits.
const (
	partRGB   = 0xfe // The three components of a color.
	partRGBA  = 0xff // The four components of a color.
	partIndex = 0x00 // A color from the table of the last colors.
	partDiff  = 0x40 // The small differences of red, green and blue.
	partLuma  = 0x80 // The difference of green, and those of red and blue from it.
	partRun   = 0xc0 // The last color again.
	partMask  = 0xc0 // The bits that tell the part.
)

// maxRun is the largest number of pixels in a run.
const maxRun = 62

// end is the end of a file.
var end = []byte{0, 0, 0, 0, 0, 0, 0, 1}

// isQOI tells if a file has this format.
func isQOI(start []byte) bool { return len(start) >= len(mark) && string(start[:len(mark)]) == mark }

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// pixel is a color with the components red, green, blue and alpha.
type pixel [4]byte

// hash returns the position of a color in the table of the last colors.
func (p pixel) hash() byte { return (p[0]*3 + p[1]*5 + p[2]*7 + p[3]*11) % 64 }

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	start := string(s.Next(len(mark)))
	width, height := int(s.Big32()), int(s.Big32())
	channels, _ := s.Byte()
	linear, _ := s.Byte()
	if s.Short() || start != mark || width == 0 || height == 0 || channels < 3 || channels > 4 || linear > 1 {
		return nil, invalid("header")
	}
	if width > maxPixels/height {
		return nil, format.ErrLimit
	}
	if width*height > s.Left()*maxRun {
		return nil, invalid("size")
	}
	space, order := raster.SRGB, rows.RGB
	if linear == 1 {
		space = raster.RGB
	}
	var more []raster.Channel
	if channels == 4 {
		more, order = []raster.Channel{raster.Alpha}, rows.RGBA
	}
	m, err := o.NewImage(width, height, space, more...)
	if err != nil {
		return nil, err
	}
	m.Type, m.Depth = raster.TrueColor, 8
	if linear == 1 {
		m.Gamma, m.Intent = 1, raster.IntentUnknown
	}
	d := decoder{data: s.Next(s.Left()), last: pixel{3: 255}}
	row := make([]byte, width*len(order))
	for y := range height {
		if !d.row(row, len(order)) {
			return nil, invalid("pixels")
		}
		order.Read(m, y, row)
	}
	return []*raster.Image{m}, nil
}

// decoder reads the compressed data.
type decoder struct {
	data  []byte // The data that the decoder did not read.
	last  pixel  // The last color.
	run   int    // The number of pixels that get the last color again.
	table [64]pixel
}

// row reads the pixels of a row. The result is false if there are not sufficient data.
//
// Parameters:
//   - dst: receives the components of the pixels.
//   - size: the number of components of a pixel: 3 or 4.
func (d *decoder) row(dst []byte, size int) bool {
	for ; len(dst) >= size; dst = dst[size:] {
		if d.run > 0 {
			d.run--
		} else if !d.next() {
			return false
		}
		copy(dst[:size], d.last[:size])
	}
	return true
}

// next reads one part of the data. The result is false if the part is not complete.
func (d *decoder) next() bool {
	if len(d.data) == 0 {
		return false
	}
	first, p := d.data[0], &d.last
	size := 1
	switch {
	case first == partRGB:
		size = 4
	case first == partRGBA:
		size = 5
	case first&partMask == partLuma:
		size = 2
	}
	if len(d.data) < size {
		return false
	}
	part, low := d.data[1:size], first&^partMask
	d.data = d.data[size:]
	switch {
	case first == partRGB, first == partRGBA:
		copy(p[:], part)
	case first&partMask == partIndex:
		*p = d.table[low]
	case first&partMask == partDiff:
		p[0] += low>>4 - 2
		p[1] += low>>2&3 - 2
		p[2] += low&3 - 2
	case first&partMask == partLuma:
		green := low - 32
		p[0] += green - 8 + part[0]>>4
		p[1] += green
		p[2] += green - 8 + part[0]&15
	default:
		d.run = int(low)
	}
	d.table[p.hash()] = *p
	return true
}

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	for _, m := range images {
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		if m.Width() > maxPixels/m.Height() {
			return format.ErrLimit
		}
		order, linear := rows.RGB, byte(0)
		if m.Has(raster.Alpha) {
			order = rows.RGBA
		}
		if m.Space == raster.RGB {
			linear = 1
		}
		header := binary.BigEndian.AppendUint32([]byte(mark), uint32(m.Width()))
		header = binary.BigEndian.AppendUint32(header, uint32(m.Height()))
		_, err = w.Write(append(header, byte(len(order)), linear))
		e := encoder{last: pixel{3: 255}}
		row := make([]byte, len(order)*m.Width())
		for y := range m.Height() {
			order.Write(row, m, y)
			e.row(row, len(order))
			if y == m.Height()-1 {
				e.endRun()
			}
			_, failed := w.Write(e.out)
			if err = errors.Join(err, failed); err != nil {
				return err
			}
			e.out = e.out[:0]
		}
		if _, err := w.Write(end); err != nil {
			return err
		}
	}
	return nil
}

// encoder compresses pixels.
type encoder struct {
	out   []byte // The compressed data.
	last  pixel  // The last color.
	run   int    // The number of pixels with the last color that are not in the data.
	table [64]pixel
}

// endRun writes the pixels that have the last color.
func (e *encoder) endRun() {
	if e.run > 0 {
		e.out = append(e.out, partRun|byte(e.run-1))
		e.run = 0
	}
}

// row compresses the pixels of a row.
//
// Parameters:
//   - src: the components of the pixels.
//   - size: the number of components of a pixel: 3 or 4.
func (e *encoder) row(src []byte, size int) {
	for ; len(src) >= size; src = src[size:] {
		p := e.last
		copy(p[:size], src)
		if p == e.last {
			if e.run++; e.run == maxRun {
				e.endRun()
			}
			continue
		}
		e.endRun()
		if at := p.hash(); e.table[at] == p {
			e.out = append(e.out, partIndex|at)
		} else {
			e.table[at] = p
			e.color(p)
		}
		e.last = p
	}
}

// color writes a color that is not in the table, in the form with the smallest size.
func (e *encoder) color(p pixel) {
	if p[3] != e.last[3] {
		e.out = append(e.out, partRGBA, p[0], p[1], p[2], p[3])
		return
	}
	red, green, blue := p[0]-e.last[0], p[1]-e.last[1], p[2]-e.last[2]
	// The numbers have no sign, thus the comparisons examine a range that starts at 0.
	switch {
	case red+2 < 4 && green+2 < 4 && blue+2 < 4:
		e.out = append(e.out, partDiff|(red+2)<<4|(green+2)<<2|(blue+2))
	case red-green+8 < 16 && green+32 < 64 && blue-green+8 < 16:
		e.out = append(e.out, partLuma|(green+32), (red-green+8)<<4|(blue-green+8))
	default:
		e.out = append(e.out, partRGB, p[0], p[1], p[2])
	}
}
