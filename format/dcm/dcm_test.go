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

// Changed: ported to Go from coders/xcf.c in ImageMagick 7.1.2-39.
package dcm_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/dcm" // The format to test.
	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/internal/reftest/filetest"
	"github.com/avsuite-go/picturemagic/raster"
)

// builder makes a file.
type builder struct {
	data     []byte
	implicit bool // The elements do not have their types.
	big      bool // The first byte of a number has the high bits.
}

// order returns the order of the bytes.
//
// Parameters:
//   - tag: the element. The elements that describe the file always have the low bits first.
func (b *builder) order(tag uint32) binary.AppendByteOrder {
	if b.big && tag>>16 != 2 {
		return binary.BigEndian
	}
	return binary.LittleEndian
}

// add adds an element.
//
// Parameters:
//   - tag: the group and the number of the element.
//   - kind: the type.
//   - v: the value: a text, bytes, or numbers with 16 bits. The value nil gives a length that is not known.
func (b *builder) add(tag uint32, kind string, v any) {
	var data []byte
	order := b.order(tag)
	switch v := v.(type) {
	case string:
		data = []byte(v)
		if len(data)%2 != 0 {
			data = append(data, ' ')
		}
	case []byte:
		data = v
	case []uint16:
		for _, n := range v {
			data = order.AppendUint16(data, n)
		}
	}
	length := uint32(len(data))
	if v == nil {
		length = 0xffffffff
	}
	b.data = order.AppendUint16(b.data, uint16(tag>>16))
	b.data = order.AppendUint16(b.data, uint16(tag))
	switch {
	case tag>>16 == 0xfffe || b.implicit && tag>>16 != 2:
		b.data = order.AppendUint32(b.data, length)
	case strings.Contains("OB OW SQ UN UT", kind):
		b.data = append(b.data, kind+"\x00\x00"...)
		b.data = order.AppendUint32(b.data, length)
	default:
		b.data = append(b.data, kind...)
		b.data = order.AppendUint16(b.data, uint16(length))
	}
	b.data = append(b.data, data...)
}

// picture describes a file for a test.
type picture struct {
	syntax            string
	implicit          bool
	width, height     int
	samples           int
	allocated, stored int
	sign, planar      int
	photometric       string
	frames            int
	more              func(b *builder) // Adds more elements before the pixels, or nil.
	pixels            []byte           // The value nil selects bytes without a pattern.
}

// file makes a file.
func (p picture) file() []byte {
	b := &builder{data: append(make([]byte, 128), "DICM"...), implicit: p.implicit, big: p.syntax == "1.2.840.10008.1.2.2"}
	b.add(0x00020000, "UL", []uint16{40, 0})
	b.add(0x00020001, "OB", []byte{0, 1})
	b.add(0x00020010, "UI", p.syntax+"\x00")
	b.add(0x00080008, "CS", "ORIGINAL\\PRIMARY")
	b.add(0x00080060, "CS", "MR")
	b.add(0x00080070, "LO", "PictureMagic test")
	b.add(0x00090010, "LO", "private")
	b.add(0x00180050, "DS", "5.000")
	number := func(tag uint32, v int) { b.add(tag, "US", []uint16{uint16(v)}) }
	number(0x00280002, max(p.samples, 1))
	if p.photometric != "" {
		b.add(0x00280004, "CS", p.photometric)
	}
	if p.planar > 0 {
		number(0x00280006, p.planar)
	}
	if p.frames > 0 {
		b.add(0x00280008, "IS", fmt.Sprintf("%-3d", p.frames))
	}
	number(0x00280010, p.height)
	number(0x00280011, p.width)
	number(0x00280100, p.allocated)
	if p.stored > 0 {
		number(0x00280101, p.stored)
		number(0x00280102, p.stored-1)
	}
	if p.sign >= 0 {
		number(0x00280103, p.sign)
	}
	if p.more != nil {
		p.more(b)
	}
	data := p.pixels
	if strings.HasPrefix(p.syntax, "1.2.840.10008.1.2.4") || strings.HasPrefix(p.syntax, "1.2.840.10008.1.2.5") {
		b.add(0x7fe00010, "OB", nil)
		b.data = append(b.data, data...)
		b.add(0xfffee0dd, "", []byte{})
		return b.data
	}
	if data == nil {
		data = noise((max(p.samples, 1)*p.allocated*p.width*p.height + 7) / 8 * max(p.frames, 1))
	}
	b.add(0x7fe00010, "OW", data)
	return b.data
}

