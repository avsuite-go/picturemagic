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

package fpx

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/avsuite-go/imagelibs/jpeg"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/compound"
	"github.com/avsuite-go/picturemagic/format/internal/jpegfile"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	maxSize      = 1 << 24
	usualQuality = 75
	jpegTable    = 1 // The number of the tables for all JPEG pictures.

	// These are the settings of a tile with JPEG compression. They are the size of the colors, the conversion and the tables.
	halfColors = 0x22 << 8
	fullColors = 0x11 << 8
	convertAll = 1 << 16
	useTable   = jpegTable << 24
)

// plane is one size of an image. It has the bytes of all pixels.
type plane struct {
	width, height, samples int
	pixels                 []byte
}

// half returns the image with half of the width and half of the height.
func (p *plane) half() *plane {
	s := p.samples
	h := &plane{width: (p.width + 1) / 2, height: (p.height + 1) / 2, samples: s}
	h.pixels = make([]byte, h.width*h.height*s)
	stride := p.width * s
	for y := range h.height {
		first, second := p.pixels[2*y*stride:], p.pixels[min(2*y+1, p.height-1)*stride:]
		dst := h.pixels[y*h.width*s:]
		for x := range h.width {
			left, right := 2*x*s, min(2*x+1, p.width-1)*s
			for i := range s {
				dst[x*s+i] = byte((int(first[left+i]) + int(first[right+i]) + int(second[left+i]) + int(second[right+i])) / 4)
			}
		}
	}
	return h
}

// tile copies the pixels of a tile. The last pixels fill the part of the tile that is outside of the image.
//
// Parameters:
//   - dst: receives the pixels.
//   - left, top: the position of the tile.
func (p *plane) tile(dst []byte, left, top int) {
	s := p.samples
	inside := min(tileSize, p.width-left) * s
	for y := range tileSize {
		line := dst[y*tileSize*s:][:tileSize*s]
		copy(line, p.pixels[(min(top+y, p.height-1)*p.width+left)*s:][:inside])
		for x := inside; x < len(line); x++ {
			line[x] = line[x-s]
		}
	}
}

// newPlane reads the pixels of an image. A gray image has only one sample in each pixel, and no alpha channel.
//
// Parameters:
//   - m: the image.
//   - gray: the image is gray.
func newPlane(m *raster.Image, gray bool) *plane {
	order := rows.RGB
	if m.Offset(raster.Alpha) >= 0 {
		order = rows.RGBA
	}
	if gray {
		order = "R"
	}
	p := &plane{width: m.Width(), height: m.Height(), samples: len(order)}
	stride := p.width * p.samples
	p.pixels = make([]byte, stride*p.height)
	for y := range p.height {
		if gray {
			red, _, _ := m.ColorOffsets()
			rows.WritePlane(p.pixels[y*stride:][:stride], m, y, red)
		} else {
			order.Write(p.pixels[y*stride:][:stride], m, y)
		}
	}
	return p
}

// encoder writes the tiles of all sizes.
type encoder struct {
	samples int
	quality int // The value 0 selects no compression.
	tables  []byte
}

// compress writes a tile as a JPEG picture without its tables.
func (e *encoder) compress(pixels []byte) ([]byte, error) {
	var file bytes.Buffer
	w, err := jpeg.NewEncoder(&file, jpeg.EncodeOptions{Width: tileSize, Height: tileSize, Components: e.samples, Quality: e.quality,
		InputColor: jpegSpace(e.samples, false), ColorSpace: jpegSpace(e.samples, true)})
	if err == nil {
		err = w.WriteRows(pixels, tileSize*e.samples, tileSize)
	}
	if err == nil {
		err = w.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("the writer for JPEG: %w", err)
	}
	tables, picture := jpegfile.Split(file.Bytes(), func(marker byte) bool { return marker == jpegfile.DQT || marker == jpegfile.DHT })
	e.tables = tables
	return picture, nil
}

// level returns the directory with one size of the image.
//
// Parameters:
//   - number: the number of the size.
//   - p: the pixels.
func (e *encoder) level(number int, p *plane) (*compound.Entry, error) {
	const recordSize, first = 16, 36 // The size of the description of a tile, and the position of the first one.
	columns, lines := (p.width+tileSize-1)/tileSize, (p.height+tileSize-1)/tileSize
	tiles := streamHeader(class(classTiles))
	put := func(values ...int) {
		for _, v := range values {
			tiles = binary.LittleEndian.AppendUint32(tiles, uint32(v))
		}
	}
	put(first, p.width, p.height, columns*lines, tileSize, tileSize, p.samples, first, recordSize)
	method, settings := methodNone, 0
	if e.quality > 0 {
		method, settings = methodJPEG, useTable|convertAll|halfColors
		if p.samples == 1 {
			settings = useTable | fullColors
		}
	}
	data := streamHeader(class(classTileData))
	pixels := make([]byte, tileSize*tileSize*p.samples)
	for i := range columns * lines {
		p.tile(pixels, i%columns*tileSize, i/columns*tileSize)
		contents := pixels
		if e.quality > 0 {
			var err error
			if contents, err = e.compress(pixels); err != nil {
				return nil, err
			}
		}
		put(len(data)-streamHeaderSize, len(contents), method, settings)
		data = append(data, contents...)
	}
	return &compound.Entry{Name: fmt.Sprintf("Resolution %04d", number), Class: class(classResolution), Children: []*compound.Entry{
		{Name: tilesName, Stream: true, Data: tiles}, {Name: dataName, Stream: true, Data: data}}}, nil
}

