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

// Changed: ported to Go from file.cc, file_layout.cc, context.cc and box.cc in libheif 1.23.7.

// Package heif reads the images and the image sequences in files with the HEIF structure, such as HEIC and AVIF.
//
// The package is a port of the parts of libheif that a reader needs. The packages of ffmpeg-go decode HEVC, AV1 and H.264.
//
// The file DETAILS.md of the module gives the technical information.
package heif

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"io"
	"slices"
	"strings"
)

// File is a file with the HEIF structure.
type File struct {
	// Primary is the image that a program shows first. It is nil if the file has no images.
	Primary *Item
	// Images has the primary image and the other images that are not a part of a different image. The numbers of the items give
	// the order.
	Images []*Item
	// Tracks has the image sequences and the videos. The numbers of the tracks give the order.
	Tracks []*Track

	data      []byte
	brands    []string // The first one is the major brand.
	small     string   // The brand that gives the codec of a file with the small structure.
	items     []*Item  // All items, in the order of their numbers.
	inline    []byte   // The contents of the box "idat".
	hasInline bool
	fits      func(width, height int) error
}

// Open reads the structure of a file. It does not decode the images.
//
// Parameters:
//   - data: the file. The result uses it.
//   - fits: returns an error if an image of this size is too large.
func Open(data []byte, fits func(width, height int) error) (*File, error) {
	f := &File{data: data, fits: fits}
	first, rest, err := nextBox(data)
	if err != nil {
		return nil, err
	}
	if first.kind != "ftyp" || first.open || first.partial {
		return nil, corrupt("the file does not start with the box \"ftyp\"")
	}
	if err := f.readBrands(first); err != nil {
		return nil, err
	}
	parts, err := findParts(rest)
	if err != nil {
		return nil, err
	}
	if b, found := find(parts, "mini"); found {
		return f, f.readSmall(b)
	}
	meta, still := find(parts, "meta")
	movie, sequence := find(parts, "moov")
	switch needed := f.HasBrand("msf1", "isom", "mp41", "mp42"); {
	case needed && !sequence:
		return nil, corrupt("the file has no box \"moov\"")
	case !needed && !still:
		return nil, corrupt("the file has no box \"meta\"")
	}
	if still {
		if err := f.readMeta(meta); err != nil {
			return nil, err
		}
	}
	if sequence {
		if err := f.readMovie(movie); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// findParts returns the boxes with information about the contents of a file. It ignores the boxes with the data.
//
// Parameters:
//   - data: the file after its first box.
func findParts(data []byte) ([]box, error) {
	const longest = 32 // The size of the longest header. libheif stops before the end of the file.
	var parts []box
	for len(data) >= longest {
		b, rest, err := nextBox(data)
		if err != nil {
			return nil, err
		}
		if b.kind == "meta" || b.kind == "mini" || b.kind == "moov" {
			if b.partial {
				return nil, corrupt("the box %q is not complete", b.kind)
			}
			parts = append(parts, b)
		}
		data = rest
	}
	if len(parts) == 0 {
		return nil, corrupt("the file has no information about its contents")
	}
	return parts, nil
}

// readBrands reads the names of the formats to which the file conforms.
func (f *File) readBrands(b box) error {
	if len(b.data) < 8 {
		return corrupt("the box \"ftyp\" is not complete")
	}
	f.brands = []string{string(b.data[:4])}
	f.small = string(b.data[4:8])
	for list := b.data[8:]; len(list) >= 4; list = list[4:] {
		f.brands = append(f.brands, string(list[:4]))
	}
	if f.brands[0] != "mif3" && !f.HasBrand("heic", "heix", "mif1", "avif", "1pic", "jpeg", "isom", "mp42", "mp41", "msf1") {
		return unsupported("the file does not have a brand of a known format")
	}
	return nil
}

// HasBrand tells if the file conforms to one of the formats.
//
// Parameters:
//   - names: the names of the formats, with four characters.
func (f *File) HasBrand(names ...string) bool {
	return slices.ContainsFunc(f.brands[1:], func(b string) bool { return slices.Contains(names, b) })
}

// readMeta reads the information about the images.
func (f *File) readMeta(b box) error {
	r, _, _, err := b.full(0)
	if err != nil {
		return err
	}
	parts, err := children(r.data, maxChildren)
	if err != nil {
		return err
	}
	handler, _ := find(parts, "hdlr")
	if len(handler.data) < 12 || string(handler.data[8:12]) != "pict" {
		return nil // The information is not about images.
	}
	if err := f.readItems(parts); err != nil {
		return err
	}
	if inline, found := find(parts, "idat"); found {
		f.inline, f.hasInline = inline.data, true
	}
	locations, found := find(parts, "iloc")
	if !found {
		return corrupt("the file has no box \"iloc\"")
	}
	if err := f.readLocations(locations); err != nil {
		return err
	}
	if b, found := find(parts, "iref"); found {
		if err := f.readReferences(b); err != nil {
			return err
		}
	}
	if err := f.readProperties(parts); err != nil {
		return err
	}
	primary, found := find(parts, "pitm")
	if !found {
		return corrupt("the file has no box \"pitm\"")
	}
	r, version, _, err := primary.full(1)
	if err != nil {
		return err
	}
	id := r.uint(2 + 2*version)
	if err := r.check("pitm"); err != nil {
		return err
	}
	return f.connect(uint32(id))
}

// readItems reads the list of items.
//
// Parameters:
//   - parts: the boxes with information about the images.
func (f *File) readItems(parts []box) error {
	list, found := find(parts, "iinf")
	if !found {
		return corrupt("the file has no box \"iinf\"")
	}
	r, version, _, err := list.full(255)
	if err != nil {
		return err
	}
	count := int(r.uint(2 + 2*min(version, 1)))
	if count > maxItems {
		return tooLarge("the file has more than %d items", maxItems)
	}
	for ; count > 0 && len(r.data) > 0; count-- {
		b, rest, err := nextBox(r.data)
		if err != nil {
			return err
		}
		if r.data = rest; b.kind != "infe" {
			continue
		}
		item, err := f.readItem(b)
		if err != nil {
			return err
		}
		f.addItem(item)
	}
	return r.check("iinf")
}

// readItem reads the type of an item.
func (f *File) readItem(b box) (*Item, error) {
	if b.partial {
		return nil, corrupt("the box \"infe\" is not complete")
	}
	r, version, flags, err := b.full(3)
	if err != nil {
		return nil, err
	}
	item := &Item{file: f}
	if version < 2 {
		item.id = uint32(r.u16())
		r.u16()
		r.text()
		item.content, item.encoding = r.text(), r.text()
		return item, r.check(b.kind)
	}
	item.hidden = flags&1 != 0
	item.id = uint32(r.uint(2 + 2*(version-2)))
	r.u16()
	item.kind = string(r.next(4))
	r.text()
	if item.kind == "mime" {
		item.content, item.encoding = r.text(), r.text()
	}
	return item, r.check(b.kind)
}

// addItem puts an item in the list at the position for its number. It ignores an item if its number is already there.
func (f *File) addItem(item *Item) {
	if i, found := slices.BinarySearchFunc(f.items, item.id, compareItem); !found {
		f.items = slices.Insert(f.items, i, item)
	}
}

// compareItem compares the number of an item with a different number.
func compareItem(item *Item, id uint32) int { return int(int64(item.id) - int64(id)) }

// item returns the item with a number, or nil.
func (f *File) item(id uint32) *Item {
	if i, found := slices.BinarySearchFunc(f.items, id, compareItem); found {
		return f.items[i]
	}
	return nil
}

// location tells where the data of an item is.
type location struct {
	inside  bool // The data is in the box "idat", and not at a position of the file.
	other   bool // The data is in a place that the package cannot read.
	base    uint64
	extents [][2]uint64 // The start and the length of each part.
}

// readLocations reads the positions of the data of all items.
func (f *File) readLocations(b box) error {
	r, version, _, err := b.full(2)
	if err != nil {
		return err
	}
	sizes := r.u16()
	// field returns the number of bytes of a number. libheif ignores the other values.
	field := func(shift int) int {
		if n := int(sizes>>shift) & 15; n == 4 || n == 8 {
			return n
		}
		return 0
	}
	offset, length, base, index := field(12), field(8), field(4), field(0)
	if version == 0 {
		index = 0
	}
	wide := version / 2 * 2
	count := int(r.uint(2 + wide))
	if count > maxItems {
		return tooLarge("the file has more than %d items", maxItems)
	}
	for ; count > 0; count-- {
		if len(r.data) == 0 {
			return corrupt("the box \"iloc\" is not complete")
		}
		item, l := f.item(uint32(r.uint(2+wide))), location{}
		if version > 0 {
			method := r.u16() & 15
			l.inside, l.other = method == 1, method > 1
		}
		r.u16()
		l.base = r.uint(base)
		parts := int(r.u16())
		if parts > maxExtents {
			return tooLarge("an item has more than %d parts", maxExtents)
		}
		for ; parts > 0; parts-- {
			r.uint(index)
			l.extents = append(l.extents, [2]uint64{r.uint(offset), r.uint(length)})
		}
		if item != nil && item.place == nil {
			item.place = &l
		}
	}
	return r.check(b.kind)
}

// readReferences reads the connections between the items.
func (f *File) readReferences(b box) error {
	r, version, _, err := b.full(1)
	if err != nil {
		return err
	}
	wide := 2 + 2*version
	for total := 0; len(r.data) > 0; total++ {
		r.u32()
		ref := reference{kind: string(r.next(4))}
		item, count := f.item(uint32(r.uint(wide))), int(r.u16())
		if r.short || count == 0 {
			return corrupt("the box \"iref\" has an entry without references")
		}
		if total >= maxItems || count > maxItems {
			return tooLarge("the file has more than %d references", maxItems)
		}
		for ; count > 0; count-- {
			ref.to = append(ref.to, uint32(r.uint(wide)))
		}
		if r.short {
			break
		}
		if item != nil {
			item.references = append(item.references, ref)
		}
	}
	return r.check(b.kind)
}

// readProperties reads the properties, and gives them to the items.
//
// Parameters:
//   - parts: the boxes with information about the images.
func (f *File) readProperties(parts []box) error {
	parts, _, err := inside(parts, "iprp")
	if err != nil {
		return err
	}
	list, found, err := inside(parts, "ipco")
	if err != nil {
		return err
	}
	if !found {
		return corrupt("the file has no box \"ipco\"")
	}
	properties := make([]any, len(list))
	for i, b := range list {
		if properties[i], err = readProperty(b); err != nil {
			if b.kind != "irot" && b.kind != "imir" && b.kind != "clap" {
				return err
			}
			properties[i] = err // This is an error only if an image uses the property.
		}
	}
	found = false
	for _, b := range parts {
		if b.kind == "ipma" {
			found = true
			if err := f.assignProperties(b, properties); err != nil {
				return err
			}
		}
	}
	if !found {
		return corrupt("the file has no box \"ipma\"")
	}
	return nil
}

// assignProperties reads the connections between the items and the properties.
//
// Parameters:
//   - b: the box with the connections.
//   - properties: the properties.
func (f *File) assignProperties(b box, properties []any) error {
	r, version, flags, err := b.full(1)
	if err != nil {
		return err
	}
	count := r.u32()
	if count > maxItems {
		return tooLarge("the file has more than %d items with properties", maxItems)
	}
	wide := 1 + int(flags&1)
	for ; count > 0 && len(r.data) > 0; count-- {
		item := f.item(uint32(r.uint(2 + 2*version)))
		first := item != nil && !item.described
		if first {
			item.described = true
		}
		for n := r.u8(); n > 0; n-- {
			v := int(r.uint(wide))
			important := v>>(8*wide-1) != 0
			v &= 1<<(8*wide-1) - 1
			if !first || v == 0 {
				continue
			}
			if v > len(properties) {
				item.fail(corrupt("the item %d has a property that is not there", item.id))
				continue
			}
			p := properties[v-1]
			if known, unused := p.(other); unused && !bool(known) && important {
				item.strange = true
			}
			item.properties = append(item.properties, p)
		}
	}
	return r.check(b.kind)
}

// readItemData returns the data of an item.
func (f *File) readItemData(item *Item) ([]byte, error) {
	if item.data != nil {
		return expand(item.data, item.encoding)
	}
	l := item.place
	switch {
	case l == nil:
		return nil, corrupt("the item %d has no data", item.id)
	case l.other:
		return nil, unsupported("the item %d has its data in a different item", item.id)
	case l.inside && !f.hasInline:
		return nil, corrupt("the file has no box \"idat\"")
	}
	source := f.data
	if l.inside {
		source = f.inline
	}
	var result []byte
	for i, e := range l.extents {
		size := uint64(len(source))
		if e[1] == 0 {
			continue
		}
		if e[0] > size || l.base > size-e[0] || e[1] > size-e[0]-l.base {
			return nil, corrupt("the data of the item %d is not complete", item.id)
		}
		part := source[e[0]+l.base:][:e[1]:e[1]]
		if i == 0 {
			result = part // The usual item has only one part. It is not necessary to copy it.
			continue
		}
		if len(result)+len(part) > maxItemData {
			return nil, tooLarge("the data of the item %d", item.id)
		}
		result = append(result, part...)
	}
	return expand(result, item.encoding)
}

// expand decompresses the data of an item with metadata.
//
// Parameters:
//   - data: the data.
//   - encoding: the name of the compression.
func expand(data []byte, encoding string) ([]byte, error) {
	var source io.Reader
	switch encoding {
	case "", "identity":
		return data, nil
	case "compress_zlib":
		z, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, corrupt("the compressed metadata: %v", err)
		}
		source = z
	case "deflate":
		source = flate.NewReader(bytes.NewReader(data))
	default:
		return nil, unsupported("the compression %q of metadata", encoding)
	}
	result, err := io.ReadAll(io.LimitReader(source, maxProfile+1))
	if err != nil {
		return nil, corrupt("the compressed metadata: %v", err)
	}
	if len(result) > maxProfile {
		return nil, tooLarge("the metadata")
	}
	return result, nil
}

// EXIF returns the data of the item with the information of the camera. It is nil if the image does not have exactly one such item.
// Four bytes at the start give the number of bytes to ignore.
func (item *Item) EXIF() ([]byte, error) {
	return item.metadata(func(m *Item) bool { return m.kind == "Exif" }, true)
}

// XMP returns the first metadata in the XMP format, or nil.
func (item *Item) XMP() ([]byte, error) {
	return item.metadata(func(m *Item) bool {
		return m.kind == "mime" && (m.content == "" || strings.EqualFold(m.content, "application/rdf+xml"))
	}, false)
}

// metadata returns the data of an item that describes the image, or nil.
//
// Parameters:
//   - match: tells if the item has the correct type.
//   - only: return nil if there is more than one item.
func (item *Item) metadata(match func(*Item) bool, only bool) ([]byte, error) {
	i := slices.IndexFunc(item.descriptions, match)
	if i < 0 || only && slices.ContainsFunc(item.descriptions[i+1:], match) {
		return nil, nil
	}
	return item.file.readItemData(item.descriptions[i])
}
