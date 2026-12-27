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

// Package jbig reads and writes the data of the method JBIG for black and white images. The data can have several resolutions: each
// one adds only the difference to the image with half of the resolution.
//
// The code comes from the recommendation ITU-T T.82. It contains no code from other programs.
package jbig

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// These are the values of [Header.Options].
const (
	optionTwoRows   = 0x40 // The contexts of the lowest resolution use the current row and one previous row, and not two.
	optionNewHeight = 0x20 // A marker can make the image shorter.
	optionTypical   = 0x10 // A pair of rows can have a mark that most of its pixels are as in the image with half of the resolution.
	optionEqualRows = 0x08 // A row of the lowest resolution can have a mark that it is equal to the previous one.
	optionCertain   = 0x04 // The data do not have the pixels that are certain from the image with half of the resolution.
	optionOwnTable  = 0x02 // The predictions for certain pixels are not the usual ones.
	optionLastTable = 0x01 // The predictions are those of the previous file.

	optionTables = optionCertain | optionOwnTable | optionLastTable
)

// These are the values of [Header.Order]. They select the order of the loops for the planes, the resolutions, and the stripes.
const (
	orderHighFirst  = 0x08 // The data start with the highest resolution.
	orderStripes    = 0x04
	orderInterleave = 0x02
	orderMiddle     = 0x01
)

// loops has the order of the loops for the three low bits of [Header.Order]. The letters are for the planes, the layers of resolution, and the
// stripes. The first letter is the outer loop.
var loops = [8]string{0: "pls", orderInterleave: "lps", orderInterleave | orderMiddle: "lsp", orderStripes: "spl",
	orderStripes | orderMiddle: "psl", orderStripes | orderInterleave: "slp"}

// These are the markers after the byte 0xff.
const (
	markerStuffed   = 0x00 // The byte 0xff is a part of the compressed data.
	markerEnd       = 0x02 // The end of a stripe.
	markerEndReset  = 0x03 // The end of a stripe. The next stripe does not use data from this one.
	markerHeight    = 0x05
	markerMovePixel = 0x06
	markerComment   = 0x07
)

// HeaderSize is the number of bytes of a header.
const HeaderSize = 20

// Header is the start of the data.
type Header struct {
	FirstLayer, LastLayer uint8 // The numbers of the lowest and of the highest resolution.
	Planes                uint8 // The number of bits of a pixel.
	Fill                  uint8
	Width, Height         uint32
	StripeRows            uint32 // The number of rows of a stripe in the lowest resolution.
	MaxX, MaxY            uint8  // The maximum distance of the adaptive pixel.
	Order, Options        uint8

	limit   uint32       // The height at the start of the data.
	certain *predictions // The predictions of the file, or nil for the usual ones.
}

// ParseHeader reads the header. The second result has the remaining data.
//
// Parameters:
//   - src: the data.
func ParseHeader(src []byte) (*Header, []byte, error) {
	h := &Header{}
	if len(src) < HeaderSize {
		return nil, nil, errShort
	}
	h.FirstLayer, h.LastLayer, h.Planes, h.Fill = src[0], src[1], src[2], src[3]
	h.Width, h.Height, h.StripeRows = order.Uint32(src[4:]), order.Uint32(src[8:]), order.Uint32(src[12:])
	h.MaxX, h.MaxY, h.Order, h.Options = src[16], src[17], src[18], src[19]
	h.limit = h.Height
	src = src[HeaderSize:]
	if h.Planes == 0 || h.Width == 0 || h.Height == 0 || h.StripeRows == 0 || h.FirstLayer > h.LastLayer || h.MaxX >= margin ||
		h.Order > 0xf || loops[h.Order&7] == "" {
		return nil, nil, corrupt("the header")
	}
	if h.FirstLayer != 0 {
		return nil, nil, fmt.Errorf("JBIG data without the lowest resolution: %w", format.ErrUnsupported)
	}
	switch h.Options & optionTables {
	case optionCertain | optionOwnTable:
		if len(src) < predictionSize {
			return nil, nil, errShort
		}
		h.certain = readPredictions(src)
		src = src[predictionSize:]
	case optionTables:
		return nil, nil, fmt.Errorf("JBIG data with the table of a different file: %w", format.ErrUnsupported)
	}
	return h, src, nil
}

// errShort is the error for data that end too early.
var errShort = corrupt("the data are not complete")

// corrupt returns the error for incorrect data.
func corrupt(text string) error { return fmt.Errorf("JBIG: %s: %w", text, format.ErrCorrupt) }

