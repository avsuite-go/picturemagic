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

package wbinfo

import (
	"bytes"
	"compress/zlib"
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/pnm"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// parts has the parts of an icon. An empty part is not in the file.
type parts struct {
	isNew                bool // The icon is for the desktop 2.0.
	drawer               bool
	picture, selected    []byte
	tool, window         string
	lines                []string
	chunks               [][]byte
	beforeForm, afterAll string
}

// icon makes a file.
func icon(p parts) []byte {
	header := make([]byte, headerSize)
	header[0], header[1] = 0xe3, 0x10
	drawer, end := "", ""
	if p.drawer {
		drawer = string(make([]byte, 56))
	}
	if p.isNew {
		header[47] = 1
		if p.drawer {
			end = "drawer"
		}
	}
	var lines []byte
	if len(p.lines) > 0 {
		lines = big.AppendUint32(nil, uint32(4*len(p.lines)+4))
		for _, line := range p.lines {
			lines = append(lines, text(line)...)
		}
	}
	for position, part := range map[int]string{22: string(p.picture), 26: string(p.selected), 50: p.tool, 54: string(lines), 66: drawer, 70: p.window} {
		if part != "" {
			header[position] = 1
		}
	}
	file := slices.Concat(header, []byte(drawer), p.picture, p.selected, text(p.tool), lines, text(p.window), []byte(end), []byte(p.beforeForm))
	if len(p.chunks) > 0 {
		data := bytes.Join(p.chunks, nil)
		file = append(big.AppendUint32(append(file, "FORM"...), uint32(len(data)+4)), "ICON"...)
		file = append(file, data...)
	}
	return append(file, p.afterAll...)
}

// text returns a text after its length. An empty text has no length.
func text(s string) []byte {
	if s == "" {
		return nil
	}
	return append(big.AppendUint32(nil, uint32(len(s)+1)), s+"\x00"...)
}

// classic makes a classic picture with random pixels.
//
// Parameters:
//   - width, height, depth: the size, and the number of planes in the file.
//   - used, set: the settings for the planes.
func classic(width, height, depth int, used, set byte) []byte {
	data := []byte{0, 0, 0, 0, 0, byte(width), 0, byte(height), 0, byte(depth), 0, 0, 0, 1, used, set, 0, 0, 0, 0}
	return append(data, formattest.Random((width+15)/16*2*height*depth)...)
}

// newIcon makes the lines of a NewIcon with random pixels.
//
// Parameters:
//   - name: the start of each line.
//   - mark: the letter "B" selects a transparent color.
//   - width, height, count: the size and the number of colors.
//   - all: use all characters. The picture then also has numbers for colors that are not in the palette.
func newIcon(name, mark string, width, height, count int, all bool) []string {
	characters := func(n int) string {
		line := formattest.Random(n)
		for i, c := range line {
			line[i] = c%128 + ' '
			if line[i] > 159 || line[i] == 127 {
				line[i] = 161 + c%48
			}
			if all && c > 240 {
				line[i] = c
			}
		}
		return string(line)
	}
	lines := []string{name + mark + string([]byte{byte(width + '!'), byte(height + '!'), byte(count>>6 + '!'), byte(count&63 + '!')}) + characters(count*24/7+1)}
	for range height * width / 8 {
		lines = append(lines, name+characters(19))
	}
	return lines
}

// part makes a chunk.
func part(name string, data ...byte) []byte {
	chunk := append(big.AppendUint32([]byte(name), uint32(len(data))), data...)
	if len(data)%2 != 0 {
		chunk = append(chunk, 0)
	}
	return chunk
}

// face makes the chunk with the size.
func face(width, height int) []byte { return part("FACE", byte(width-1), byte(height-1), 0, 0, 0, 0) }

// glow makes a chunk with a picture.
//
// Parameters:
//   - transparent, count, flags, depth: the settings.
//   - compression: the methods for the pixels and the palette.
//   - pixels, palette: the data.
func glow(transparent, count, flags, depth byte, compression [2]byte, pixels, palette []byte) []byte {
	data := []byte{transparent, count - 1, flags, compression[0], compression[1], depth}
	data = big.AppendUint16(data, uint16(len(pixels)-1))
	data = big.AppendUint16(data, uint16(len(palette)-1))
	return part("IMAG", slices.Concat(data, pixels, palette)...)
}

// argb makes a chunk with random compressed samples.
func argb(size int) []byte {
	b := bytes.NewBuffer(make([]byte, 10))
	z := zlib.NewWriter(b)
	_, _ = z.Write(formattest.Random(size))
	_ = z.Close()
	return part("ARGB", b.Bytes()...)
}

// runs has 50 values with 3 bits: a run with 41 values, a part that has no function, and 9 different values.
var runs = []byte{216, 0b010_10000, 0b000_00001, 0b000_00101, 0b0_0111001, 0b01110111, 0b00000000, 0, 0, 0}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "old", Format: "WBINFO", Data: icon(parts{picture: classic(20, 11, 2, 3, 0), selected: classic(16, 9, 1, 1, 2)})},
		{Name: "new", Format: "WBINFO", Data: icon(parts{isNew: true, drawer: true, picture: classic(33, 7, 3, 7, 0), selected: classic(9, 9, 4, 5, 2),
			tool: "SYS:Tool", window: "CON:", lines: []string{"A=1", "B=2"}})},
		{Name: "NewIcon", Format: "WBINFO", Data: icon(parts{picture: classic(20, 11, 2, 3, 0),
			lines: slices.Concat([]string{"X", "*** DON'T EDIT ***"}, newIcon("IM1=", "B", 20, 13, 6, false), newIcon("IM2=", "C", 30, 30, 200, true))})},
		{Name: "GlowIcon", Format: "WBINFO", Data: icon(parts{picture: classic(20, 11, 2, 3, 0), beforeForm: "FORM....ICONxx", chunks: [][]byte{face(10, 5),
			glow(2, 8, 3, 3, [2]byte{1, 0}, runs, formattest.Random(24)), part("NONE", 1, 2, 3), glow(0, 8, 0, 8, [2]byte{}, formattest.Random(40), []byte{0})}})},
		{Name: "ARGB", Format: "WBINFO", Data: icon(parts{chunks: [][]byte{face(9, 7), argb(9 * 7 * 4), argb(9*7*4 + 1), argb(100)}})},
		{Name: "cut", Format: "WBINFO", Data: icon(parts{picture: classic(20, 11, 2, 3, 0), tool: "SYS:Tool"})[:200]},
		{Name: "cut chunk", Format: "WBINFO", Data: icon(parts{chunks: [][]byte{face(9, 7), argb(9 * 7 * 4), glow(0, 8, 0, 8, [2]byte{1, 0}, []byte{1, 2}, []byte{0})}})},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "WBINFO"},
		{Name: "mark", Format: "WBINFO", Data: make([]byte, 200)},
		{Name: "no pictures", Format: "WBINFO", Data: icon(parts{tool: "a"})},
		{Name: "width", Format: "WBINFO", Data: icon(parts{picture: classic(0, 9, 1, 1, 0)})},
		{Name: "short", Format: "WBINFO", Data: icon(parts{picture: classic(20, 11, 2, 3, 0)})[:120]},
		{Name: "short drawer", Format: "WBINFO", Data: icon(parts{drawer: true})[:120]},
		{Name: "colors", Format: "WBINFO", Data: icon(parts{lines: newIcon("IM1=", "B", 20, 13, 0, false)})},
		{Name: "missing pixels", Format: "WBINFO", Data: icon(parts{lines: newIcon("IM1=", "B", 20, 13, 9, false)[:2]})},
	},
	Multiple: true,
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestDamaged makes sure that the reader refuses files without a complete picture.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }
