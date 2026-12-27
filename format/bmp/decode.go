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

// Changed: ported to Go from coders/bmp.c in ImageMagick 7.1.2-39.

package bmp

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/dib"
	"github.com/avsuite-go/picturemagic/raster"
)

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	d := decoder{data: s.Next(s.Left()), o: o, ignoreSize: format.Enabled(&o.Defines, "bmp:ignore-filesize")}
	if !isBMP(d.data) {
		return nil, invalid("start of the file")
	}
	var images []*raster.Image
	for start, more := 0, true; more; {
		found, end, err := d.image(start)
		if err != nil {
			return nil, err
		}
		images = append(images, found...)
		start = end
		more = end >= 0 && isBMP(d.data[end:])
	}
	return images, nil
}

// decoder reads a file. The positions in a BMP file are not in sequence, thus it has all bytes.
type decoder struct {
	data       []byte
	o          *format.DecodeOptions
	ignoreSize bool
	pixels     uint32 // The position of the pixels in the last image.
}

// from returns a source that starts at a position of the file. After the end of the file, the source is empty.
func (d *decoder) from(position int) *format.Source {
	return format.NewSource(d.data[min(position, len(d.data)):])
}

// info has the header of an image and the color information of the newer versions.
type info struct {
	header
	fileSize    uint32
	next        int       // The position of the next image, or 0 if it comes after this image.
	pixels      uint32    // The position of the pixels.
	masks       [4]uint32 // The bits of red, green, blue and alpha in a pixel.
	profile     [2]int    // The position and the size of the color profile. The size is 0 if there is no profile.
	calibration []float64 // The primary colors and the gamma, or nil if the file has the usual colors.
	intent      raster.Intent
}

// image reads one image. If the pixels are a JPEG or PNG file, the result has all images of this file.
//
// Parameters:
//   - start: the position of the image.
//
// The second result is the position after the image, or a negative number if there can be no more images.
func (d *decoder) image(start int) ([]*raster.Image, int, error) {
	h, err := d.info(start)
	if err != nil {
		return nil, 0, err
	}
	switch h.compression {
	case methodJPEG:
		return d.embedded("JPEG", start+int(h.pixels))
	case methodPNG:
		return d.embedded("PNG", start+int(h.pixels))
	}
	if err := h.check(len(d.data)); err != nil {
		return nil, 0, err
	}
	// ImageMagick refuses a second image with the same position of the pixels.
	if h.pixels == d.pixels {
		return nil, 0, invalid("position of the pixels")
	}
	d.pixels = h.pixels
	var palette []raster.Color
	if h.bits < 16 {
		entry := 4
		if h.size == version2Size || h.size == 64 {
			entry = 3
		}
		count := int(h.colors)
		if count == 0 {
			count = 1 << h.bits
		}
		data := d.from(start + fileHeaderSize + int(h.size)).Next(count * entry)
		if data == nil {
			return nil, 0, invalid("palette")
		}
		palette = dib.Palette(data, entry)
	}
	s := d.from(start + int(h.pixels))
	raw, err := h.raw(s, h.width, h.rows(), false)
	if err != nil {
		return nil, 0, err
	}
	m, err := d.newImage(h, raw, palette)
	if err != nil {
		return nil, 0, err
	}
	end := len(d.data) - s.Left()
	if h.profile[1] >= 4 {
		if from, to := start+fileHeaderSize+h.profile[0], start+fileHeaderSize+h.profile[0]+h.profile[1]; from >= end && to <= len(d.data) {
			m.Profiles.Set("icc", trimProfile(d.data[from:to]))
			end = to
		}
	}
	if h.next != 0 {
		if h.next < end {
			return nil, 0, invalid("position of the next image")
		}
		end = min(h.next, len(d.data))
	}
	return []*raster.Image{m}, end, nil
}

// trimProfile returns a copy of a color profile without the bytes after its end. The first 4 bytes of a profile are its size.
func trimProfile(data []byte) []byte {
	if size := int(binary.BigEndian.Uint32(data)); size > 0 && size < len(data) {
		data = data[:size]
	}
	return append([]byte(nil), data...)
}