// Limit ignores the rows after a number of rows. Data can have a very large height at the start and the correct height at the end. The result
// is false if the image has too many rows, and the data cannot change this.
//
// Parameters:
//   - rows: the number of rows.
func (h *Header) Limit(rows int) bool {
	if int64(h.Height) > int64(rows) {
		if h.Options&optionNewHeight == 0 || h.LastLayer != 0 {
			return false
		}
		h.Height = uint32(rows)
	}
	return true
}

// size returns the size of a resolution.
//
// Parameters:
//   - layer: the number of the resolution.
func (h *Header) size(layer int) (width, height int) {
	width, height = int(h.Width), int(h.Height)
	for range int(h.LastLayer) - layer {
		width, height = (width+1)/2, (height+1)/2
	}
	return width, height
}

// stripes returns the number of stripes. It is the same for all resolutions.
func (h *Header) stripes() int {
	_, height := h.size(0)
	return (height + int(h.StripeRows) - 1) / int(h.StripeRows)
}

// rows returns the first row of a stripe, and the row after its last one.
//
// Parameters:
//   - stripe: the number of the stripe.
//   - layer: the number of the resolution.
//   - height: the height of the resolution.
func (h *Header) rows(stripe, layer, height int) (from, to int) {
	from, to = stripe*int(h.StripeRows)<<layer, height
	if stripe+1 < h.stripes() {
		to = (stripe + 1) * int(h.StripeRows) << layer
	}
	return from, to
}

// part tells the position of a stripe in the image.
type part struct{ plane, layer, stripe int }

