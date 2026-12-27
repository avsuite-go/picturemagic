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

// Changed: ported to Go from coders/pict.c in ImageMagick 7.1.2-39.

package pict

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"slices"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	longestSide = 0xffff
	longestRow  = 0x7fff
	longestRun  = 128
)

// encoder writes a picture.
type encoder struct {
	bytes.Buffer
	m       *raster.Image
	indexed bool
	x, y    float64 // The resolution.
}

// put adds numbers with 16 bits.
func (e *encoder) put(numbers ...int) {
	for _, n := range numbers {
		e.Write(binary.BigEndian.AppendUint16(nil, uint16(n)))
	}
}

// putLong adds numbers with 32 bits.
func (e *encoder) putLong(numbers ...uint32) {
	for _, n := range numbers {
		e.Write(binary.BigEndian.AppendUint32(nil, n))
	}
}

// putSize adds a rectangle with the size of the image.
func (e *encoder) putSize() { e.put(0, 0, e.m.Height(), e.m.Width()) }

// encode writes one image. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	m := images[0]
	useJPEG := o.Compression == raster.CompressionJPEG
	components := 3
	if m.Has(raster.Alpha) {
		components = 4
	}
	if m.Width() > longestSide || m.Height() > longestSide || 4*m.Width()+2*longestRun >= longestRow &&
		(m.Width()+2*longestRun >= longestRow || !m.Has(raster.Index) || useJPEG) {
		return fmt.Errorf("the size of the image: %w", format.ErrLimit)
	}
	if !m.Space.IsSRGBCompatible() {
		var err error
		if m, err = colors.Convert(m, raster.SRGB, colors.Options{}); err != nil {
			return err
		}
	}
	e := &encoder{m: m, indexed: m.Has(raster.Index) && !useJPEG, x: usualDensity, y: usualDensity}
	if r := m.Resolution; r.X > epsilon && r.Y > epsilon {
		if e.x, e.y = r.X, r.Y; r.Unit == raster.PixelsPerCentimeter {
			e.x, e.y = 2.54*r.X, 2.54*r.Y
		}
	}
	e.header()
	if useJPEG {
		if err := e.putJPEG(o); err != nil {
			return err
		}
	}
	e.describe(components)
	start := e.Len()
	switch {
	case e.indexed:
		e.pack(1, raster.Index)
	case useJPEG: // The JPEG image has the pixels. This image is only black.
		row := make([]byte, 4*m.Width())
		for range m.Height() {
			e.packRow(row)
		}
	case components == 4:
		e.pack(4, raster.Alpha, raster.Red, raster.Green, raster.Blue)
	default:
		e.pack(3, raster.Red, raster.Green, raster.Blue)
	}
	if (e.Len()-start)%2 != 0 {
		e.WriteByte(0)
	}
	e.put(opEnd)
	_, err := e.WriteTo(w)
	return err
}

// epsilon is the smallest number that ImageMagick uses as a resolution.
const epsilon = 1e-12

// header adds the start of the picture and the profiles.
func (e *encoder) header() {
	e.Write(make([]byte, headerSize))
	e.put(headerSize) // The size of the picture must be here, but ImageMagick writes this number.
	e.putSize()
	e.put(0x11, 0x02ff, opHeader)
	e.putLong(0xfffe0000)
	e.put(int(e.x), 0, int(e.y), 0)
	e.putSize()
	e.putLong(0)
	if data, found := e.m.Profiles.Get("iptc"); found {
		e.put(opComment, commentIPTC, len(data)+4)
		e.WriteString("8BIM")
		e.Write(data)
	}
	if data, found := e.m.Profiles.Get("icc"); found {
		e.put(opComment, commentICC, len(data)+4)
		e.putLong(0)
		e.Write(data)
		e.put(opComment, commentICC, 4)
		e.putLong(2)
	}
	e.put(opClip, 10)
	e.putSize()
}

