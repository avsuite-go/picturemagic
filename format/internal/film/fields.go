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

// Changed: ported to Go from coders/dpx.c and coders/cin.c in ImageMagick 7.1.2-39.

// Package film has the common parts of the formats for the scanners of films, CIN and DPX: the fields of the header, and the samples
// that fill a part of a word.
package film

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/ctext"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// Field is a part of a header that is a property of the image.
type Field struct {
	At   int    // The number of bytes before the field.
	Name string // The name without the start "dpx:", which is the same for CIN.
	Kind Kind
}

// Kind is the type of a field.
type Kind interface {
	// Text returns the value of a field. The second result is false if the file does not give the value.
	//
	// Parameters:
	//   - data: the header from the start of the field.
	//   - order: the order of the bytes in a number.
	Text(data []byte, order binary.ByteOrder) (string, bool)
	// Put writes the value of a field.
	//
	// Parameters:
	//   - data: the header from the start of the field.
	//   - order: the order of the bytes in a number.
	//   - text: the value. A text without a number gives 0.
	Put(data []byte, order binary.ByteOrder, text string)
}

// prefix is the start of the names of the properties.
const prefix = "dpx:"

// Read sets the properties of an image.
//
// Parameters:
//   - m: the image.
//   - header: the header. The function ignores the fields after its end.
//   - order: the order of the bytes in a number.
//   - fields: the fields.
func Read(m *raster.Image, header []byte, order binary.ByteOrder, fields []Field) {
	for _, f := range fields {
		if f.At < len(header) {
			if text, found := f.Kind.Text(header[f.At:], order); found {
				m.SetProperty(prefix+f.Name, text)
			}
		}
	}
}

// Value returns the special setting with a name, or else the property. The second result is false if there is no value.
//
// Parameters:
//   - m: the image.
//   - o: the options.
//   - name: the name without the start "dpx:".
func Value(m *raster.Image, o *format.EncodeOptions, name string) (string, bool) {
	if text, found := o.Defines.Get(prefix + name); found {
		return text, true
	}
	return m.Properties.Get(prefix + name)
}

// Write writes the properties of an image to a header. It does not change a field whose property is not there.
//
// Parameters:
//   - header: the header.
//   - order: the order of the bytes in a number.
//   - fields: the fields.
//   - m: the image.
//   - o: the options. A special setting has priority over the property with the same name.
func Write(header []byte, order binary.ByteOrder, fields []Field, m *raster.Image, o *format.EncodeOptions) {
	for _, f := range fields {
		if text, found := Value(m, o, f.Name); found {
			f.Kind.Put(header[f.At:], order, text)
		}
	}
}

// Text is a text with a fixed size. The byte 0 ends a shorter text.
type Text struct {
	Size   int
	Limit  int  // The largest number of characters that the reader uses.
	Always bool // An empty text is also a value.
}

// Text returns the characters before the first byte 0.
func (t Text) Text(data []byte, _ binary.ByteOrder) (string, bool) {
	text := ctext.String(data[:t.Limit])
	return text, t.Always || text != ""
}

// Put writes the text and a byte 0. It does not change the subsequent bytes, as in ImageMagick.
func (t Text) Put(data []byte, _ binary.ByteOrder, text string) {
	data[copy(data[:t.Size-1], ctext.String([]byte(text)))] = 0
}

// Integer is a number with 1 or 4 bytes.
type Integer struct {
	Size    int
	Signed  bool
	Unknown int64 // The number that tells that there is no value.
}

// Text returns the decimal digits of the number.
func (n Integer) Text(data []byte, order binary.ByteOrder) (string, bool) {
	var v int64
	switch {
	case n.Size == 1 && n.Signed:
		v = int64(int8(data[0]))
	case n.Size == 1:
		v = int64(data[0])
	case n.Signed:
		v = int64(int32(order.Uint32(data)))
	default:
		v = int64(order.Uint32(data))
	}
	return strconv.FormatInt(v, 10), v != n.Unknown
}

// Put writes the low bits of the number. A large field without a sign gets 0 for a negative number.
func (n Integer) Put(data []byte, order binary.ByteOrder, text string) {
	v := ctext.Integer(text)
	switch {
	case n.Size == 1:
		data[0] = byte(v)
	case n.Signed || v > 0:
		order.PutUint32(data, uint32(v))
	default:
		order.PutUint32(data, 0)
	}
}

// Float is a floating-point number with 32 bits.
type Float struct {
	Known func(v float32) bool // Tells if the number is a value.
}

// Text returns the number with six digits.
func (f Float) Text(data []byte, order binary.ByteOrder) (string, bool) {
	v := math.Float32frombits(order.Uint32(data))
	return number.Format(float64(v), 6), f.Known(v)
}

// Put writes the number.
func (f Float) Put(data []byte, order binary.ByteOrder, text string) {
	v, _ := number.Parse(text)
	order.PutUint32(data, math.Float32bits(float32(v)))
}

// TimeCode is a number whose eight hexadecimal digits are hours, minutes, seconds and frames, such as "01:02:03:04".
type TimeCode struct{}

// Text returns the digits. There is a colon after each pair.
func (TimeCode) Text(data []byte, order binary.ByteOrder) (string, bool) {
	v := order.Uint32(data)
	return fmt.Sprintf("%02x:%02x:%02x:%02x", v>>24, v>>16&0xff, v>>8&0xff, v&0xff), true
}

// Put writes the first eight digits. It ignores the other characters.
func (TimeCode) Put(data []byte, order binary.ByteOrder, text string) {
	const (
		longest = 11 // The number of characters that have an effect.
		digits  = "0123456789abcdef"
	)
	value, shift := uint32(0), 28
	for _, c := range []byte(strings.ToLower(text[:min(len(text), longest)])) {
		if digit := strings.IndexByte(digits, c); digit >= 0 && shift >= 0 {
			value |= uint32(digit) << shift
			shift -= 4
		}
	}
	order.PutUint32(data, value)
}
