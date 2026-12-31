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

package pes_test

import (
	"encoding/binary"
	"slices"
	"testing"

	_ "github.com/avsuite-go/picturemagic/format/pes" // The format to test.
	_ "github.com/avsuite-go/picturemagic/format/svg"
	"github.com/avsuite-go/picturemagic/internal/formattest"
)

// file makes a file.
//
// Parameters:
//   - colors: the numbers of the colors.
//   - stitches: the instructions.
func file(colors []byte, stitches ...byte) []byte {
	header := binary.LittleEndian.AppendUint32([]byte("#PES0001"), 20)
	list := append([]byte{byte(len(colors) - 1)}, colors...)
	return slices.Concat(header, make([]byte, 8+48), list, make([]byte, 560-48-len(list)), stitches)
}

// These are the stitches of a pattern with three colors. The second block is empty.
var stitches = []byte{5, 7, 20, 0x70, 0x80, 90, 0x80, 60, 0xfe, 0xb0, 1, 0xfe, 0xb0, 2, 0x8f, 0xe0, 3, 10, 0x8f, 0xd0, 0x41, 9, 0xfe, 0xb0, 1, 30, 30, 0x6a, 12, 0xff, 0}

// suite has the files for the tests.
var suite = formattest.Suite{
	Files: []formattest.File{
		{Name: "three colors", Format: "PES", Data: file([]byte{5, 1, 13, 6}, stitches...)},
		{Name: "few colors", Format: "PES", Data: file([]byte{200}, stitches...)},
		{Name: "no end", Format: "PES", Data: file([]byte{7}, stitches[:len(stitches)-2]...)},
	},
	Damaged: []formattest.File{
		{Name: "empty", Format: "PES"},
		{Name: "header", Format: "PES", Data: []byte("#PES0001\x01\x00\x00\x00 and more")},
		{Name: "position", Format: "PES", Data: []byte("#PES0001\x14\x00\x00\x00 and more")},
		{Name: "short", Format: "PES", Data: file([]byte{5}, stitches...)[:200]},
		{Name: "no stitches", Format: "PES", Data: file([]byte{5}, 0xff, 0)},
		{Name: "one stitch", Format: "PES", Data: file([]byte{5}, 5, 5, 0xff, 0)},
		{Name: "many colors", Format: "PES", Data: file([]byte{5}, slices.Repeat([]byte{0xfe, 0xb0, 0}, 300)...)},
	},
}

// TestDecode compares the reader with the C program.
func TestDecode(t *testing.T) { suite.Decode(t) }

// TestDamaged makes sure that the reader refuses damaged files.
func TestDamaged(t *testing.T) { suite.Refuse(t) }

// FuzzDecode makes sure that no file stops the program.
func FuzzDecode(f *testing.F) { suite.Fuzz(f) }