// noise returns bytes without a pattern. The bytes are the same for each call.
func noise(n int) []byte {
	r := rand.New(rand.NewPCG(uint64(n), 7))
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	return data
}

// items puts the parts of compressed frames in a file. The first part is the table of the frames.
func items(parts ...[]byte) []byte {
	b := &builder{}
	for _, part := range parts {
		b.add(0xfffee000, "", part)
	}
	return b.data
}

// runs compresses a frame. Each segment has equal bytes, and bytes without a pattern.
//
// Parameters:
//   - size: the number of pixels.
//   - segments: the number of segments.
func runs(size, segments int) []byte {
	head := binary.LittleEndian.AppendUint32(nil, uint32(segments))
	var data []byte
	for i := range 15 {
		position := 0
		if i < segments {
			position = 64 + len(data)
			for left, part := size, 0; left > 0; part++ {
				n := min(left, 1+(part*37+i)%128)
				if left -= n; part%2 == 0 && n > 1 {
					data = append(data, byte(257-n), byte(part*9))
				} else {
					data = append(append(data, byte(n-1)), noise(n)...)
				}
			}
		}
		head = binary.LittleEndian.AppendUint32(head, uint32(position))
	}
	return append(head, data...)
}

// encode makes a file in a different format.
func encode(t testing.TB, name string, m *raster.Image) []byte {
	var b bytes.Buffer
	if err := format.Encode(&b, []*raster.Image{m}, name, &format.EncodeOptions{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const (
	implicit = "1.2.840.10008.1.2"
	little   = "1.2.840.10008.1.2.1"
	big      = "1.2.840.10008.1.2.2"
	lengths  = "1.2.840.10008.1.2.5"
	jpeg     = "1.2.840.10008.1.2.4.50"
	jpeg2000 = "1.2.840.10008.1.2.4.90"
)

// files returns the files for the tests.
func files(t testing.TB) map[string]picture {
	palette := func(size int) func(b *builder) {
		return func(b *builder) {
			for i := range uint32(3) {
				b.add(0x00281101+i, "US", []uint16{uint16(size), 0, 16})
				values := make([]uint16, size)
				for j := range values {
					values[j] = uint16(j*257*int(i+1) + int(i)*1000)
				}
				b.add(0x00281201+i, "OW", values)
			}
		}
	}
	window := func(values ...string) func(b *builder) {
		return func(b *builder) {
			for i, v := range values {
				if v != "" {
					b.add(0x00281050+uint32(i), "DS", v)
				}
			}
		}
	}
	color, gray := reftest.Noise(t, 40, 30, raster.SRGB), reftest.Noise(t, 40, 30, raster.GRAY)
	first, second := encode(t, "JPEG", color), encode(t, "JPEG", gray)
	codestream := encode(t, "J2K", gray)
	list := map[string]picture{
		"gray 8":            {syntax: little, allocated: 8, stored: 8, photometric: "MONOCHROME2"},
		"inverse 8":         {syntax: little, allocated: 8, stored: 8, photometric: "MONOCHROME1"},
		"no photometric":    {syntax: little, allocated: 8, stored: 8, sign: -1},
		"presentation":      {syntax: little, allocated: 8, stored: 8, more: func(b *builder) { b.add(0x20500020, "CS", "INVERSE") }},
		"only allocated":    {syntax: little, allocated: 8, sign: -1, photometric: "MONOCHROME2"},
		"only allocated 16": {syntax: little, allocated: 16, sign: -1, photometric: "MONOCHROME2"},
		"implicit":          {syntax: implicit, implicit: true, allocated: 16, stored: 12, photometric: "MONOCHROME2"},
		"big":               {syntax: big, allocated: 16, stored: 12, photometric: "MONOCHROME2"},
		"12 of 16":          {syntax: little, allocated: 16, stored: 12, photometric: "MONOCHROME2"},
		"12 of 16 inverse":  {syntax: little, allocated: 16, stored: 12, photometric: "MONOCHROME1"},
		"12 of 16 signed":   {syntax: little, allocated: 16, stored: 12, sign: 1, photometric: "MONOCHROME2"},
		"12 of 12":          {syntax: little, allocated: 12, stored: 12, photometric: "MONOCHROME2"},
		"10 of 16":          {syntax: little, allocated: 16, stored: 10, photometric: "MONOCHROME2"},
		"16":                {syntax: little, allocated: 16, stored: 16, photometric: "MONOCHROME2"},
		"16 inverse":        {syntax: little, allocated: 16, stored: 16, photometric: "MONOCHROME1"},
		"16 signed":         {syntax: little, allocated: 16, stored: 16, sign: 1, photometric: "MONOCHROME2"},
		"16 sign ffff":      {syntax: little, allocated: 16, stored: 16, sign: 0xffff, photometric: "MONOCHROME2"},
		"4 of 8":            {syntax: little, allocated: 8, stored: 4, photometric: "MONOCHROME2"},
		"window":            {syntax: little, allocated: 16, stored: 12, photometric: "MONOCHROME2", more: window("1000", "700", "-10", "1.25")},
		"window center":     {syntax: little, allocated: 16, stored: 12, photometric: "MONOCHROME2", more: window("1000.5\\30", "", "-1024", "")},
		"color 8":           {syntax: little, allocated: 8, stored: 8, samples: 3, photometric: "RGB"},
		"color 5 of 8":      {syntax: little, allocated: 8, stored: 5, samples: 3, photometric: "RGB"},
		"color 16":          {syntax: little, allocated: 16, stored: 16, samples: 3, photometric: "RGB"},
		"color 12":          {syntax: little, allocated: 16, stored: 12, samples: 3, photometric: "RGB"},
		"four samples":      {syntax: little, allocated: 8, stored: 8, samples: 4, photometric: "ARGB"},
		"four samples 16":   {syntax: little, allocated: 16, stored: 16, samples: 4, photometric: "ARGB"},
		"two samples":       {syntax: little, allocated: 8, stored: 8, samples: 2, pixels: noise(3 * 100 * 60)},
		"planes":            {syntax: little, allocated: 8, stored: 8, samples: 3, planar: 1, photometric: "RGB"},
		"two planes":        {syntax: little, allocated: 8, stored: 8, samples: 2, planar: 1},
		"four planes":       {syntax: little, allocated: 8, stored: 8, samples: 4, planar: 1},
		"frames of planes":  {syntax: little, allocated: 8, stored: 8, samples: 3, planar: 1, frames: 3},
		"gray color":        {syntax: little, allocated: 8, stored: 8, samples: 3, pixels: bytes.Repeat([]byte{77}, 3*100*60)},
		"palette":           {syntax: little, allocated: 8, stored: 8, photometric: "PALETTE COLOR ", more: palette(256)},
		"small palette":     {syntax: little, allocated: 8, stored: 8, photometric: "PALETTE COLOR ", more: palette(100), pixels: bytes.Repeat([]byte{7, 99, 50}, 2000)},
		"palette 16":        {syntax: little, allocated: 16, stored: 16, photometric: "PALETTE COLOR ", more: palette(8192), pixels: bytes.Repeat([]byte{7, 9, 50, 2}, 3000)},
		"palette big":       {syntax: big, allocated: 8, stored: 8, photometric: "PALETTE COLOR ", more: palette(256)},
		"lookup":            {syntax: little, allocated: 16, stored: 8, photometric: "MONOCHROME2", more: func(b *builder) { b.add(0x00283006, "US", slope(600)) }},
		"lookup 8":          {syntax: little, allocated: 8, stored: 8, photometric: "MONOCHROME2", more: func(b *builder) { b.add(0x00281200, "US", slope(300)) }},
		"frames":            {syntax: little, allocated: 8, stored: 8, frames: 3, photometric: "MONOCHROME2"},
		"frames 16":         {syntax: little, allocated: 16, stored: 12, frames: 2, photometric: "MONOCHROME2"},
		"sequence": {syntax: little, allocated: 8, stored: 8, photometric: "MONOCHROME2", more: func(b *builder) {
			b.add(0x00081140, "SQ", nil)
			b.add(0xfffee000, "", nil)
			b.add(0x00081150, "UI", "1.2.3.4.5\x00")
			b.add(0xfffee00d, "", []byte{})
			b.add(0xfffee0dd, "", []byte{})
			b.add(0x00200013, "IS", "12")
			b.add(0x00200032, "DS", "-1.5\\2.25\\3")
			b.add(0x00181310, "US", []uint16{0, 256, 256, 0})
			b.add(0x00189087, "FD", []byte{1, 2, 3, 4, 5, 6, 7, 8})
			b.add(0x00186020, "SL", []uint16{1, 0, 2, 0})
			b.add(0x00280034, "IS", "1\\1")
		}},
		"runs 8":           {syntax: lengths, allocated: 8, stored: 8, photometric: "MONOCHROME2", pixels: items(nil, runs(6000, 1))},
		"runs 16":          {syntax: lengths, allocated: 16, stored: 16, photometric: "MONOCHROME2", pixels: items([]byte{8, 0, 0, 0}, runs(6000, 2))},
		"runs 12":          {syntax: lengths, allocated: 16, stored: 12, photometric: "MONOCHROME2", pixels: items([]byte{8, 0, 0, 0}, runs(6000, 2))},
		"runs 16 zero":     {syntax: lengths, allocated: 16, stored: 16, photometric: "MONOCHROME2", pixels: items(make([]byte, 4), runs(6000, 2))},
		"runs 16 no table": {syntax: lengths, allocated: 16, stored: 16, photometric: "MONOCHROME2", pixels: items(nil, runs(6000, 2))},
		"runs color":       {syntax: lengths, allocated: 8, stored: 8, samples: 3, planar: 1, pixels: items([]byte{8, 0, 0, 0}, runs(6000, 3))},
		"runs color mixed": {syntax: lengths, allocated: 8, stored: 8, samples: 3, pixels: items(nil, runs(18000, 1))},
		"runs color 16":    {syntax: lengths, allocated: 16, stored: 16, samples: 3, pixels: items(nil, runs(36000, 1))},
		"runs color 12":    {syntax: lengths, allocated: 16, stored: 12, samples: 3, pixels: items(nil, runs(36000, 1))},
		"runs frames":      {syntax: lengths, allocated: 8, stored: 8, frames: 2, pixels: items(nil, runs(6000, 1), runs(6000, 1))},
		"runs palette":     {syntax: lengths, allocated: 8, stored: 8, more: palette(256), pixels: items(nil, runs(6000, 1))},
		"JPEG":             {syntax: jpeg, allocated: 8, stored: 8, samples: 3, pixels: items(nil, first)},
		"JPEG frames":      {syntax: jpeg, allocated: 8, stored: 8, samples: 3, frames: 2, pixels: items(make([]byte, 8), first, second)},
		"JPEG parts":       {syntax: jpeg, allocated: 8, stored: 8, frames: 3, pixels: items(nil, first[:100], first[100:200], first[200:], second)},
		"JPEG no end":      {syntax: jpeg, allocated: 8, stored: 8, frames: 2, pixels: items(nil, first[:len(first)-2], second)},
		"JPEG 2000":        {syntax: jpeg2000, allocated: 8, stored: 8, samples: 3, frames: 2, pixels: items(nil, codestream, codestream)},
		"JPEG no frames":   {syntax: jpeg, allocated: 8, stored: 8},
		"wrong syntax":     {syntax: implicit + "x", allocated: 8, stored: 8},
		"other syntax":     {syntax: "1.3", allocated: 8, stored: 8},
		"no syntax":        {syntax: "", allocated: 8, stored: 8},
	}
	for name, p := range list {
		p.width, p.height = 100, 60
		list[name] = p
	}
	return list
}

// slope returns numbers that increase.
func slope(n int) []uint16 {
	list := make([]uint16, n)
	for i := range list {
		list[i] = uint16(i * 40)
	}
	return list
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) {
	program := reftest.Find(t)
	for name, p := range files(t) {
		t.Run(name, func(t *testing.T) {
			images := filetest.SameReader(t, program, p.file(), "DCM")
			if damaged := name == "wrong syntax" || name == "JPEG no frames" || name == "runs 16 zero"; (images == nil) != damaged {
				t.Errorf("there are %d images", len(images))
			}
		})
	}
}

// TestSettings compares the settings of the format with the C program.
func TestSettings(t *testing.T) {
	program := reftest.Find(t)
	list := files(t)
	for _, name := range []string{"12 of 16", "16 signed", "window", "window center", "runs 16"} {
		data := list[name].file()
		for i, settings := range [][]string{
			{"dcm:display-range", "reset"}, {"dcm:window", "900x500"}, {"dcm:window", "900"}, {"dcm:window", "x300"}, {"dcm:window", "50x1"},
			{"dcm:rescale", "true"}, {"dcm:rescale", "false", "dcm:window", "40x30"}, {"dcm:fix-byte-order", "true"},
		} {
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, data, "DCM", settings...) })
		}
	}
}

