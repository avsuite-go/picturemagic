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

// Changed: ported to Go from coders/xpm.c in ImageMagick 7.1.2-39.

package xpm

import (
	"bytes"
	"fmt"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/identifier"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// letters has the characters for the pixels.
const letters = " .XoO+@#$%&*=-;:>,<1234567890qwertyuipasdfghjk" + "lzxcvbnmMNBVCZASDFGHJKLPIUYTREWQ!~^/()_`'][{}|"

// source has the parts of a file that are different for the two writers.
type source struct {
	kind  string   // The type of the variable.
	name  string   // The name of the variable.
	space string   // The text at the end of the header.
	names []string // The name of each color, and the symbolic name after it.
	// numbers reads the color numbers of a row.
	numbers func(dst []byte, y int)
}

// write writes the C source code of an image.
//
// Parameters:
//   - w: the destination.
//   - width, height: the size of the image.
func (s *source) write(w io.Writer, width, height int) error {
	size := 1
	for limit := len(letters); len(s.names) > limit; limit *= len(letters) {
		size++
	}
	// Each color has its own characters. The first character changes first.
	symbols := make([]byte, 0, size*len(s.names))
	for i := range s.names {
		for range size {
			symbols, i = append(symbols, letters[i%len(letters)]), i/len(letters)
		}
	}
	out := fmt.Appendf(nil, "/* XPM */\nstatic %s *%s[] = {\n/* columns rows colors chars-per-pixel */\n\"%d %d %d %d%s\",\n", s.kind, s.name, width, height, len(s.names), size, s.space)
	for i, name := range s.names {
		out = fmt.Appendf(out, "\"%s c %s\",\n", symbols[i*size:][:size], name)
	}
	if _, err := w.Write(append(out, "/* pixels */\n"...)); err != nil {
		return err
	}
	numbers := make([]byte, width)
	for y := range height {
		s.numbers(numbers, y)
		out = append(out[:0], '"')
		for _, number := range numbers {
			out = append(out, symbols[int(number)*size:][:size]...)
		}
		if out = append(out, '"'); y < height-1 {
			out = append(out, ',')
		}
		if _, err := w.Write(append(out, '\n')); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "};\n")
	return err
}

// nameOf returns the name of a color in the format, or its hexadecimal digits. The function ignores alpha.
func nameOf(c raster.Color) string {
	s := colors.Spec{Color: c, Space: raster.SRGB, Depth: 8}
	if name := s.StandardName(colors.XPM); name != "" {
		return name
	}
	return s.Hex()
}

// clearest returns the number of the color with the lowest alpha, or -1 if all colors are opaque.
func clearest(palette []raster.Color) int {
	result := -1
	for i, c := range palette {
		if c.Alpha != raster.Max && (result < 0 || math.Abs(float64(c.Alpha)) < math.Abs(float64(palette[result].Alpha))) {
			result = i
		}
	}
	return result
}

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		m, err := rows.Color(m)
		if err != nil {
			return err
		}
		alpha, kind := m.Has(raster.Alpha), raster.Paletted
		if alpha {
			kind = raster.PalettedBilevelAlpha
		}
		if !indexed.Has(m, 256) || alpha && clearest(m.Palette) < 0 {
			if m, err = colors.SetType(m, kind, colors.Riemersma); err != nil {
				return err
			}
		}
		s := source{kind: "char", name: identifier.FromPath(o.Path), space: " ", names: make([]string, len(m.Palette)),
			numbers: func(dst []byte, y int) { indexed.Numbers(dst, m, y) }}
		transparent := -1
		if alpha {
			transparent = clearest(m.Palette)
		}
		for i, c := range m.Palette {
			name := nameOf(c)
			if i == transparent {
				name = "None"
			}
			s.names[i] = name
			if symbol, found := m.Properties.Get(symbolic + name); found {
				s.names[i] += " s " + identifier.Clean(symbol)
			}
		}
		if err := s.write(w, m.Width(), m.Height()); err != nil {
			return err
		}
	}
	return nil
}