// describe returns the properties of one size.
//
// Parameters:
//   - number: the number of the size.
//   - p: the pixels.
//   - method: the method that made the size, or 0 for the full size.
func (e *encoder) describe(number int, p *plane, method uint32) []property {
	const (
		notMeasured = 1 << 31 // The colors have no relation to a color profile.
		withAlpha   = 0x8000
		bytesOnly   = 0x11
	)
	colors := binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, 1), uint32(e.samples))
	for i := range uint32(e.samples) {
		value := spaceRGB<<16 | i
		switch {
		case e.samples == 1:
			value = spaceGray << 16
		case e.samples == 4 && i == 3:
			value = spaceRGB<<16 | alphaName
		case e.samples == 4:
			value |= withAlpha
		}
		colors = binary.LittleEndian.AppendUint32(colors, value|notMeasured)
	}
	at := uint32(number) << 16
	return []property{
		integer(propertyLevelWidth|at, typeUnsigned, uint32(p.width)), integer(propertyLevelHeight|at, typeUnsigned, uint32(p.height)),
		sized(propertyColors|at, typeBytes, colors),
		{propertyNumeric | at, typeVector | typeUnsigned, binary.LittleEndian.AppendUint32([]byte{1, 0, 0, 0}, bytesOnly)},
		integer(propertyDecimation|at, typeInteger, method),
	}
}

// encode writes an image with all its sizes. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := rows.Color(images[0])
	if err != nil {
		return err
	}
	if m.Width() >= maxSize || m.Height() >= maxSize {
		return fmt.Errorf("the size of the image: %w", format.ErrUnsupported)
	}
	p := newPlane(m, o.Type() != raster.TrueColor && rows.IsGray(m))
	e := &encoder{samples: p.samples}
	if o.Compression == raster.CompressionJPEG || m.Compression == raster.CompressionJPEG {
		e.quality = cmp.Or(o.Quality, m.Quality, usualQuality)
	}
	sizes := []*plane{p} // The full size is the first one.
	for p.width > tileSize || p.height > tileSize {
		p = p.half()
		sizes = append(sizes, p)
	}

	store := &compound.Entry{Name: "Data Object Store 000001", Class: class(classStore)}
	contents := []property{integer(propertyResolutions, typeUnsigned, uint32(len(sizes))),
		integer(propertyWidth, typeUnsigned, uint32(m.Width())), integer(propertyHeight, typeUnsigned, uint32(m.Height()))}
	const average = 4 // The method for the small sizes.
	for i, p := range sizes {
		number, method := len(sizes)-1-i, uint32(average)
		if i == 0 {
			method = 0
		}
		directory, err := e.level(number, p)
		if err != nil {
			return err
		}
		store.Children = append(store.Children, directory)
		contents = append(contents, e.describe(number, p, method)...)
	}
	if e.tables != nil {
		contents = append(contents, sized(propertyTable|jpegTable<<16, typeBytes, e.tables),
			integer(propertyLastTable, typeUnsigned, jpegTable))
	}
	const unicode = 1200 // The number of the code page.
	store.Children = append(store.Children, stream(contentsName, class(classContents), unicode, contents...),
		&compound.Entry{Name: "ICC Profile 0001", Stream: true, Data: streamHeader(class(classProfile))})
	root := &compound.Entry{Class: class(classFile), Children: []*compound.Entry{store, summary(m), global(), object(m)}}
	return compound.Write(w, root)
}

// summary returns the stream with the texts for the user.
func summary(m *raster.Image) *compound.Entry {
	const utf8 = 65001 // The number of the code page.
	// This class is the same in all files with such a stream.
	kind := [16]byte{0xe0, 0x85, 0x9f, 0xf2, 0xf9, 0x4f, 0x68, 0x10, 0xab, 0x91, 0x08, 0x00, 0x2b, 0x27, 0xb3, 0xd9}
	var list []property
	if label, found := m.Properties.Get("label"); found {
		list = append(list, text(propertyTitle, label))
	}
	if comment, found := m.Properties.Get("comment"); found {
		list = append(list, text(propertyComments, comment))
	}
	return stream(summaryName, kind, utf8, list...)
}

// These functions return streams that each file must have.

// global returns the list of the images. There is one image, and it is visible.
func global() *compound.Entry {
	return stream("\x05Global Info", class(classGlobal), 1200,
		property{0x10100, typeVector | typeUnsigned, []byte{1, 0, 0, 0, 1, 0, 0, 0}},
		integer(0x10101, typeUnsigned, 1), integer(0x10102, typeUnsigned, 0), integer(0x10103, typeUnsigned, 0))
}

// object returns the description of the image in the list.
func object(m *raster.Image) *compound.Entry {
	// The identifier must be different for each image in one file. There is only one image.
	identifier := class(classDataObject + 1)
	return stream("\x05Data Object 000001", class(classDataObject), 1200,
		property{0x10000, typeClass, identifier[:]}, integer(0x10100, typeUnsigned, 0x10001), integer(0x10101, typeUnsigned, 0),
		property{0x10102, typeVector | typeUnsigned, make([]byte, 4)},
		integer(0x10000000, typeUnsigned, uint32(m.Width())), integer(0x10000001, typeUnsigned, uint32(m.Height())))
}
