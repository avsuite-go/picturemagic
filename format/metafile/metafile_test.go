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

package metafile_test

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/draw"
	"github.com/avsuite-go/picturemagic/fonts"
	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/metafile" // The formats to test.
	_ "github.com/avsuite-go/picturemagic/format/svg"      // Another format for the drawing.
	"github.com/avsuite-go/picturemagic/internal/testfonts"
	"github.com/avsuite-go/picturemagic/raster"
)

// side is the size of the images in the tests, and also the size of the window.
const side = 100

// These are colors in a file.
const (
	red    = 0x0000ff
	green  = 0x00ff00
	blue   = 0xff0000
	yellow = 0x00ffff
	white  = 0xffffff
	black  = 0
)

// pack returns the bytes of some values.
func pack(values ...any) []byte {
	var b bytes.Buffer
	for _, v := range values {
		switch v := v.(type) {
		case int: // In this test, numbers of the type int have 32 bits, and those of the type int16 have 16 bits.
			_ = binary.Write(&b, binary.LittleEndian, int32(v))
		case float64:
			_ = binary.Write(&b, binary.LittleEndian, float32(v))
		case string:
			b.WriteString(v)
		case []byte:
			b.Write(v)
		default:
			_ = binary.Write(&b, binary.LittleEndian, v)
		}
	}
	return b.Bytes()
}

// short returns numbers with 16 bits.
func short(values ...int) []byte {
	result := make([]byte, 0, 2*len(values))
	for _, v := range values {
		result = binary.LittleEndian.AppendUint16(result, uint16(v))
	}
	return result
}

// wide returns a text with 16 bits for each character.
func wide(text string) []byte {
	var values []int
	for _, c := range text {
		values = append(values, int(c))
	}
	return short(values...)
}

// even adds a byte to a text with an odd length.
func even(text string) string { return text + strings.Repeat("\x00", len(text)%2) }

// old returns a record of a file with the format WMF.
//
// Parameters:
//   - function: the number of the record.
//   - values: the parameters.
func old(function int, values ...any) []byte {
	data := pack(values...)
	return append(pack(len(data)/2+3, uint16(function)), data...)
}

// wmf returns a file with the format WMF.
func wmf(records ...[]byte) []byte {
	const inch = 72
	file := pack([]byte{0xd7, 0xcd, 0xc6, 0x9a}, short(0, 0, 0, side, side, inch), 0, short(0), short(1, 9, 0x300), 0, short(9), 0, short(0))
	file = append(file, old(0x20b, short(0, 0))...)
	file = append(file, old(0x20c, short(side, side))...)
	for _, r := range records {
		file = append(file, r...)
	}
	return append(file, old(0)...)
}

// enhanced returns a record of a file with the format EMF.
//
// Parameters:
//   - number: the number of the record.
//   - values: the parameters.
func enhanced(number int, values ...any) []byte {
	data := pack(values...)
	for len(data)%4 != 0 {
		data = append(data, 0)
	}
	return append(pack(number, len(data)+8), data...)
}

// emf returns a file with the format EMF. A pixel of the device is a pixel of the image.
func emf(records ...[]byte) []byte {
	const inch = 2540 // 0.01 mm
	header := enhanced(1, 0, 0, side, side, 0, 0, side*inch/72, side*inch/72, " EMF", 0x10000, 0, 0, 0, 0, 0, 0, 7200, 7200, 2540, 2540)
	for _, r := range records {
		header = append(header, r...)
	}
	return append(header, enhanced(14, 0, 0, 20)...)
}

// shape returns the record of a shape in a file with the format EMF. These records start with a box.
func shape(number int, values ...any) []byte {
	return enhanced(number, append([]any{0, 0, side, side}, values...)...)
}

// bitmap returns a bitmap with four pixels: red and green are at the top, and blue and white are at the bottom.
//
// Parameters:
//   - bits: the number of bits for a pixel.
func bitmap(bits int) (header, pixels []byte) {
	header = pack(40, 2, 2, short(1, bits), 0, 0, 0, 0, 0, 0)
	switch bits {
	case 8:
		header = pack(40, 2, 2, short(1, bits), 0, 0, 0, 0, 4, 0, 0xff0000, 0xff00, 0xff, 0xffffff)
		return header, []byte{2, 3, 0, 0, 0, 1, 0, 0}
	case 32:
		return header, pack(0xff, 0xffffff, 0xff0000, 0xff00)
	}
	return header, []byte{255, 0, 0, 255, 255, 255, 0, 0, 0, 0, 255, 0, 255, 0, 0, 0}
}

// both returns a bitmap in one text.
func both(bits int) []byte {
	header, pixels := bitmap(bits)
	return append(header, pixels...)
}

// attached returns the four numbers that give the position of a bitmap in a record.
//
// Parameters:
//   - at: the position of the bitmap.
//   - bits: the number of bits for a pixel.
func attached(at, bits int) []byte {
	header, pixels := bitmap(bits)
	return pack(at, len(header), at+len(header), len(pixels))
}

// check is the color of a pixel.
type check struct{ x, y, color int }

// options returns the options for the reader.
func options(t testing.TB, settings ...string) *format.DecodeOptions {
	t.Helper()
	catalog := &fonts.Catalog{}
	catalog.Add(&fonts.Font{Name: "Test", Family: "Arial", Weight: 400, Glyphs: testfonts.Path(t, testfonts.TrueType)})
	o := &format.DecodeOptions{Typesetter: &fonts.Typesetter{Catalog: catalog}}
	for i := 0; i < len(settings); i += 2 {
		o.Defines.Set(settings[i], settings[i+1])
	}
	return o
}