// embedded reads pixels that are a file with a different format.
//
// Parameters:
//   - name: the name of the format.
//   - position: the start of the file.
func (d *decoder) embedded(name string, position int) ([]*raster.Image, int, error) {
	s := d.from(position)
	if s.Left() == 0 {
		return nil, 0, invalid("pixels")
	}
	f := format.Find(name)
	if f == nil {
		return nil, 0, fmt.Errorf("pixels in the format %s: %w", name, format.ErrUnsupported)
	}
	images, err := f.Read(s.Next(s.Left()), d.o)
	return images, -1, err
}

// info reads the headers of an image.
//
// Parameters:
//   - start: the position of the image.
func (d *decoder) info(start int) (*info, error) {
	s, h := d.from(start), &info{intent: raster.Perceptual}
	mark := strings.ToUpper(string(s.Next(2)))
	for mark == "BA" { // The header of a list of images.
		s.Next(4)
		h.next = int(s.Little32())
		s.Next(4)
		mark = strings.ToUpper(string(s.Next(2)))
	}
	if mark != "BM" && mark != "CI" {
		return nil, invalid("start of the image")
	}
	h.fileSize = s.Little32()
	s.Next(4)
	h.pixels, h.size = s.Little32(), s.Little32()
	known := h.size == version2Size || h.size == version3Size || h.size == 52 || h.size == 56 || h.size >= 64 && h.size <= version5Size
	if !known || mark == "CI" && h.size != version2Size && h.size != version3Size && h.size != 64 || h.pixels < h.size {
		return nil, invalid("size of the header")
	}
	h.pixels = max(h.pixels, fileHeaderSize+h.size)
	if size := int(h.fileSize); !d.ignoreSize && size != 0 && (size > len(d.data) || start == 0 && h.next == 0 && size != len(d.data)) {
		return nil, invalid("size of the file")
	}
	if h.size == version2Size {
		h.width, h.height = int(int16(s.Little16())), int(int16(s.Little16()))
		h.planes, h.bits = int(s.Little16()), int(s.Little16())
	} else if err := h.windows(s); err != nil {
		return nil, err
	}
	if s.Short() {
		return nil, invalid("header")
	}
	if h.width <= 0 || h.height == 0 || h.height == math.MinInt32 {
		return nil, invalid("size of the image")
	}
	return h, nil
}

// read reads the first 40 bytes of a header, after the field with its size.
func (h *header) read(s *format.Source) {
	h.width, h.height = int(int32(s.Little32())), int(int32(s.Little32()))
	h.planes, h.bits = int(s.Little16()), int(s.Little16())
	h.compression, h.imageSize = s.Little32(), s.Little32()
	h.xPixels, h.yPixels = s.Little32(), s.Little32()
	h.colors, h.important = s.Little32(), s.Little32()
}

// rows returns the height of the image.
func (h *header) rows() int { return max(h.height, -h.height) }

// windows reads the header of Windows, after the field with its size.
func (h *info) windows(s *format.Source) error {
	h.read(s)
	bitfields := h.compression == methodBitfields || h.compression == methodAlphaBitfields
	if h.height < 0 && h.compression != methodNone && !bitfields {
		return invalid("compression")
	}
	if h.size > version3Size || bitfields {
		for i := range 3 {
			h.masks[i] = s.Little32()
		}
		alpha := h.compression == methodAlphaBitfields
		if alpha && h.size == version3Size {
			h.masks[3] = s.Little32()
		}
		if (alpha || h.size == version3Size) && h.bits != 16 && h.bits != 32 {
			return invalid("number of bits")
		}
	}
	if h.size >= 56 {
		h.masks[3] = s.Little32()
	}
	if h.size < version4Size {
		return nil
	}
	space := s.Little32()
	var calibration []float64
	for i := range 12 {
		unit := float64(1 << 30)
		if i >= 9 { // The gamma values.
			unit = 1 << 16
		}
		calibration = append(calibration, float64(s.Little32())/unit)
	}
	if space == 0 {
		h.calibration = calibration
	}
	if h.size < version5Size {
		return nil
	}
	number := s.Little32()
	for intent, n := range intents {
		if n == number {
			h.intent = intent
		}
	}
	if position, size := int(s.Little32()), int(s.Little32()); space == embeddedProfile && position > 0 {
		h.profile = [2]int{position, size}
	}
	return nil
}

