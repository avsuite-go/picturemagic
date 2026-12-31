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

package postscript

import (
	"io"
	"math"
	"strconv"
	"strings"
)

// maxNesting is the largest number of procedures in procedures, and of parentheses in a string.
const maxNesting = 1000

// isSpace tells if a character divides two words.
func isSpace(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}

// isDelimiter tells if a character starts a new word immediately.
func isDelimiter(c byte) bool { return strings.IndexByte("()<>[]{}/%", c) >= 0 }

// scanner reads objects from a file.
type scanner struct {
	in    *Interpreter
	file  *File
	depth int // The number of open procedures.
}

// next returns the next object. The error is [io.EOF] at the end of the file.
func (s *scanner) next() (Object, error) {
	for {
		c, err := s.file.ReadByte()
		if err != nil {
			return Object{}, err
		}
		switch {
		case isSpace(c):
		case c == '%':
			for c != '\n' && c != '\r' {
				if c, err = s.file.ReadByte(); err != nil {
					return Object{}, err
				}
			}
		default:
			return s.object(c)
		}
	}
}

// object reads an object.
//
// Parameters:
//   - c: the first character, which is not in the file now.
func (s *scanner) object(c byte) (Object, error) {
	switch c {
	case '(':
		return s.string()
	case '<':
		switch next, err := s.file.Peek(); {
		case err != nil:
			return Object{}, ErrSyntax
		case next == '<':
			s.file.ReadByte()
			return Object{Name("<<"), true}, nil
		case next == '~':
			s.file.ReadByte()
			return s.encoded(newASCII85(s.file))
		}
		return s.encoded(newHexadecimal(s.file))
	case '>':
		if next, _ := s.file.ReadByte(); next != '>' {
			return Object{}, ErrSyntax
		}
		return Object{Name(">>"), true}, nil
	case '[', ']':
		return Object{Name(c), true}, nil
	case '{':
		return s.procedure()
	case '}':
		if s.depth == 0 {
			return Object{}, ErrSyntax
		}
		return Object{}, errEndOfProcedure
	case ')':
		return Object{}, ErrSyntax
	case '/':
		next, err := s.file.Peek()
		if err == nil && next == '/' {
			s.file.ReadByte()
			text, err := s.word(nil)
			if err != nil {
				return Object{}, err
			}
			return s.in.lookup(Name(text)) // The scanner replaces such a name with its value.
		}
		text, err := s.word(nil)
		return Literal(Name(text)), err
	}
	text, err := s.word([]byte{c})
	if err != nil {
		return Object{}, err
	}
	if o, ok := parseNumber(text); ok {
		return o, nil
	}
	return Object{Name(text), true}, nil
}

// errEndOfProcedure is the result of the character "}".
var errEndOfProcedure = Error("the end of a procedure")

// word reads the characters until a space or a delimiter. It also removes one space after the word, because data can follow.
//
// Parameters:
//   - text: the start of the word.
func (s *scanner) word(text []byte) (string, error) {
	for {
		c, err := s.file.Peek()
		if err == io.EOF {
			return string(text), nil
		}
		if err != nil {
			return "", err
		}
		if isDelimiter(c) {
			return string(text), nil
		}
		s.file.ReadByte()
		if isSpace(c) {
			if next, err := s.file.Peek(); c == '\r' && err == nil && next == '\n' {
				s.file.ReadByte()
			}
			return string(text), nil
		}
		if text = append(text, c); len(text) > maxString {
			return "", ErrLimitCheck
		}
	}
}

// procedure reads the objects until the character "}".
func (s *scanner) procedure() (Object, error) {
	if s.depth++; s.depth > maxNesting {
		return Object{}, ErrLimitCheck
	}
	defer func() { s.depth-- }()
	list := Array{}
	for {
		switch o, err := s.next(); {
		case err == errEndOfProcedure:
			return Object{list, true}, nil
		case err == io.EOF:
			return Object{}, ErrSyntax
		case err != nil:
			return Object{}, err
		default:
			if err := s.in.Use(objectSize); err != nil {
				return Object{}, err
			}
			list = append(list, o)
		}
	}
}

// encoded reads a string with hexadecimal digits or with the method ASCII 85.
//
// Parameters:
//   - r: the decoder.
func (s *scanner) encoded(r io.Reader) (Object, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxString+1))
	switch {
	case err != nil:
		return Object{}, ErrSyntax
	case len(data) > maxString:
		return Object{}, ErrLimitCheck
	}
	return Literal(String(data)), s.in.Use(len(data))
}

// string reads a string until its last parenthesis.
func (s *scanner) string() (Object, error) {
	text := String{}
	for depth := 1; ; {
		c, err := s.file.ReadByte()
		if err != nil {
			return Object{}, ErrSyntax
		}
		switch c {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return Literal(text), s.in.Use(len(text))
			}
		case '\r':
			s.skipLineFeed()
			c = '\n'
		case '\\':
			var ok bool
			if c, ok, err = s.escape(); err != nil {
				return Object{}, ErrSyntax
			} else if !ok {
				continue
			}
		}
		if text = append(text, c); len(text) > maxString {
			return Object{}, ErrLimitCheck
		}
	}
}

// skipLineFeed removes the second character of a line end.
func (s *scanner) skipLineFeed() {
	if c, err := s.file.Peek(); err == nil && c == '\n' {
		s.file.ReadByte()
	}
}

// escape reads the characters after a backslash in a string. If ok is false, they have no result.
func (s *scanner) escape() (c byte, ok bool, err error) {
	if c, err = s.file.ReadByte(); err != nil {
		return 0, false, err
	}
	if i := strings.IndexByte("nrtbf", c); i >= 0 {
		return "\n\r\t\b\f"[i], true, nil
	}
	switch {
	case c == '\r':
		s.skipLineFeed()
		return 0, false, nil
	case c == '\n':
		return 0, false, nil
	case c < '0' || c > '7':
		return c, true, nil
	}
	v := c - '0'
	for range 2 { // An octal number has a maximum of three digits.
		next, err := s.file.Peek()
		if err != nil || next < '0' || next > '7' {
			break
		}
		s.file.ReadByte()
		v = v<<3 | (next - '0')
	}
	return v, true, nil
}

// parseNumber reads a number, also with a base such as in "16#FF".
func parseNumber(text string) (o Object, ok bool) {
	if text == "" || text[0] != '+' && text[0] != '-' && text[0] != '.' && (text[0] < '0' || text[0] > '9') {
		return Object{}, false
	}
	if v, err := strconv.ParseInt(text, 10, 64); err == nil && v == int64(int32(v)) {
		return Literal(int(v)), true
	}
	if base, digits, found := strings.Cut(text, "#"); found {
		b, err := strconv.ParseUint(base, 10, 8)
		if err != nil || b < 2 || b > 36 || strings.HasPrefix(digits, "+") {
			return Object{}, false
		}
		v, err := strconv.ParseUint(digits, int(b), 32)
		return Literal(int(int32(v))), err == nil
	}
	if strings.ContainsAny(text, "xXpPiInN_") { // Go permits more forms of a number than PostScript.
		return Object{}, false
	}
	v, err := strconv.ParseFloat(text, 32)
	if err != nil && !math.IsInf(v, 0) {
		return Object{}, false
	}
	if math.IsInf(v, 0) {
		return Object{}, false
	}
	return Literal(float32(v)), true
}