// each calls a function for all stripes in the order of the data, and stops at the first error. The function can make the height smaller.
//
// Parameters:
//   - do: the function.
func (h *Header) each(do func(part) error) error {
	names := loops[h.Order&7]
	var numbers [3]int
	limit := func(level int) int {
		switch names[level] {
		case 'p':
			return int(h.Planes)
		case 'l':
			return int(h.LastLayer) + 1
		}
		return h.stripes()
	}
	for numbers[0] = 0; numbers[0] < limit(0); numbers[0]++ {
		for numbers[1] = 0; numbers[1] < limit(1); numbers[1]++ {
			for numbers[2] = 0; numbers[2] < limit(2); numbers[2]++ {
				var p part
				for i, n := range numbers {
					switch names[i] {
					case 'p':
						p.plane = int(h.Planes) - 1 - n // The highest bit is the first one.
					case 'l':
						if p.layer = n; h.Order&orderHighFirst != 0 {
							p.layer = int(h.LastLayer) - n
						}
					default:
						p.stripe = n
					}
				}
				if err := do(p); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// move is a change of the position of the adaptive pixel.
type move struct {
	used bool
	row  int // The row of the stripe that starts to use the new position.
	x, y int // The distance to the left, and the number of rows above. Two zeros are for the usual position.
}

// stripe is a stripe of the compressed data.
type stripe struct {
	data  []byte // The data for the arithmetic decoder.
	reset bool   // The next stripe does not use data from this one.
	move  move
}

// Decode reads the pixels of all planes. The first plane has the lowest bits. If the data make the image shorter, the function changes the
// height of the header. The second result has the data after the image.
//
// Parameters:
//   - src: the data after the header.
func (h *Header) Decode(src []byte) ([]*Plane, []byte, error) {
	// The order of the data can be different from the order for the decoder. Thus first find all parts.
	parts := map[part]stripe{}
	err := h.each(func(p part) (err error) {
		var s stripe
		if src, err = h.markers(src, &s.move); err != nil {
			return err
		}
		if p.stripe >= h.stripes() { // The marker before this stripe has a new height.
			src = skipEnd(src)
			return nil
		}
		if s.data, s.reset, src, err = nextStripe(src); err == nil {
			parts[p] = s
		}
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	if h.Options&optionNewHeight != 0 && len(src) >= 2 && src[0] == 0xff && src[1] == markerHeight {
		if src, err = h.markers(src, new(move)); err != nil { // The new height is in the last stripe.
			return nil, nil, err
		}
		src = skipEnd(src)
	}
	planes := make([]*Plane, h.Planes)
	for i := range planes {
		var low *Plane
		for number := range int(h.LastLayer) + 1 {
			l := newLayer(h, number, NewPlane(h.size(number)), low)
			for n := range h.stripes() {
				s := parts[part{i, number, n}]
				var d decoder
				d.start(s.data)
				if l.stripe(&d, n, s.move); s.reset {
					_, end := h.rows(n, number, l.Height)
					l.reset(end)
				}
			}
			low = l.Plane
		}
		planes[i] = low
	}
	return planes, src, nil
}

// markers reads the markers before a stripe. The result is the data after them. A marker can change the height.
//
// Parameters:
//   - src: the data.
//   - m: receives the change of the adaptive pixel.
func (h *Header) markers(src []byte, m *move) ([]byte, error) {
	for len(src) >= 2 && src[0] == 0xff {
		size := 6
		switch src[1] {
		case markerStuffed, markerEnd, markerEndReset:
			return src, nil
		case markerHeight:
		case markerMovePixel:
			size = 8
		case markerComment:
			if len(src) >= size {
				size += int(order.Uint32(src[2:]))
			}
		default:
			return nil, corrupt("a marker")
		}
		if size > len(src) {
			return nil, errShort
		}
		value := order.Uint32(src[2:])
		switch src[1] {
		case markerHeight:
			if h.Options&optionNewHeight == 0 || value > h.limit || value == 0 {
				return nil, corrupt("the new height")
			}
			h.Height = min(h.Height, value)
		case markerMovePixel:
			*m = move{used: true, row: int(value), x: int(int8(src[6])), y: int(src[7])}
			if m.x > int(h.MaxX) || m.x < -int(h.MaxX) || m.y > int(h.MaxY) || m.y == 0 && (m.x < 0 || m.x == 1 || m.x == 2) {
				return nil, corrupt("the adaptive pixel")
			}
		}
		src = src[size:]
	}
	return src, nil
}

// nextStripe finds the end of a stripe.
//
// Parameters:
//   - src: the data. The function also returns the data after the stripe.
func nextStripe(src []byte) (data []byte, reset bool, rest []byte, err error) {
	end := 0
	for {
		i := bytes.IndexByte(src[end:], 0xff)
		if i < 0 || end+i+1 >= len(src) {
			return nil, false, nil, errShort
		}
		if end += i; src[end+1] != markerStuffed {
			break
		}
		end += 2
	}
	if marker := src[end+1]; marker != markerEnd && marker != markerEndReset {
		return nil, false, nil, corrupt("the end of a stripe")
	}
	return bytes.ReplaceAll(src[:end], stuffed, stuffed[:1]), src[end+1] == markerEndReset, src[end+2:], nil
}

// skipEnd returns the data after the mark for the end of a stripe. After a new height, this mark can occur without data.
//
// Parameters:
//   - src: the data. If they do not start with the mark, the result is the same.
func skipEnd(src []byte) []byte {
	if len(src) >= 2 && src[0] == 0xff && (src[1] == markerEnd || src[1] == markerEndReset) {
		return src[2:]
	}
	return src
}

// stuffed is the byte 0xff in the compressed data.
var stuffed = []byte{0xff, markerStuffed}

// NewHeader returns the header with the usual settings for an image with one plane.
//
// Parameters:
//   - width, height: the size.
//   - layers: the number of smaller copies.
func NewHeader(width, height, layers int) *Header {
	h := &Header{LastLayer: uint8(layers), Planes: 1, Width: uint32(width), Height: uint32(height), MaxX: 8, Order: orderInterleave | orderMiddle,
		Options: optionTypical | optionEqualRows | optionCertain}
	// The recommendation suggests approximately 35 stripes. Large stripes need too much memory in some decoders.
	const usual, largest, least = 35, 128, 2
	_, low := h.size(0)
	h.StripeRows = uint32(max(min(low/usual, largest>>layers), least))
	return h
}

// Encode returns the data of an image, with the header.
//
// Parameters:
//   - p: the image. It must have the size in the header.
func (h *Header) Encode(p *Plane) ([]byte, error) {
	out, err := binary.Append(nil, order, []uint8{h.FirstLayer, h.LastLayer, h.Planes, h.Fill})
	if err != nil {
		return nil, err
	}
	for _, v := range []uint32{h.Width, h.Height, h.StripeRows} {
		out = order.AppendUint32(out, v)
	}
	out = append(out, h.MaxX, h.MaxY, h.Order, h.Options)
	layers := make([]*layer, h.LastLayer+1)
	for i := len(layers) - 1; i >= 0; i-- {
		var low *Plane
		if i > 0 {
			low = p.reduce()
		}
		layers[i] = newLayer(h, i, p, low)
		layers[i].coincidences = &coincidences{max: int(h.MaxX)}
		p = low
	}
	var e encoder
	err = h.each(func(part part) error {
		l := layers[part.layer]
		move := l.coincidences.next(l.shiftX)
		if move.used {
			out = append(out, 0xff, markerMovePixel, 0, 0, 0, 0, byte(move.x), byte(move.y))
		}
		e.start()
		l.stripe(&e, part.stripe, move)
		out = append(bytes.Join([][]byte{out, bytes.ReplaceAll(e.finish(), stuffed[:1], stuffed)}, nil), 0xff, markerEnd)
		return nil
	})
	return out, err
}
