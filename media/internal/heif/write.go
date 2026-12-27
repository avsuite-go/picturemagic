// HEIF codec.
// Copyright (c) 2017 Dirk Farin <dirk.farin@gmail.com>
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public License as
// published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License along with this file. If not, see
// <http://www.gnu.org/licenses/>.

// Changed: ported to Go from box.cc, brands.cc, context.cc, file.cc and image_item.cc in libheif 1.23.7.

package heif

import (
	"bytes"
	"encoding/binary"
	"io"
	"slices"
	"strings"
)

// Encoder changes a picture to the data of an item. It makes the difference between the formats of the images.
type Encoder interface {
	// encode codes the planes with colors.
	//
	// Parameters:
	//   - p: the picture. The function does not use its alpha plane.
	//   - known: the data tells the meaning of the colors.
	encode(p *Picture, known bool) (*coded, error)
}

// coded is a picture after the coding.
type coded struct {
	kind          string // The type of the item.
	config        []byte // The box with the start information for a decoder.
	alpha         string // The name of an auxiliary image that contains the opacity.
	brand         string // The brand of a file with this image.
	width, height int    // The size of the coded picture. It can be larger than the picture.
	planes        int    // The number of planes.
	data          []byte
}

// Info has the information that a file can have for each image.
type Info struct {
	Color *Color // The meaning of the colors, or nil. A file with a color profile does not contain it.
	ICC   []byte
	Light *Light // The brightness, or nil.
	// Turns has the transformations that a program must do before it shows the image. Each of them is a [Rotation] or a [Mirror].
	Turns     []any
	EXIF, XMP []byte
}

// Writer makes a file with images. The first image is the primary image.
type Writer struct {
	items      []writtenItem
	properties [][]byte // The boxes, without duplicates.
	references []byte
	brands     []string
}

// writtenItem is an item in the new file.
type writtenItem struct {
	kind       string
	name       string // The type of the contents, for metadata with the type "mime".
	hidden     bool
	properties []byte // The numbers of the properties. The highest bit tells that a program must know the property.
	data       []byte
}

// Add codes an image and adds it to the file.
//
// Parameters:
//   - p: the picture. If it has an alpha plane, the file gets a second item for this plane.
//   - e: the encoder.
//   - info: the information about the image.
func (w *Writer) Add(p *Picture, e Encoder, info Info) error {
	c, err := e.encode(p, true)
	if err != nil {
		return err
	}
	if len(w.items) == 0 {
		w.brands = []string{c.brand, "mif1", c.brand}
		if c.kind == "av01" || p.model != ycbcr || p.Width&(1<<p.shiftX-1) == 0 && p.Height&(1<<p.shiftY-1) == 0 {
			w.brands = append(w.brands, "miaf")
		}
	}
	color := []byte{}
	switch {
	case info.ICC != nil:
		color = Box("colr", "prof", info.ICC)
	case info.Color != nil:
		full := byte(0)
		if info.Color.Full {
			full = 0x80
		}
		color = Box("colr", "nclx", info.Color.Primaries, info.Color.Transfer, info.Color.Matrix, full)
	}
	light := []byte{}
	if info.Light != nil {
		light = Box("clli", uint16(info.Light.MaxContent), uint16(info.Light.MaxAverage))
	}
	id, err := w.addPicture(p, c, color, light, nil, info.Turns)
	if err != nil {
		return err
	}
	if p.Alpha != nil {
		alpha := &Picture{Width: p.Width, Height: p.Height, Color: []*Plane{p.Alpha}, meaning: p.meaning}
		alpha.meaning.Full = true
		if c, err = e.encode(alpha, false); err != nil {
			return err
		}
		second, err := w.addPicture(alpha, c, nil, nil, Box("auxC", 0, c.alpha, byte(0)), info.Turns)
		if err != nil {
			return err
		}
		w.refer("auxl", second, id)
	}
	return w.addMetadata(info, id)
}

// addPicture adds an item with a picture. The result is its number.
//
// Parameters:
//   - p: the picture.
//   - c: the data of the picture.
//   - color, light, purpose: the boxes with the information about the picture. An empty box is not in the file.
//   - turns: the transformations.
func (w *Writer) addPicture(p *Picture, c *coded, color, light, purpose []byte, turns []any) (int, error) {
	item := writtenItem{kind: c.kind, data: c.data}
	depth := Join(0, byte(c.planes))
	for range c.planes {
		depth = append(depth, byte(p.Color[0].Bits))
	}
	aperture := []byte{}
	if c.width != p.Width || c.height != p.Height {
		aperture = Box("clap", p.Width, 1, p.Height, 1, p.Width-c.width, 2, p.Height-c.height, 2)
	}
	type property struct {
		essential, transforms bool
		box                   []byte
	}
	list := []property{{true, false, c.config}, {false, false, color}, {false, false, Box("ispe", 0, c.width, c.height)},
		{true, true, aperture}, {false, false, Box("pixi", depth)}, {false, false, light}}
	for _, turn := range turns {
		box := []byte{}
		switch turn := turn.(type) {
		case Rotation:
			box = Box("irot", byte(turn/90))
		case Mirror:
			box = Box("imir", byte(0))
			if turn {
				box = Box("imir", byte(1))
			}
		}
		list = append(list, property{true, true, box})
	}
	list = append(list, property{true, false, purpose})
	var transformations []byte // The numbers of these properties come after the others.
	for _, p := range list {
		if len(p.box) == 0 {
			continue
		}
		i := slices.IndexFunc(w.properties, func(b []byte) bool { return bytes.Equal(b, p.box) })
		if i < 0 {
			i = len(w.properties)
			w.properties = append(w.properties, p.box)
		}
		number, to := uint16(i+1), &item.properties
		if p.essential {
			number |= 1 << 15
		}
		if p.transforms {
			to = &transformations
		}
		*to = binary.BigEndian.AppendUint16(*to, number)
	}
	item.properties = append(item.properties, transformations...)
	return w.addItem(item)
}

