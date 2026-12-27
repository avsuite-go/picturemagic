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

// Changed: ported to Go from coders/bmp.c and coders/dib.c in ImageMagick 7.1.2-39.

package bmp

import (
	"cmp"
	"encoding/binary"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/dib"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

// subtypes has the masks of red, green, blue and alpha for the setting "bmp:subtype". Each pixel has 16 bits.
var subtypes = map[string][4]uint32{
	"ARGB4444": {0xf00, 0xf0, 0xf, 0xf000},
	"ARGB1555": {0x7c00, 0x3e0, 0x1f, 0x8000},
	"RGB555":   {0x7c00, 0x3e0, 0x1f, 0},
	"RGB565":   {0xf800, 0x7e0, 0x1f, 0},
}

// encoder writes one image.
type encoder struct {
	header
	m       *raster.Image
	version int
	masks   [4]uint32
	pixels  []byte
	profile []byte
	cut     bool // Remove the low bits of a component, and do not round it. DIB files need this.
}

// encode writes the images one after the other. It is the function [format.Format.Encode].
func encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	version := 4
	setting, _ := o.Defines.Get("bmp:format")
	switch strings.ToUpper(cmp.Or(setting, o.Name)) {
	case "BMP2":
		version = 2
	case "BMP3":
		version = 3
	}
	for _, m := range images {
		e := encoder{m: m, version: version}
		if err := e.prepare(o); err != nil {
			return err
		}
		if _, err := w.Write(e.file()); err != nil {
			return err
		}
		if _, err := w.Write(e.pixels); err != nil {
			return err
		}
		padding := make([]byte, -len(e.profile)&3)
		if _, err := w.Write(append(e.profile[:len(e.profile):len(e.profile)], padding...)); err != nil {
			return err
		}
	}
	return nil
}

// start converts the image to SRGB and sets the fields that BMP and DIB files have in common.
func (e *encoder) start() error {
	if e.m.Width() > math.MaxInt32/8 || e.m.Height() > math.MaxInt32/8 {
		return format.ErrLimit
	}
	if !e.m.Space.IsSRGBCompatible() {
		var err error
		if e.m, err = colors.Convert(e.m, raster.SRGB, colors.Options{}); err != nil {
			return err
		}
	}
	e.width, e.height, e.planes = e.m.Width(), e.m.Height(), 1
	x, y := dib.PixelsPerMeter(e.m.Resolution)
	e.xPixels, e.yPixels = toUint32(x+0.5), toUint32(y+0.5)
	return nil
}

// toUint32 removes the fraction of a number, and limits the number to the range of the result.
func toUint32(v float64) uint32 {
	switch {
	case !(v > 0): // This includes NaN.
		return 0
	case v >= math.MaxUint32:
		return math.MaxUint32
	default:
		return uint32(v)
	}
}

// indexed tells if the image has a palette that fits into the file.
func (e *encoder) indexed() bool {
	return e.m.Has(raster.Index) && len(e.m.Palette) <= 256
}

// prepare selects the type of the file and makes the bytes of the pixels.
func (e *encoder) prepare(o *format.EncodeOptions) error {
	if err := e.start(); err != nil {
		return err
	}
	if e.version == 2 && (e.width > math.MaxInt16 || e.height > math.MaxInt16) {
		return format.ErrLimit
	}
	alpha := e.m.Has(raster.Alpha)
	e.masks = [4]uint32{0xff0000, 0xff00, 0xff, 0xff000000}
	if e.indexed() && !alpha {
		switch count := len(e.m.Palette); {
		case o.Compression == raster.CompressionRLE || count > 16:
			e.bits = 8
		case count > 2:
			e.bits = 4
		default:
			e.bits = 1
		}
		e.colors = 1 << e.bits
	} else {
		e.direct(alpha, o)
	}
	e.important = e.colors
	e.selectHeader()
	stride := dib.Stride(e.width, e.bits)
	if int64(stride)*int64(e.height) > math.MaxUint32-1<<16-int64(len(e.profile)) {
		return format.ErrLimit
	}
	e.pack(stride)
	if e.version > 2 && e.bits == 8 && o.Compression != raster.CompressionNone {
		e.pixels = compress(e.pixels, e.width, stride)
		e.compression = methodRLE8
	}
	e.imageSize = uint32(len(e.pixels))
	return nil
}

