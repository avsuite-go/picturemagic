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

// Changed: ported to Go from coders/png.c in ImageMagick 7.1.2-39.

package png

import (
	"bytes"
	"path"
	"strings"

	"github.com/avsuite-go/picturemagic/raster"
)

// text is one text of a file with its keyword.
type text struct{ key, value string }

// untilZero returns the data before the first zero byte, as a text.
func untilZero(data []byte) string {
	before, _, _ := bytes.Cut(data, []byte{0})
	return string(before)
}

// parseText reads the chunk tEXt: a keyword, a zero byte and the text.
func parseText(data []byte) text {
	key, value, _ := bytes.Cut(data, []byte{0})
	return text{string(key), untilZero(value)}
}

// parseCompressedText reads the chunk zTXt: a keyword, a zero byte, the method and the compressed text. The second result is false
// if the chunk is damaged.
func parseCompressedText(data []byte) (text, bool) {
	key, rest, _ := bytes.Cut(data, []byte{0})
	if len(key) < 1 || len(key) > 79 || len(rest) < 2 || rest[0] != 0 {
		return text{}, false
	}
	value := inflate(rest[1:], largestText)
	return text{string(key), string(value)}, value != nil
}

// parseInternationalText reads the chunk iTXt: a keyword, the compression, the method, a language, a keyword in this language, and
// the text. The second result is false if the chunk is damaged.
func parseInternationalText(data []byte) (text, bool) {
	key, rest, _ := bytes.Cut(data, []byte{0})
	if len(rest) < 3 || rest[0] > 1 || rest[1] != 0 {
		return text{}, false
	}
	compressed := rest[0] == 1
	_, rest, _ = bytes.Cut(rest[2:], []byte{0})
	_, value, _ := bytes.Cut(rest, []byte{0})
	if len(value) == 0 {
		return text{}, false
	}
	if compressed {
		value = inflate(value, largestText)
	}
	return text{string(key), string(value)}, value != nil
}

// setInternational adds the text of a chunk iTXt to an image. The text can be an XMP profile.
func setInternational(m *raster.Image, t text) {
	if strings.EqualFold(t.key, keywordXMP) {
		m.SetProfile("xmp", []byte(t.value))
		return
	}
	setText(m, t)
}

// setText sets a property of an image.
func setText(m *raster.Image, t text) { m.SetProperty(t.key, untilZero([]byte(t.value))) }

// parseRawProfile reads a profile that is a text with hexadecimal digits. The text has a line with a name, the number of bytes, and
// then the digits. The result is nil if the text is damaged.
func parseRawProfile(value string) []byte {
	if len(value) < 2 {
		return nil
	}
	_, rest, _ := strings.Cut(value[1:], "\n")
	rest = strings.TrimLeft(rest, " \n\x00")
	end := strings.IndexAny(rest, " \n")
	if len(rest) < 8 || end < 0 {
		return nil
	}
	size := 0
	for _, digit := range []byte(rest[:end]) {
		if digit < '0' || digit > '9' || size > largestTextsTotal {
			break
		}
		size = 10*size + int(digit-'0')
	}
	rest = rest[end:]
	if size == 0 || size > len(rest)/2 {
		return nil
	}
	profile, digits := make([]byte, size), 0
	for _, c := range []byte(rest) {
		var digit byte
		switch {
		case c >= '0' && c <= '9':
			digit = c - '0'
		case c >= 'a' && c <= 'f':
			digit = c - 'a' + 10
		case c == 0:
			return nil
		default:
			continue
		}
		profile[digits/2] |= digit << (4 - digits%2*4)
		if digits++; digits == 2*size {
			break
		}
	}
	return profile
}

// isMember tells if a name is in a list with commas or spaces. The names in the list can have the wildcards "*" and "?". The
// character "!" before a name excludes it. The function ignores the case of the letters.
//
// Parameters:
//   - name: the name.
//   - list: the list.
func isMember(name, list string) bool {
	name = strings.ToLower(name)
	for _, pattern := range strings.FieldsFunc(strings.ToLower(list), func(r rune) bool { return r == ',' || r == ' ' }) {
		if pattern[0] == '!' && pattern[1:] == name {
			return false
		}
		if found, _ := path.Match(pattern, name); found {
			return true
		}
	}
	return false
}