// putJPEG adds the image with the compression JPEG.
//
// Parameters:
//   - o: the options.
func (e *encoder) putJPEG(o *format.EncodeOptions) error {
	m := e.m
	var file bytes.Buffer
	options := *o
	options.Name = "JPEG"
	if err := format.Find("JPEG").Encode(&file, []*raster.Image{m}, &options); err != nil {
		return err
	}
	e.put(opJPEG)
	e.putLong(uint32(file.Len() + jpegDescription))
	e.put(0)
	// These are the matrix for the position, and the rectangle of the source.
	e.putLong(0x10000, 0, 0, 0, 0x10000, 0, 0, 0, 0x40000000, 0, 0, 0, 0x400000)
	e.put(0, m.Height(), m.Width(), 0, 768, 0)
	e.putLong(0)
	e.putLong(0x00566a70, 0x65670000, 0, 1, 0x00016170, 0x706c0000, 0) // The texts "jpeg" and "appl".
	e.put(768, m.Width(), m.Height(), int(e.x), 0, int(e.y), 0)
	e.putLong(uint32(file.Len()))
	e.put(1)
	e.putLong(0x0b466f74, 0x6f202d20, 0x4a504547, 0, 0, 0, 0, 0, 0x0018ffff) // The text "Foto - JPEG" with its length.
	size := file.Len()
	file.WriteTo(e)
	if size%2 != 0 {
		e.WriteByte(0)
	}
	return nil
}

// describe adds the command for the image, and the description of its pixels.
//
// Parameters:
//   - components: the number of components of a pixel without a palette.
func (e *encoder) describe(components int) {
	x, y := int(e.x+0.5), int(e.y+0.5)
	if e.indexed {
		e.put(opPacked, e.m.Width()|hasPalette)
		e.putSize()
		e.put(0, 0, 0, 0, x, 0, y, 0, 0, 8, 1, 8)
	} else {
		e.put(opDirect, 0, 0xff, 4*e.m.Width()|hasPalette)
		e.putSize()
		e.put(0, 4, 0, 0, x, 0, y, 0, 16, 32, components, 8)
	}
	e.putLong(0, 0, 0)
	mode := 0x40
	if e.indexed {
		mode = 0
		e.put(0, 0, 0, len(e.m.Palette)-1)
		for i, c := range e.m.Palette {
			e.put(i, int(raster.To16(c.Red)), int(raster.To16(c.Green)), int(raster.To16(c.Blue)))
		}
	}
	e.putSize()
	e.putSize()
	e.put(mode)
}

// pack adds the compressed pixels.
//
// Parameters:
//   - count: the number of bytes of a pixel.
//   - channels: the channels in the order of the file.
func (e *encoder) pack(count int, channels ...raster.Channel) {
	width, step := e.m.Width(), len(e.m.Channels())
	red, green, blue := e.m.ColorOffsets()
	offsets := map[raster.Channel]int{raster.Red: red, raster.Green: green, raster.Blue: blue}
	line := make([]byte, count*width)
	for y := range e.m.Height() {
		row := e.m.Row(y)
		for i, c := range channels {
			offset, found := offsets[c]
			if !found {
				offset = e.m.Offset(c)
			}
			to := line[i*width : (i+1)*width]
			for x := range to {
				if v := row[x*step+offset]; c == raster.Index {
					to[x] = byte(int(v))
				} else {
					to[x] = raster.To8(v)
				}
			}
		}
		e.packRow(line)
	}
}

// packRow adds a compressed row. ImageMagick starts at the end of the row, thus the result is not the same as the usual result of the
// method PackBits.
//
// Parameters:
//   - row: the bytes of the row.
func (e *encoder) packRow(row []byte) {
	var out []byte // The result in the opposite order.
	single := 0    // The number of bytes after the last length.
	finish := func() {
		if single > 0 {
			out = append(out, byte(single-1))
		}
		single = 0
	}
	for end := len(row); end > 0; {
		value, n := row[end-1], 1
		for n < end && row[end-1-n] == value {
			n++
		}
		end -= n
		if n < 3 {
			for range n {
				out = append(out, value)
				if single++; single == longestRun {
					finish()
				}
			}
			continue
		}
		for finish(); n > 0; n -= longestRun {
			out = append(out, value, byte(257-min(n, longestRun)))
		}
	}
	finish()
	slices.Reverse(out)
	if len(row) > wide {
		e.WriteByte(byte(len(out) >> 8))
	}
	e.WriteByte(byte(len(out)))
	e.Write(out)
}
