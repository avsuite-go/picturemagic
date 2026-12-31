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

package xps

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
)

// These are the limits for the XML text of a part.
const (
	maxNodes = 1 << 23
	maxDepth = 200
)

// node is an element of an XML text.
type node struct {
	name     string // The name without its namespace.
	values   map[string]string
	children []*node
}

// parse reads an XML text.
func parse(data []byte) (*node, error) {
	d := xml.NewDecoder(bytes.NewReader(decodeText(data)))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil } // The text is already in UTF-8.
	root := &node{}
	stack := []*node{root}
	for count := 0; ; {
		token, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			if count++; count > maxNodes || len(stack) > maxDepth {
				return nil, ErrSize
			}
			n := &node{name: t.Name.Local}
			if len(t.Attr) > 0 {
				n.values = make(map[string]string, len(t.Attr))
			}
			for _, a := range t.Attr {
				n.values[a.Name.Local] = a.Value
			}
			top := stack[len(stack)-1]
			top.children = append(top.children, n)
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) == 1 || stack[len(stack)-1].name != t.Name.Local {
				return nil, errors.New("the elements do not have a correct order")
			}
			stack = stack[:len(stack)-1]
		}
	}
	if len(root.children) == 0 || len(stack) > 1 {
		return nil, io.ErrUnexpectedEOF
	}
	n := root.children[0]
	n.selectAlternatives()
	return n, nil
}

// decodeText returns a text in UTF-8. An XPS file can also contain UTF-16.
func decodeText(data []byte) []byte {
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		order = binary.LittleEndian
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		order = binary.BigEndian
	default:
		return bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	}
	units := make([]uint16, len(data)/2-1)
	for i := range units {
		units[i] = order.Uint16(data[2*i+2:])
	}
	return []byte(string(utf16.Decode(units)))
}

// selectAlternatives replaces each element "AlternateContent" with the elements for programs that know only the standard.
func (n *node) selectAlternatives() {
	var list []*node
	changed := false
	for _, c := range n.children {
		c.selectAlternatives()
		if c.name != "AlternateContent" {
			list = append(list, c)
			continue
		}
		changed = true
		if fallback := c.child("Fallback"); fallback != nil {
			list = append(list, fallback.children...)
		} else if choice := c.child("Choice"); choice != nil {
			list = append(list, choice.children...)
		}
	}
	if changed {
		n.children = list
	}
}

// child returns the first child with a name, or nil.
func (n *node) child(name string) *node {
	for _, c := range n.children {
		if c.name == name {
			return c
		}
	}
	return nil
}

// find returns the children with a name.
func (n *node) find(name string) []*node {
	var list []*node
	for _, c := range n.children {
		if c.name == name {
			list = append(list, c)
		}
	}
	return list
}

// number returns a value that is a number.
//
// Parameters:
//   - name: the name of the value.
//   - usual: the result if the value is missing or not correct.
func (n *node) number(name string, usual float64) float64 {
	if v, err := strconv.ParseFloat(strings.TrimSpace(n.values[name]), 64); err == nil && v-v == 0 {
		return v
	}
	return usual
}

// numbers returns a value that is a list of numbers, or nil if one of them is not correct.
//
// Parameters:
//   - text: the list. Commas and spaces divide the numbers.
func numbers(text string) []float64 {
	var list []float64
	for word := range strings.FieldsFuncSeq(text, isDivider) {
		v, err := strconv.ParseFloat(word, 64)
		if err != nil || v-v != 0 {
			return nil
		}
		list = append(list, v)
	}
	return list
}

// isDivider tells if a character is between two numbers.
func isDivider(c rune) bool { return c == ',' || c == ' ' || c == '\t' || c == '\n' || c == '\r' }
