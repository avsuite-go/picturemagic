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

package ifd

import (
	"cmp"
	"encoding/binary"
	"errors"
	"math"
	"slices"
)

// Writer makes a TIFF file in memory.
type Writer struct {
	layout
	Data []byte
	link int // The position of the offset for the next directory.
}

// NewWriter returns a writer that has only the header of a file.
//
// Parameters:
//   - bigEndian: the first byte of a number has the high bits.
//   - big: writes a BigTIFF file.
func NewWriter(bigEndian, big bool) *Writer {
	w := &Writer{layout: layout{order: binary.LittleEndian, big: big}}
	mark := "II"
	if bigEndian {
		w.order, mark = binary.BigEndian, "MM"
	}
	w.Data = append(w.Data, mark...)
	if big {
		w.short(43)
		w.short(8)
		w.short(0)
	} else {
		w.short(42)
	}
	w.link = len(w.Data)
	w.offset(0)
	return w
}

// short writes an integer with 16 bits.
func (w *Writer) short(v uint16) { w.Data = append(w.Data, w.number(uint64(v), 2)...) }

// offset writes an offset.
func (w *Writer) offset(v uint64) { w.Data = append(w.Data, w.number(v, w.offsetSize())...) }

// number returns the bytes of an integer.
//
// Parameters:
//   - v: the integer.
//   - size: the number of bytes, which is 1, 2, 4 or 8.
func (l layout) number(v uint64, size int) []byte {
	b := make([]byte, 8)
	switch size {
	case 1:
		b[0] = byte(v)
	case 2:
		l.order.PutUint16(b, uint16(v))
	case 4:
		l.order.PutUint32(b, uint32(v))
	default:
		l.order.PutUint64(b, v)
	}
	return b[:size]
}

// Append writes bytes at an even position, and returns this position.
func (w *Writer) Append(data []byte) uint64 {
	if len(w.Data)%2 != 0 {
		w.Data = append(w.Data, 0)
	}
	offset := len(w.Data)
	w.Data = append(w.Data, data...)
	return uint64(offset)
}

// Set adds a tag to a directory, or replaces it.
//
// Parameters:
//   - id: the number of the tag.
//   - kind: the type of the values.
//   - count: the number of values.
//   - data: the bytes of the values.
func (d *Directory) Set(id uint16, kind Type, count int, data []byte) {
	t := Tag{ID: id, Type: kind, Count: count, Data: data}
	if i := slices.IndexFunc(d.Tags, func(o Tag) bool { return o.ID == id }); i >= 0 {
		d.Tags[i] = t
		return
	}
	d.Tags = append(d.Tags, t)
}

// SetIntegers adds a tag with integers.
//
// Parameters:
//   - d: the directory.
//   - id: the number of the tag.
//   - kind: the type of the values, such as [Short].
//   - values: the integers.
func (w *Writer) SetIntegers(d *Directory, id uint16, kind Type, values ...uint64) {
	var data []byte
	for _, v := range values {
		data = append(data, w.number(v, kind.Size())...)
	}
	d.Set(id, kind, len(values), data)
}

// SetSize adds a tag with one integer. The type is [Short] if this is sufficient, and [Long] for larger integers.
//
// Parameters:
//   - d: the directory.
//   - id: the number of the tag.
//   - value: the integer.
func (w *Writer) SetSize(d *Directory, id uint16, value int) {
	kind := Short
	if value > math.MaxUint16 {
		kind = Long
	}
	w.SetIntegers(d, id, kind, uint64(value))
}

// SetOffsets adds a tag with the positions or the lengths of data. The type is [Long], or [Long8] in a BigTIFF file.
func (w *Writer) SetOffsets(d *Directory, id uint16, values []uint64) {
	kind := Long
	if w.big {
		kind = Long8
	}
	w.SetIntegers(d, id, kind, values...)
}

// SetRationals adds a tag with positive quotients.
func (w *Writer) SetRationals(d *Directory, id uint16, values ...float64) {
	var data []byte
	for _, v := range values {
		a, b := quotient(v)
		data = append(append(data, w.number(uint64(a), 4)...), w.number(uint64(b), 4)...)
	}
	d.Set(id, Rational, len(values), data)
}

// SetReals adds a tag with floating-point numbers.
//
// Parameters:
//   - d: the directory.
//   - id: the number of the tag.
//   - kind: [Float] or [Double].
//   - values: the numbers.
func (w *Writer) SetReals(d *Directory, id uint16, kind Type, values ...float64) {
	var data []byte
	for _, v := range values {
		bits := math.Float64bits(v)
		if kind == Float {
			bits = uint64(math.Float32bits(float32(v)))
		}
		data = append(data, w.number(bits, kind.Size())...)
	}
	d.Set(id, kind, len(values), data)
}

// SetText adds a tag with a text. The file contains a zero after the text.
func (d *Directory) SetText(id uint16, text string) {
	d.Set(id, ASCII, len(text)+1, append([]byte(text), 0))
}

// Finish writes a directory, and connects it to the previous one.
func (w *Writer) Finish(d *Directory) error {
	slices.SortFunc(d.Tags, func(a, b Tag) int { return cmp.Compare(a.ID, b.ID) })
	size := w.offsetSize()
	var body []byte
	for _, t := range d.Tags {
		body = append(body, w.number(uint64(t.ID), 2)...)
		body = append(body, w.number(uint64(t.Type), 2)...)
		body = append(body, w.number(uint64(t.Count), size)...)
		value := t.Data
		if len(value) > size {
			value = w.number(w.Append(value), size)
		}
		body = append(body, value...)
		body = append(body, make([]byte, size-len(value))...)
	}
	start := w.Append(nil)
	copy(w.Data[w.link:], w.number(start, size))
	if w.big {
		w.Data = append(w.Data, w.number(uint64(len(d.Tags)), 8)...)
	} else {
		w.short(uint16(len(d.Tags)))
	}
	w.Data = append(w.Data, body...)
	w.link = len(w.Data)
	w.offset(0)
	if !w.big && len(w.Data) > math.MaxUint32 {
		return errors.New("the file has more than 4 GB, thus it must be a TIFF64 file")
	}
	return nil
}

// quotient returns two integers whose quotient is near a positive number. It uses a continued fraction.
func quotient(v float64) (a, b uint32) {
	if !(v > 0) { // This includes NaN.
		return 0, 1
	}
	if v >= math.MaxUint32 {
		return math.MaxUint32, 1
	}
	a0, b0, a1, b1 := 0., 1., 1., 0.
	for x := v; ; {
		whole := math.Floor(x)
		a2, b2 := whole*a1+a0, whole*b1+b0
		if a2 > math.MaxUint32 || b2 > math.MaxUint32 {
			break
		}
		a0, b0, a1, b1 = a1, b1, a2, b2
		if part := x - whole; float32(a1/b1) != float32(v) && part > 0 {
			x = 1 / part
			continue
		}
		break
	}
	if b1 == 0 {
		return 0, 1
	}
	return uint32(a1), uint32(b1)
}
