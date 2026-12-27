// Copyright (c) 1988-1997 Sam Leffler
// Copyright (c) 1991-1997 Silicon Graphics, Inc.
// The libtiff notice is in the file NOTICE.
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

// Changed: ported to Go from tif_fax3.c, tif_fax3.h, mkg3states.c and t4.h in libtiff 4.5.1.

package codec

import "sync"

// faxCode is a code of the facsimile methods. The first bit is the highest one of its length.
type faxCode struct{ code, length uint16 }

// faxKind tells what a code is.
type faxKind uint8

// These are the values of [faxKind]. The value 0 is for bits that are not a code.
const (
	faxBad  faxKind = iota
	faxRun          // The last part of a run.
	faxPart         // A part of a run. More parts follow.
	faxEOL          // The end of a row.
	faxPass
	faxHorizontal
	faxVertical
	faxExtension
)

// faxEntry tells which code the next bits contain.
type faxEntry struct {
	kind  faxKind
	width uint8
	value int16 // The length of a run, or the distance of a vertical code.
}

// These are the numbers of bits that select an entry in each table.
const (
	faxModeBits  = 7
	faxWhiteBits = 12
	faxBlackBits = 13
)

// faxTables has the tables for the reader.
type faxTables struct {
	mode [1 << faxModeBits]faxEntry
	runs [2][]faxEntry // White and black.
}

// These codes give the relation to the previous row.
var (
	faxPassCode       = faxCode{1, 4}
	faxHorizontalCode = faxCode{1, 3}
	// The codes for the distances from -3 to 3.
	faxVerticalCodes = [7]faxCode{{2, 7}, {2, 6}, {2, 3}, {1, 1}, {3, 3}, {3, 6}, {3, 7}}
)

// faxEOLCode is the mark at the end of a row.
var faxEOLCode = faxCode{1, 12}

// getFaxTables returns the tables for the reader.
var getFaxTables = sync.OnceValue(func() *faxTables {
	t := &faxTables{}
	fillFax(t.mode[:], faxModeBits, faxPassCode, faxEntry{kind: faxPass})
	fillFax(t.mode[:], faxModeBits, faxHorizontalCode, faxEntry{kind: faxHorizontal})
	fillFax(t.mode[:], faxModeBits, faxCode{1, 7}, faxEntry{kind: faxExtension})
	fillFax(t.mode[:], faxModeBits, faxCode{0, 7}, faxEntry{kind: faxEOL})
	for i, c := range faxVerticalCodes {
		fillFax(t.mode[:], faxModeBits, c, faxEntry{kind: faxVertical, value: int16(i - 3)})
	}
	for color, width := range []int{faxWhiteBits, faxBlackBits} {
		table := make([]faxEntry, 1<<width)
		for i, c := range faxRuns[color] {
			if i < 64 {
				fillFax(table, width, c, faxEntry{kind: faxRun, value: int16(i)})
			} else {
				fillFax(table, width, c, faxEntry{kind: faxPart, value: int16(64 * (i - 63))})
			}
		}
		// The last bit of the mark is not in this code, because more zeros can come before it.
		fillFax(table, width, faxCode{0, 11}, faxEntry{kind: faxEOL})
		t.runs[color] = table
	}
	return t
})

// fillFax adds a code to a table.
//
// Parameters:
//   - table: the table.
//   - width: the number of bits that select an entry.
//   - c: the code.
//   - e: the entry without its width.
func fillFax(table []faxEntry, width int, c faxCode, e faxEntry) {
	e.width = uint8(c.length)
	free := width - int(c.length)
	for i := range 1 << free {
		table[int(c.code)<<free|i] = e
	}
}

