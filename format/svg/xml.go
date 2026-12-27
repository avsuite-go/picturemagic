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

package svg

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/avsuite-go/picturemagic/format"
)

// attribute is a name with a value, such as fill="red". The name can have a prefix, such as "xlink:href".
type attribute struct{ name, value string }

// handler gets the parts of an XML text.
type handler interface {
	// encoding gets the name of the character set from the XML declaration.
	encoding(name string)
	// start gets the start of an element.
	start(name string, attributes []attribute) error
	// end gets the end of an element.
	end(name string) error
	// characters gets a text in an element.
	characters(text string)
	// remark gets a comment.
	remark(text string)
}

// maxDepth is the largest number of elements that contain each other.
const maxDepth = 600

var (
	encodings = regexp.MustCompile(`encoding\s*=\s*["']([^"']*)["']`)
	entities  = regexp.MustCompile(`<!ENTITY\s+([\pL_:][\pL\pN_:.-]*)\s+("[^"]*"|'[^']*')\s*>`)
	reference = regexp.MustCompile(`&(?:[\pL_:][\pL\pN_:.-]*|#[0-9]+|#x[0-9a-fA-F]+);`)
	usual     = regexp.MustCompile(`^&(?:amp|lt|gt|quot|apos|#.*);$`)
)

// parse reads an XML text and gives its parts to a handler.
//
// Parameters:
//   - data: the text.
//   - h: the handler.
func parse(data []byte, h handler) error {
	data = fromUTF16(data)
	d := xml.NewDecoder(bytes.NewReader(data))
	d.CharsetReader = charset
	d.Entity = map[string]string{}
	var open []string // The names of the elements that are not closed.
	root := false
	for {
		t, err := d.RawToken()
		if err == io.EOF {
			if !root || len(open) > 0 {
				return fmt.Errorf("the document is not complete: %w", ErrXML)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrXML, err)
		}
		switch t := t.(type) {
		case xml.ProcInst:
			if m := encodings.FindSubmatch(t.Inst); t.Target == "xml" && m != nil {
				h.encoding(string(m[1]))
			}
		case xml.Directive:
			if err := declare(d.Entity, string(t), data); err != nil {
				return err
			}
		case xml.Comment:
			h.remark(string(t))
		case xml.CharData:
			if len(open) > 0 {
				h.characters(string(t))
			} else if len(bytes.TrimSpace(t)) > 0 && !bytes.Equal(t, []byte("\ufeff")) {
				return fmt.Errorf("a text is outside of the elements: %w", ErrXML)
			}
		case xml.StartElement:
			if len(open) == maxDepth {
				return ErrNested
			}
			if root && len(open) == 0 {
				return fmt.Errorf("there is a second document: %w", ErrXML)
			}
			root = true
			open = append(open, full(t.Name))
			list := make([]attribute, len(t.Attr))
			for i, a := range t.Attr {
				list[i] = attribute{full(a.Name), a.Value}
				if slices.ContainsFunc(list[:i], func(b attribute) bool { return b.name == list[i].name }) {
					return fmt.Errorf("the attribute %q occurs two times: %w", list[i].name, ErrXML)
				}
			}
			if err := h.start(full(t.Name), list); err != nil {
				return err
			}
		case xml.EndElement:
			name := full(t.Name)
			if len(open) == 0 || open[len(open)-1] != name {
				return fmt.Errorf("the end of %q is not at its correct position: %w", name, ErrXML)
			}
			open = open[:len(open)-1]
			if err := h.end(name); err != nil {
				return err
			}
		}
	}
}

// full returns a name with its prefix.
func full(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}

// declare adds the entities of a document type. An entity is a name for a text, such as "&title;". An entity can contain other entities,
// thus a short file can give a very long text. The function returns [format.ErrLimit] in this case.
//
// Parameters:
//   - known: the entities.
//   - text: the document type.
//   - data: the full file.
func declare(known map[string]string, text string, data []byte) error {
	const limit = 1 << 24
	total := 0
	for _, m := range entities.FindAllStringSubmatch(text, -1) {
		if _, found := known[m[1]]; found { // The first declaration has priority.
			continue
		}
		length := 0
		value := reference.ReplaceAllStringFunc(m[2][1:len(m[2])-1], func(name string) string {
			v, found := known[name[1:len(name)-1]]
			switch {
			case usual.MatchString(name): // The names that each XML file has, and numbers of characters.
				v = html.UnescapeString(name)
			case !found:
				return name
			}
			if length += len(v); length > limit {
				return ""
			}
			return v
		})
		known[m[1]] = value
		total += length + len(value)*bytes.Count(data, []byte("&"+m[1]+";"))
		if length > limit || total > limit || len(known) > 1<<12 {
			return format.ErrLimit
		}
	}
	return nil
}

// fromUTF16 changes a text with 16 bits for each character to UTF-8. The text must start with a byte order mark. The function does not
// change other texts.
func fromUTF16(data []byte) []byte {
	if len(data) < 2 || (data[0] != 0xff || data[1] != 0xfe) && (data[0] != 0xfe || data[1] != 0xff) {
		return data
	}
	low := int(data[0] & 1) // The first byte has the low bits if the mark starts with 0xFF.
	units := make([]uint16, len(data)/2-1)
	for i := range units {
		pair := data[2*i+2:]
		units[i] = uint16(pair[1-low]) | uint16(pair[low])<<8
	}
	return []byte(string(utf16.Decode(units)))
}

// windows1252 has the characters 0x80 to 0x9F of the character set with this name. The other characters are the same as in Latin 1.
const windows1252 = "€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ"

// charset returns a reader that changes a character set to UTF-8.
//
// Parameters:
//   - name: the name of the character set.
//   - r: the text.
func charset(name string, r io.Reader) (io.Reader, error) {
	name = strings.ToLower(name)
	switch name {
	case "utf-8", "utf8", "us-ascii", "ascii", "utf-16", "utf-16le", "utf-16be":
		return r, nil // Refer to fromUTF16.
	case "iso-8859-1", "latin1", "windows-1252", "cp1252":
	default:
		return nil, fmt.Errorf("the character set %q is not known", name)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	upper := []rune(windows1252)
	var b strings.Builder
	for _, c := range data {
		if c >= 0x80 && c < 0xa0 && strings.HasSuffix(name, "1252") {
			b.WriteRune(upper[c-0x80])
		} else {
			b.WriteRune(rune(c))
		}
	}
	return strings.NewReader(b.String()), nil
}
