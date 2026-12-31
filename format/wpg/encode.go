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

// Changed: ported to Go from coders/wpg.c in ImageMagick 7.1.2-39.

package wpg

import (
	"encoding/binary"
	"io"
	"math"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/raster"
)

// resolution is the number of pixels in an inch that the writer gives for all pictures.
const resolution = 75

// encode writes the first image as a file of level 1. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	m, err := rows.Color(images[0])
	if err != nil {
		return err
	}
	if m.Width() > math.MaxUint16 || m.Height() > math.MaxUint16 {
		return format.ErrLimit
	}
	if m, err = colors.SetType(m, raster.Paletted, colors.Riemersma); err != nil {
		return err
	}
	bits := 8
	if len(m.Palette) <= 2 {
		bits = 1
	} else if len(m.Palette) <= 16 {
		bits = 4
	}
	order := binary.LittleEndian
	file := append([]byte(signature), headerSize, 0, 0, 0, 1, graphics, 1, 0, 0, 0, 0, 0)
	size := order.AppendUint16(order.AppendUint16(nil, uint16(m.Width())), uint16(m.Height()))
	file = append(append(file, recordStart, 6, 1, 0), size...)
	if bits > 1 {
		file = appendPalette(file, m.Palette, 1<<bits)
	}
	data := append([]byte(nil), size...)
	for _, v := range []uint16{uint16(bits), resolution, resolution} {
		data = order.AppendUint16(data, v)
	}
	data = pack(data, m, bits)
	// The length has 31 bits. The high part is first.
	file = append(file, recordBitmap, 0xff)
	file = order.AppendUint16(file, uint16(0x8000|len(data)>>16))
	file = order.AppendUint16(file, uint16(len(data)))
	_, err = w.Write(append(append(file, data...), recordEnd, 0))
	return err
}

// appendPalette adds the record with the colors.
//
// Parameters:
//   - file: the bytes before the record.
//   - palette: the colors of the image.
//   - count: the number of colors in the file. The colors that are not in the image are gray.
func appendPalette(file []byte, palette []raster.Color, count int) []byte {
	file = append(file, recordPalette)
	if length := 3*count + 4; length < 0xff {
		file = append(file, byte(length))
	} else {
		file = binary.LittleEndian.AppendUint16(append(file, 0xff), uint16(length))
	}
	file = binary.LittleEndian.AppendUint16(append(file, 0, 0), uint16(count))
	for i := range count {
		if i < len(palette) {
			c := palette[i]
			file = append(file, raster.To8(c.Red), raster.To8(c.Green), raster.To8(c.Blue))
		} else {
			file = append(file, byte(i), byte(i), byte(i))
		}
	}
	return file
}

// pack compresses the pixels.
//
// Parameters:
//   - out: the bytes before the pixels.
//   - m: the image.
//   - bits: the number of bits of a pixel: 1, 4 or 8.
func pack(out []byte, m *raster.Image, bits int) []byte {
	p := packer{out: out}
	row := make([]byte, (m.Width()*bits+7)/8)
	step, index := len(m.Channels()), m.Offset(raster.Index)
	for y := range m.Height() {
		if bits == 1 {
			rows.Bits(row, m, y, false)
		} else {
			clear(row)
			samples := m.Row(y)[index:]
			for x := range m.Width() {
				bit := x * bits
				row[bit/8] |= byte(samples[x*step]) << (8 - bits - bit%8)
			}
		}
		for _, b := range row {
			p.add(b)
		}
		p.finish()
	}
	return p.out
}

// maxLiteral is the largest number of literal bytes in an instruction.
const maxLiteral = 0x7f

// packer compresses bytes. It finds the same instructions as ImageMagick.
type packer struct {
	out     []byte
	pending []byte // The bytes that are not in the output yet.
	repeat  int    // The number of the last pending bytes that are equal to the byte before them.
}

// add adds a byte.
func (p *packer) add(b byte) {
	p.pending = append(p.pending, b)
	n := len(p.pending)
	if n == 1 {
		return
	}
	if p.repeat < maxLiteral-1 && p.pending[n-2] == b {
		p.repeat++
	} else {
		p.flushRun()
	}
	switch n = len(p.pending); {
	case n-p.repeat >= maxLiteral:
		p.flush(maxLiteral)
	case n >= maxLiteral && p.repeat > 0:
		p.flush(n - p.repeat - 1)
	}
}

// flushRun writes the bytes before the last one, if they end with equal bytes.
func (p *packer) flushRun() {
	if p.repeat > 0 {
		run, last := p.repeat+1, len(p.pending)-1
		p.flush(last - run)
		p.out = append(p.out, byte(highBit|run), p.pending[0])
		p.pending = append(p.pending[:0], p.pending[len(p.pending)-1])
	}
	p.repeat = 0
}

// flush writes literal bytes.
//
// Parameters:
//   - count: the number of bytes. The function writes not more than there are, and not more than maxLiteral.
func (p *packer) flush(count int) {
	if count = min(count, len(p.pending), maxLiteral); count <= 0 {
		return
	}
	p.out = append(append(p.out, byte(count)), p.pending[:count]...)
	p.pending = append(p.pending[:0], p.pending[count:]...)
	if len(p.pending) == 0 {
		p.repeat = 0
	}
}

// finish writes all pending bytes at the end of a row.
func (p *packer) finish() {
	if p.repeat > 1 {
		p.add(^p.pending[len(p.pending)-1])
	} else {
		p.flush(maxLiteral)
		p.flush(maxLiteral)
	}
	p.pending, p.repeat = p.pending[:0], 0
}