// direct selects the layout of the pixels for an image without a palette.
//
// Parameters:
//   - alpha: tells if the image has an alpha channel.
//   - o: the options with the settings "bmp:subtype" and "bmp3:alpha".
func (e *encoder) direct(alpha bool, o *format.EncodeOptions) {
	setting, _ := o.Defines.Get("bmp:subtype")
	for name, masks := range subtypes {
		if e.version > 2 && alpha == (masks[3] != 0) && len(setting) >= len(name) && strings.EqualFold(setting[:len(name)], name) {
			// The older headers have no masks.
			e.version, e.bits, e.compression, e.masks = 4, 16, methodBitfields, masks
			return
		}
	}
	switch e.bits = 24; {
	case alpha && e.version > 3:
		e.bits, e.compression = 32, methodBitfields
	case alpha && e.version == 3 && format.Enabled(&o.Defines, "bmp3:alpha"):
		e.bits = 32
	}
}

// intent returns the method for colors that the image has in ImageMagick. A gray image has none.
func (e *encoder) intent() raster.Intent {
	if e.m.Space.IsGray() {
		return raster.IntentUnknown
	}
	return e.m.Intent
}

// selectHeader selects the size of the header.
func (e *encoder) selectHeader() {
	if e.version > 3 {
		e.profile, _ = e.m.Profiles.Get("icc")
	}
	known := e.intent() != raster.IntentUnknown || e.profile != nil
	switch {
	case e.version == 2:
		e.size = version2Size
	case e.version == 3, !e.m.Has(raster.Alpha) && !known && e.m.Gamma == 0 && e.bits != 16:
		e.version, e.size = 3, version3Size
	case known:
		e.size = version5Size
	default:
		e.size = version4Size
	}
}

// pack makes the bytes of the pixels.
//
// Parameters:
//   - stride: the number of bytes of a row.
func (e *encoder) pack(stride int) {
	e.pixels = make([]byte, stride*e.height)
	numbers := make([]byte, e.width)
	for y := range e.height {
		row := e.pixels[(e.height-1-y)*stride:][:stride]
		switch {
		case e.bits <= 8:
			indexed.Numbers(numbers, e.m, y)
			dib.Pack(row, numbers, e.bits)
		case e.bits == 16:
			e.words(row, y)
		default:
			dib.WriteColors(row, e.m, y, e.bits/8)
		}
	}
}

// words writes a row with 16 bits for each pixel.
//
// Parameters:
//   - dst: the bytes of the row.
//   - y: the number of the row in the image.
func (e *encoder) words(dst []byte, y int) {
	row, n := e.m.Row(y), len(e.m.Channels())
	r, g, b := e.m.ColorOffsets()
	offsets := [4]int{r, g, b, e.m.Offset(raster.Alpha)}
	for ; len(row) >= n; row, dst = row[n:], dst[2:] {
		word := uint64(0)
		for i, mask := range e.masks {
			if mask == 0 {
				continue
			}
			unit := uint64(mask & -mask)
			limit := uint64(mask) / unit
			value := raster.ToRange(row[offsets[i]], limit)
			if e.cut {
				value = uint64(raster.To8(row[offsets[i]])) * (limit + 1) >> 8
			}
			word |= value * unit
		}
		binary.LittleEndian.PutUint16(dst, uint16(word))
	}
}

// file returns all bytes before the pixels.
func (e *encoder) file() []byte {
	entry := 4
	if e.version == 2 {
		entry = 3
	}
	offset := fileHeaderSize + int(e.size) + entry*int(e.colors)
	end := offset + len(e.pixels)
	le := binary.LittleEndian
	b := le.AppendUint32([]byte("BM"), uint32(end+(len(e.profile)+3)&^3))
	b = le.AppendUint32(b, 0)
	b = le.AppendUint32(b, uint32(offset))
	if e.version == 2 {
		b = le.AppendUint32(b, e.size)
		for _, v := range []int{e.width, e.height, e.planes, e.bits} {
			b = le.AppendUint16(b, uint16(v))
		}
	} else {
		b = e.append(b)
	}
	if e.size > version3Size {
		b = e.appendColorInfo(b, end)
	}
	return dib.AppendPalette(b, e.m.Palette, int(e.colors), entry)
}

