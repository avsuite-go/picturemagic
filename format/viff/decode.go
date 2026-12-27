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

// Changed: ported to Go from coders/viff.c in ImageMagick 7.1.2-39.

package viff

import (
	"encoding/binary"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/ctext"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// file has the information for one image of a file.
type file struct {
	numbers
	order   binary.ByteOrder
	comment string
}

// decode reads all images. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var images []*raster.Image
	for {
		if first, _ := s.Byte(); first != mark {
			if len(images) == 0 {
				return nil, invalid("header")
			}
			return images, nil // Other bytes after the images have no effect.
		}
		f, err := readHeader(s)
		if err != nil {
			return nil, err
		}
		m, err := f.image(s, o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
	}
}

// readHeader reads the header after its first byte.
func readHeader(s *format.Source) (*file, error) {
	const machines = 7 // The number of bytes before the comment.
	start, comment := s.Next(machines), s.Next(commentSize)
	f := &file{order: binary.BigEndian}
	data := s.Next(binary.Size(&f.numbers))
	if s.Next(paddingSize) == nil {
		return nil, invalid("header")
	}
	if machine := start[3]; machine == 4 || machine == 8 {
		f.order = binary.LittleEndian
	}
	f.comment = ctext.String(comment[:commentSize-1])
	if _, err := binary.Decode(data, f.order, &f.numbers); err != nil {
		return nil, invalid("header")
	}
	return f, f.check()
}

// image reads the palette and the samples of one image.
//
// Parameters:
//   - s: the file, after the header.
//   - o: the options.
func (f *file) image(s *format.Source, o *format.DecodeOptions) (*raster.Image, error) {
	palette, err := f.palette(s)
	if err != nil {
		return nil, err
	}
	// These are the numbers of bytes of a row in one plane, and of all planes.
	stride, planes := (int64(f.Width)+7)/8, int64(1)
	if f.Storage != storageBit {
		stride, planes = int64(f.Width)*int64(f.Storage.size()), int64(f.Bands)
	}
	if int64(f.Height) > int64(s.Left())/(stride*planes) {
		return nil, invalid("samples")
	}
	data := s.Next(int(stride * planes * int64(f.Height)))
	var more []raster.Channel
	if f.Bands == 4 {
		more = []raster.Channel{raster.Alpha}
	}
	if palette != nil {
		more = append(more, raster.Index)
	}
	width := int(f.Width)
	m, err := o.NewImage(width, int(f.Height), f.space(), more...)
	if err != nil {
		return nil, err
	}
	m.Depth, m.LittleEndian = f.depth(), f.order == binary.LittleEndian
	if len(f.comment) > 4 { // ImageMagick ignores shorter comments.
		m.SetProperty("comment", f.comment)
	}
	if f.Storage == storageBit {
		primaries := raster.SRGBPrimaries
		m.Intent, m.Chromaticities = raster.Perceptual, &primaries // ImageMagick keeps these values also for gray images.
	} else {
		data = f.toBytes(data)
	}
	if palette != nil {
		return m, f.paint(m, palette, data)
	}
	for i, c := range []raster.Channel{raster.Red, raster.Green, raster.Blue, raster.Alpha}[:f.Bands] {
		for y := range m.Height() {
			rows.ReadPlane(m, y, m.Offset(c), data[(i*m.Height()+y)*width:])
		}
	}
	return m, nil
}

// palette returns the colors of the image. The result is nil if the image has no palette.
//
// Parameters:
//   - s: the file, after the header.
func (f *file) palette(s *format.Source) ([]raster.Color, error) {
	var colors []raster.Color
	if f.hasPalette() {
		count, size := int(f.MapColumns), f.MapStorage.size()
		if count == 0 || count > indexed.MaxColors || int(f.MapRows) > s.Left()/size/count {
			return nil, invalid("palette")
		}
		data, read := s.Next(size*count*int(f.MapRows)), f.MapStorage.reader(f.order)
		at := func(plane, i int) float32 { return raster.From8(toByte(read(data[(plane*count+i)*size:]))) }
		colors = make([]raster.Color, count)
		for i := range colors {
			// A palette without green or blue uses the values of red.
			v := at(0, i)
			colors[i] = raster.Color{Red: v, Green: v, Blue: v, Alpha: raster.Max}
			if f.MapRows > 1 {
				colors[i].Green = at(1, i)
			}
			if f.MapRows > 2 {
				colors[i].Blue = at(2, i)
			}
		}
	}
	switch {
	case f.Storage == storageBit:
		return indexed.Ramp(2), nil // The image has no other colors than black and white.
	case colors != nil || f.Bands >= 3:
		return colors, nil
	case f.Storage == storageByte || f.depth() == 8:
		return indexed.Ramp(256), nil
	}
	return indexed.Ramp(indexed.MaxColors), nil
}

// toBytes changes the samples of all planes to bytes.
//
// For an image without a palette, ImageMagick changes the range of the samples to that of 16 bits, but then limits the result to 255.
// Thus almost all samples become 255.
func (f *file) toBytes(data []byte) []byte {
	if f.Storage == storageByte {
		return data
	}
	size, read := f.Storage.size(), f.Storage.reader(f.order)
	result := make([]byte, len(data)/size)
	low, scale := 0.0, 1.0
	if !f.hasPalette() {
		low, scale = sampleRange(data, size, read)
	}
	for i := range result {
		result[i] = toByte(float64(raster.Sample((read(data[i*size:]) - low) * scale)))
	}
	return result
}

// sampleRange returns the number for black and the factor for all samples.
//
// Parameters:
//   - data: the bytes of all samples.
//   - size: the number of bytes of a sample.
//   - read: reads one sample.
func sampleRange(data []byte, size int, read func(b []byte) float64) (low, scale float64) {
	low = read(data)
	high := low
	for i := 0; i < len(data); i += size {
		if v := read(data[i:]); v > high {
			high = v
		} else if v < low {
			low = v
		}
	}
	switch {
	case low == 0 && high == 0:
		return 0, 0
	case low == high:
		return 0, raster.Max / low
	}
	return low, raster.Max / (high - low)
}

// paint sets the colors of an image with a palette.
//
// Parameters:
//   - m: the image. It gets the palette.
//   - palette: the colors.
//   - data: a color number for each pixel, or a bit for each pixel.
func (f *file) paint(m *raster.Image, palette []raster.Color, data []byte) error {
	m.Palette = palette
	painter, width := indexed.NewPainter(m, palette), m.Width()
	bits, stride := make([]byte, width), (width+7)/8
	for y := range m.Height() {
		var row []byte
		if f.Storage == storageBit {
			// The first pixel is in the lowest bit, and the bit 1 is black.
			for x := range bits {
				bits[x] = ^data[y*stride+x/8] >> (x % 8) & 1
			}
			row = bits
		} else {
			row = data[y*width : (y+1)*width]
		}
		if !indexed.Paint(painter, m.Row(y), row) {
			return invalid("color number")
		}
	}
	return nil
}
