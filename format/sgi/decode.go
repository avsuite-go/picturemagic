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
	"bytes"
	"encoding/binary"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

// decode reads all images. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var images []*raster.Image
	for start := s.Next(headerSize); ; start = s.Next(headerSize) {
		// Other bytes after an image are the end.
		if start == nil || len(images) > 0 && !isSGI(start) {
			break
		}
		d := decoder{Source: s}
		if _, err := binary.Decode(start, binary.BigEndian, &d.header); err != nil {
			return nil, err
		}
		if err := d.check(s.Size()); err != nil {
			return nil, err
		}
		if err := d.newImage(o); err != nil {
			return nil, err
		}
		read := d.rows
		if d.Compressed == 1 {
			read = d.runs
		}
		if err := read(); err != nil {
			return nil, err
		}
		images = append(images, d.m)
	}
	if len(images) == 0 {
		return nil, invalid("header")
	}
	return images, nil
}

// decoder reads the pixels of an image.
type decoder struct {
	*format.Source
	header
	m *raster.Image
	// paint changes the numbers of a row to samples.
	//
	// Parameters:
	//   - y: the number of the row in the image.
	//   - plane: the number of the component.
	//   - src: the numbers.
	paint func(y, plane int, src []byte)
}

// newImage makes the image and the function that paints its rows. An image with one or two components has a gray palette, and the
// second component has no function.
func (d *decoder) newImage(o *format.DecodeOptions) error {
	width, height, size := int(d.Width), int(d.Height), int(d.Bytes)
	var err error
	if d.Planes < 3 {
		var painter *indexed.Painter
		d.m, painter, err = indexed.NewImage(o, width, height, indexed.Ramp(int(limitOf(size))+1))
		numbers := make([]uint16, width)
		d.paint = func(y, plane int, src []byte) {
			if plane > 0 {
				return
			}
			for x := range numbers {
				if size == 2 {
					numbers[x] = binary.BigEndian.Uint16(src[2*x:])
				} else {
					numbers[x] = uint16(src[x])
				}
			}
			indexed.Paint(painter, d.m.Row(y), numbers)
		}
	} else {
		more := []raster.Channel{raster.Alpha}[:d.Planes-3]
		d.m, err = o.NewImage(width, height, raster.SRGB, more...)
		sample := samplesOf(size)
		d.paint = func(y, plane int, src []byte) {
			// The channels red, green, blue and alpha have the order of the components.
			row, n := d.m.Row(y), len(d.m.Channels())
			for x := range width {
				row[x*n+plane] = sample(src[x*size:])
			}
		}
	}
	if err != nil {
		return err
	}
	d.m.Depth, d.m.Compression = 8*size, raster.CompressionNone
	if d.Compressed == 1 {
		d.m.Compression = raster.CompressionRLE
	}
	if name, _, _ := bytes.Cut(d.Name[:len(d.Name)-1], []byte{0}); len(name) > 0 {
		d.m.Properties.Set("label", string(name))
	}
	return nil
}

// rows reads the pixels without compression.
func (d *decoder) rows() error {
	for plane := range int(d.Planes) {
		for y := int(d.Height) - 1; y >= 0; y-- {
			src := d.Next(int(d.Width) * int(d.Bytes))
			if src == nil {
				return invalid("pixels")
			}
			d.paint(y, plane, src)
		}
	}
	return nil
}

// runs reads the compressed pixels. Two tables give the position and the length of each row.
func (d *decoder) runs() error {
	height, count := int(d.Height), int(d.Height)*int(d.Planes)
	positions, lengths := d.Next(4*count), d.Next(4*count)
	if d.Short() {
		return invalid("tables")
	}
	row := make([]byte, int(d.Width)*int(d.Bytes))
	// If the rows of a file are not in the usual order, the next image starts after the last row of the last component. If not,
	// ImageMagick looks for it directly after the tables, and thus it finds only one image.
	after, ascending, last := d.Position(), true, uint32(0)
	for i := range count {
		position := binary.BigEndian.Uint32(positions[4*(i/int(d.Planes)+i%int(d.Planes)*height):])
		ascending, last = ascending && position >= last, position
	}
	for i := range count {
		position, length := binary.BigEndian.Uint32(positions[4*i:]), binary.BigEndian.Uint32(lengths[4*i:])
		if position > 1<<31-1 || int(length) > 4*int(d.Width)+10 || !d.Seek(int(position)) {
			return invalid("tables")
		}
		clear(row)
		if !expand(row, d.Next(int(length)), int(d.Bytes)) || d.Short() {
			return invalid("pixels")
		}
		d.paint(height-1-i%height, i/height, row)
	}
	if ascending {
		d.Seek(after)
	}
	return nil
}

// expand decompresses a row. The result is false if the data are not correct.
//
// Parameters:
//   - dst: receives the numbers. A row can end too soon, and then the other numbers do not change.
//   - src: the compressed data.
//   - size: the number of bytes of a number.
func expand(dst, src []byte, size int) bool {
	src = src[:len(src)/size*size]
	for len(dst) > 0 {
		if len(src) == 0 {
			return false
		}
		control := src[size-1]
		count := int(control&0x7f) * size
		if src = src[size:]; count == 0 {
			break
		}
		if count > len(dst) {
			return false
		}
		if control&0x80 != 0 { // Different numbers follow.
			if count > len(src) {
				return false
			}
			copy(dst[:count], src)
			src = src[count:]
		} else { // One number follows.
			if len(src) == 0 {
				return false
			}
			for i := 0; i < count; i += size {
				copy(dst[i:], src[:size])
			}
			src = src[size:]
		}
		dst = dst[count:]
	}
	return true
}