// check examines the fields that describe the pixels.
//
// Parameters:
//   - size: the size of the file.
func (h *info) check(size int) error {
	known := false
	switch h.bits {
	case 1, 4, 8, 16, 24, 32, 64:
		known = true
	}
	switch {
	case h.planes != 1:
		return invalid("number of planes")
	case !known, h.compression == methodRLE8 && h.bits != 8, h.compression == methodRLE4 && h.bits != 4,
		h.compression == methodBitfields && h.bits < 16:
		return invalid("number of bits")
	case h.bits < 16 && h.colors > 1<<h.bits, int(h.colors) > size:
		return invalid("number of colors")
	case h.compression > methodAlphaBitfields:
		return invalid("compression")
	case h.width > 8*size || h.rows() > 8*size:
		return invalid("size of the image")
	}
	return nil
}

// raw returns the bytes of the pixels. Pixels with run-length compression have one byte for each pixel in the result.
//
// Parameters:
//   - s: the source at the start of the pixels.
//   - width, height: the size in pixels.
//   - strict: selects the rules of DIB for run-length compression.
func (h *header) raw(s *format.Source, width, height int, strict bool) ([]byte, error) {
	if h.compression != methodRLE4 && h.compression != methodRLE8 {
		stride := dib.Stride(width, h.bits)
		if height > s.Left()/stride {
			return nil, invalid("some pixels are missing")
		}
		return s.Next(stride * height), nil
	}
	if dib.Stride(width, 8) > 256*(s.Size()+1)/height {
		return nil, invalid("some pixels are missing")
	}
	e := expander{s, width, height, h.compression == methodRLE4, strict}
	pixels, correct := e.expand()
	if !correct || s.Short() {
		return nil, invalid("run-length compression")
	}
	return pixels, nil
}

// each calls a function for each row of an image, with the bytes of this row.
//
// Parameters:
//   - m: the image.
//   - raw: the bytes of all rows, in the order of the file.
//   - read: the function. It gets the number of the row in the image and the bytes. It stops the loop with an error.
func (h *header) each(m *raster.Image, raw []byte, read func(y int, src []byte) error) error {
	stride := len(raw) / m.Height()
	for i := range m.Height() {
		y := i
		if h.upward() {
			y = m.Height() - 1 - i
		}
		if err := read(y, raw[i*stride:][:stride]); err != nil {
			return err
		}
	}
	return nil
}