// append adds the first 40 bytes of the header to a file.
func (h *header) append(b []byte) []byte {
	le := binary.LittleEndian
	b = le.AppendUint32(b, h.size)
	b = le.AppendUint32(b, uint32(h.width))
	b = le.AppendUint32(b, uint32(h.height))
	b = le.AppendUint16(b, uint16(h.planes))
	b = le.AppendUint16(b, uint16(h.bits))
	for _, v := range []uint32{h.compression, h.imageSize, h.xPixels, h.yPixels, h.colors, h.important} {
		b = le.AppendUint32(b, v)
	}
	return b
}

// appendColorInfo adds the fields of the versions 4 and 5 to a file.
//
// Parameters:
//   - b: the file.
//   - end: the position after the pixels, which is the position of the color profile.
func (e *encoder) appendColorInfo(b []byte, end int) []byte {
	le := binary.LittleEndian
	for _, mask := range e.masks {
		b = le.AppendUint32(b, mask)
	}
	space := uint32(standardSpace)
	if e.profile != nil {
		space = embeddedProfile
	}
	b = le.AppendUint32(b, space)
	primaries := raster.SRGBPrimaries
	switch {
	case e.m.Chromaticities != nil:
		primaries = *e.m.Chromaticities
	case e.intent() == raster.IntentUnknown: // ImageMagick has no primary colors for these images.
		primaries = raster.Primaries{}
	}
	for _, p := range []raster.Point{primaries.Red, primaries.Green, primaries.Blue} {
		x, y := unit(p.X), unit(p.Y)
		for _, v := range []float64{x, y, max(1-(x+y), 0)} {
			b = le.AppendUint32(b, uint32(v*(1<<30)))
		}
	}
	b = append(b, make([]byte, 12)...) // ImageMagick writes no gamma.
	if e.size < version5Size {
		return b
	}
	position := 0
	if e.profile != nil {
		position = end - fileHeaderSize
	}
	for _, v := range []uint32{intents[e.intent()], uint32(position), uint32((len(e.profile) + 3) &^ 3), 0} {
		b = le.AppendUint32(b, v)
	}
	return b
}

// unit returns a number, or 0 if it is not between 0 and 1.
func unit(v float64) float64 {
	if v > 0 && v <= 1 {
		return v
	}
	return 0
}

// encodeDIB writes the images one after the other. It is the function [format.Format.Encode].
//
// If the setting "depth" is more than 8, an image with a palette gets 16 bits for each pixel.
func encodeDIB(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		e := encoder{m: m, version: 3}
		if err := e.start(); err != nil {
			return err
		}
		e.selectDIB(o)
		stride := dib.Stride(e.width, e.bits)
		if int64(stride)*int64(e.height) > math.MaxUint32 {
			return format.ErrLimit
		}
		e.pack(stride)
		if e.bits == 8 && o.Compression == raster.CompressionRLE {
			e.pixels, e.compression = compress(e.pixels, e.width, stride), methodRLE8
		}
		e.size, e.imageSize, e.important = version3Size, uint32(len(e.pixels)), e.colors
		b := dib.AppendPalette(e.append(nil), e.m.Palette, int(e.colors), 4)
		if e.bits == 16 {
			for _, mask := range e.masks[:3] {
				b = binary.LittleEndian.AppendUint32(b, mask)
			}
		}
		if _, err := w.Write(append(b, e.pixels...)); err != nil {
			return err
		}
	}
	return nil
}

// selectDIB selects the layout of the pixels for a DIB file.
//
// Parameters:
//   - o: the options with the setting "depth".
func (e *encoder) selectDIB(o *format.EncodeOptions) {
	if !e.indexed() {
		if e.bits = 24; e.m.Has(raster.Alpha) {
			e.bits = 32
		}
		return
	}
	setting, _ := o.Defines.Get("depth")
	depth, _ := strconv.Atoi(setting)
	examined := *e.m
	if examined.Type != raster.Bilevel {
		examined.Type = raster.TypeUnknown // Then the function GrayType examines the pixels.
	}
	switch {
	case examined.GrayType() == raster.Bilevel:
		e.bits, e.colors = 1, 2
	case depth > 8:
		e.bits, e.compression, e.masks = 16, methodBitfields, subtypes["RGB565"]
		e.cut = true
	default:
		e.bits, e.colors = 8, 256
	}
}
