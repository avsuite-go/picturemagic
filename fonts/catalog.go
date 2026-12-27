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

// Changed: ported to Go from MagickCore/type.c in ImageMagick 7.1.2-39.

// Package fonts finds the fonts of the computer, and draws texts with them.
//
// A [Catalog] has the fonts by their names. The fonts are from the files with the name type.xml, and from the font directories of the
// system. A [Typesetter] draws the letters.
package fonts

import (
	"bytes"
	"encoding/xml"
	"io"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/policy"
)

// File is the name of the files with a list of fonts.
const File = "type.xml"

// maxDepth is the maximum number of files that include each other.
const maxDepth = 100

// Font describes a font.
type Font struct {
	Name        string
	Description string
	Family      string
	Foundry     string
	Format      string
	Encoding    string
	Style       string // The value is "normal", "italic" or "oblique". It is empty if it is not known.
	Stretch     string // The width of the letters, such as "condensed". It is empty if it is not known.
	Weight      int    // The thickness of the letters, from 100 to 900.
	Glyphs      string // The file with the letters.
	Metrics     string // A second file with the distances of a Type 1 font.
	Index       int    // The number of the font in the file.
	Source      string // The place that describes the font.
	Hidden      bool   // The font is not in lists.
}

// Catalog has fonts by their names. The case of the letters in a name has no effect.
type Catalog struct {
	fonts map[string]*Font
	order []*Font // The fonts in the order of their names, or nil if this is not known.
}

// Add adds a font. It replaces a font with the same name.
func (c *Catalog) Add(f *Font) {
	if c.fonts == nil {
		c.fonts = map[string]*Font{}
	}
	c.fonts[strings.ToLower(f.Name)] = f
	c.order = nil
}

// All returns the fonts in the order of their names.
func (c *Catalog) All() iter.Seq[*Font] {
	if c.order == nil {
		for _, f := range c.fonts {
			c.order = append(c.order, f)
		}
		slices.SortFunc(c.order, func(a, b *Font) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	}
	return slices.Values(c.order)
}

// Find returns the font with a name, or nil. The name "*" selects the first font.
func (c *Catalog) Find(name string) *Font {
	if name == "*" {
		return c.First()
	}
	return c.fonts[strings.ToLower(name)]
}

// First returns the first font that has a file, or nil.
func (c *Catalog) First() *Font {
	for f := range c.All() {
		if f.Glyphs != "" {
			return f
		}
	}
	return nil
}

// substitutes has families that replace other families.
var substitutes = map[string]string{
	"fixed": "courier", "modern": "courier", "monotype corsiva": "courier", "news gothic": "helvetica", "system": "courier",
	"terminal": "courier", "wingdings": "symbol",
}

// stretches has the names of the widths. The order is that of the C program, which calculates the difference of two widths with it.
var stretches = []string{
	"", "normal", "ultracondensed", "extracondensed", "condensed", "semicondensed", "semiexpanded", "expanded", "extraexpanded",
	"ultraexpanded",
}

// Family returns the font of a family that agrees best with the style, the width and the thickness of a text. If the family is not there,
// the function returns a similar font. The second result then tells if the font is from the list of substitutes.
//
// Parameters:
//   - family: the name of the family. An empty name selects Arial or Helvetica.
//   - o: the settings of the text.
func (c *Catalog) Family(family string, o *draw.TextSettings) (f *Font, replaced bool) {
	weight := o.Weight
	if weight == 0 {
		weight = 400
	}
	style, stretch := known(o.Style), known(o.Stretch)
	best := 0
	for candidate := range c.All() {
		name := candidate.Family
		if name == "" || family != "" && !strings.EqualFold(name, family) ||
			family == "" && !strings.EqualFold(name, "arial") && !strings.EqualFold(name, "helvetica") {
			continue
		}
		if (style == "" || candidate.Style == style) && (stretch == "" || candidate.Stretch == stretch) && candidate.Weight == weight {
			return candidate, false
		}
		if points := candidate.score(style, stretch, weight); points > best {
			best, f = points, candidate
		}
	}
	if f != nil || family == "" {
		return f, false
	}
	if other, found := substitutes[strings.ToLower(family)]; found {
		if f, _ = c.Family(other, o); f != nil {
			return f, true
		}
	}
	return c.Family("", o)
}

// known returns a name, or an empty text if the user accepts all values.
func known(name string) string {
	if name == "any" || name == "undefined" {
		return ""
	}
	return name
}

// score tells how good a font agrees with the settings of a text.
//
// Parameters:
//   - style, stretch: the style and the width, or an empty text for all values.
//   - weight: the thickness.
func (f *Font) score(style, stretch string, weight int) int {
	points := 0
	isSlanted := func(style string) bool { return style == "italic" || style == "oblique" }
	switch {
	case style == "" || f.Style == style:
		points = 32
	case isSlanted(style) && isSlanted(f.Style):
		points = 25
	}
	weight = min(weight, 900)
	points += 16 * (800 - (max(weight, f.Weight) - min(weight, f.Weight))) / 800
	if stretch == "" {
		return points + 8
	}
	distance := slices.Index(stretches, stretch) - slices.Index(stretches, f.Stretch)
	return points + 8 - max(distance, -distance)
}

// Default returns the fonts of the files type.xml and of the system. The first call can take some time.
//
// The function uses the files in the directories of the policy file, and then the file in the directory of the environment variable
// MAGICK_FONT_PATH. If two fonts have the same name, the last one has priority.
var Default = sync.OnceValue(func() *Catalog {
	c := &Catalog{}
	system, user := policy.Directories()
	for _, directory := range append(append(system, user...), os.Getenv("MAGICK_FONT_PATH")) {
		if directory == "" {
			continue
		}
		_ = c.LoadFile(filepath.Join(directory, File)) // The C program also uses the fonts before an error.
	}
	for _, f := range systemFonts(directories()) {
		c.Add(f)
	}
	return c
})

// LoadFile reads a file with the format of type.xml, and adds its fonts. Refer to [Catalog.Load].
func (c *Catalog) LoadFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return c.Load(data, path)
}

