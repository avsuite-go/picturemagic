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

package vips_test

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/avsuite-go/picturemagic/format"
	_ "github.com/avsuite-go/picturemagic/format/vips"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// file makes a file with 3×2 pixels.
//
// Parameters:
//   - order: the order of the bytes.
//   - bands: the number of samples of a pixel.
//   - kind: the type of the samples.
//   - space: the number of the color space.
//   - data: the samples and the text after them.
func file(order binary.AppendByteOrder, bands, kind, space uint32, data []byte) []byte {
	result := []byte{0x08, 0xf2, 0xa6, 0xb6}
	if order == binary.AppendByteOrder(binary.LittleEndian) {
		slices.Reverse(result)
	}
	for _, v := range []uint32{3, 2, bands, 8, kind, 0, space, math.Float32bits(2.5), math.Float32bits(1.5), 0, 0, 0, 0, 0, 0} {
		result = order.AppendUint32(result, v)
	}
	return append(result, data...)
}

// floats returns 60 numbers with 32 or 64 bits. Some of them are not in the usual range.
//
// Parameters:
//   - largest: the usual largest number.
//   - double: the numbers have 64 bits.
func floats(largest float64, double bool) []byte {
	var data []byte
	for i := range 60 {
		v := (float64(i)/40 - 0.1) * largest
		if double {
			data = binary.BigEndian.AppendUint64(data, math.Float64bits(v))
		} else {
			data = binary.BigEndian.AppendUint32(data, math.Float32bits(float32(v)))
		}
	}
	return data
}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: files(),
	Damaged: []formattest.File{
		{Name: "empty", Format: "VIPS"},
		{Name: "header", Format: "VIPS", Data: file(binary.BigEndian, 1, 0, 1, nil)[:60]},
		{Name: "short", Format: "VIPS", Data: file(binary.BigEndian, 3, 0, 22, make([]byte, 17))},
		{Name: "no bands", Format: "VIPS", Data: file(binary.BigEndian, 0, 0, 22, make([]byte, 17))},
		{Name: "many bands", Format: "VIPS", Data: file(binary.BigEndian, 6, 0, 22, make([]byte, 99))},
	},
	Writers: []string{"VIPS"},
	Options: []format.EncodeOptions{{}, formattest.Settings(0, "endian", "LSB")},
}

// files returns files with all types of samples, color spaces and numbers of bands.
func files() []formattest.File {
	var list []formattest.File
	add := func(name string, data []byte) {
		list = append(list, formattest.File{Name: name, Format: "VIPS", Data: data})
	}
	for space := range map[uint32]bool{1: true, 15: true, 17: true, 22: true, 25: true, 26: true} {
		for bands := range uint32(5) {
			if space == 15 && bands < 3 {
				continue // The C program gives black a very small value.
			}
			text := fmt.Sprintf(" of space %d, %d bands", space, bands+1)
			if space < 25 {
				add("8 bits"+text, file(binary.BigEndian, bands+1, 0, space, formattest.Random(6*int(bands+1))))
			}
			add("16 bits"+text, file(binary.LittleEndian, bands+1, 2, space, formattest.Random(12*int(bands+1))))
		}
		largest := map[uint32]float64{1: 255, 17: 255, 25: 65535, 26: 65535}[space]
		if largest == 0 {
			largest = 1
		}
		if space == 15 {
			continue
		}
		add(fmt.Sprintf("32 bits of space %d", space), file(binary.BigEndian, 3, 4, space, formattest.Random(72)))
		add(fmt.Sprintf("float of space %d", space), file(binary.BigEndian, 3, 6, space, floats(largest, false)[:72]))
		add(fmt.Sprintf("double of space %d", space), file(binary.BigEndian, 3, 8, space, floats(largest, true)[:144]))
	}
	add("text", file(binary.BigEndian, 1, 0, 1, []byte("abcdef<?xml version=\"1.0\"?>\n<root/>\n")))
	return list
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestEncode compares the writer with the C program.
func TestEncode(t *testing.T) { suite.Encode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }

// BenchmarkDecode measures the reader.
func BenchmarkDecode(b *testing.B) { suite.BenchmarkDecode(b) }

// BenchmarkEncode measures the writer.
func BenchmarkEncode(b *testing.B) { suite.BenchmarkEncode(b) }