// colorAt returns the color of a pixel as in a file.
func colorAt(m *raster.Image, x, y int) int {
	c := m.ColorAt(x, y)
	level := func(v float32) int { return int(math.Round(float64(min(max(v/raster.Max, 0), 1)) * 255)) }
	return level(c.Red) | level(c.Green)<<8 | level(c.Blue)<<16
}

// paper is a white rectangle on the full image. The image of a file with the format WMF is as large as its shapes.
var paper = [][]byte{old(0x2fa, short(5, 0, 0), white), old(0x12d, short(0)), old(0x41b, short(side, side, 0, 0))}

// ink returns records that select a brush without a pen.
func ink(color int) []byte {
	return bytes.Join([][]byte{old(0x2fc, short(0), color, short(0)), old(0x12d, short(1)), old(0x1f0, short(1))}, nil)
}

// line returns records that select a pen without a brush.
//
// Parameters:
//   - style, width, color: the pen.
func line(style, width, color int) []byte {
	return bytes.Join([][]byte{old(0x2fc, short(1), 0, short(0)), old(0x12d, short(1)), old(0x2fa, short(style, width, 0), color), old(0x12d, short(2)),
		old(0x1f0, short(1)), old(0x1f0, short(2))}, nil)
}

// wmfTests has the records for each test of the format WMF.
var wmfTests = map[string]struct {
	records [][]byte
	checks  []check
}{
	"rectangle":       {[][]byte{ink(red), old(0x41b, short(50, 60, 20, 10))}, []check{{11, 21, red}, {59, 49, red}, {61, 40, white}, {30, 51, white}}},
	"ellipse":         {[][]byte{ink(blue), old(0x418, short(80, 90, 20, 10))}, []check{{50, 50, blue}, {12, 22, white}, {12, 50, blue}}},
	"round rectangle": {[][]byte{ink(blue), old(0x61c, short(40, 40, 90, 90, 10, 10))}, []check{{50, 12, blue}, {12, 12, white}, {17, 17, blue}}},
	"polygon":         {[][]byte{ink(green), old(0x324, short(3, 10, 10, 90, 10, 10, 90))}, []check{{20, 20, green}, {80, 80, white}}},
	"even-odd rule": {[][]byte{ink(green), old(0x538, short(2, 4, 4, 10, 10, 90, 10, 90, 90, 10, 90, 30, 30, 70, 30, 70, 70, 30, 70))},
		[]check{{20, 20, green}, {50, 50, white}}},
	"winding rule": {[][]byte{ink(green), old(0x106, short(2)), old(0x538, short(2, 4, 4, 10, 10, 90, 10, 90, 90, 10, 90, 30, 30, 70, 30, 70, 70, 30, 70))},
		[]check{{20, 20, green}, {50, 50, green}}},
	"pie":      {[][]byte{ink(red), old(0x81a, short(0, 50, 50, 100, 100, 100, 0, 0))}, []check{{65, 35, red}, {35, 35, white}, {65, 65, white}}},
	"chord":    {[][]byte{ink(red), old(0x830, short(0, 50, 50, 100, 100, 100, 0, 0))}, []check{{82, 18, red}, {60, 40, white}}},
	"arc":      {[][]byte{line(0, 6, red), old(0x817, short(0, 50, 50, 100, 90, 90, 10, 10))}, []check{{78, 22, red}, {50, 50, white}, {22, 78, white}}},
	"line":     {[][]byte{line(0, 4, blue), old(0x214, short(20, 10)), old(0x213, short(20, 90))}, []check{{50, 20, blue}, {50, 25, white}}},
	"polyline": {[][]byte{line(0, 4, blue), old(0x325, short(3, 10, 10, 90, 10, 90, 90))}, []check{{50, 10, blue}, {90, 50, blue}, {50, 50, white}}},
	"dashes": {[][]byte{line(1, 1, black), old(0x214, short(20, 0)), old(0x213, short(20, 100))},
		[]check{{5, 20, black}, {21, 20, white}, {30, 20, black}}},
	"pixel":  {[][]byte{old(0x41f, red, short(30, 40))}, []check{{40, 30, red}, {41, 30, white}, {40, 31, white}}},
	"window": {[][]byte{ink(red), old(0x20c, short(50, 50)), old(0x41b, short(20, 20, 10, 10))}, []check{{25, 25, red}, {15, 15, white}, {39, 39, red}}},
	"window functions": {[][]byte{ink(red), old(0x410, short(2, 1, 2, 1)), old(0x20f, short(5, 5)), old(0x41b, short(20, 20, 10, 10))},
		[]check{{12, 12, red}, {28, 28, red}, {32, 32, white}}},
	"save and restore": {[][]byte{ink(red), old(0x1e), ink(blue), old(0x127, short(-1)), old(0x41b, short(50, 50, 10, 10))}, []check{{30, 30, red}}},
	"clip":             {[][]byte{ink(red), old(0x416, short(60, 60, 20, 20)), old(0x41b, short(90, 90, 10, 10))}, []check{{30, 30, red}, {15, 15, white}, {70, 30, white}}},
	"excluded area":    {[][]byte{ink(red), old(0x415, short(60, 60, 20, 20)), old(0x41b, short(90, 90, 10, 10))}, []check{{30, 30, white}, {15, 15, red}, {70, 30, red}}},
	"region": {[][]byte{ink(red), old(0x6ff, short(0, 6, 0, 0, 0, 1, 2, 10, 10, 90, 90, 2, 10, 90, 10, 30, 2)), old(0x12b, short(1)), old(0x12c, short(1)), old(0x1f0, short(1)), ink(blue),
		old(0x41b, short(50, 90, 40, 0))}, []check{{20, 80, red}, {50, 80, white}, {20, 45, blue}, {5, 45, white}}},
	"hatch": {[][]byte{old(0x2fc, short(2), red, short(0)), old(0x12d, short(1)), old(0x201, yellow), old(0x41b, short(80, 80, 0, 0))},
		[]check{{20, 19, red}, {20, 21, yellow}, {25, 27, red}}},
	"transparent hatch": {[][]byte{old(0x2fc, short(2), red, short(1)), old(0x12d, short(1)), old(0x102, short(1)), old(0x41b, short(80, 80, 0, 0))},
		[]check{{19, 20, red}, {21, 20, white}}},
	"palette": {[][]byte{old(0xf7, short(0x300, 2), black, green), old(0x234, short(1)), old(0x2fc, short(0), 0x1000001, short(0)), old(0x12d, short(2)),
		old(0x41b, short(80, 80, 0, 0))}, []check{{20, 20, green}}},
	"operations":       {[][]byte{ink(red), old(0x104, short(11)), old(0x41b, short(50, 50, 0, 0)), old(0x104, short(1)), old(0x41b, short(90, 90, 60, 60))}, []check{{20, 20, white}, {70, 70, black}}},
	"filled area":      {[][]byte{ink(red), old(0x61d, 0xf00021, short(20, 30, 40, 50))}, []check{{55, 45, red}, {81, 45, white}, {55, 61, white}}},
	"black area":       {[][]byte{old(0x61d, 0x42, short(20, 30, 40, 50))}, []check{{55, 45, black}}},
	"bitmap":           {[][]byte{old(0xf43, 0xcc0020, short(0, 2, 2, 0, 0, 80, 80, 10, 10), both(24))}, []check{{20, 20, red}, {80, 20, green}, {20, 80, blue}, {80, 80, white}}},
	"mirrored bitmap":  {[][]byte{old(0xf43, 0xcc0020, short(0, 2, 2, 0, 0, -80, 80, 90, 10), both(8))}, []check{{20, 20, blue}, {80, 20, white}, {20, 80, red}, {80, 80, green}}},
	"part of a bitmap": {[][]byte{old(0xf43, 0xcc0020, short(0, 1, 1, 0, 0, 80, 80, 10, 10), both(32))}, []check{{20, 20, blue}, {80, 80, blue}}},
	"large bitmap":     {[][]byte{old(0x1e), old(0x20c, short(1, 1)), old(0xf43, 0xcc0020, short(0, 2, 2, 0, 0, 80, 80, -40, -40), both(24)), old(0x127, short(-1)), old(0x416, short(100, 100, 0, 0))}, nil},
	"inverted bitmap":  {[][]byte{old(0xb41, 0x330008, short(2, 2, 0, 0, 80, 80, 10, 10), both(24))}, []check{{20, 20, white - red}}},
	"bitmap with and":  {[][]byte{ink(yellow), old(0x41b, short(100, 100, 0, 0)), old(0xb41, 0x8800c6, short(2, 2, 0, 0, 80, 80, 10, 10), both(24))}, []check{{20, 20, red}, {80, 20, green}, {20, 80, black}}},
	"bitmap with or":   {[][]byte{ink(red), old(0x41b, short(100, 100, 0, 0)), old(0xb41, 0xee0086, short(2, 2, 0, 0, 80, 80, 10, 10), both(24))}, []check{{20, 20, red}, {80, 20, yellow}}},
	"bitmap with xor":  {[][]byte{old(0xb41, 0x660046, short(2, 2, 0, 0, 80, 80, 10, 10), both(24))}, []check{{80, 80, black}, {20, 20, white - red}}},
	"small bitmap":     {[][]byte{old(0x940, 0xcc0020, short(0, 0, 2, 2, 30, 40), both(24))}, []check{{40, 30, red}, {41, 30, green}, {40, 31, blue}}},
	"bitmap to device": {[][]byte{old(0xd33, short(0, 2, 0, 0, 0, 2, 2, 30, 40), both(24))}, []check{{40, 30, red}, {41, 30, green}, {40, 31, blue}}},
	"no bitmap":        {[][]byte{old(0x940, 0x42, short(0, 0, 0, 20, 20, 30, 40)), old(0xb41, 0xff0062, short(0, 0, 0, 0, 0, 10, 10, 30, 40))}, []check{{55, 45, black}, {45, 35, white}}},
	"old bitmap": {[][]byte{old(0x201, green), old(0x209, red), old(0x922, 0xcc0020, short(0, 0, 2, 16, 30, 40), short(0, 16, 2, 2, 0x101), []byte{0xf0, 0, 0xf0, 0})},
		[]check{{41, 30, green}, {50, 31, red}}},
	"stretched old bitmap": {[][]byte{old(0xb23, 0xcc0020, short(2, 16, 0, 0, 80, 80, 10, 10), short(0, 16, 2, 2, 0x101), []byte{0xf0, 0, 0xf0, 0})}, []check{{15, 50, white}, {80, 50, black}}},
	"tiles":                {[][]byte{old(0x142, short(5, 0), both(24)), old(0x12d, short(1)), old(0x41b, short(80, 80, 0, 0))}, []check{{20, 20, red}, {21, 20, green}, {20, 21, blue}, {41, 40, green}}},
	"old tiles":            {[][]byte{old(0x1f9, short(0, 8, 2, 2, 0x101), make([]byte, 22), []byte{0xf0, 0, 0xf0, 0}), old(0x12d, short(1)), old(0x41b, short(80, 80, 0, 0))}, []check{{17, 20, white}, {22, 20, black}}},
}

