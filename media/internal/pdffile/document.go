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

// Package pdffile writes PDF documents that exist only in the memory. The readers of other document formats use it, and then draw its pages.
package pdffile

import (
	"bytes"
	"fmt"
	"hash/maphash"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/media/internal/shape"
)

// Document collects the objects of a PDF file.
type Document struct {
	objects   [][]byte
	pages     []int
	resources map[string]map[string]int // The number of the object for each category and name.
	names     map[uint64]string         // The names of the objects that the document has already, for a hash of their contents.
	seed      maphash.Seed
}

// These are the objects at the start of each document.
const (
	catalogObject = iota + 1
	pagesObject
	ResourcesObject
	firstObject
)

// New makes an empty document.
func New() *Document {
	return &Document{objects: make([][]byte, firstObject-1), resources: map[string]map[string]int{}, names: map[uint64]string{},
		seed: maphash.MakeSeed()}
}

// Add adds an object and returns its number.
func (d *Document) Add(object []byte) int {
	d.objects = append(d.objects, object)
	return len(d.objects)
}

// Stream adds an object that has data.
//
// Parameters:
//   - dictionary: the entries of its dictionary, without the length.
//   - data: the data.
func (d *Document) Stream(dictionary string, data []byte) int {
	return d.Add(StreamObject(dictionary, data))
}

// StreamObject returns the text of an object that has data.
func StreamObject(dictionary string, data []byte) []byte {
	var b bytes.Buffer
	b.Grow(len(dictionary) + len(data) + 60)
	fmt.Fprintf(&b, "<<%s/Length %d>>stream\n", dictionary, len(data))
	b.Write(data)
	b.WriteString("\nendstream")
	return b.Bytes()
}

// Resource adds an object that the pages use, and returns its name. If the document has the same object, the function returns that name.
//
// Parameters:
//   - category: the category, such as "XObject".
//   - object: the text of the object.
func (d *Document) Resource(category string, object []byte) string {
	var h maphash.Hash
	h.SetSeed(d.seed)
	h.WriteString(category)
	h.Write(object)
	key := h.Sum64()
	if name, found := d.names[key]; found {
		return name
	}
	if d.resources[category] == nil {
		d.resources[category] = map[string]int{}
	}
	number := d.Add(object)
	name := "/R" + strconv.Itoa(number)
	d.resources[category][name] = number
	d.names[key] = name
	return name
}

// Page adds a page.
//
// Parameters:
//   - contents: the commands that draw it.
//   - box: its left, lower, right and upper position.
func (d *Document) Page(contents []byte, box [4]float64) {
	stream := d.Stream("", contents)
	d.pages = append(d.pages, d.Add(fmt.Appendf(nil, "<</Type/Page/Parent %d 0 R/Resources %d 0 R/MediaBox[%s %s %s %s]/Contents %d 0 R>>",
		pagesObject, ResourcesObject, Number(box[0]), Number(box[1]), Number(box[2]), Number(box[3]), stream)))
}

// Pages returns the number of pages.
func (d *Document) Pages() int { return len(d.pages) }

// File returns the PDF file.
func (d *Document) File() []byte {
	d.objects[catalogObject-1] = fmt.Appendf(nil, "<</Type/Catalog/Pages %d 0 R>>", pagesObject)
	var b bytes.Buffer
	b.WriteString("<</Type/Pages/Kids[")
	for _, p := range d.pages {
		fmt.Fprintf(&b, "%d 0 R ", p)
	}
	fmt.Fprintf(&b, "]/Count %d>>", len(d.pages))
	d.objects[pagesObject-1] = bytes.Clone(b.Bytes())
	b.Reset()
	b.WriteString("<<")
	for _, category := range slices.Sorted(maps.Keys(d.resources)) {
		fmt.Fprintf(&b, "/%s<<", category)
		for _, name := range slices.Sorted(maps.Keys(d.resources[category])) {
			fmt.Fprintf(&b, "%s %d 0 R", name, d.resources[category][name])
		}
		b.WriteString(">>")
	}
	b.WriteString(">>")
	d.objects[ResourcesObject-1] = bytes.Clone(b.Bytes())

	size := 0
	for _, o := range d.objects {
		size += len(o) + 50
	}
	b.Reset()
	b.Grow(size + 200)
	b.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(d.objects))
	for i, o := range d.objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n", i+1)
		b.Write(o)
		b.WriteString("\nendobj\n")
		d.objects[i] = nil // The file has the only copy.
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<</Size %d/Root %d 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, catalogObject, start)
	return b.Bytes()
}

// largest is the largest number in a file. No picture has such a size.
const largest = 1e7

// AppendNumber adds a number to a text. A PDF file cannot have numbers with exponents.
//
// Parameters:
//   - b: the text.
//   - v: the number.
//   - digits: the largest number of digits after the point.
func AppendNumber(b []byte, v float64, digits int) []byte {
	if math.IsNaN(v) {
		v = 0
	}
	v = min(max(v, -largest), largest)
	n := len(b)
	b = strconv.AppendFloat(b, v, 'f', digits, 64)
	for len(b) > n+1 && b[len(b)-1] == '0' {
		b = b[:len(b)-1]
	}
	if b[len(b)-1] == '.' {
		b = b[:len(b)-1]
	}
	if s := b[n:]; len(s) == 0 || len(s) == 1 && s[0] == '-' || len(s) == 2 && s[0] == '-' && s[1] == '0' {
		return append(b[:n], '0')
	}
	return b
}

// Number returns the text of a number.
func Number(v float64) string { return string(AppendNumber(nil, v, 9)) }

// Numbers returns the text of some numbers.
func Numbers(list ...float64) string {
	var b []byte
	for i, v := range list {
		if i > 0 {
			b = append(b, ' ')
		}
		b = AppendNumber(b, v, 9)
	}
	return string(b)
}

// HexText returns a text in the notation for a PDF file.
func HexText(s []byte) string { return fmt.Sprintf("<%x>", s) }

// NameText returns a name in the notation for a PDF file.
func NameText(s string) string {
	var b strings.Builder
	b.WriteByte('/')
	for _, c := range []byte(s) {
		if c <= ' ' || c > '~' || strings.IndexByte("()<>[]{}/%#", c) >= 0 {
			fmt.Fprintf(&b, "#%02x", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// AppendPath adds the operators for a path to the commands of a page.
//
// Parameters:
//   - b: the commands.
//   - p: the path.
func AppendPath(b []byte, p *shape.Path) []byte {
	for i := range p.Segments {
		s := &p.Segments[i]
		for _, q := range s.Ends() {
			b = append(AppendNumber(b, q.X, 4), ' ')
			b = append(AppendNumber(b, q.Y, 4), ' ')
		}
		b = append(b, s.Kind, '\n')
	}
	return b
}
