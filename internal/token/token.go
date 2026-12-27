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

// Changed: ported to Go from MagickCore/token.c and draw.c in ImageMagick 7.1.2-39.

// Package token divides a text into words, numbers and single characters.
package token

import (
	"strings"

	"github.com/avsuite-go/picturemagic/internal/number"
)

// Spaces has the characters that separate tokens.
const Spaces = " \t\n\v\f\r"

// Reader reads the tokens of a text one after the other.
type Reader struct {
	Rest string // The text that is not read yet.
}

// Space goes to the next character that is not a space.
func (t *Reader) Space() { t.Rest = t.Rest[number.Spaces(t.Rest):] }

// Comma goes to the next character that is not a space. If it is a comma, the function goes after it.
func (t *Reader) Comma() {
	t.Space()
	t.Rest = strings.TrimPrefix(t.Rest, ",")
}

// IsNumber tells if the text continues with a number.
func (t *Reader) IsNumber() bool {
	_, n := number.Parse(t.Rest)
	return n > 0
}

// Peek returns the next token, but it does not go after it.
func (t *Reader) Peek() string {
	next := *t
	return next.Next()
}

// Number reads a number, which can have a comma before it. The second result is false if there is no number.
func (t *Reader) Number() (float64, bool) {
	token := t.Next()
	if token == "," {
		token = t.Next()
	}
	if token == "" || !strings.ContainsRune("0123456789.+-", rune(token[0])) {
		return 0, false
	}
	v, n := number.Parse(token)
	return v, n > 0
}

// Next reads a token and the Spaces after it. At the end of the text, the result is empty.
//
// A token is a number, a text in quotation marks or braces, a word, or one other character. A word can include parentheses, such as
// "rgb(1, 2, 3)". The function changes "url(#name)" to "name".
func (t *Reader) Next() string {
	t.Space()
	token, n := "", 0
	switch text := t.Rest; {
	case text == "":
	case strings.IndexByte("\"'`{", text[0]) >= 0:
		token, n = quoted(text)
	case text[0] == '/':
		if n = 1; len(text) > 1 && (text[1] == '>' || text[1] == '/') {
			n = 2
		}
		token = text[:n]
	default:
		if n = numberLength(text); n == 0 {
			n = wordLength(text)
		}
		token = text[:n]
	}
	t.Rest = t.Rest[n:]
	t.Space()
	if len(token) >= 5 && strings.EqualFold(token[:5], "url(#") {
		if end := strings.LastIndexByte(token, ')'); end >= 0 {
			token = token[5:end]
		}
	}
	return token
}

// quoted reads a text up to the character that closes it. A backslash permits this character in the text.
//
// The function returns the text, and the number of bytes that it used.
func quoted(text string) (string, int) {
	end := text[0]
	switch end {
	case '`':
		end = '\''
	case '{':
		end = '}'
	}
	if n := strings.IndexByte(text[1:], end); n >= 0 && strings.IndexByte(text[1:n+1], '\\') < 0 {
		return text[1 : n+1], n + 2
	}
	var b strings.Builder
	i := 1
	for ; i < len(text); i++ {
		if text[i] == '\\' && i+1 < len(text) && (text[i+1] == end || text[i+1] == '\\') {
			i++
		} else if text[i] == end {
			i++
			break
		}
		b.WriteByte(text[i])
	}
	return b.String(), i
}

// isLetter tells if a character is a letter of the English alphabet.
func isLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// numberLength returns the length of the number at the start of a text, with a percent sign after it. The result is 0 if there is no
// number.
func numberLength(text string) int {
	switch c := text[0]; { // This check is much faster than the parser for a number.
	case c >= '0' && c <= '9', c == '+', c == '-', c == '.', c|0x20 == 'i', c|0x20 == 'n':
	default:
		return 0
	}
	_, n := number.Parse(text)
	if n == 0 || n == len(text) {
		return n
	}
	next := text[n]
	if isLetter(text[0]) && (isLetter(next) || next >= '0' && next <= '9' || next == '_') { // A word such as "NanumGothic".
		return 0
	}
	if next == '%' {
		n++
	}
	return n
}

// wordLength returns the length of the word at the start of a text. If there is no letter, the length is 1.
func wordLength(text string) int {
	if c := text[0]; !isLetter(c) && c != '#' && c != '<' {
		return 1
	}
	i := 0
	for ; i < len(text); i++ {
		c := text[i]
		if strings.IndexByte(Spaces+"=,:;", c) >= 0 && i > 0 && text[i-1] != '\\' || i > 0 && c == '<' {
			break
		}
		if c == '(' {
			for i++; i < len(text) && (text[i] != ')' || text[i-1] == '\\'); i++ {
			}
			if i == len(text) {
				break
			}
		}
	}
	return i
}