// verify reads a file and examines some of its pixels.
//
// Parameters:
//   - data: the file.
//   - name: the name of the format.
//   - checks: the pixels.
func verify(t *testing.T, data []byte, name string, checks []check) {
	t.Helper()
	images, err := format.Decode(data, name+":", options(t))
	if err != nil {
		t.Fatal(err)
	}
	m := images[0]
	if m.Width() != side || m.Height() != side {
		t.Fatalf("the size is %dx%d", m.Width(), m.Height())
	}
	for _, c := range checks {
		got := colorAt(m, c.x, c.y)
		for shift := 0; shift < 24; shift += 8 { // The change of the size of a bitmap gives small differences.
			const tolerance = 18
			if d := got>>shift&255 - c.color>>shift&255; d < -tolerance || d > tolerance {
				got = -1 - got
			}
		}
		if got < 0 {
			got = -1 - got
			t.Errorf("%d,%d: got %06x, want %06x", c.x, c.y, got, c.color)
		}
	}
}

// TestWMF draws each shape of the format WMF.
func TestWMF(t *testing.T) {
	for name, test := range wmfTests {
		t.Run(name, func(t *testing.T) {
			verify(t, wmf(append(paper[:len(paper):len(paper)], test.records...)...), "WMF", test.checks)
		})
	}
}

