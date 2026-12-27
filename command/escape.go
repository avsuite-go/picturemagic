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

// Changed: ported to Go from InterpretImageProperties in MagickCore/property.c in ImageMagick 7.1.2-39.

package command

import (
	"fmt"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/internal/glob"
	"github.com/avsuite-go/picturemagic/metadata"
	"github.com/avsuite-go/picturemagic/profile"
	"github.com/avsuite-go/picturemagic/raster"
)

// Expand replaces the percent escapes in a text, such as "%w" for the width or "%[colorspace]" for the color space. The text
// "@FILE" gives the contents of a file without changes. An escape that is not known gives a warning and no text.
//
// Parameters:
//   - p: the image for the escapes, or nil.
//   - text: the text of the user.
func (s *Session) Expand(p *Picture, text string) (string, error) {
	if !strings.ContainsAny(text, `%\&@`) && strings.TrimSpace(text) != "" {
		return strings.TrimLeft(text, " \t\r\n\v\f"), nil
	}
	text = strings.TrimLeft(text, " \t\r\n\v\f")
	if name, found := strings.CutPrefix(text, "@"); found && exists(name) {
		data, err := s.ReadList(name)
		return string(data), err
	}
	var b strings.Builder
	digit := false // The character before is a number, thus "50%" is not an escape.
	for i := 0; i < len(text); i++ {
		c, rest := text[i], text[i+1:]
		afterDigit := digit
		digit = c >= '0' && c <= '9'
		switch {
		case c == '\\':
			n, value := backslash(rest)
			b.WriteString(value)
			i += n
			digit = value != "" && value[0] >= '0' && value[0] <= '9'
		case c == '&':
			n, value := entity(text[i:])
			b.WriteString(value)
			i += n - 1
		case c != '%':
			b.WriteByte(c)
		case rest == "" || rest[0] == '\'' || rest[0] == '"':
			b.WriteByte('%')
		case rest[0] == '%':
			b.WriteByte('%')
			i++
		case rest[0] != '[':
			if afterDigit {
				b.WriteByte('%')
				continue
			}
			value, found := s.letter(p, rest[0])
			if !found {
				s.Warn(fmt.Errorf("unknown image property \"%%%c\"", rest[0]))
			}
			b.WriteString(value)
			i++
			digit = rest[0] >= '0' && rest[0] <= '9'
		default:
			name, closed := bracket(rest[1:])
			if !closed {
				return "", fmt.Errorf("unbalanced braces \"%%[%s\"", name)
			}
			value, found := s.named(p, name)
			if !found {
				s.Warn(fmt.Errorf("unknown image property \"%%[%s]\"", name))
			}
			b.WriteString(value)
			i += len(name) + 2
		}
	}
	return b.String(), nil
}

// backslash returns the text for the characters after a backslash, and the number of these characters.
func backslash(rest string) (n int, value string) {
	switch {
	case rest == "":
		return 0, ""
	case rest[0] == 'r':
		return 1, "\r"
	case rest[0] == 'n':
		return 1, "\n"
	case strings.HasPrefix(rest, "\r\n"):
		return 2, ""
	case rest[0] == '\r' || rest[0] == '\n':
		return 1, "" // A backslash at the end of a line continues the line.
	}
	return 1, rest[:1]
}

// entity returns the character for a name such as "&lt;", and the length of the name.
func entity(text string) (n int, value string) {
	for name, value := range map[string]string{"&lt;": "<", "&gt;": ">", "&amp;": "&"} {
		if _, found := cutPrefix(text, name); found {
			return len(name), value
		}
	}
	return 1, "&"
}

// bracket returns the text before the bracket "]" that closes an escape. The second result is false if there is no such bracket.
func bracket(text string) (string, bool) {
	depth := 1
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '[':
			depth++
		case ']':
			if depth--; depth == 0 {
				return text[:i], true
			}
		}
	}
	return text, false
}

// named returns the value for the escape "%[NAME]". The second result tells if the name is known.
//
// Parameters:
//   - p: the image, or nil.
//   - name: the name. The prefixes "option:", "artifact:" and "property:" select one of the tables.
func (s *Session) named(p *Picture, name string) (string, bool) {
	if name == "" {
		return "", false
	}
	var properties, artifacts raster.Properties
	if p != nil {
		properties, artifacts = p.Properties, p.Artifacts
	}
	for prefix, table := range map[string]*raster.Properties{"option:": &s.Settings.Properties, "artifact:": &artifacts,
		"property:": &properties} {
		if key, found := cutPrefix(name, prefix); found {
			value, known := lookUp(table, key)
			if !known && prefix == "artifact:" {
				return s.Settings.Get(key) // The settings are the usual values of the artifacts.
			}
			return value, known
		}
	}
	if v, found := s.calculate(p, name); found {
		return v, true
	}
	if _, found := cutPrefix(name, "icc:"); found && p != nil {
		texts := profile.Texts(&p.Metadata)
		for key, value := range properties.All { // The properties of the image have priority.
			texts.Set(key, value)
		}
		return lookUp(&texts, name)
	}
	if p != nil {
		if v, found := metadata.Property(&p.Metadata, name); found {
			return v, true
		}
	}
	if isGlob(name) {
		return lookUp(&properties, name)
	}
	if v, found := s.property(p, name); found {
		return v, true
	}
	if v, found := artifacts.Get(name); found {
		return v, true
	}
	return s.Settings.Get(name)
}

// lookUp returns a value of a table. For a pattern such as "png:*", the result has one line "NAME=VALUE" for each value.
//
// Parameters:
//   - table: the values.
//   - name: the name or the pattern.
func lookUp(table *raster.Properties, name string) (string, bool) {
	if !isGlob(name) {
		return table.Get(name)
	}
	var lines []string
	for key, value := range table.All {
		if glob.Fold(key, name) {
			lines = append(lines, key+"="+value+"\n")
		}
	}
	slices.SortFunc(lines, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return strings.Join(lines, ""), true
}
