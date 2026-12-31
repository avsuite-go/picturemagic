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

// Changed: ported to Go from tif_lzw.c in libtiff 4.5.1.

// Package lzw compresses data with the variant of the method LZW in TIFF, PostScript and PDF files. The first bit of a code is the high
// bit of a byte, and the codes get one more bit one code earlier than in GIF files.
package lzw

import "github.com/avsuite-go/picturemagic/format/internal/bitio"

// These are the special codes and the limits of the method.
const (
	clearCode = 256 // Removes all strings.
	endCode   = 257
	firstCode = 258 // The first code for a string.
	firstBits = 9   // The number of bits of the first codes.
	lastBits  = 12  // The highest number of bits of a code.
	hashBits  = 14  // The number of bits for the hash of a string.
)

// Limit is the highest number of codes for the parameter full of [Encode].
const Limit = 1 << lastBits

// encoder writes the codes.
type encoder struct {
	bitio.Writer
	// An element has the string in the high part and its code in the low part. The value 0 is for no string.
	table             [1 << hashBits]uint32
	width, next, full int
}

// start removes all strings.
func (e *encoder) start() {
	clear(e.table[:])
	e.width, e.next = firstBits, firstCode
}

// put writes a code, and counts the string that the reader adds after it.
//
// Parameters:
//   - code: the code.
//   - last: there are no more codes for strings.
func (e *encoder) put(code int, last bool) {
	e.Put(uint32(code), e.width)
	e.next++
	switch {
	case e.next == Limit && last: // The reader does not need the string, and the codes cannot get more bits.
	case e.next == e.full:
		e.Put(clearCode, e.width)
		e.start()
	case e.next >= 1<<e.width:
		e.width++
	}
}

// Encode adds the compressed data to a slice.
//
// Parameters:
//   - dst: the slice.
//   - src: the data.
//   - full: the number of codes after which the table starts again, not more than [Limit]. Programs use different values.
func Encode(dst, src []byte, full int) []byte {
	e := &encoder{Writer: bitio.Writer{Out: dst}, full: full}
	e.start()
	e.Put(clearCode, e.width)
	if len(src) > 0 {
		prefix := int(src[0])
	bytes:
		for _, v := range src[1:] {
			text := uint32(prefix)<<8 | uint32(v)
			h := text * 2654435761 >> (32 - hashBits)
			for ; e.table[h] != 0; h = (h + 1) % (1 << hashBits) {
				if e.table[h]>>lastBits == text {
					prefix = int(e.table[h] & (1<<lastBits - 1))
					continue bytes
				}
			}
			e.table[h] = text<<lastBits | uint32(e.next)
			e.put(prefix, false)
			prefix = int(v)
		}
		e.put(prefix, true)
	}
	e.Put(endCode, e.width)
	e.Align(8)
	return e.Out
}
