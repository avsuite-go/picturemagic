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

// Changed: ported to Go from context.cc and image_item.cc in libheif 1.23.7.

package heif

import "slices"

// These are the names of the auxiliary images with a purpose that the package knows.
var (
	alphaNames = []string{"urn:mpeg:avc:2015:auxid:1", "urn:mpeg:hevc:2015:auxid:1",
		"urn:mpeg:mpegB:cicp:systems:auxiliary:alpha"}
	depthNames = []string{"urn:mpeg:hevc:2015:auxid:2", "urn:mpeg:mpegB:cicp:systems:auxiliary:depth"}
)

// codecs has the types of the images that a decoder can read, and the type of the box with the start information.
var codecs = map[string]string{"hvc1": "hvcC", "av01": "av1C", "avc1": "avcC"}

// Item is an image or metadata in a file.
type Item struct {
	// Width and Height are the size of the image after the transformations.
	Width, Height int
	// StoredWidth and StoredHeight are the size of the image before the transformations. They are 0 if the file does not give them.
	StoredWidth, StoredHeight int
	// Color is the meaning of the colors, or nil if only the data for the decoder can tell this.
	Color *Color
	// ICC is the color profile, or nil.
	ICC []byte
	// Depth is an image with distances, or nil.
	Depth *Item

	file              *File
	id                uint32
	kind              string // The four characters of its type.
	content, encoding string // The type and the compression of metadata.
	hidden            bool
	place             *location
	data              []byte // The data of an item without a location.
	references        []reference
	properties        []any
	described         bool // The item has a list of properties.
	strange           bool // The item has an important property that is not known.
	err               error
	config            *config
	alpha             *Item
	descriptions      []*Item // The items with metadata for this image.
	inputs            []uint32
	layout            layout
}

// reference connects an item with other items.
type reference struct {
	kind string
	to   []uint32
}

// isImage tells if the item is an image, also if the package cannot decode it.
func (item *Item) isImage() bool {
	switch item.kind {
	case "hvc1", "av01", "avc1", "grid", "iovl", "iden", "jpeg", "vvc1", "unci", "j2k1", "lhv1", "mski":
		return true
	}
	return item.kind == "mime" && item.content == "image/jpeg"
}

// isDerived tells if the image has no data for a decoder, but is made from other images.
func (item *Item) isDerived() bool {
	return item.kind == "grid" || item.kind == "iovl" || item.kind == "iden"
}

// fail keeps the first error of an item. A file with such an item is usable if the program does not decode the item.
func (item *Item) fail(err error) {
	if item.err == nil {
		item.err = err
	}
}

// refersTo returns the items to which an item refers.
//
// Parameters:
//   - kind: the type of the reference.
func (item *Item) refersTo(kind string) []uint32 {
	for _, r := range item.references {
		if r.kind == kind {
			return r.to
		}
	}
	return nil
}

// property returns the first property of a type. The second result tells if there is one.
func property[T any](item *Item) (value T, found bool) {
	for _, p := range item.properties {
		if v, ok := p.(T); ok {
			return v, true
		}
	}
	return value, false
}

// Light returns the brightness of the image. The second result tells if the file gives it.
func (item *Item) Light() (Light, bool) { return property[Light](item) }

// Transformations returns the properties that change the position of the pixels, in their order. The types are [Aperture],
// [Rotation] and [Mirror].
func (item *Item) Transformations() []any {
	var list []any
	for _, p := range item.properties {
		switch p.(type) {
		case Aperture, Rotation, Mirror:
			list = append(list, p)
		}
	}
	return list
}

// HasAlpha tells if the image has an alpha channel.
func (item *Item) HasAlpha() bool {
	if item.alpha != nil {
		return true
	}
	return item.kind == "grid" && slices.ContainsFunc(item.inputs, func(id uint32) bool {
		tile := item.file.item(id)
		return tile != nil && tile.alpha != nil
	})
}

// Bits returns the number of bits of a sample, or 0 if it is not known.
func (item *Item) Bits() int {
	first := item.firstCoded()
	switch {
	case first == nil || first.config == nil || item.err != nil:
		return 0
	case item.kind == "iovl":
		return max(first.config.luma, 8)
	}
	return first.config.luma
}

// firstCoded follows the first reference of images that are made from others. It returns nil if there is no image with data.
func (item *Item) firstCoded() *Item {
	for range maxItems {
		if item == nil || !item.isDerived() {
			return item
		}
		if len(item.inputs) == 0 {
			return nil
		}
		item = item.file.item(item.inputs[0])
	}
	return nil
}

