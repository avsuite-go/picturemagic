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

// Changed: ported to Go from MagickCore/property.c and MagickCore/profile.c in ImageMagick 7.1.2-39.

package metadata

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/raster"
)

// minXMP is the size of the smallest profile that the package reads.
const minXMP = 17

// element is an element of an XML text.
type element struct {
	name     string
	text     strings.Builder
	children []*element
}

// parse reads an XML text. If there is an error in the text, the result has the part before the error.
//
// Parameters:
//   - data: the text.
//
// The result is the parent of the first element.
func parse(data []byte) *element {
	top := &element{}
	open := []*element{top}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = false
	for {
		// The names keep their prefix, because the properties also have it.
		token, err := decoder.RawToken()
		if err != nil {
			return top
		}
		last := open[len(open)-1]
		switch t := token.(type) {
		case xml.StartElement:
			child := &element{name: t.Name.Local}
			if t.Name.Space != "" {
				child.name = t.Name.Space + ":" + t.Name.Local
			}
			last.children = append(last.children, child)
			open = append(open, child)
		case xml.EndElement:
			if len(open) == 1 {
				return top
			}
			open = open[:len(open)-1]
		case xml.CharData:
			last.text.Write(t)
		}
	}
}

// all returns the elements in an element with a name.
func (e *element) all(name string) []*element {
	var list []*element
	for _, child := range e.children {
		if child.name == name {
			list = append(list, child)
		}
	}
	return list
}

// addXMP makes properties for the values of the XMP profile. The names are those of the XML elements, such as "dc:format".
func addXMP(m *raster.Metadata) {
	profile, _ := m.Profiles.Get("xmp")
	if len(profile) < minXMP {
		return
	}
	profile, _, _ = bytes.Cut(profile, []byte{0})
	for _, start := range []string{"<x:xmpmeta", "<rdf:RDF"} {
		if i := bytes.Index(profile, []byte(start)); i >= 0 {
			profile = profile[i:]
			break
		}
	}
	top := parse(profile)
	lists := top.all("rdf:RDF")
	if len(top.children) > 0 {
		lists = append(lists, top.children[0].all("rdf:RDF")...)
	}
	if len(lists) == 0 {
		return
	}
	for _, description := range lists[0].all("rdf:Description") {
		visited := map[string]bool{}
		for _, node := range description.children {
			// Of the elements with the same name, ImageMagick uses only the first one.
			if visited[node.name] {
				continue
			}
			visited[node.name] = true
			name := strings.ReplaceAll(node.name, "exif:", "xmp:")
			if len(node.children) == 0 {
				addText(m, name, node)
			}
			for _, child := range node.children {
				addText(m, name, child)
			}
		}
	}
}

// addText makes a property with the text of an element, if there is a text.
//
// Parameters:
//   - name: the name of the property.
//   - e: the element.
func addText(m *raster.Metadata, name string, e *element) {
	if text := e.text.String(); strings.TrimSpace(text) != "" {
		m.Properties.Set(name, text)
	}
}

// storeXMP returns an XMP profile with the resolution and the orientation of an image. It changes only the elements that are there.
//
// Parameters:
//   - profile: the profile. It does not change.
//   - m: the metadata of the image.
func storeXMP(profile []byte, m *raster.Metadata) []byte {
	for _, v := range []struct{ name, value string }{
		{"tiff:XResolution", fraction(m.Resolution.X)},
		{"tiff:YResolution", fraction(m.Resolution.Y)},
		{"tiff:ResolutionUnit", fmt.Sprint(int(m.Resolution.Unit) + 1)},
		{"tiff:Orientation", fmt.Sprint(int(m.Orientation))},
	} {
		before, after, found := bytes.Cut(profile, []byte("<"+v.name+">"))
		if end := bytes.IndexByte(after, '<'); found && end >= 0 {
			profile = fmt.Appendf(nil, "%s<%s>%s%s", before, v.name, v.value, after[end:])
		}
	}
	return profile
}

// fraction returns a number as a text such as "3001/10". It uses the continued fraction of the number.
func fraction(value float64) string {
	const (
		epsilon  = 1e-12
		maxSteps = 128
	)
	if !(value > epsilon) {
		return "0/1"
	}
	if value >= math.MaxUint64 {
		return fmt.Sprintf("%d/1", uint64(math.MaxUint64))
	}
	// next returns the next numerator or denominator. The second result is false if it is too large.
	next := func(term float64, last, before uint64) (uint64, bool) {
		v := float64(term*float64(last)) + float64(before)
		return uint64(v), v < math.MaxUint64
	}
	a, oldA, b, oldB, rest := uint64(1), uint64(0), uint64(0), uint64(1), value
	for range maxSteps {
		term := math.Floor(rest)
		newA, possibleA := next(term, a, oldA)
		newB, possibleB := next(term, b, oldB)
		if !possibleA || !possibleB || newB == 0 {
			break
		}
		a, oldA, b, oldB = newA, a, newB, b
		if math.Abs(float64(a)/float64(b)-value) <= epsilon || rest <= term {
			break
		}
		rest = 1 / (rest - term)
	}
	return fmt.Sprintf("%d/%d", a, max(b, 1))
}