// addItem adds an item. The result is its number.
//
// Parameters:
//   - item: the item.
func (w *Writer) addItem(item writtenItem) (int, error) {
	const most = 1<<15 - 1 // The numbers of the items and of the properties have 15 bits or more.
	if len(w.items) >= most || len(w.properties) > most {
		return 0, tooLarge("the number of images")
	}
	w.items = append(w.items, item)
	return len(w.items), nil
}

// refer adds a reference from one item to another item.
//
// Parameters:
//   - kind: the type of the reference.
//   - from, to: the numbers of the items.
func (w *Writer) refer(kind string, from, to int) {
	w.references = append(w.references, Box(kind, uint16(from), uint16(1), uint16(to))...)
}

// addMetadata adds the items with the metadata of an image.
//
// Parameters:
//   - info: the information about the image.
//   - image: the number of the image.
func (w *Writer) addMetadata(info Info, image int) error {
	add := func(item writtenItem) error {
		item.hidden = true
		id, err := w.addItem(item)
		w.refer("cdsc", id, image)
		return err
	}
	// The item starts with the position of the TIFF data. A profile without TIFF data is not correct.
	start := bytes.Index(info.EXIF, []byte("MM\x00*"))
	if other := bytes.Index(info.EXIF, []byte("II*\x00")); start < 0 || other >= 0 && other < start {
		start = other
	}
	if start >= 0 {
		if err := add(writtenItem{kind: "Exif", data: Join(start, info.EXIF)}); err != nil {
			return err
		}
	}
	if len(info.XMP) > 0 {
		return add(writtenItem{kind: "mime", name: "application/rdf+xml", data: info.XMP})
	}
	return nil
}

// Write writes the file.
//
// Parameters:
//   - to: the destination.
func (w *Writer) Write(to io.Writer) error {
	start := Box("ftyp", w.brands[0], 0, strings.Join(w.brands[1:], ""))
	size := 0
	for _, item := range w.items {
		size += len(item.data)
	}
	const headerSize = 8
	if uint64(size) > 1<<32-1<<28 {
		return tooLarge("the file")
	}
	// The size of the first part does not change with the positions in it.
	first := len(start) + len(w.meta(0)) + headerSize
	parts := [][]byte{start, w.meta(first), Join(headerSize+size, "mdat")}
	for _, item := range w.items {
		parts = append(parts, item.data)
	}
	for _, part := range parts {
		if _, err := to.Write(part); err != nil {
			return err
		}
	}
	return nil
}

// meta returns the box with the information about the items.
//
// Parameters:
//   - position: the position of the data of the first item in the file.
func (w *Writer) meta(position int) []byte {
	count := uint16(len(w.items))
	locations := Join(0, byte(0x44), byte(0x40), count)
	information := Join(0, count)
	owners, pictures := []byte{}, 0
	for i, item := range w.items {
		id := uint16(i + 1)
		locations = append(locations, Join(id, uint16(0), position, uint16(1), 0, len(item.data))...)
		position += len(item.data)

		flags, name := 0, []byte{0}
		if item.hidden {
			flags = 1
		}
		if item.name != "" {
			name = Join(name, item.name, uint16(0)) // The last byte is an empty text for the compression.
		}
		information = append(information, Box("infe", 2<<24|flags, id, uint16(0), item.kind, name)...)

		if len(item.properties) > 0 {
			pictures++
			owners = append(owners, Join(id, byte(len(item.properties)/2), w.propertyNumbers(item.properties))...)
		}
	}
	wide := 0
	if w.hasWideNumbers() {
		wide = 1
	}
	properties := Box("iprp", Box("ipco", bytes.Join(w.properties, nil)), Box("ipma", wide, pictures, owners))
	references := []byte{}
	if len(w.references) > 0 {
		references = Box("iref", 0, w.references)
	}
	return Box("meta", 0, Box("hdlr", 0, 0, "pict", make([]byte, 13)), Box("iloc", locations), Box("iinf", information),
		Box("pitm", 0, uint16(1)), properties, references)
}

// hasWideNumbers tells if the numbers of the properties need two bytes.
func (w *Writer) hasWideNumbers() bool { return len(w.properties) > 0x7f }

// propertyNumbers changes the numbers of properties to the form in the file.
//
// Parameters:
//   - numbers: the numbers with two bytes each.
func (w *Writer) propertyNumbers(numbers []byte) []byte {
	if w.hasWideNumbers() {
		return numbers
	}
	small := make([]byte, 0, len(numbers)/2)
	for i := 0; i < len(numbers); i += 2 {
		small = append(small, numbers[i]|numbers[i+1])
	}
	return small
}
