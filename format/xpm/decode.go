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
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/ctext"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

// isSpace tells if a character is a space for the program language C.
func isSpace(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }

// readSource returns the C source code of a file until the end of the variable, without the ends of the lines.
func readSource(s *format.Source) []byte {
	var source []byte
	for line, found := ctext.Next(s); found && !bytes.HasPrefix(line, []byte("};")); line, found = ctext.Next(s) {
		if len(source) == 0 && bytes.HasPrefix(line, []byte("#")) {
			continue
		}
		source = append(source, line...)
	}
	return source
}

// header has the numbers in the first text.
type header struct {
	width, height int
	colors        int
	size          int // The number of characters of a pixel.
}

// readHeader finds the first text with four numbers. The results are the numbers and all texts after them.
func readHeader(source []byte) (h header, texts [][]byte, err error) {
	for {
		start := bytes.IndexByte(source, '"')
		if start < 0 {
			return h, nil, invalid("header")
		}
		source = source[start+1:]
		text, _, _ := bytes.Cut(source, []byte{'"'})
		if h, found := parseHeader(text); found {
			if h.width == 0 || h.height == 0 || h.size < 1 || h.size > 3 || h.colors < 1 || h.colors > indexed.MaxColors {
				return h, nil, invalid("header")
			}
			// The source is now after the first quotation mark, thus each second part is in quotation marks.
			parts := bytes.Split(source, []byte{'"'})
			if len(parts)%2 != 0 {
				return h, nil, invalid("quotation marks")
			}
			for i := 2; i < len(parts); i += 2 {
				texts = append(texts, parts[i])
			}
			return h, texts, nil
		}
	}
}

// parseHeader reads the four numbers of a text. The second result is false if there are fewer numbers.
func parseHeader(text []byte) (h header, found bool) {
	f := strings.Fields(string(text))
	if len(f) < 4 {
		return h, false
	}
	for i, part := range []*int{&h.width, &h.height, &h.colors, &h.size} {
		if i == 3 { // Other characters can follow the last number.
			f[i] = f[i][:len(f[i])-len(strings.TrimLeft(f[i], "0123456789"))]
		}
		v, err := strconv.ParseUint(f[i], 10, 31)
		if err != nil {
			return h, false
		}
		*part = int(v)
	}
	return h, true
}

// targets has the types of screens for a color. The first one in this list that the file has selects the color. The last one is not
// a screen, but the symbolic name of the color.
var targets = [...]string{"c ", "g ", "g4 ", "m ", "b ", "s "}

// parseColor finds the color in a text. The second result is the symbolic name, or empty.
//
// Parameters:
//   - text: the text of the color.
//   - start: the position after the characters for a pixel.
func parseColor(text string, start int) (color, symbol string) {
	color = "gray"
	at := -1
	for _, target := range targets {
		for i := start; i < len(text) && at < 0; i++ {
			if isSpace(text[i-1]) && strings.HasPrefix(text[i:], target) {
				at = i + strings.IndexByte(target, ' ')
			}
		}
	}
	if at < 0 {
		return color, ""
	}
	color = text[at:]
	// The next type of a screen is the end of the color.
	for i := 1; i < len(color); i++ {
		if !isSpace(color[i-1]) || isSpace(color[i]) {
			continue
		}
		for _, target := range targets {
			if strings.HasPrefix(color[i:], target[:2]) {
				rest := color[i:]
				if len(rest) > 2 && rest[0] == 's' && isSpace(rest[1]) {
					symbol = rest[2:]
				}
				return strings.TrimSpace(color[:i]), symbol
			}
		}
	}
	return strings.TrimSpace(color), ""
}

// numbers finds the color number for the characters of a pixel.
type numbers struct {
	size  int
	table []int32        // The number plus one for each value of one or two characters.
	more  map[string]int // The numbers for three characters.
}

// newNumbers returns an empty object.
//
// Parameters:
//   - size: the number of characters of a pixel.
func newNumbers(size int) *numbers {
	if size > 2 {
		return &numbers{size: size, more: map[string]int{}}
	}
	return &numbers{size: size, table: make([]int32, 1<<(8*size))}
}

// position returns the position of one or two characters in the table.
func position(key []byte) int {
	at := 0
	for _, c := range key {
		at = at<<8 | int(c)
	}
	return at
}

// set stores the number for some characters.
func (n *numbers) set(key []byte, number int) {
	if n.table != nil {
		n.table[position(key)] = int32(number) + 1
	} else {
		n.more[string(key)] = number
	}
}

// get returns the number for some characters. The second result is false if there is no such color.
func (n *numbers) get(key []byte) (int, bool) {
	if n.table != nil {
		v := n.table[position(key)]
		return int(v) - 1, v > 0
	}
	v, found := n.more[string(key)]
	return v, found
}

// decode reads the image. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	h, texts, err := readHeader(readSource(s))
	if err != nil {
		return nil, err
	}
	if len(texts) < h.colors || len(texts)-h.colors < h.height || h.width > s.Size()/h.size {
		return nil, invalid("size")
	}
	palette, depth, clearColor := make([]raster.Color, h.colors), 1, false
	table := newNumbers(h.size)
	var properties raster.Properties
	for i, text := range texts[:h.colors] {
		if len(text) < h.size {
			return nil, invalid("color")
		}
		table.set(text[:h.size], i)
		name, symbol := parseColor(string(text), h.size)
		if symbol != "" {
			properties.Set(symbolic+name, symbol)
		}
		name = strings.Replace(name, "grey", "gray", 1)
		clearColor = clearColor || strings.EqualFold(name, "none")
		color, err := colors.ParseStandard(name, colors.XPM)
		if err != nil {
			return nil, invalid("color")
		}
		palette[i], depth = color.Color, max(depth, color.Depth)
	}
	// An image with a transparent color has no palette.
	channel := raster.Index
	if clearColor {
		channel = raster.Alpha
	}
	m, err := o.NewImage(h.width, h.height, raster.SRGB, channel)
	if err != nil {
		return nil, err
	}
	m.Depth, m.Properties = depth, properties
	if !clearColor {
		m.Palette = palette
	}
	painter, row := indexed.NewPainter(m, palette), make([]uint16, h.width)
	for y, text := range texts[h.colors:][:h.height] {
		if len(text) < h.width*h.size {
			return nil, invalid("pixels")
		}
		for x := range row {
			number, found := table.get(text[x*h.size:][:h.size])
			if !found {
				return nil, invalid("pixels")
			}
			row[x] = uint16(number)
		}
		indexed.Paint(painter, m.Row(y), row)
	}
	return []*raster.Image{m}, nil
}