// solid returns records that select a brush with one color and no pen.
func solid(color int) []byte {
	return bytes.Join([][]byte{enhanced(39, 1, 0, color, 0), enhanced(37, 1), enhanced(37, math.MinInt32+8)}, nil)
}

// stroke returns records that select a pen and no brush.
//
// Parameters:
//   - width, color: the pen.
func stroke(width, color int) []byte {
	return bytes.Join([][]byte{enhanced(38, 2, 0, width, 0, color), enhanced(37, 2), enhanced(37, math.MinInt32+5)}, nil)
}

// copyRecord returns a record that copies a bitmap of 2×2 pixels to a square.
//
// Parameters:
//   - number: the number of the record.
//   - operation: the raster operation, or the parameters of the mixture.
//   - bits: the number of bits for a pixel.
func copyRecord(number, operation, bits int) []byte {
	return shape(number, 10, 10, 80, 80, operation, 0, 0, 1., 0., 0., 1., 0., 0., 0, 0, attached(108, bits), 2, 2, both(bits))
}

// emfTests has the records for each test of the format EMF.
var emfTests = map[string]struct {
	records [][]byte
	checks  []check
}{
	"rectangle":       {[][]byte{solid(red), enhanced(43, 10, 20, 60, 50)}, []check{{11, 21, red}, {59, 49, red}, {61, 40, white}, {30, 51, white}}},
	"ellipse":         {[][]byte{solid(blue), enhanced(42, 10, 20, 90, 80)}, []check{{50, 50, blue}, {12, 22, white}}},
	"round rectangle": {[][]byte{solid(blue), enhanced(44, 10, 10, 90, 90, 40, 40)}, []check{{50, 12, blue}, {12, 12, white}}},
	"polygon":         {[][]byte{solid(green), shape(3, 3, 10, 10, 90, 10, 10, 90)}, []check{{20, 20, green}, {80, 80, white}}},
	"short polygon":   {[][]byte{solid(green), shape(86, 3, short(10, 10, 90, 10, 10, 90))}, []check{{20, 20, green}, {80, 80, white}}},
	"polygons": {[][]byte{solid(green), shape(91, 2, 8, 4, 4, short(10, 10, 90, 10, 90, 90, 10, 90, 30, 30, 70, 30, 70, 70, 30, 70))},
		[]check{{20, 20, green}, {50, 50, white}}},
	"winding rule": {[][]byte{solid(green), enhanced(19, 2), shape(8, 2, 8, 4, 4, 10, 10, 90, 10, 90, 90, 10, 90, 30, 30, 70, 30, 70, 70, 30, 70)},
		[]check{{20, 20, green}, {50, 50, green}}},
	"polylines": {[][]byte{stroke(4, blue), shape(7, 2, 4, 2, 2, 10, 10, 90, 10, 10, 90, 90, 90), shape(90, 1, 2, 2, short(10, 50, 90, 50))},
		[]check{{50, 10, blue}, {50, 90, blue}, {50, 50, blue}, {10, 30, white}}},
	"polyline":      {[][]byte{stroke(4, blue), shape(4, 3, 10, 10, 90, 10, 90, 90), shape(87, 2, short(10, 50, 40, 50))}, []check{{50, 10, blue}, {90, 50, blue}, {20, 50, blue}}},
	"line":          {[][]byte{stroke(4, blue), enhanced(27, 10, 20), enhanced(54, 90, 20)}, []check{{50, 20, blue}, {50, 25, white}}},
	"more lines":    {[][]byte{stroke(4, blue), enhanced(27, 10, 20), shape(6, 1, 90, 20), shape(89, 1, short(90, 80))}, []check{{50, 20, blue}, {90, 50, blue}}},
	"curve":         {[][]byte{stroke(4, blue), shape(2, 4, 10, 10, 10, 90, 90, 90, 90, 10), shape(85, 4, short(10, 90, 10, 10, 90, 10, 90, 90))}, []check{{50, 70, blue}, {50, 30, blue}, {50, 50, white}}},
	"more curves":   {[][]byte{stroke(4, blue), enhanced(27, 10, 10), shape(5, 3, 10, 90, 90, 90, 90, 10), shape(88, 3, short(90, 10, 90, 10, 10, 10))}, []check{{50, 70, blue}, {50, 10, blue}}},
	"mixed points":  {[][]byte{stroke(4, blue), shape(56, 3, 10, 10, 90, 10, 90, 90, []byte{6, 2, 3})}, []check{{50, 10, blue}, {90, 50, blue}, {50, 50, blue}}},
	"mixed shorts":  {[][]byte{stroke(4, blue), shape(92, 4, short(10, 10, 10, 90, 90, 90, 90, 10), []byte{6, 4, 4, 4})}, []check{{50, 70, blue}, {50, 10, white}}},
	"arc":           {[][]byte{stroke(6, red), enhanced(45, 10, 10, 90, 90, 100, 50, 50, 0)}, []check{{78, 22, red}, {22, 78, white}}},
	"clockwise arc": {[][]byte{stroke(6, red), enhanced(57, 2), enhanced(45, 10, 10, 90, 90, 100, 50, 50, 0)}, []check{{78, 22, white}, {22, 78, red}}},
	"chord":         {[][]byte{solid(red), enhanced(46, 0, 0, 100, 100, 100, 50, 50, 0)}, []check{{82, 18, red}, {60, 40, white}}},
	"pie":           {[][]byte{solid(red), enhanced(47, 0, 0, 100, 100, 100, 50, 50, 0)}, []check{{65, 35, red}, {35, 35, white}}},
	"arc to":        {[][]byte{stroke(6, red), enhanced(27, 50, 50), enhanced(55, 10, 10, 90, 90, 100, 50, 50, 0)}, []check{{78, 22, red}, {70, 50, red}}},
	"angle arc":     {[][]byte{stroke(6, red), enhanced(27, 50, 50), enhanced(41, 50, 50, 40, 0., 90.)}, []check{{78, 22, red}, {70, 50, red}, {78, 78, white}}},
	"pixel":         {[][]byte{enhanced(15, 40, 30, red)}, []check{{40, 30, red}, {41, 30, white}}},
	"window":        {[][]byte{solid(red), enhanced(17, 8), enhanced(9, 50, 50), enhanced(11, 100, 100), enhanced(43, 10, 10, 20, 20)}, []check{{25, 25, red}, {15, 15, white}, {39, 39, red}}},
	"isotropic window": {[][]byte{solid(red), enhanced(17, 7), enhanced(9, 50, 100), enhanced(11, 100, 100), enhanced(10, 5, 5), enhanced(12, 10, 10), enhanced(43, 5, 5, 15, 15)},
		[]check{{12, 12, red}, {18, 18, red}, {22, 22, white}}},
	"scaled window": {[][]byte{solid(red), enhanced(17, 8), enhanced(9, 50, 50), enhanced(11, 100, 100), enhanced(32, 2, 1, 2, 1), enhanced(31, 2, 1, 2, 1), enhanced(43, 10, 10, 20, 20)},
		[]check{{25, 25, red}, {39, 39, red}, {41, 41, white}}},
	"metric units":      {[][]byte{solid(red), enhanced(17, 4), enhanced(43, 0, -10, 20, -30)}, []check{{5, 15, red}, {5, 5, white}}},
	"world transform":   {[][]byte{solid(red), enhanced(35, 2., 0., 0., 2., 10., 10.), enhanced(43, 5, 5, 20, 20)}, []check{{25, 25, red}, {15, 15, white}, {48, 48, red}}},
	"changed transform": {[][]byte{solid(red), enhanced(36, 2., 0., 0., 2., 0., 0., 2), enhanced(36, 1., 0., 0., 1., 10., 10., 3), enhanced(43, 5, 5, 20, 20)}, []check{{25, 25, red}, {15, 15, white}}},
	"save and restore":  {[][]byte{solid(red), enhanced(33), solid(blue), enhanced(34, -1), enhanced(43, 10, 10, 50, 50)}, []check{{30, 30, red}}},
	"path":              {[][]byte{solid(red), enhanced(59), enhanced(27, 10, 10), enhanced(54, 90, 10), enhanced(54, 10, 90), enhanced(61), enhanced(60), shape(62)}, []check{{20, 20, red}, {80, 80, white}}},
	"path with line":    {[][]byte{solid(red), enhanced(38, 2, 0, 6, 0, blue), enhanced(37, 2), enhanced(59), enhanced(43, 20, 20, 80, 80), enhanced(60), shape(63)}, []check{{50, 50, red}, {20, 50, blue}}},
	"line of a path":    {[][]byte{stroke(6, blue), enhanced(59), enhanced(43, 20, 20, 80, 80), enhanced(60), shape(64)}, []check{{50, 50, white}, {20, 50, blue}}},
	"clip":              {[][]byte{solid(red), enhanced(30, 20, 20, 60, 60), enhanced(43, 10, 10, 90, 90)}, []check{{30, 30, red}, {15, 15, white}, {70, 30, white}}},
	"excluded area":     {[][]byte{solid(red), enhanced(29, 20, 20, 60, 60), enhanced(43, 10, 10, 90, 90)}, []check{{30, 30, white}, {15, 15, red}}},
	"path clip":         {[][]byte{solid(red), enhanced(59), enhanced(42, 0, 0, 100, 100), enhanced(60), enhanced(67, 5), enhanced(30, 0, 0, 50, 100), enhanced(43, 0, 0, 100, 100)}, []check{{5, 5, white}, {30, 30, red}, {70, 30, white}}},
	"region clip": {[][]byte{solid(red), enhanced(75, 48, 5, 32, 1, 1, 16, 20, 20, 60, 60, 20, 20, 60, 60), enhanced(75, 48, 4, 32, 1, 1, 16, 30, 30, 40, 40, 30, 30, 40, 40), enhanced(43, 10, 10, 90, 90)},
		[]check{{25, 25, red}, {35, 35, white}, {15, 15, white}}},
	"no clip":                         {[][]byte{solid(red), enhanced(30, 20, 20, 60, 60), enhanced(75, 0, 5), enhanced(43, 10, 10, 90, 90)}, []check{{15, 15, red}}},
	"region":                          {[][]byte{solid(red), shape(74, 48, 32, 1, 1, 16, 20, 20, 60, 60, 20, 20, 60, 60), shape(71, 48, 1, 32, 1, 1, 16, 70, 70, 90, 90, 70, 70, 90, 90)}, []check{{25, 25, red}, {80, 80, red}, {15, 15, white}}},
	"wide pen":                        {[][]byte{enhanced(95, 3, 0, 0, 0, 0, 0x10200, 10, 0, blue, 0, 0), enhanced(37, 3), enhanced(27, 20, 20), enhanced(54, 80, 20)}, []check{{50, 24, blue}, {18, 20, white}, {50, 27, white}}},
	"user dashes":                     {[][]byte{enhanced(95, 3, 0, 0, 0, 0, 0x10207, 10, 0, blue, 0, 2, 20, 10), enhanced(37, 3), enhanced(27, 0, 20), enhanced(54, 100, 20)}, []check{{10, 20, blue}, {25, 20, white}, {40, 20, blue}}},
	"empty brush of a pen":            {[][]byte{enhanced(95, 3, 0, 0, 0, 0, 0x10200, 10, 1, blue, 0, 0), enhanced(37, 3), enhanced(27, 20, 20), enhanced(54, 80, 20)}, []check{{50, 20, white}}},
	"palette":                         {[][]byte{enhanced(49, 4, short(0x300, 2), black, green), enhanced(48, 4), solid(0x1000001), enhanced(43, 10, 10, 60, 50)}, []check{{20, 20, green}}},
	"deleted brush":                   {[][]byte{solid(red), enhanced(40, 1), enhanced(37, 1), enhanced(43, 10, 10, 60, 50)}, []check{{20, 20, red}}},
	"stock brush":                     {[][]byte{enhanced(37, math.MinInt32+4), enhanced(43, 10, 10, 60, 50)}, []check{{20, 20, black}}},
	"bitmap":                          {[][]byte{copyRecord(77, 0xcc0020, 24)}, []check{{20, 20, red}, {80, 20, green}, {20, 80, blue}, {80, 80, white}}},
	"turned bitmap":                   {[][]byte{enhanced(35, 0., 1., -1., 0., 100., 0.), copyRecord(77, 0xcc0020, 24)}, []check{{80, 20, red}, {80, 80, green}, {20, 20, blue}, {20, 80, white}}},
	"small bitmap":                    {[][]byte{shape(76, 40, 30, 2, 2, 0xcc0020, 0, 0, 1., 0., 0., 1., 0., 0., 0, 0, attached(100, 24), both(24))}, []check{{40, 30, red}, {41, 30, green}, {40, 31, blue}}},
	"masked bitmap":                   {[][]byte{copyRecord(78, 0xaacc0020, 24)}, nil},
	"opaque bitmap with 32 bits":      {[][]byte{copyRecord(77, 0xcc0020, 32)}, []check{{20, 20, red}, {80, 20, green}}},
	"half transparent bitmap":         {[][]byte{copyRecord(114, 0x800000, 24)}, []check{{20, 20, 0x7f7fff}}},
	"bitmap with alpha":               {[][]byte{copyRecord(114, 0x1ff0000, 32)}, []check{{20, 20, white}}},
	"bitmap with a transparent color": {[][]byte{copyRecord(116, red, 24)}, []check{{20, 20, white}, {80, 20, green}}},
	"device bitmap":                   {[][]byte{shape(80, 40, 30, 0, 0, 2, 2, attached(76, 24), 0, 0, 2, both(24))}, []check{{40, 30, red}, {41, 30, green}, {40, 31, blue}}},
	"stretched bitmap":                {[][]byte{shape(81, 10, 10, 0, 0, 2, 2, attached(80, 8), 0, 0xcc0020, 80, 80, both(8))}, []check{{20, 20, red}, {80, 20, green}, {20, 80, blue}}},
	"tiles":                           {[][]byte{enhanced(94, 5, 0, attached(32, 24), both(24)), enhanced(37, 5), enhanced(43, 0, 0, 80, 80)}, []check{{20, 20, red}, {21, 20, green}, {20, 21, blue}}},
	"gradient": {[][]byte{shape(118, 2, 1, 0, 0, 0, short(0xff00, 0, 0, 0), 100, 50, short(0, 0, 0xff00, 0), 0, 1), shape(118, 2, 1, 1, 0, 50, short(0, 0xff00, 0, 0), 100, 100, short(0, 0, 0, 0), 0, 1)},
		[]check{{1, 25, 0x0200fd}, {50, 52, 0x00f500}}},
	"triangle": {[][]byte{shape(118, 3, 1, 2, 0, 0, short(0xff00, 0, 0, 0), 100, 0, short(0xff00, 0, 0, 0), 0, 100, short(0xff00, 0, 0, 0), 0, 1, 2)}, []check{{20, 20, red}, {80, 80, white}}},
}

