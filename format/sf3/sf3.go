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

// Changed: ported to Go from coders/sf3.c in ImageMagick 7.1.2-39.

// Package sf3 reads and writes the images of the Simple File Format Family. A file has a short header, and then the samples of one or more
// images with the same size.
package sf3

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// signature is the start of a file. The last byte tells that the file has images.
const signature = "\x81SF3\x00\xe0\xd0\r\n\n\x03"

// signatureSize is the size of the signature with the checksum and one empty byte.
const signatureSize = len(signature) + 5

// These are the parts of the number for the type of the samples. The low bits have the number of bytes of a sample. As in ImageMagick, the
// reader does not know negative samples.
const (
	signedKind   = 0x00
	unsignedKind = 0x10
	floatKind    = 0x20
	sizeMask     = 0x0f
)

// orders has the components of a pixel for each number of the format. The low bits of the number are the quantity of the components.
var orders = map[byte][]samples.Component{
	0x01: {samples.Gray},
	0x02: {samples.Gray, samples.Alpha},
	0x12: {samples.Alpha, samples.Gray},
	0x03: {samples.Red, samples.Green, samples.Blue},
	0x13: {samples.Blue, samples.Green, samples.Red},
	0x04: {samples.Red, samples.Green, samples.Blue, samples.Alpha},
	0x14: {samples.Alpha, samples.Blue, samples.Green, samples.Red},
	0x24: {samples.Alpha, samples.Red, samples.Green, samples.Blue},
	0x34: {samples.Blue, samples.Green, samples.Red, samples.Alpha},
	// The samples of CMYK have the names of red, green, blue and black.
	0x44: {samples.Red, samples.Green, samples.Blue, samples.Black},
	0x54: {samples.Black, samples.Blue, samples.Green, samples.Red},
}

// errSizes tells that the images cannot be in the same file.
var errSizes = errors.New("the images have different sizes")

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "SF3", Description: "Simple File Format Family Images", MIME: "image/x.sf3",
		Detect: func(start []byte) bool { return strings.HasPrefix(string(start), signature) }, Decode: decode, Encode: encode})
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// decode reads all images. As in ImageMagick, it does not examine the checksum. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if start := s.Next(signatureSize); start == nil || string(start[:len(signature)]) != signature {
		return nil, invalid("header")
	}
	width, height, count := s.Little32(), s.Little32(), s.Little32()
	order, _ := s.Byte()
	kind, _ := s.Byte()
	components, size := orders[order], int(kind&sizeMask)
	isFloat := kind&^sizeMask == floatKind
	if s.Short() || width == 0 || height == 0 || count == 0 || components == nil || !slices.Contains([]int{1, 2, 4, 8}, size) ||
		kind > floatKind+sizeMask || isFloat && size == 1 {
		return nil, invalid("header")
	}
	// Examine the size of the file before the program uses memory. A float64 has no overflow.
	bytes := float64(width) * float64(height) * float64(size*len(components))
	if bytes*float64(count) > float64(s.Left()) {
		return nil, invalid("pixels")
	}
	space, more := raster.SRGB, []raster.Channel(nil)
	switch {
	case slices.Contains(components, samples.Gray):
		space = raster.GRAY
	case slices.Contains(components, samples.Black):
		space = raster.CMYK
	}
	if slices.Contains(components, samples.Alpha) {
		more = append(more, raster.Alpha)
	}
	encoding := samples.NewEncoding(&o.Defines, 8*size, true)
	encoding.Depth, encoding.Float, encoding.LittleEndian = 8*size, isFloat, true
	images := make([]*raster.Image, count)
	for i := range images {
		m, err := o.NewImage(int(width), int(height), space, more...)
		if err != nil {
			return nil, err
		}
		m.Depth, m.Compression, m.Orientation = 8*size, raster.CompressionNone, raster.TopLeft
		encoding.ReadRows(m, s.Next(int(bytes)), components...)
		images[i] = m
	}
	return images, nil
}

// orderOf returns the number for the order of the components that is the best one for an image.
//
// Parameters:
//   - m: the image.
func orderOf(m *raster.Image) byte {
	order := byte(0x03)
	switch {
	case m.Space.IsGray():
		order = 0x01
	case m.Space == raster.CMYK:
		return 0x44
	}
	if m.Has(raster.Alpha) {
		order++
	}
	return order
}

// encode writes all images with the size, the components and the type of the first one. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	images = slices.Clone(images)
	for i, m := range images {
		if m.Width() != images[0].Width() || m.Height() != images[0].Height() {
			return errSizes
		}
		if m.Space == raster.CMYK && !m.Has(raster.Alpha) { // There is no order for CMYK with alpha.
			continue
		}
		var err error
		if images[i], err = rows.Color(m); err != nil {
			return err
		}
	}
	first := images[0]
	order := orderOf(first)
	for _, m := range images[1:] {
		if other := orderOf(m); other != order {
			return fmt.Errorf("the images have different channels: %w", format.ErrUnsupported)
		}
	}

	encoding := samples.NewEncoding(&o.Defines, first.Depth, true)
	encoding.LittleEndian = true
	size := 1
	for 8*size < encoding.Depth {
		size *= 2
	}
	kind := byte(unsignedKind)
	if encoding.Float {
		kind = floatKind
	} else if text, _ := o.Defines.Get(samples.FormatSetting); strings.EqualFold(text, "signed") {
		kind = signedKind
	}
	encoding.Depth = 8 * size

	if len(images) > math.MaxUint32 {
		return format.ErrLimit
	}
	var header []byte
	for _, v := range []int{first.Width(), first.Height(), len(images)} {
		header = binary.LittleEndian.AppendUint32(header, uint32(v))
	}
	parts := [][]byte{append(header, order, kind|byte(size))}
	for _, m := range images {
		parts = append(parts, encoding.WriteRows(m, orders[order]...))
	}
	checksum := crc32.NewIEEE()
	for _, part := range parts {
		_, _ = checksum.Write(part)
	}
	start := append(binary.LittleEndian.AppendUint32([]byte(signature), checksum.Sum32()), 0)
	for _, part := range slices.Insert(parts, 0, start) {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}