// connect gives the images their properties and connects them to the other items.
//
// Parameters:
//   - primary: the number of the primary image.
func (f *File) connect(primary uint32) error {
	var images []*Item
	for _, item := range f.items {
		if !item.isImage() {
			continue
		}
		images = append(images, item)
		item.prepare()
		if !item.hidden {
			f.Images = append(f.Images, item)
			if item.id == primary {
				f.Primary = item
			}
		}
	}
	if f.Primary == nil {
		return corrupt("the primary image is not there, or its type is not known")
	}
	for _, item := range images {
		if item.err == nil {
			if err := item.applyProperties(); err != nil {
				return err
			}
		}
	}
	for _, item := range images {
		for _, r := range item.references {
			if err := f.connectImage(item, r); err != nil {
				return err
			}
		}
	}
	for _, item := range images {
		if item.err == nil && item.kind == "grid" && len(item.inputs) > 0 {
			if tile := f.item(item.inputs[0]); tile != nil && tile.isImage() {
				if item.ICC == nil {
					item.ICC = tile.ICC
				}
				if item.Color == nil {
					item.Color = tile.Color
				}
			}
		}
	}
	for _, item := range f.items {
		if item.isImage() {
			continue
		}
		if err := f.connectDescription(item); err != nil {
			return err
		}
	}
	return nil
}

// prepare finds the information that is necessary to decode an image. It keeps an error for later, because a program can use the
// other images of the file.
func (item *Item) prepare() {
	if !item.described {
		item.fail(corrupt("the item %d has no properties", item.id))
		return
	}
	if kind, coded := codecs[item.kind]; coded {
		for _, p := range item.properties {
			if c, ok := p.(config); ok && c.kind == kind && item.config == nil {
				item.config = &c
			}
		}
		if item.config == nil {
			item.fail(corrupt("the item %d has no box %q", item.id, kind))
		}
		return
	}
	if !item.isDerived() {
		item.fail(unsupported("images of the type %q", item.kind))
		return
	}
	item.inputs = item.refersTo("dimg")
	if item.kind == "iden" {
		return
	}
	data, err := item.file.readItemData(item)
	if err == nil {
		item.layout, err = readLayout(item.kind, data, len(item.inputs))
	}
	if err != nil {
		item.fail(err)
	}
}

// applyProperties calculates the size of an image, and sets its color information.
func (item *Item) applyProperties() error {
	if item.strange {
		return unsupported("the item %d has an important property that is not known", item.id)
	}
	for _, p := range item.properties {
		switch p := p.(type) {
		case error:
			return p
		case size:
			if p.width == 0 || p.height == 0 {
				return corrupt("the item %d has no pixels", item.id)
			}
			item.StoredWidth, item.StoredHeight = p.width, p.height
		case Color:
			item.Color = &p
		case profile:
			item.ICC = p
		}
	}
	item.Width, item.Height = item.StoredWidth, item.StoredHeight
	for _, p := range item.properties {
		switch p := p.(type) {
		case Aperture:
			if item.Width, item.Height = p.Size(); item.Width <= 0 || item.Height <= 0 {
				return corrupt("the clean aperture of the item %d is empty", item.id)
			}
		case Mirror, Rotation:
			angle, turned := p.(Rotation)
			if turned && angle%180 == 0 {
				continue
			}
			if item.StoredWidth == 0 {
				return corrupt("the item %d has no size", item.id)
			}
			if turned {
				item.Width, item.Height = item.Height, item.Width
			}
		}
	}
	return nil
}

// connectImage uses a reference from an image to the image to which it belongs.
//
// Parameters:
//   - item: the image with the reference.
//   - r: the reference.
func (f *File) connectImage(item *Item, r reference) error {
	if r.kind != "thmb" && r.kind != "auxl" {
		return nil
	}
	name, _ := property[auxiliary](item)
	if r.kind == "auxl" && name == "" {
		return corrupt("the auxiliary image %d has no type", item.id)
	}
	for _, id := range r.to {
		master := f.item(id)
		switch {
		case master == nil || r.kind == "thmb" && !master.isImage():
			return corrupt("the item %d belongs to an image that is not there", item.id)
		case master == item:
			return corrupt("the item %d belongs to itself", item.id)
		case !master.isImage():
			continue
		}
		if r.kind == "auxl" {
			if slices.Contains(alphaNames, string(name)) {
				master.alpha = item
			} else if slices.Contains(depthNames, string(name)) {
				master.Depth = item
			}
		}
		f.Images = slices.DeleteFunc(f.Images, func(i *Item) bool { return i == item })
	}
	return nil
}

// connectDescription uses the references from an item with metadata to the images that it describes.
func (f *File) connectDescription(item *Item) error {
	for _, id := range item.refersTo("mask") { // This image gives the shape of an area, and is not for the user.
		f.Images = slices.DeleteFunc(f.Images, func(i *Item) bool { return i.id == id })
	}
	for _, id := range item.refersTo("cdsc") {
		master := f.item(id)
		if master == nil {
			return corrupt("the item %d describes an image that is not there", item.id)
		}
		if master.isImage() && item.kind != "rgan" {
			master.descriptions = append(master.descriptions, item)
		}
	}
	return nil
}