// TestEMF draws each shape of the format EMF.
func TestEMF(t *testing.T) {
	for name, test := range emfTests {
		t.Run(name, func(t *testing.T) { verify(t, emf(test.records...), "EMF", test.checks) })
	}
}

// extent returns the box around the pixels that are not white.
func extent(m *raster.Image) (left, top, right, bottom int) {
	left, top = m.Width(), m.Height()
	for y := range m.Height() {
		for x := range m.Width() {
			if colorAt(m, x, y) != white {
				left, top, right, bottom = min(left, x), min(top, y), max(right, x+1), max(bottom, y+1)
			}
		}
	}
	return left, top, right, bottom
}

// near fails if a number is too far from the correct one.
func near(t *testing.T, name string, got, want, tolerance int) {
	t.Helper()
	if got < want-tolerance || got > want+tolerance {
		t.Errorf("%s: got %d, want %d", name, got, want)
	}
}

// face returns records that select a font.
//
// Parameters:
//   - height, angle: the size of the letters, and the direction in tenths of a degree.
//   - flags: the bytes for italic letters, lines and the character set.
//   - name: the name of the font.
func face(height, angle int, flags []byte, name string) []byte {
	name += "\x00"
	return bytes.Join([][]byte{old(0x2fb, short(height, 0, angle, angle, 400), flags, make([]byte, 4), even(name)), old(0x12d, short(1)), old(0x1f0, short(1)), old(0x102, short(1))}, nil)
}

