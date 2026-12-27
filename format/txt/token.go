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

// Changed: ported to Go from GetNextToken in MagickCore/token.c in ImageMagick 7.1.2-39.

package txt

import (
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
)

// trim returns the text after the spaces at its start.
func trim(text string) string { return text[number.Spaces(text):] }

// next returns the first part of a text, and the text after it. These are the rules:
//
//   - A text in quotation marks or in braces is one part. The result does not have these characters. A backslash can be before
//     them, and then they are a part of the text.
//   - A number is one part, with the character "%" after it.
//   - A name is one part. If it has parentheses, these and the text in them belong to it, such as in "rgb(0,0,0)".
//   - All other characters are parts with one character. The characters "/>" and "//" are also one part.
//
// The function ignores the spaces before and after the part. The part is empty if there is no further part, or if there is no text
// in the quotation marks.
func next(text string) (part, rest string) {
	text = trim(text)
	if text == "" {
		return "", ""
	}
	switch end := 1; text[0] {
	case '"', '\'', '`', '{':
		part, rest = quoted(text)
	case '/':
		if len(text) > 1 && (text[1] == '>' || text[1] == '/') {
			end = 2
		}
		part, rest = text[:end], text[end:]
	default:
		if n := numberLength(text); n > 0 {
			end = n
		} else if isLetter(text[0]) || text[0] == '#' || text[0] == '<' {
			end = nameLength(text)
		}
		part, rest = text[:end], text[end:]
	}
	if len(part) >= 5 && strings.EqualFold(part[:5], "url(#") {
		if end := strings.LastIndexByte(part, ')'); end >= 0 {
			part = part[5:end]
		}
	}
	return part, trim(rest)
}

// isLetter tells if a character is a letter from A to Z.
func isLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// quoted returns the text in the quotation marks at the start of a text, and the text after them.
func quoted(text string) (part, rest string) {
	end := text[0]
	switch end {
	case '`':
		end = '\''
	case '{':
		end = '}'
	}
	var b strings.Builder
	for i := 1; i < len(text); i++ {
		if text[i] == end {
			return b.String(), text[i+1:]
		}
		if text[i] == '\\' && i+1 < len(text) && (text[i+1] == end || text[i+1] == '\\') {
			i++
		}
		b.WriteByte(text[i])
	}
	return b.String(), ""
}

// numberLength returns the number of bytes of the number at the start of a text, with the character "%" after it.
func numberLength(text string) int {
	switch c := text[0]; {
	case c >= '0' && c <= '9', c == '+', c == '-', c == '.', c|0x20 == 'i', c|0x20 == 'n':
	default:
		return 0
	}
	_, n := number.Parse(text)
	if n == 0 {
		return 0
	}
	if n < len(text) {
		after := text[n]
		if isLetter(text[0]) && (isLetter(after) || after >= '0' && after <= '9' || after == '_') {
			return 0 // A word such as "NanumGothic" only starts with the name of a number.
		}
		if after == '%' {
			n++
		}
	}
	return n
}

// nameLength returns the number of bytes of the name at the start of a text.
func nameLength(text string) int {
	for i := 0; i < len(text); i++ {
		c := text[i]
		if (number.Spaces(text[i:i+1]) > 0 || strings.IndexByte("=,:;", c) >= 0) && (i == 0 || text[i-1] != '\\') || i > 0 && c == '<' {
			return i
		}
		if c == '>' {
			return i + 1
		}
		if c == '(' {
			// The name ends after the parentheses only if a separator is there.
			for i++; i < len(text) && (text[i] != ')' || text[i-1] == '\\'); i++ {
			}
		}
	}
	return len(text)
}
