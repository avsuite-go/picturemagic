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

// Changed: ported to Go from MagickCore/token-private.h in ImageMagick 7.1.2-39.

// Package letters reads the characters of texts that can have errors in their UTF-8 encoding.
package letters

import (
	"strings"
	"unicode/utf8"
)

// Invalid is the character for a byte that is not correct in UTF-8. End is the character after the end of a text.
const (
	Invalid rune = -1
	End     rune = 0
)

// First returns the first character of a text, and its number of bytes. For [Invalid] and [End], this number is 1.
func First(text string) (rune, int) {
	if text == "" {
		return End, 1
	}
	c, n := utf8.DecodeRuneInString(text)
	if c == utf8.RuneError && n == 1 {
		c = Invalid
	}
	return c, n
}

// IsSpace tells if a character is a space or the end of a line.
func IsSpace(c rune) bool {
	switch {
	case c >= 0x09 && c <= 0x0d, c >= 0x2000 && c <= 0x200a:
		return true
	}
	switch c {
	case 0x20, 0x85, 0xa0, 0x1680, 0x180e, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000:
		return true
	}
	return false
}

// IsBreak tells if a line can end at a character.
func IsBreak(c rune) bool { return c != 0xa0 && IsSpace(c) }

// Count returns the number of characters of a text. If the text is not correct UTF-8, each byte is one character.
func Count(text string) int {
	if !utf8.ValidString(text) {
		return len(text)
	}
	return utf8.RuneCountInString(text)
}

// Correct returns a text in UTF-8. If the text is not correct UTF-8, the function reads it as Latin-1.
func Correct(text string) string {
	if utf8.ValidString(text) {
		return text
	}
	var b strings.Builder
	for i := range len(text) {
		b.WriteRune(rune(text[i]))
	}
	return b.String()
}