// newImage makes an image from the bytes of the pixels.
//
// Parameters:
//   - h: the header.
//   - raw: the bytes of the pixels.
//   - palette: the palette, or nil if the image has none.
func (d *decoder) newImage(h *info, raw []byte, palette []raster.Color) (*raster.Image, error) {
	bitfields := h.compression == methodBitfields || h.compression == methodAlphaBitfields
	alpha := bitfields && h.masks[3] != 0
	if h.compression == methodNone {
		if h.size == version3Size && h.bits == 32 {
			// The byte has no meaning in version 3, but some programs write alpha values. Then one or more are not 0.
			for i := 3; i < len(raw) && !alpha; i += 4 {
				alpha = raw[i] != 0
			}
		}
		h.masks = [4]uint32{}
	}
	h.defaultMasks(alpha && !bitfields)
	var more []raster.Channel
	if alpha {
		more = append(more, raster.Alpha)
	}
	if palette != nil {
		more = append(more, raster.Index)
	}
	m, err := d.o.NewImage(h.width, h.rows(), raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	h.describe(m)
	// Most files have one byte for each component. The faster function for files without masks is then correct.
	bytewise := h.compression == methodNone || h.masks == [4]uint32{0xff0000, 0xff00, 0xff, 0xff000000}
	switch {
	case palette != nil:
		m.Depth = h.bits
		// ImageMagick accepts a number that is too high if a pixel has one bit.
		return m, h.paint(m, raw, palette, h.bits == 1)
	case h.bits == 64:
		m.Depth = 16
		return m, h.each(m, raw, func(y int, src []byte) error { readWide(m, y, src); return nil })
	case h.bits == 24 || h.bits == 32 && bytewise:
		return m, h.each(m, raw, func(y int, src []byte) error { dib.ReadColors(m, y, src, h.bits/8); return nil })
	default:
		return m, h.each(m, raw, h.fields(m))
	}
}

// defaultMasks sets the masks if the file has none.
//
// Parameters:
//   - alpha: tells that the byte with the highest bits is alpha.
func (h *info) defaultMasks(alpha bool) {
	if h.masks[0]|h.masks[1]|h.masks[2] != 0 {
		return
	}
	last := h.masks[3]
	if alpha {
		last = 0xff000000
	}
	if h.masks = [4]uint32{0xff0000, 0xff00, 0xff, last}; h.bits == 16 {
		h.masks = [4]uint32{0x7c00, 0x3e0, 0x1f, last}
	}
}

// describe sets the metadata of an image.
func (h *info) describe(m *raster.Image) {
	m.Depth = 8
	m.Intent = h.intent
	h.setResolution(m)
	switch h.compression {
	case methodNone:
		m.Compression = raster.CompressionNone
	case methodRLE4, methodRLE8:
		m.Compression = raster.CompressionRLE
	}
	if c := h.calibration; c != nil {
		point := func(xyz []float64) raster.Point {
			scale := 1.0
			if sum := xyz[0] + xyz[1] + xyz[2]; sum > 0 {
				scale = 1 / max(sum, 1e-12)
			}
			return raster.Point{X: xyz[0] * scale, Y: xyz[1] * scale}
		}
		m.Chromaticities = &raster.Primaries{Red: point(c), Green: point(c[3:]), Blue: point(c[6:]), White: raster.SRGBPrimaries.White}
		m.Gamma = (c[9] + c[10] + c[11]) / 3
	}
}

// setResolution sets the resolution of an image. The header has the number of pixels in a meter.
func (h *header) setResolution(m *raster.Image) {
	m.Resolution = raster.Resolution{X: float64(h.xPixels) / 100, Y: float64(h.yPixels) / 100, Unit: raster.PixelsPerCentimeter}
}

// readWide reads a row with 16 bits for each component.
//
// Parameters:
//   - m: the image that receives the samples.
//   - y: the number of the row in the image.
//   - src: the bytes of the row.
func readWide(m *raster.Image, y int, src []byte) {
	row, n, alpha := m.Row(y), len(m.Channels()), m.Offset(raster.Alpha)
	for ; len(row) >= n; row, src = row[n:], src[8:] {
		v := binary.LittleEndian.Uint64(src)
		row[2], row[1], row[0] = raster.From16(uint16(v)), raster.From16(uint16(v>>16)), raster.From16(uint16(v>>32))
		if alpha >= 0 {
			row[alpha] = raster.From16(uint16(v >> 48))
		}
	}
}

// field is one component of a pixel with 16 or 32 bits.
type field struct {
	offset int    // The position of the sample in the pixel of the image.
	mask   uint32 // The bits of the component.
	shift  int    // The number of zeros above the component.
	size   int    // The number of adjacent bits.
}

// newField returns the field for a mask.
func newField(offset int, mask uint32) field {
	f := field{offset: offset, mask: mask}
	if mask != 0 {
		for ; mask>>31 == 0; mask <<= 1 {
			f.shift++
		}
		for ; mask>>31 != 0; mask <<= 1 {
			f.size++
		}
	}
	return f
}

// sample returns the value of the component. It repeats the bits, so that the highest value gives full intensity.
//
// Parameters:
//   - pixel: the pixel.
func (f *field) sample(pixel uint32) float32 {
	v := pixel & f.mask << f.shift >> 16
	if f.size == 0 {
		return raster.From16(uint16(v))
	}
	result := v
	for shift := f.size; shift < 16; shift += f.size {
		result |= v >> shift
	}
	return raster.From16(uint16(result))
}

// fields returns the function for [header.each] that reads pixels with 16 or 32 bits.
//
// Parameters:
//   - m: the image that receives the samples.
func (h *info) fields(m *raster.Image) func(y int, src []byte) error {
	fields := []field{newField(0, h.masks[0]), newField(1, h.masks[1]), newField(2, h.masks[2])}
	if alpha := m.Offset(raster.Alpha); alpha >= 0 {
		fields = append(fields, newField(alpha, h.masks[3]))
	}
	n, size := len(m.Channels()), h.bits/8
	return func(y int, src []byte) error {
		for row := m.Row(y); len(row) >= n; row, src = row[n:], src[size:] {
			pixel := uint32(binary.LittleEndian.Uint16(src))
			if size == 4 {
				pixel = binary.LittleEndian.Uint32(src)
			}
			for i := range fields {
				row[fields[i].offset] = fields[i].sample(pixel)
			}
		}
		return nil
	}
}
