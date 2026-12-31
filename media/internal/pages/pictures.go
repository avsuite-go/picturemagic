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

package pages

import (
	"maps"

	"github.com/avsuite-go/picturemagic/media/internal/samples"
	"github.com/go-pdfkit/reader"
)

// maxParts is the largest number of parts of a page that the search for pictures examines.
const maxParts = 1 << 12

// maxLarger is the largest number of pixels of a picture that gets the size of its mask.
const maxLarger = 1 << 26

// maxColors is the largest number of pixels of a picture that becomes the palette of the larger picture.
const maxColors = 1 << 8

// pictures prepares the pictures of a page for the library.
type pictures struct {
	*Document
	left    int                              // The number of parts that the search can still examine.
	found   bool                             // The page can contain pictures.
	changed map[*reader.Stream]reader.Stream // The pictures that are different now, and their old contents.
}

// prepare finds the pictures of a page. It changes those that the library does not draw correctly.
//
// Parameters:
//   - number: the number of the page.
func (d *Document) prepare(number int) *pictures {
	p := &pictures{Document: d, left: maxParts, changed: map[*reader.Stream]reader.Stream{}}
	page, err := d.Page(number)
	if err != nil {
		return p
	}
	resources, _ := d.GetDict(page, "Resources")
	p.search(resources)
	return p
}

// restore undoes the changes. Thus the memory does not contain the large pictures of all pages.
func (p *pictures) restore() {
	for s, old := range p.changed {
		*s = old
	}
}

// search looks for pictures in a dictionary of resources, and in the parts that have their own resources.
//
// Parameters:
//   - resources: the dictionary.
func (p *pictures) search(resources reader.Dict) {
	for _, kind := range []reader.Name{"XObject", "Pattern"} {
		parts, _ := p.GetDict(resources, kind)
		for _, entry := range parts {
			if p.left--; p.left < 0 {
				p.found = true // There can be more.
				return
			}
			part := p.stream(entry)
			if part == nil {
				continue
			}
			if p.name(part, "Subtype") == "Image" {
				p.found = true
				if _, done := p.changed[part]; !done {
					p.correct(part)
				}
			} else if own, ok := p.GetDict(part.Dict, "Resources"); ok {
				p.search(own)
			}
		}
	}
}

// stream returns the stream that an object is or refers to, or nil.
func (p *pictures) stream(o reader.Object) *reader.Stream {
	if o, err := p.Resolve(o); err == nil {
		if s, ok := reader.ToStream(o); ok {
			return s
		}
	}
	return nil
}

// value returns an entry of a dictionary. If the entry refers to an object, the result is that object.
func (p *pictures) value(d reader.Dict, key reader.Name) reader.Object {
	if o, err := p.Resolve(d.Get(key)); err == nil {
		return o
	}
	return reader.Null{}
}

// name returns an entry of a stream that is a name, or "".
func (p *pictures) name(s *reader.Stream, key reader.Name) reader.Name {
	n, _ := reader.ToName(p.value(s.Dict, key))
	return n
}

// integer returns an entry of a stream that is a number, or a usual value.
func (p *pictures) integer(s *reader.Stream, key reader.Name, usual int) int {
	if n, ok := reader.ToInt(p.value(s.Dict, key)); ok {
		return int(n)
	}
	return usual
}

