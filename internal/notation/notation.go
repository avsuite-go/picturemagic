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

// Changed: ported to Go from coders/json.c and coders/yaml.c in ImageMagick 7.1.2-39.

// Package notation writes names and values as JSON or YAML text. The layout is the same as in the reports of ImageMagick.
package notation

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Value is a part of a report. Each type knows how to write itself in the two notations.
type Value interface {
	// json returns the text for JSON. The level is the number of the groups around the value.
	json(level int) string
	// yaml returns the text for YAML. For the parameter, refer to json.
	yaml(level int) string
}

// indent returns the space at the start of a line.
func indent(level int) string { return strings.Repeat("  ", level) }

// null is the text for a value that is missing.
const null = "null"

// Text is a text from a user or a file. An empty text is null.
type Text string

// escapes has the letters that are after a backslash, for the characters that have a short escape in the two notations.
var escapes = map[rune]string{'"': `\"`, '\\': `\\`, '\b': `\b`, '\f': `\f`, '\n': `\n`, '\r': `\r`, '\t': `\t`}

// quote returns a text between quotation marks. The function change returns the text for a character that has no short escape.
//
// Parameters:
//   - text: the text.
//   - change: a function for a character and its number of bytes.
func quote(text string, change func(c rune, size int) (string, bool)) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(text); {
		c, size := utf8.DecodeRuneInString(text[i:])
		if escape, found := escapes[c]; found {
			b.WriteString(escape)
		} else if escape, found := change(c, size); found {
			b.WriteString(escape)
		} else {
			b.WriteString(text[i : i+size])
		}
		i += size
	}
	b.WriteByte('"')
	return b.String()
}

// control returns the escape for a control character.
func control(c rune) (string, bool) { return fmt.Sprintf(`\u%04X`, c), c < ' ' }

func (t Text) json(int) string {
	if t == "" {
		return null
	}
	return quote(string(t), func(c rune, size int) (string, bool) {
		if c == utf8.RuneError && size == 1 {
			return `\uFFFD`, true // The byte is not correct UTF-8.
		}
		return control(c)
	})
}

func (t Text) yaml(int) string {
	switch {
	case t == "":
		return null
	case t.special():
		return quote(string(t), func(c rune, _ int) (string, bool) { return control(c) })
	}
	return string(t)
}

// special tells if the text has a character with a special function in YAML.
func (t Text) special() bool {
	isSpecial := func(c rune) bool { return c < ' ' || strings.ContainsRune(`:#"\,[]{}`, c) }
	return t[0] == ' ' || t[len(t)-1] == ' ' || strings.IndexByte("?|>!&*%@`'\"#,[]{}~", t[0]) >= 0 || t == "-" ||
		strings.HasPrefix(string(t), "- ") || strings.ContainsFunc(string(t), isSpecial)
}

// Word is a text that never needs an escape, such as "10x100".
type Word string

func (w Word) json(int) string { return `"` + string(w) + `"` }
func (w Word) yaml(int) string { return string(w) }

// Plain is a number or a logical value.
type Plain string

func (p Plain) json(int) string {
	switch strings.TrimPrefix(string(p), "-") {
	case "nan", "inf":
		return null // JSON has no text for these.
	}
	return string(p)
}
func (p Plain) yaml(int) string { return string(p) }

// Int returns the value for an integer.
func Int(v int) Plain { return Plain(fmt.Sprint(v)) }

// Color is a color with hexadecimal digits.
type Color string

func (c Color) json(int) string { return `"` + string(c) + `"` }
func (c Color) yaml(int) string { return "'" + string(c) + "'" }

// Colors is a palette.
type Colors []Color

// colorsInLine is the number of the colors in a line of JSON.
const colorsInLine = 5

func (l Colors) json(level int) string {
	line := "\n" + indent(level+1)
	text := "[" + line
	for i, c := range l {
		text += c.json(0)
		if i+1 < len(l) {
			text += ","
		}
		if (i+1)%colorsInLine == 0 {
			text += line
		}
	}
	return text + "\n" + indent(level) + "]"
}