// TestTexts examines the positions of texts.
func TestTexts(t *testing.T) {
	plain := make([]byte, 4)
	text := func(x, y int, s string) []byte { return old(0x521, short(len(s)), even(s), short(y, x)) }
	read := func(t *testing.T, records ...[]byte) (left, top, right, bottom int) {
		t.Helper()
		images, err := format.Decode(wmf(append(paper[:len(paper):len(paper)], records...)...), "WMF:", options(t))
		if err != nil {
			t.Fatal(err)
		}
		return extent(images[0])
	}
	big := face(-40, 0, plain, "Arial")
	left, _, right, bottom := read(t, big, old(0x12e, short(24)), text(10, 60, "HH"))
	width := right - left
	near(t, "left side", left, 10, 4)
	near(t, "baseline", bottom, 60, 2)
	_, top, _, _ := read(t, big, text(10, 10, "HH"))
	if top <= 12 || top > 30 {
		t.Errorf("a text below its position starts at %d", top)
	}
	_, _, right, _ = read(t, big, old(0x12e, short(2)), text(90, 10, "HH"))
	near(t, "right side", right, 90, 4)
	left, _, right, _ = read(t, big, old(0x12e, short(6)), text(50, 10, "HH"))
	near(t, "center", (left+right)/2, 50, 3)
	_, _, _, bottom = read(t, big, old(0x12e, short(8)), text(10, 80, "HH"))
	if bottom < 60 || bottom > 78 {
		t.Errorf("a text above its position ends at %d", bottom)
	}
	_, top, right, bottom = read(t, face(-40, 900, plain, "Arial"), old(0x12e, short(24)), text(60, 90, "HH"))
	near(t, "width of a vertical text", bottom-top, width, 3)
	near(t, "start of a vertical text", bottom, 90, 4)
	near(t, "baseline of a vertical text", right, 60, 3)
	if small, _, end, _ := read(t, face(40, 0, plain, "Arial"), text(10, 10, "HH")); end-small >= width {
		t.Error("a height with the space above the letters does not make the letters smaller")
	}
	left, _, right, _ = read(t, big, old(0x12e, short(24)), old(0xa32, short(60, 5, 2, 0), "HH", short(60, 30)))
	if right-left < 60 {
		t.Errorf("the distance between the letters has no effect: %d", right-left)
	}
	_, _, _, bottom = read(t, face(-40, 0, []byte{0, 1, 0, 0}, "Arial"), old(0x12e, short(24)), text(10, 60, "HH"))
	if bottom < 62 {
		t.Errorf("there is no line below the text: %d", bottom)
	}
	left, top, right, bottom = read(t, big, old(0x201, yellow), old(0xa32, short(60, 5, 0, 2, 20, 30, 80, 90)))
	for i, got := range []int{left, top, right, bottom} { // The pixels at the sides can have a mixture of the colors.
		near(t, "area behind a text", got, []int{20, 30, 80, 90}[i], 1)
	}
	_, _, right, _ = read(t, big, old(0x12e, short(25)), old(0x214, short(60, 10)), text(0, 0, "H"), text(0, 0, "H"))
	near(t, "text at the current position", right, 10+width, 5)
	left, _, right, _ = read(t, big, old(0xa32, short(10, 10, 2, 4, 0, 0, 30, 90), "HH"))
	if right > 31 || left > 20 {
		t.Errorf("the clip of the text has no effect: %d to %d", left, right)
	}
	symbols := []byte{0, 0, 0, 2}
	if _, _, end, _ := read(t, face(-40, 0, symbols, "Symbol"), text(10, 10, "55")); end < 20 {
		t.Error("there are no symbols")
	}
}

