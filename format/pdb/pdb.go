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

// Changed: ported to Go from coders/pdb.c in ImageMagick 7.1.2-39.

// Package pdb reads and writes the pictures of the program ImageViewer for Palm computers. A picture has 2, 4 or 16 gray values. The file is a
// database with one record for the picture, and one for a comment.
package pdb

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"path/filepath"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/format/internal/rows"
	"github.com/avsuite-go/picturemagic/internal/filetime"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// kind has the type and the name of the program in each database. Its position is typeOffset.
const (
	kind       = "vIMGView"
	typeOffset = 60
)

// epoch is the time of the operating system, in seconds before 1970.
const epoch = 2082844800

// imageRecord and commentRecord are the information about the two records.
const (
	imageRecord   = "\x40\x6f\x80\x00"
	commentRecord = "\x40\x6f\x80\x01"
)

// database is the header of a file.
type database struct {
	Name              [32]byte
	_                 [2]uint16
	Created, Modified uint32
	_                 [4]uint32
	Kind              [8]byte
	_, Next           uint32
	Records           uint16
	ImageOffset       uint32
	ImageAttributes   [4]byte
}

// picture is the header of the record with the picture.
type picture struct {
	Name             [32]byte
	Version, Type    uint8 // A picture with version 1 has a compression.
	_                [16]byte
	AnchorX, AnchorY uint16
	Width, Height    int16
}

// types has the number of bits of a pixel for the types that are not black and white.
var types = map[uint8]int{0: 2, 2: 4}

// init registers the name.
func init() {
	format.Register(&format.Format{Name: "PDB", Description: "Palm Database ImageViewer Format", Decode: decode, Encode: encode,
		Detect: func(start []byte) bool {
			return len(start) > typeOffset && bytes.HasPrefix(start[typeOffset:], []byte(kind))
		}})
}

// invalid returns the error for a damaged part of a file.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// readHeader reads a header with a fixed size.
//
// Parameters:
//   - s: the file.
//   - h: receives the values.
func readHeader(s *format.Source, h any) error {
	data := s.Next(binary.Size(h))
	if data == nil {
		return invalid("header")
	}
	_, err := binary.Decode(data, binary.BigEndian, h)
	return err
}

// decode reads the picture. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var d database
	if err := readHeader(s, &d); err != nil {
		return nil, err
	}
	if string(d.Kind[:]) != kind || d.Next != 0 || int16(d.Records) < 1 || string(d.ImageAttributes[1:]) != imageRecord[1:] {
		return nil, invalid("header")
	}
	comment := 0 // The position of the comment.
	if d.Records > 1 {
		comment = int(s.Big32())
		if attributes := s.Next(4); attributes == nil || string(attributes[1:]) != commentRecord[1:] {
			return nil, invalid("header")
		}
	}
	if int(d.ImageOffset) < s.Position() || !s.Seek(int(d.ImageOffset)) {
		return nil, invalid("position")
	}
	var p picture
	if err := readHeader(s, &p); err != nil {
		return nil, err
	}
	width, height, bits := max(int(p.Width), -int(p.Width)), max(int(p.Height), -int(p.Height)), 1
	if width == 0 || height == 0 {
		return nil, invalid("size")
	}
	if wide, found := types[p.Type]; found {
		bits = wide
	}
	stride := (width*bits + 7) / 8
	data, compression := []byte(nil), raster.CompressionNone
	switch p.Version & 7 {
	case 0:
		data = bytes.Clone(s.Next(stride * height))
	case 1:
		compression = raster.CompressionRLE
		data = unpack(s, stride*height)
	}
	if data == nil {
		return nil, invalid("pixels")
	}
	m, painter, err := indexed.NewImage(o, width, height, indexed.Ramp(1<<bits))
	if err != nil {
		return nil, err
	}
	m.Depth, m.Compression = 8, compression
	numbers := make([]byte, width)
	for y := range height {
		row := data[y*stride:][:stride]
		for i := range row { // The value 0 is white.
			row[i] = ^row[i]
		}
		indexed.Unpack(numbers, row, bits)
		indexed.Paint(painter, m.Row(y), numbers)
	}
	if comment >= s.Position() && d.Records > 1 && s.Seek(comment) {
		text, _, _ := bytes.Cut(s.Next(s.Left()), []byte{0})
		m.Properties.Set("comment", string(text))
	}
	return []*raster.Image{m}, nil
}

