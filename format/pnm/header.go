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

// Changed: ported to Go from coders/pnm.c in ImageMagick 7.1.2-39.

package pnm

import (
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// header has the values from the start of an image.
type header struct {
	variant       byte
	width, height int
	limit         uint64 // The integer for full intensity.
	space         raster.Colorspace
	alpha         bool
	scale         float64 // The factor for floating-point samples. A negative number selects the byte order with the low bits first.
}

// depth returns the number of bits that the limit needs.
func (h *header) depth() int { return bits.Len64(h.limit) }

// channels returns the number of samples of a pixel.
func (h *header) channels() int {
	n := len(h.space.Channels())
	if h.alpha {
		n++
	}
	return n
}

// invalid returns the error for a value in the header that is not possible.
//
// Parameters:
//   - what: the name of the value.
func invalid(what string) error {
	return fmt.Errorf("the %s is not correct: %w", what, format.ErrCorrupt)
}

// parser reads the text of a file and collects the comments.
type parser struct {
	*format.Source
	comment strings.Builder
}

// next returns the next character, or a negative number at the end of the file.
func (p *parser) next() int {
	if b, ok := p.Byte(); ok {
		return int(b)
	}
	return -1
}

// skipComment reads a comment after its first character "#" and returns the character that ends the line. The text of the
// comment includes this character.
func (p *parser) skipComment() int {
	for {
		c := p.next()
		if c >= 0 {
			p.comment.WriteByte(byte(c))
		}
		if c < 0 || c == '\n' || c == '\r' {
			return c
		}
	}
}

// skipSpace returns the first character that is not a space, a line end or a part of a comment.
func (p *parser) skipSpace() int {
	for {
		c := p.next()
		if c == '#' {
			c = p.skipComment()
		}
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return c
		}
	}
}

// bit reads one digit of a black and white image. The value 0 is white.
func (p *parser) bit() uint32 {
	if c := p.skipSpace(); c >= 0 {
		return uint32(c - '0')
	}
	return 0
}

// integer reads a decimal number and the character after it. If there is no digit, the result is 0. Digits that make the number
// too large have no effect.
func (p *parser) integer() uint32 {
	value, c := uint32(0), p.skipSpace()
	for ; isDigit(c); c = p.next() {
		if value <= math.MaxInt32/10 {
			value *= 10
			if digit := uint32(c - '0'); value <= math.MaxInt32-digit {
				value += digit
			}
		}
	}
	if c == '#' {
		p.skipComment()
	}
	return value
}

// line returns the text to the end of the line, but not more than 31 characters.
func (p *parser) line() string {
	var text []byte
	for len(text) < 31 {
		c := p.next()
		if c < 0 || c == '\n' || c == '\r' {
			break
		}
		text = append(text, byte(c))
	}
	return string(text)
}

// isDigit tells if a character is a decimal digit.
func isDigit(c int) bool { return '0' <= c && c <= '9' }

// isWord tells if a character is a letter or a digit.
func isWord(c int) bool { return isDigit(c) || 'a' <= c|0x20 && c|0x20 <= 'z' }

// isSpace tells if a character is a space or ends a line.
func isSpace(c int) bool { return c == ' ' || '\t' <= c && c <= '\r' }

// header reads the start of an image after the letter P.
func (p *parser) header() (*header, error) {
	c := p.next()
	if c < 0 || strings.IndexByte("1234567fFhH", byte(c)) < 0 {
		return nil, invalid("variant")
	}
	h := &header{variant: byte(c), limit: 1, scale: 1}
	if err := p.fields(h); err != nil {
		return nil, err
	}
	if h.limit == 0 || h.limit > math.MaxUint32 {
		return nil, invalid("highest sample")
	}
	// Eight pixels need one byte or more. This stops a small file that tells a large size.
	if h.width <= 0 || h.height <= 0 || h.width > math.MaxInt/h.height || h.width*h.height/8 > p.Size() {
		return nil, invalid("size of the image")
	}
	return h, nil
}

// fields reads the values of the header after the variant.
//
// Parameters:
//   - h: the function writes the values to this header.
func (p *parser) fields(h *header) error {
	if h.variant == '7' {
		return p.named(h)
	}
	// The next character is usually a line end. "PF4" and "PH4" have an alpha channel.
	switch c := p.next(); {
	case c == '#':
		p.skipComment()
	case c == '4' && (h.variant == 'F' || h.variant == 'H'):
		h.alpha = true
	}
	h.width, h.height = int(p.integer()), int(p.integer())
	if strings.IndexByte("1245fh", h.variant) >= 0 {
		h.space = raster.GRAY
	}
	switch h.variant {
	case '1', '4':
	case 'f', 'F', 'h', 'H':
		h.scale = number(p.line())
		if h.scale == 0 || math.IsNaN(h.scale) || math.IsInf(h.scale, 0) {
			return invalid("scale")
		}
	default:
		h.limit = uint64(p.integer())
	}
	return nil
}

// number returns the floating-point number at the start of a text, or 0. The text after the number has no effect.
func number(text string) float64 {
	text = strings.TrimSpace(text)
	for ; text != ""; text = text[:len(text)-1] {
		if v, err := strconv.ParseFloat(text, 64); err == nil {
			return v
		}
	}
	return 0
}

// tuples has the values of the field TUPLTYPE.
var tuples = map[string]struct {
	space raster.Colorspace
	alpha bool
}{
	"BLACKANDWHITE":       {raster.GRAY, false},
	"BLACKANDWHITE_ALPHA": {raster.GRAY, true},
	"GRAYSCALE":           {raster.GRAY, false},
	"GRAYSCALE_ALPHA":     {raster.GRAY, true},
	"RGB":                 {raster.SRGB, false},
	"RGB_ALPHA":           {raster.SRGB, true},
	"CMYK":                {raster.CMYK, false},
	"CMYK_ALPHA":          {raster.CMYK, true},
}

// named reads the header of the variant 7, which has a name before each value. The names ignore the case of the letters.
//
// Parameters:
//   - h: the function writes the values to this header.
func (p *parser) named(h *header) error {
	var known bool // The file has a value for TUPLTYPE that the package knows.
	var depth uint64
	for {
		name, value, ok := p.field()
		if !ok {
			return invalid("end of the header")
		}
		// If the text is not a number, the result is 0. If the number is too large, the result is the highest number.
		n, _ := strconv.ParseUint(strings.TrimRight(value, "_"), 10, 64)
		switch name {
		case "ENDHDR":
			return h.complete(known, depth)
		case "DEPTH":
			depth = n
		case "WIDTH":
			h.width = int(min(n, math.MaxInt))
		case "HEIGHT":
			h.height = int(min(n, math.MaxInt))
		case "MAXVAL":
			h.limit = n
		case "TUPLTYPE":
			if value == "ALPHA" {
				h.alpha = true
			} else if t, found := tuples[value]; found && !known {
				h.space, h.alpha, known = t.space, h.alpha || t.alpha, true
			}
		}
	}
}

// field reads a name and its value, in capital letters. The name "ENDHDR" has no value. The last result is false at the end of the
// file.
func (p *parser) field() (name, value string, ok bool) {
	c := p.next()
	for isSpace(c) || c == '#' {
		if c == '#' {
			p.skipComment()
		}
		c = p.next()
	}
	if c < 0 {
		return "", "", false
	}
	var text []byte
	for first := true; first || isWord(c); first = false {
		text = append(text, byte(c))
		c = p.next()
	}
	name = strings.ToUpper(string(text))
	if name == "ENDHDR" {
		return name, "", true
	}
	for isSpace(c) {
		c = p.next()
	}
	for text = text[:0]; isWord(c) || c == '_'; c = p.next() {
		text = append(text, byte(c))
	}
	return name, strings.ToUpper(string(text)), true
}

// complete selects the channels from the number of samples, if the header does not give them, and compares the two values.
//
// Parameters:
//   - known: tells if the header gives the channels.
//   - depth: the number of samples of a pixel, or 0 if the header does not give it.
func (h *header) complete(known bool, depth uint64) error {
	if !known {
		switch depth {
		case 1:
			h.space = raster.GRAY
		case 2:
			h.space, h.alpha = raster.GRAY, true
		case 4:
			h.alpha = true
		}
	}
	if depth != 0 && depth != uint64(h.channels()) {
		return invalid("number of samples")
	}
	return nil
}