// TestEnhancedTexts compares the records for texts of the format EMF.
func TestEnhancedTexts(t *testing.T) {
	font := bytes.Join([][]byte{enhanced(82, 1, -40, 0, 0, 0, 400, 0, 0, wide("Arial"), make([]byte, 54)), enhanced(37, 1), enhanced(18, 1), enhanced(22, 24)}, nil)
	var first *raster.Image
	for _, test := range []struct {
		name   string
		record []byte
	}{
		{"wide", shape(84, 1, 1., 1., 10, 60, 2, 76, 0, 0, 0, 0, 0, 0, wide("HH"))},
		{"narrow", shape(83, 1, 1., 1., 10, 60, 2, 76, 0, 0, 0, 0, 0, 0, "HH")},
		{"small", enhanced(108, 10, 60, 2, 0x300, 1, 1., 1., "HH")},
		{"small wide", enhanced(108, 10, 60, 2, 0, 1, 1., 1., 0, 0, 0, 0, wide("HH"))},
	} {
		images, err := format.Decode(emf(font, test.record), "EMF:", options(t))
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = images[0]
			if left, _, _, bottom := extent(first); left > 15 || bottom < 58 || bottom > 62 {
				t.Errorf("the text starts at %d and ends at %d", left, bottom)
			}
			continue
		}
		for y := range side {
			for x := range side {
				if colorAt(first, x, y) != colorAt(images[0], x, y) {
					t.Fatalf("%s: the pixel %d,%d is different", test.name, x, y)
				}
			}
		}
	}
}