// faxRuns has the codes for the runs of white and of black pixels. The first 64 codes are for the runs from 0 to 63. The other codes
// are for the runs from 64 to 2560 in steps of 64.
var faxRuns = [2][104]faxCode{
	{
		{0x35, 8}, {0x7, 6}, {0x7, 4}, {0x8, 4}, {0xB, 4}, {0xC, 4}, {0xE, 4}, {0xF, 4},
		{0x13, 5}, {0x14, 5}, {0x7, 5}, {0x8, 5}, {0x8, 6}, {0x3, 6}, {0x34, 6}, {0x35, 6},
		{0x2A, 6}, {0x2B, 6}, {0x27, 7}, {0xC, 7}, {0x8, 7}, {0x17, 7}, {0x3, 7}, {0x4, 7},
		{0x28, 7}, {0x2B, 7}, {0x13, 7}, {0x24, 7}, {0x18, 7}, {0x2, 8}, {0x3, 8}, {0x1A, 8},
		{0x1B, 8}, {0x12, 8}, {0x13, 8}, {0x14, 8}, {0x15, 8}, {0x16, 8}, {0x17, 8}, {0x28, 8},
		{0x29, 8}, {0x2A, 8}, {0x2B, 8}, {0x2C, 8}, {0x2D, 8}, {0x4, 8}, {0x5, 8}, {0xA, 8},
		{0xB, 8}, {0x52, 8}, {0x53, 8}, {0x54, 8}, {0x55, 8}, {0x24, 8}, {0x25, 8}, {0x58, 8},
		{0x59, 8}, {0x5A, 8}, {0x5B, 8}, {0x4A, 8}, {0x4B, 8}, {0x32, 8}, {0x33, 8}, {0x34, 8},
		{0x1B, 5}, {0x12, 5}, {0x17, 6}, {0x37, 7}, {0x36, 8}, {0x37, 8}, {0x64, 8}, {0x65, 8},
		{0x68, 8}, {0x67, 8}, {0xCC, 9}, {0xCD, 9}, {0xD2, 9}, {0xD3, 9}, {0xD4, 9}, {0xD5, 9},
		{0xD6, 9}, {0xD7, 9}, {0xD8, 9}, {0xD9, 9}, {0xDA, 9}, {0xDB, 9}, {0x98, 9}, {0x99, 9},
		{0x9A, 9}, {0x18, 6}, {0x9B, 9}, {0x8, 11}, {0xC, 11}, {0xD, 11}, {0x12, 12}, {0x13, 12},
		{0x14, 12}, {0x15, 12}, {0x16, 12}, {0x17, 12}, {0x1C, 12}, {0x1D, 12}, {0x1E, 12}, {0x1F, 12},
	},
	{
		{0x37, 10}, {0x2, 3}, {0x3, 2}, {0x2, 2}, {0x3, 3}, {0x3, 4}, {0x2, 4}, {0x3, 5},
		{0x5, 6}, {0x4, 6}, {0x4, 7}, {0x5, 7}, {0x7, 7}, {0x4, 8}, {0x7, 8}, {0x18, 9},
		{0x17, 10}, {0x18, 10}, {0x8, 10}, {0x67, 11}, {0x68, 11}, {0x6C, 11}, {0x37, 11}, {0x28, 11},
		{0x17, 11}, {0x18, 11}, {0xCA, 12}, {0xCB, 12}, {0xCC, 12}, {0xCD, 12}, {0x68, 12}, {0x69, 12},
		{0x6A, 12}, {0x6B, 12}, {0xD2, 12}, {0xD3, 12}, {0xD4, 12}, {0xD5, 12}, {0xD6, 12}, {0xD7, 12},
		{0x6C, 12}, {0x6D, 12}, {0xDA, 12}, {0xDB, 12}, {0x54, 12}, {0x55, 12}, {0x56, 12}, {0x57, 12},
		{0x64, 12}, {0x65, 12}, {0x52, 12}, {0x53, 12}, {0x24, 12}, {0x37, 12}, {0x38, 12}, {0x27, 12},
		{0x28, 12}, {0x58, 12}, {0x59, 12}, {0x2B, 12}, {0x2C, 12}, {0x5A, 12}, {0x66, 12}, {0x67, 12},
		{0xF, 10}, {0xC8, 12}, {0xC9, 12}, {0x5B, 12}, {0x33, 12}, {0x34, 12}, {0x35, 12}, {0x6C, 13},
		{0x6D, 13}, {0x4A, 13}, {0x4B, 13}, {0x4C, 13}, {0x4D, 13}, {0x72, 13}, {0x73, 13}, {0x74, 13},
		{0x75, 13}, {0x76, 13}, {0x77, 13}, {0x52, 13}, {0x53, 13}, {0x54, 13}, {0x55, 13}, {0x5A, 13},
		{0x5B, 13}, {0x64, 13}, {0x65, 13}, {0x8, 11}, {0xC, 11}, {0xD, 11}, {0x12, 12}, {0x13, 12},
		{0x14, 12}, {0x15, 12}, {0x16, 12}, {0x17, 12}, {0x1C, 12}, {0x1D, 12}, {0x1E, 12}, {0x1F, 12},
	},
}