// These are the colors of an icon, with the digits of red, green and blue.
var (
	iconColors = []uint32{0x000000, 0x2f4f4f, 0x708090, 0x7e7e7e, 0xdcdcdc, 0xffffff, 0x000080, 0x0000ff, 0x1e90ff, 0x87ceeb, 0xe6e6fa,
		0x00ffff, 0x800080, 0xb22222, 0x2e8b57, 0x32cd32, 0x00ff00, 0x98fb98, 0xff00ff, 0xff0000, 0xff6347, 0xffa500, 0xffd700,
		0xffff00, 0xee82ee, 0xa0522d, 0xcd853f, 0xd2b48c, 0xf5deb3, 0xfffacd}
	iconGrays = []uint32{0x000000, 0x121212, 0x212121, 0x333333, 0x454545, 0x545454, 0x666666, 0x787878, 0x878787, 0x999999, 0xababab,
		0xbababa, 0xcccccc, 0xdedede, 0xededed, 0xffffff}
)

// iconPalette returns an image with one pixel for each color.
func iconPalette(list []uint32) (*raster.Image, error) {
	m, err := raster.New(len(list), 1, raster.SRGB)
	if err != nil {
		return nil, err
	}
	for i, c := range list {
		for j := range 3 {
			m.Pix[3*i+j] = raster.From8(uint8(c >> (16 - 8*j)))
		}
	}
	return m, nil
}

// iconSize is the largest size of an icon.
const iconSize = 48

// encodeIcon writes the images as icons. It is the function [format.Format.Encode].
func encodeIcon(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	var out bytes.Buffer
	for _, m := range images {
		icon, err := newIcon(m, o)
		if err != nil {
			return err
		}
		s := source{kind: "const char", name: identifier.FromPath(o.Path), names: make([]string, len(icon.Palette)),
			numbers: func(dst []byte, y int) { indexed.Numbers(dst, icon, y) }}
		for i, c := range icon.Palette {
			s.names[i] = nameOf(c)
		}
		if alpha := icon.Offset(raster.Alpha); alpha >= 0 {
			// The transparent pixels get an additional color.
			clearColor := byte(len(s.names))
			s.names = append(s.names, "grey75")
			s.numbers = func(dst []byte, y int) {
				indexed.Numbers(dst, icon, y)
				row, n := icon.Row(y), len(icon.Channels())
				for x := range dst {
					if row[x*n+alpha] == 0 {
						dst[x] = clearColor
					}
				}
			}
		}
		if err := s.write(&out, icon.Width(), icon.Height()); err != nil {
			return err
		}
	}
	_, err := out.WriteTo(w)
	return err
}

// newIcon makes an image smaller and gives it the colors of an icon.
func newIcon(m *raster.Image, o *format.EncodeOptions) (*raster.Image, error) {
	m, err := rows.Color(m)
	if err != nil {
		return nil, err
	}
	list := iconColors
	if o.Type() != raster.TrueColor && rows.IsGray(m) {
		list = iconGrays
	}
	palette, err := iconPalette(list)
	if err != nil {
		return nil, err
	}
	size, _, err := geometry.Region(fmt.Sprintf("%dx%[1]d>", iconSize), m.Width(), m.Height())
	if err != nil {
		return nil, err
	}
	if m, err = transform.Resize(m, size.Width, size.Height, transform.FilterOptions{Filter: transform.FilterTriangle}); err != nil {
		return nil, err
	}
	results, err := colors.Remap([]*raster.Image{m}, palette, colors.ReduceOptions{})
	if err != nil {
		return nil, err
	}
	m = results[0]
	return colors.Reduce(m, colors.ReduceOptions{Colors: len(m.Palette), TreeDepth: 8, Dither: colors.NoDither})
}
