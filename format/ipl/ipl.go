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

// Changed: ported to Go from coders/ipl.c in ImageMagick 7.1.2-39.

// Package ipl reads and writes the files of the microscope program IPLab. A file has one image for each position of the focus and for
// each point in time. The samples of a component are together, before those of the next component.
package ipl

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// These are the marks in a file. The first one tells the order of the bytes.
const (
	littleMark = "iiii"
	bigMark    = "mmmm"
	version    = "100f"
	dataMark   = "data"
	endMark    = "fini"
)

// These are the sizes of the parts of a file.
const (
	markSize   = 4
	dataStart  = 12 // The position of the mark for the data.
	headerSize = 28 // The seven numbers after the size of the data.
)

// The numbers for the types of the samples in the files that this package writes.
const (
	type8     = 0
	type16    = 1
	type32    = 3
	typeFloat = 4
	type64    = 10
)

// kinds has the layout for each type. As in ImageMagick, the reader does not know negative samples.
var kinds = map[uint32]samples.Layout{
	type8: {Depth: 8}, type16: {Depth: 16}, 2: {Depth: 16}, type32: {Depth: 32}, typeFloat: {Depth: 32, Float: true}, 5: {Depth: 8},
	6: {Depth: 16}, type64: {Depth: 64, Float: true},
}

// errSizes tells that the images cannot be in the same file.
var errSizes = errors.New("the images have different sizes")

// colorPlanes are the components of an image with colors, in the order of the file.
var colorPlanes = []samples.Component{samples.Red, samples.Green, samples.Blue}

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "IPL", Description: "IPL Image Sequence", Detect: hasMarks, Decode: decode, Encode: encode})
}

// hasMarks tells if the start of a file has the two marks.
func hasMarks(start []byte) bool {
	if len(start) < dataStart+markSize || string(start[dataStart:][:markSize]) != dataMark {
		return false
	}
	mark := string(start[:markSize])
	return mark == littleMark || mark == bigMark
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// decode reads all images. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	start := s.Next(dataStart + markSize)
	if !hasMarks(start) {
		return nil, invalid("header")
	}
	isLittle := string(start[:markSize]) == littleMark
	next := s.Big32
	if isLittle {
		next = s.Little32
	}
	next() // The size of the data.
	width, height, colors, focus, times, kind := next(), next(), next(), next(), next(), next()
	layout, found := kinds[kind]
	if !found {
		layout.Depth = 16
	}
	layout.LittleEndian = isLittle
	space, planes := raster.GRAY, []samples.Component{samples.Gray}
	switch colors {
	case 1:
	case 3:
		space, planes = raster.SRGB, colorPlanes
	default:
		return nil, invalid("number of colors")
	}
	if s.Short() || width == 0 || height == 0 || focus == 0 || times == 0 {
		return nil, invalid("header")
	}
	// Examine the size of the file before the program uses memory. A float64 has no overflow.
	size := float64(width) * float64(height) * float64(layout.Depth/8)
	if size*float64(len(planes))*float64(focus)*float64(times) > float64(s.Left()) {
		return nil, invalid("pixels")
	}
	encoding := samples.NewEncoding(&o.Defines, layout.Depth, isLittle)
	encoding.Depth, encoding.Float, encoding.LittleEndian = layout.Depth, layout.Float, isLittle
	images := make([]*raster.Image, focus*times)
	for i := range images {
		m, err := o.NewImage(int(width), int(height), space)
		if err != nil {
			return nil, err
		}
		m.Depth = layout.Depth
		m.Resolution.X, m.Resolution.Y = 1, 1
		for _, plane := range planes {
			encoding.ReadRows(m, s.Next(int(size)), plane)
		}
		images[i] = m
	}
	return images, nil
}

// encode writes all images with the size and the type of the first one. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	first := images[0]
	encoding := samples.NewEncoding(&o.Defines, first.Depth, true)
	kind := uint32(type32)
	switch depth := encoding.Depth; {
	case encoding.Float && depth > 32:
		kind = type64
	case encoding.Float:
		kind, encoding.Depth = typeFloat, 32
	case depth <= 8:
		kind, encoding.Depth = type8, 8
	case depth <= 16:
		kind, encoding.Depth = type16, 16
	default:
		encoding.Depth = 32
	}
	var order binary.AppendByteOrder = binary.LittleEndian
	mark := littleMark
	if !encoding.LittleEndian {
		order, mark = binary.BigEndian, bigMark
	}
	plane := encoding.RowSize(first.Width()) * first.Height()
	header := append(order.AppendUint32([]byte(mark), markSize), version+dataMark...)
	for _, v := range []int{headerSize + plane*len(colorPlanes)*len(images), first.Width(), first.Height(), len(colorPlanes), len(images), 1, int(kind)} {
		header = order.AppendUint32(header, uint32(v))
	}
	if _, err := w.Write(header); err != nil {
		return err
	}
	for _, m := range images {
		if m.Width() != first.Width() || m.Height() != first.Height() {
			return errSizes
		}
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		for _, component := range colorPlanes {
			if _, err := w.Write(encoding.WriteRows(m, component)); err != nil {
				return err
			}
		}
	}
	_, err := w.Write(order.AppendUint32([]byte(endMark), 0))
	return err
}