func (l Colors) yaml(level int) string {
	line := "\n" + indent(level+1)
	text := line
	for _, c := range l {
		text += "- " + c.yaml(0) + line
	}
	return text + "\n" + indent(level)
}

// join returns the texts of some values in one line.
//
// Parameters:
//   - list: the values.
//   - separator: the text between the values.
//   - text: the function that returns the text of a value.
func join[T Value](list []T, separator string, text func(T) string) string {
	parts := make([]string, len(list))
	for i, v := range list {
		parts[i] = text(v)
	}
	return strings.Join(parts, separator)
}

// inYAML returns values as a list in one line for YAML.
func inYAML[T Value](list []T) string {
	return "[" + join(list, ", ", func(v T) string { return v.yaml(0) }) + "]"
}

// Texts is a list of texts.
type Texts []Text

func (l Texts) json(int) string {
	return "[" + join(l, ",", func(t Text) string { return t.json(0) }) + "]"
}
func (l Texts) yaml(int) string { return inYAML(l) }

// Words is a list of words.
type Words []Word

func (l Words) json(int) string {
	return "[ " + join(l, ", ", func(w Word) string { return w.json(0) }) + "]"
}
func (l Words) yaml(int) string { return inYAML(l) }

// Numbers is a list of numbers.
type Numbers []Plain

func (l Numbers) json(int) string {
	return "[" + join(l, ", ", func(p Plain) string { return p.json(0) }) + "]"
}
func (l Numbers) yaml(int) string { return inYAML(l) }

// field is a value with a name. The name is a [Text] or a [Word].
type field struct{ name, value Value }

// Group is a list of values with names.
type Group struct {
	fields []field
	// Loose adds a space to the line after the group in YAML. ImageMagick has it between the groups of channels.
	Loose bool
}

// Add adds a value at the end of the group. The result is the group.
//
// Parameters:
//   - name: the name.
//   - value: the value.
func (g *Group) Add(name string, value Value) *Group { return g.AddTo(Text(name), value) }

// AddTo adds a value with a name that can be a [Word], which gets no quotation marks in YAML. The result is the group.
func (g *Group) AddTo(name, value Value) *Group {
	g.fields = append(g.fields, field{name, value})
	return g
}

// Len returns the number of the values.
func (g *Group) Len() int { return len(g.fields) }

func (g *Group) json(level int) string {
	parts := make([]string, len(g.fields))
	for i, f := range g.fields {
		parts[i] = indent(level+1) + f.name.json(0) + ": " + f.value.json(level+1)
	}
	return "{\n" + strings.Join(parts, ",\n") + "\n" + indent(level) + "}"
}

func (g *Group) yaml(level int) string {
	text := "\n" + g.lines(level) + indent(level)
	if g.Loose {
		text += " "
	}
	return text
}

// lines returns the lines of the values for YAML. For the parameter, refer to [Value].
func (g *Group) lines(level int) string {
	var b strings.Builder
	for _, f := range g.fields {
		b.WriteString(indent(level+1) + f.name.yaml(0) + ": " + f.value.yaml(level+1) + "\n")
	}
	return b.String()
}

// Groups is a list of groups.
type Groups []*Group

func (l Groups) json(level int) string {
	return "[" + join(l, ", ", func(g *Group) string { return g.json(level) }) + "]"
}

func (l Groups) yaml(level int) string {
	return join(l, "", func(g *Group) string {
		text := strings.TrimSuffix(g.lines(level+1), "\n")
		start := indent(level + 2)
		return "\n" + strings.TrimSuffix(start, "  ") + "- " + strings.TrimPrefix(text, start)
	})
}

// JSON returns a list of groups as JSON.
func JSON(list []*Group) string {
	return "[" + join(list, ",\n", func(g *Group) string { return g.json(0) }) + "]"
}

// YAML returns a list of groups as YAML documents. The last value of each group must be a group. As in ImageMagick, there is no line
// at its end.
func YAML(list []*Group) string {
	var b strings.Builder
	for _, g := range list {
		text := g.lines(0)
		b.WriteString("---\n" + strings.TrimSuffix(text, indent(1)+"\n") + "...\n")
	}
	return b.String()
}