// unpack removes the compression. The result is nil if there are not sufficient bytes.
//
// Parameters:
//   - s: the file.
//   - size: the number of bytes in the result.
func unpack(s *format.Source, size int) []byte {
	if size/(maxRun/2) > s.Left() { // Two bytes give not more than 128 bytes.
		return nil
	}
	data := make([]byte, 0, size+maxRun)
	for len(data) < size {
		count, _ := s.Byte()
		if count >= maxRun {
			data = append(data, bytes.Repeat(s.Next(1), int(count)-maxRun+1)...)
		} else {
			data = append(data, s.Next(min(int(count)+1, size-len(data)))...)
		}
		if s.Short() {
			return nil
		}
	}
	return data[:size]
}

// maxRun is the largest number of bytes from one instruction.
const maxRun = 128

// packer compresses bytes. An instruction can have literal bytes, and then a byte that repeats.
type packer struct {
	out     []byte
	literal []byte
	repeat  int // The number of bytes after the literal bytes that are equal to last.
	last    byte
}

// add adds a byte.
func (p *packer) add(b byte) {
	n := len(p.literal)
	switch {
	case p.repeat > 0 && b == p.last:
		p.repeat++
	case p.repeat > 0:
		p.flush()
		p.literal = append(p.literal, b)
	case n > 0 && b == p.literal[n-1]:
		p.literal, p.repeat, p.last = p.literal[:n-1], 2, b
	default:
		p.literal = append(p.literal, b)
	}
	if p.repeat == maxRun || len(p.literal) == maxRun {
		p.flush()
	}
}

// flush writes the bytes that are not in the output yet.
func (p *packer) flush() {
	if len(p.literal) > 0 {
		p.out = append(append(p.out, byte(len(p.literal)-1)), p.literal...)
	}
	if p.repeat > 0 {
		p.out = append(p.out, byte(maxRun+p.repeat-1), p.last)
	}
	p.literal, p.repeat = p.literal[:0], 0
}

// encode writes the first image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m, err := rows.Color(images[0])
	if err != nil {
		return err
	}
	if m.Width() > math.MaxInt16-15 || m.Height() > math.MaxInt16 {
		return format.ErrLimit
	}
	p := picture{Version: 1, Type: 2, AnchorX: math.MaxUint16, AnchorY: math.MaxUint16, Width: int16((m.Width() + 15) / 16 * 16),
		Height: int16(m.Height())}
	bits := 4
	if rows.IsBlackWhite(m) {
		p.Type, bits = math.MaxUint8, 1
	} else if len(m.Palette) <= 4 { // As in ImageMagick, this includes all images without a palette.
		p.Type, bits = 0, 2
	}
	d := database{Created: uint32(filetime.Now().Unix() + epoch), Records: 1, ImageAttributes: [4]byte([]byte(imageRecord))}
	d.Modified = d.Created
	copy(d.Kind[:], kind)
	copy(d.Name[:len(d.Name)-1], filepath.Base(o.Path))
	p.Name = d.Name
	comment, found := m.Properties.Get("comment")
	position := binary.Size(d) + binary.Size(p)
	if found {
		position += recordSize
		d.Records++
	}
	d.ImageOffset = uint32(position - binary.Size(p))
	data := pack(m, bits, int(p.Width))
	file, err := binary.Append(nil, binary.BigEndian, d)
	if err != nil {
		return err
	}
	if found {
		file = append(binary.BigEndian.AppendUint32(file, uint32(position+len(data))), commentRecord...)
	}
	if file, err = binary.Append(file, binary.BigEndian, p); err != nil {
		return err
	}
	_, err = w.Write(append(append(file, data...), comment...))
	return err
}

// recordSize is the number of bytes for the position and the attributes of a record.
const recordSize = 8

// pack changes the pixels to gray values and compresses them.
//
// Parameters:
//   - m: the image.
//   - bits: the number of bits of a pixel.
//   - width: the number of pixels of a row in the file. The pixels after the end of the image are white.
func pack(m *raster.Image, bits, width int) []byte {
	var p packer
	encoding := samples.Encoding{}
	row := make([]float32, m.Width())
	perByte := 8 / bits
	for y := range m.Height() {
		encoding.Gather(row, m, y, samples.Gray, 1)
		for x := 0; x < width; x += perByte {
			value := byte(0)
			for i := range perByte {
				value <<= bits
				if x+i < len(row) {
					value |= ^raster.To8(row[x+i]) >> (8 - bits)
				}
			}
			p.add(value)
		}
	}
	p.flush()
	return p.out
}