// correct changes a picture in two cases:
//   - The library ignores the color space of a JPEG 2000 picture.
//   - The library uses only one sample of the mask for each pixel of the picture. Scanned documents often have a picture with one pixel
//     and a large mask with the letters.
//
// If the function cannot read the picture, the picture stays the same.
//
// Parameters:
//   - s: the picture.
func (p *pictures) correct(s *reader.Stream) {
	mask := p.stream(s.Dict.Get("SMask"))
	if mask == nil {
		mask = p.stream(s.Dict.Get("Mask"))
	}
	width, height := p.integer(s, "Width", 0), p.integer(s, "Height", 0)
	newWidth, newHeight := width, height
	if mask != nil {
		newWidth, newHeight = max(width, p.integer(mask, "Width", 0)), max(height, p.integer(mask, "Height", 0))
	}
	large := (newWidth > width || newHeight > height) && newWidth <= maxLarger && newHeight <= maxLarger/newWidth
	space := p.value(s.Dict, "ColorSpace")
	_, noSpace := space.(reader.Null)
	recode := p.lastFilter(s) == "JPXDecode" && !noSpace && p.integer(s, "SMaskInData", 0) == 0
	if width <= 0 || height <= 0 || !large && !recode {
		return
	}
	data, filter, err := p.DecodeStream(s)
	if err != nil {
		return
	}
	bits := p.integer(s, "BitsPerComponent", 8) // The size of a sample, and then that of a pixel.
	var picture *samples.Picture
	switch filter {
	case "":
		pixels := width * height * bits
		if row := len(data) / height * 8; pixels > 0 && row >= width*bits {
			bits *= max(row/(width*bits), 1)
		} else {
			return
		}
	case "DCTDecode", "DCT":
		picture, err = samples.JPEG(data, -1)
		if err == nil && picture.Components == 4 {
			return // The library knows the special cases of these colors.
		}
	case "JPXDecode":
		if !recode {
			return
		}
		picture, err = samples.JPEG2000(data, isIndexed(space))
	default:
		return
	}
	if err != nil {
		return
	}
	dictionary := maps.Clone(s.Dict)
	if picture != nil {
		width, height, data, bits = picture.Width, picture.Height, picture.Pix, 8*picture.Components
		newWidth, newHeight = max(newWidth, width), max(newHeight, height)
		dictionary["BitsPerComponent"] = reader.Integer(8)
	}
	if large {
		_, noDecode := p.value(dictionary, "Decode").(reader.Null)
		if n := width * height; n <= maxColors && noDecode && !noSpace && !isIndexed(space) && bits%8 == 0 && len(data) >= n*bits/8 &&
			dictionary["BitsPerComponent"] == reader.Integer(8) {
			// The library converts each color of a palette only one time.
			dictionary["ColorSpace"] = reader.Array{reader.Name("Indexed"), space, reader.Integer(n - 1), reader.String(data[:n*bits/8])}
			data, bits = make([]byte, n), 8
			for i := range data {
				data[i] = byte(i)
			}
		}
		data = enlarge(data, width, height, bits, newWidth, newHeight)
		width, height = newWidth, newHeight
	}
	dictionary["Width"], dictionary["Height"] = reader.Integer(width), reader.Integer(height)
	delete(dictionary, "Filter")
	delete(dictionary, "DecodeParms")
	p.changed[s] = *s
	s.Dict, s.Raw = dictionary, data
}

// lastFilter returns the name of the filter that makes the samples of a picture.
func (p *pictures) lastFilter(s *reader.Stream) reader.Name {
	filter := p.value(s.Dict, "Filter")
	if list, ok := reader.ToArray(filter); ok && len(list) > 0 {
		filter, _ = p.Resolve(list[len(list)-1])
	}
	name, _ := reader.ToName(filter)
	return name
}

// isIndexed tells if the samples of a color space are numbers of colors.
func isIndexed(space reader.Object) bool {
	list, ok := reader.ToArray(space)
	if !ok || len(list) == 0 {
		return false
	}
	name, _ := reader.ToName(list[0])
	return name == "Indexed" || name == "I"
}

// enlarge repeats the pixels of a picture. Each row starts at a new byte.
//
// Parameters:
//   - data: the samples.
//   - width, height: the size of the picture.
//   - bits: the size of a pixel.
//   - newWidth, newHeight: the new size.
func enlarge(data []byte, width, height, bits, newWidth, newHeight int) []byte {
	row, newRow := (width*bits+7)/8, (newWidth*bits+7)/8
	out := make([]byte, newRow*newHeight)
	last := -1
	for y := range newHeight {
		to, from := out[y*newRow:][:newRow], y*height/newHeight
		if from == last {
			copy(to, out[(y-1)*newRow:])
			continue
		}
		last = from
		if (from+1)*row > len(data) {
			break // The data is not complete.
		}
		line := data[from*row:][:row]
		if size := bits / 8; bits%8 == 0 {
			for x := range newWidth {
				copy(to[x*size:][:size], line[x*width/newWidth*size:])
			}
			continue
		}
		for x := range newWidth {
			for i := range bits {
				source, target := x*width/newWidth*bits+i, x*bits+i
				to[target/8] |= line[source/8] >> (7 - source%8) & 1 << (7 - target%8)
			}
		}
	}
	return out
}