// Load adds the fonts of a file with the format of type.xml. The function ignores a font if its files are not there.
//
// Parameters:
//   - data: the contents of the file.
//   - path: the name of the file. The names in the file are relative to it.
func (c *Catalog) Load(data []byte, path string) error { return c.load(data, path, 0) }

// load is [Catalog.Load] for a file that other files include. The number depth is the number of these files.
func (c *Catalog) load(data []byte, path string, depth int) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	for {
		token, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		element, found := token.(xml.StartElement)
		if !found {
			continue
		}
		switch strings.ToLower(element.Name.Local) {
		case "type":
			if f := newFont(element.Attr, path); f != nil {
				c.Add(f)
			}
		case "include":
			for _, a := range element.Attr {
				if !strings.EqualFold(a.Name.Local, "file") || depth >= maxDepth {
					continue
				}
				name := relative(a.Value, path)
				if more, err := os.ReadFile(name); err == nil {
					if err := c.load(more, name, depth+1); err != nil {
						return err
					}
				}
			}
		}
	}
}

// relative returns the path for a name in a file.
//
// Parameters:
//   - name: the name.
//   - path: the path of the file.
func relative(name, path string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(filepath.Dir(path), name)
}

// newFont makes a font from the attributes of an element. The result is nil if the font is not usable.
//
// Parameters:
//   - attributes: the attributes.
//   - path: the path of the file with the element.
func newFont(attributes []xml.Attr, path string) *Font {
	f := &Font{Source: path}
	texts := map[string]*string{
		"encoding": &f.Encoding, "family": &f.Family, "format": &f.Format, "foundry": &f.Foundry, "fullname": &f.Description,
		"name": &f.Name,
	}
	files := map[string]*string{"glyphs": &f.Glyphs, "metrics": &f.Metrics}
	for _, a := range attributes {
		key := strings.ToLower(a.Name.Local)
		if text := texts[key]; text != nil {
			*text = a.Value
			continue
		}
		if file := files[key]; file != nil {
			if *file = a.Value; !exists(a.Value) {
				if *file = relative(a.Value, path); !exists(*file) {
					return nil
				}
			}
			continue
		}
		switch key {
		case "face":
			f.Index = number.ParseInteger(a.Value)
		case "stealth":
			f.Hidden = slices.Contains([]string{"true", "on", "yes", "1"}, strings.ToLower(a.Value))
		case "stretch":
			f.Stretch = strings.ToLower(a.Value)
		case "style":
			f.Style = strings.ToLower(a.Value)
		case "weight":
			f.Weight = draw.ParseWeight(a.Value)
		}
	}
	if f.Name == "" {
		return nil
	}
	return f
}
