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

// Changed: ported to Go from coders/dpx.c in ImageMagick 7.1.2-39.

package dpx

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/film"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// decode reads the images. Each element is one image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	header := s.Next(atSource)
	if header == nil || !strings.EqualFold(string(header[:4]), bigEndianMark) && !strings.EqualFold(string(header[:4]), littleEndianMark) {
		return nil, invalid("header")
	}
	littleEndian := !strings.EqualFold(string(header[:4]), bigEndianMark)
	order := order(littleEndian)
	offset := int64(order.Uint32(header[atSamples:]))
	header, profile, err := readRest(s, header, order, offset)
	if err != nil {
		return nil, err
	}
	position := int64(len(header) + len(profile))
	if position < offset {
		if s.Next(int(offset-position)) == nil {
			return nil, invalid("header")
		}
		position = offset
	}
	orientation, count := order.Uint16(header[atOrientation:]), int(order.Uint16(header[atElementCount:]))
	if orientation > 7 || count < 1 || count > greatestElement {
		return nil, invalid("header")
	}

	images := make([]*raster.Image, count)
	for i := range images {
		e := readElement(header[atElements+i*elementSize:], order)
		if e.position != 0 && e.position != math.MaxUint32 {
			// ImageMagick does not know that the samples of the earlier elements change the position in the file. Thus it goes
			// forward from the end of these samples.
			if e.position < position {
				s.Seek(int(e.position))
			} else if s.Next(int(e.position-position)) == nil {
				return nil, invalid("position of the samples")
			}
			position = e.position
		}
		m, err := e.read(s, o, order, int64(order.Uint32(header[atWidth:])), int64(order.Uint32(header[atHeight:])))
		if err != nil {
			return nil, err
		}
		if p, found := primaries[e.primaries]; found && i > 0 && m.Space == raster.SRGB {
			m.Chromaticities = &p
		}
		m.LittleEndian = littleEndian
		images[i] = m
	}
	setMetadata(images[0], header, order)
	images[0].Orientation = film.Orientation(int(orientation))
	images[0].SetProfile(profileName, profile)
	return images, nil
}

// readRest reads the parts of the header that are not in all files.
//
// Parameters:
//   - s: the file after the first parts of the header.
//   - header: the first parts of the header.
//   - order: the order of the bytes in a number.
//   - offset: the position of the samples.
func readRest(s *format.Source, header []byte, order binary.ByteOrder, offset int64) (all, profile []byte, err error) {
	size := atSource
	for _, end := range []int{atFilm, atTelevision, atUser} {
		if offset >= int64(end) {
			size = end
		}
	}
	if offset > atProfile {
		size = atProfile
	}
	s.Seek(0)
	if header = s.Next(size); header == nil {
		return nil, nil, invalid("header")
	}
	const idSize = atProfile - atUser
	if userSize := order.Uint32(header[atUserSize:]); size == atProfile && userSize != math.MaxUint32 && userSize > idSize {
		if int64(userSize-idSize) > int64(s.Left()) {
			return nil, nil, invalid("data of the user")
		}
		profile = s.Next(int(userSize - idSize))
	}
	return header, profile, nil
}

// readElement returns the description of an element.
//
// Parameters:
//   - data: the bytes of the description.
//   - order: the order of the bytes in a number.
func readElement(data []byte, order binary.ByteOrder) element {
	return element{
		descriptor: data[atDescriptor], transfer: data[atTransfer], primaries: data[atPrimaries], depth: int(data[atDepth]),
		filled: order.Uint16(data[atPacking:]) != 0, position: int64(order.Uint32(data[atPosition:])),
	}
}

// space returns the color space of an element.
func (e *element) space() raster.Colorspace {
	switch e.descriptor {
	case sharedYCbCr, sharedYCbCrA, ycbcr:
		return raster.Rec709YCbCr
	case luma:
		return raster.GRAY
	}
	if e.transfer == density || e.transfer == logarithm {
		return raster.Log
	}
	return raster.SRGB
}

// read returns the image of an element.
//
// Parameters:
//   - s: the file at the start of the samples.
//   - o: the options.
//   - order: the order of the bytes in a number.
//   - width, height: the size of the image.
func (e *element) read(s *format.Source, o *format.DecodeOptions, order binary.ByteOrder, width, height int64) (*raster.Image, error) {
	const deepest = 32
	if e.depth < 1 || e.depth > deepest || width == 0 || height == 0 || width > int64(s.Left())*8 {
		return nil, invalid("size")
	}
	r := film.Rows{Filled: e.filled}
	r.Components, r.Shared = components(e.descriptor)
	r.Encoding = samples.NewEncoding(&o.Defines, e.depth, false)
	r.LittleEndian = order == binary.LittleEndian
	stride := film.Stride(r.Count(int(width)), e.depth, e.filled)
	if height > int64(s.Left()/stride) {
		return nil, invalid("samples")
	}
	if !r.Fits(int(width), stride) {
		return nil, fmt.Errorf("floating-point samples with %d bits: %w", e.depth, format.ErrUnsupported)
	}
	var extra []raster.Channel
	if len(r.Components) == 4 {
		extra = append(extra, raster.Alpha)
	}
	m, err := o.NewImage(int(width), int(height), e.space(), extra...)
	if err != nil {
		return nil, err
	}
	m.Type, m.Depth = raster.TrueColor, e.depth
	if !r.Shared && len(r.Components) == 1 {
		if m.Type = raster.Grayscale; e.depth == 1 {
			m.Type = raster.Bilevel
		}
	}
	r.Read(m, s.Next(stride*m.Height()), stride)
	return m, nil
}

// setMetadata sets the properties from the header.
//
// Parameters:
//   - m: the image.
//   - header: the header.
//   - order: the order of the bytes in a number.
func setMetadata(m *raster.Image, header []byte, order binary.ByteOrder) {
	film.Read(m, header, order, readFields)
	film.Read(m, header, order, fields)
	for name, source := range aliases {
		const longest = 100
		if text, found := m.Properties.Get(source); found {
			m.SetProperty(name, text[:min(len(text), longest)])
		}
	}
	m.SetProperty("dpx:image.orientation", strconv.Itoa(int(order.Uint16(header[atOrientation:]))))
	for i := range greatestElement {
		transfer := "Reserved"
		if v := int(header[atElements+i*elementSize+atTransfer]); v < len(transfers) {
			transfer = transfers[v]
		}
		m.SetProperty(fmt.Sprintf("dpx:image.element[%d].transfer-characteristic", i), transfer)
	}
}