// TestSizes examines the size of the image for different settings.
func TestSizes(t *testing.T) {
	plain := wmf(paper...)[22:]
	double := func(data []byte) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		_, _ = z.Write(data)
		_ = z.Close()
		return b.Bytes()
	}
	for _, test := range []struct {
		name     string
		data     []byte
		settings []string
		want     string
	}{
		{"WMF", wmf(paper...), nil, "100x100"},
		{"WMF", wmf(paper...), []string{"density", "144x36"}, "200x50"},
		{"WMF", plain, nil, "100x100"},
		{"WMF", append(plain[:18:18], append(bytes.Join(paper, nil), old(0)...)...), nil, "100x100"},
		{"WMZ", double(wmf(paper...)), nil, "100x100"},
		{"EMF", emf(), nil, "100x100"},
		{"EMF", emf(), []string{"density", "144"}, "200x200"},
		{"EMF", emf(), []string{"size", "30x40"}, "30x40"},
		{"EMF", double(emf()), nil, "100x100"},
	} {
		images, err := format.Find(test.name).Read(test.data, options(t, test.settings...))
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%dx%d", images[0].Width(), images[0].Height()); got != test.want {
			t.Errorf("%s %v: got %s, want %s", test.name, test.settings, got, test.want)
		}
	}
}

// TestErrors reads files that are not correct.
func TestErrors(t *testing.T) {
	plus := enhanced(70, 32, "EMF+", short(0x4001, 0), 28, 16, 0, 0, 0, 0)
	for name, test := range map[string]struct {
		data []byte
		want error
	}{
		"WMF short header":   {wmf()[:30], format.ErrCorrupt},
		"WMF empty":          {wmf(), format.ErrCorrupt},
		"WMF short record":   {wmf(paper...)[:80], format.ErrCorrupt},
		"WMF without a font": {wmf(append(paper[:3:3], old(0x521, short(1), "H\x00", short(10, 10)))...), draw.ErrText},
		"EMF short header":   {emf()[:60], format.ErrCorrupt},
		"EMF short record":   {emf(solid(red))[:100], format.ErrCorrupt},
		"EMF new records":    {emf(plus), format.ErrUnsupported},
		"EMF without size":   {emf()[:24:24], format.ErrCorrupt},
	} {
		if _, err := format.Find(name[:3]).Read(test.data, nil); !errors.Is(err, test.want) {
			t.Errorf("%s: got the error %v, want %v", name, err, test.want)
		}
	}
	verify(t, wmf(append(paper[:3:3], old(0xf43, 0xcc0020, short(0, 2, 2, 0, 0, 80, 80, 10, 10), both(24)[:41]))...), "WMF", []check{{50, 50, white}})
}

// TestDrawing makes sure that the image has the drawing, so that a writer for drawings can use it.
func TestDrawing(t *testing.T) {
	images, err := format.Decode(emf(solid(red), enhanced(43, 10, 20, 60, 50)), "EMF:", options(t))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := format.Encode(&b, images, "MVG", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "fill \"#ff0000\"\nstroke none\npath \"M9.5") {
		t.Errorf("the drawing is %s", b.String())
	}
}

// Fuzz makes sure that a damaged file cannot stop the program.
func Fuzz(f *testing.F) {
	for _, test := range wmfTests {
		f.Add(wmf(append(paper[:len(paper):len(paper)], test.records...)...))
	}
	for _, test := range emfTests {
		f.Add(emf(test.records...))
	}
	o := options(f)
	o.Limits = &format.Limits{Width: 1 << 9, Height: 1 << 9, Memory: 1 << 24}
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, name := range []string{"WMF:", "EMF:"} {
			_, _ = format.Decode(data, name, o)
		}
	})
}

// Benchmark measures the readers with many shapes.
func Benchmark(b *testing.B) {
	const count = 2000
	var records, more [][]byte
	records = append(records, paper...)
	for i := range count {
		x, y := i*37%90, i*53%90
		records = append(records, ink(i*0x10305&white), old(0x418, short(y+10, x+10, y, x)))
		more = append(more, solid(i*0x10305&white), enhanced(42, x, y, x+10, y+10))
	}
	o := options(b, "density", "720")
	for name, data := range map[string][]byte{"WMF": wmf(records...), "EMF": emf(more...)} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				if _, err := format.Decode(data, name+":", o); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