// TestDamaged compares files with errors with the C program.
func TestDamaged(t *testing.T) {
	program := reftest.Find(t)
	list := files(t)
	r := rand.New(rand.NewPCG(3, 4))
	for _, name := range []string{"implicit", "big", "color 8", "palette", "sequence", "runs 16", "frames", "JPEG parts"} {
		data := list[name].file()
		for i := range 25 {
			bad := bytes.Clone(data[:len(data)-i%5*i])
			for range i % 4 {
				bad[132+r.IntN(min(len(bad)-132, 500))] = byte(r.Uint32())
			}
			t.Run(fmt.Sprint(name, " ", i), func(t *testing.T) { filetest.SameReader(t, program, bad, "DCM") })
		}
	}
}

// TestSmall makes sure that a file without an image gives an error.
func TestSmall(t *testing.T) {
	for _, data := range [][]byte{nil, make([]byte, 100), append(make([]byte, 128), "DICM"...), make([]byte, 300)} {
		if _, err := format.Decode(data, "DCM", nil); err == nil {
			t.Errorf("there is no error for %d bytes", len(data))
		}
	}
}

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) {
	for _, p := range files(f) {
		p.width, p.height = 6, 4
		if len(p.pixels) == 0 || strings.HasPrefix(p.syntax, lengths) {
			f.Add(p.file())
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		o := &format.DecodeOptions{Limits: &format.Limits{Width: 1000, Height: 1000, Memory: 1 << 26}}
		format.Decode(data, "DCM", o)
	})
}

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) {
	const size = 1024
	for name, p := range map[string]picture{
		"gray":   {syntax: little, allocated: 16, stored: 12},
		"window": {syntax: little, allocated: 16, stored: 12, more: func(b *builder) { b.add(0x00281053, "DS", "1.5") }},
		"color":  {syntax: little, allocated: 8, stored: 8, samples: 3},
		"runs":   {syntax: lengths, allocated: 16, stored: 16, pixels: items([]byte{8, 0, 0, 0}, runs(size*size, 2))},
	} {
		p.width, p.height = size, size
		data := p.file()
		b.Run(name, func(b *testing.B) {
			o := &format.DecodeOptions{}
			if name == "window" {
				o.Defines.Set("dcm:window", "900x500")
			}
			b.SetBytes(size * size)
			for b.Loop() {
				if _, err := format.Decode(data, "DCM", o); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
