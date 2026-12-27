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

// Changed: ported to Go from coders/hdr.c, coders/vicar.c and MagickCore/string-private.h in ImageMagick 7.1.2-39.

package ctext

import (
	"bytes"
	"math"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
)

// MaxText is the largest number of characters of a name or a value in ImageMagick. It drops the other characters.
const MaxText = 4095

// End is the character of a [Header] after the end of the file.
const End = -1

// Header reads a text such as "NAME = value" one character at a time.
type Header struct {
	source *format.Source
	C      int // The current character, or End.
}

// NewHeader returns a header whose current character is the next byte of a file.
func NewHeader(s *format.Source) *Header {
	h := &Header{source: s}
	h.Next()
	return h
}

// Next goes to the next character.
func (h *Header) Next() {
	h.C = End
	if c, found := h.source.Byte(); found {
		h.C = int(c)
	}
}

// Text returns the characters from the current one until a function returns false, or until the end of the file.
//
// Parameters:
//   - limit: the largest size of the result. The function drops the other characters.
//   - accept: tells if a character is a part of the text.
func (h *Header) Text(limit int, accept func(c byte) bool) string {
	var b strings.Builder
	for ; h.C != End && accept(byte(h.C)); h.Next() {
		if b.Len() < limit {
			b.WriteByte(byte(h.C))
		}
	}
	return String([]byte(b.String()))
}

// Name returns the name at the current character, and goes to the start of its value. The second result tells if there is the
// character "=" between them.
func (h *Header) Name() (name string, assigned bool) {
	name = h.Text(MaxText, func(c byte) bool { return IsLetter(c) || c == '_' })
	for ; h.C == '=' || h.IsSpace(); h.Next() {
		assigned = assigned || h.C == '='
	}
	return name, assigned
}

// IsSpace tells if the current character is a space or a character with a similar effect.
func (h *Header) IsSpace() bool { return h.C != End && IsSpace(byte(h.C)) }

// IsVisible tells if the current character is a visible ASCII character.
func (h *Header) IsVisible() bool { return h.C > ' ' && h.C < 0x7f }

// IsLetter tells if the current character is a letter or a digit.
func (h *Header) IsLetter() bool { return h.C != End && IsLetter(byte(h.C)) }

// IsLetter tells if a character is an ASCII letter or a digit.
func IsLetter(c byte) bool { return '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'z' }

// IsSpace tells if a character is a space or a character with a similar effect.
func IsSpace(c byte) bool { return c == ' ' || '\t' <= c && c <= '\r' }

// String returns the text before the first byte 0.
func String(data []byte) string {
	text, _, _ := bytes.Cut(data, []byte{0})
	return string(text)
}

// Integer reads a decimal integer from the start of a text, with the rules of strtol in C. It ignores the spaces before the number
// and all text after it. The result is 0 if there is no number.
func Integer(text string) int64 {
	text = strings.TrimLeft(text, " \t\n\v\f\r")
	negative := strings.HasPrefix(text, "-")
	if negative || strings.HasPrefix(text, "+") {
		text = text[1:]
	}
	value := int64(0)
	for i := 0; i < len(text) && '0' <= text[i] && text[i] <= '9'; i++ {
		digit := int64(text[i] - '0')
		if value > (math.MaxInt64-digit)/10 {
			value = math.MaxInt64
			break
		}
		value = 10*value + digit
	}
	if negative {
		return -value
	}
	return value
}
