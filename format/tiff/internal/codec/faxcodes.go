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

import (
	"sync"

	"github.com/avsuite-go/picturemagic/format/internal/faxcode"
)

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

// getFaxTables returns the tables for the reader.
var getFaxTables = sync.OnceValue(func() *faxTables {
	t := &faxTables{}
	fillFax(t.mode[:], faxModeBits, faxcode.Pass, faxEntry{kind: faxPass})
	fillFax(t.mode[:], faxModeBits, faxcode.Horizontal, faxEntry{kind: faxHorizontal})
	fillFax(t.mode[:], faxModeBits, faxcode.Code{Bits: 1, Length: 7}, faxEntry{kind: faxExtension})
	fillFax(t.mode[:], faxModeBits, faxcode.Code{Bits: 0, Length: 7}, faxEntry{kind: faxEOL})
	for i, c := range faxcode.Vertical {
		fillFax(t.mode[:], faxModeBits, c, faxEntry{kind: faxVertical, value: int16(i - 3)})
	}
	for color, width := range []int{faxWhiteBits, faxBlackBits} {
		table := make([]faxEntry, 1<<width)
		for i, c := range faxcode.Runs[color] {
			if i < 64 {
				fillFax(table, width, c, faxEntry{kind: faxRun, value: int16(i)})
			} else {
				fillFax(table, width, c, faxEntry{kind: faxPart, value: int16(64 * (i - 63))})
			}
		}
		// The last bit of the mark is not in this code, because more zeros can come before it.
		fillFax(table, width, faxcode.Code{Bits: 0, Length: 11}, faxEntry{kind: faxEOL})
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
func fillFax(table []faxEntry, width int, c faxcode.Code, e faxEntry) {
	e.width = uint8(c.Length)
	free := width - int(c.Length)
	for i := range 1 << free {
		table[int(c.Bits)<<free|i] = e
	}
}
