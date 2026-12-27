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

package codec

import (
	"bytes"
	"encoding/binary"

	"github.com/avsuite-go/picturemagic/format/internal/bitio"
)

// These are the special codes and the limits of LZW.
const (
	lzwClear = 256 // Removes all strings.
	lzwEnd   = 257
	lzwFirst = 258 // The first code for a string.
	lzwBits  = 9   // The number of bits of the first codes.
	lzwWide  = 12  // The highest number of bits of a code.
	lzwFull  = 1<<lzwWide - 2
)

// decodeLZW reads the codes of LZW. Files of very old programs have the first bit of a code in the low bits of a byte, and
// change the number of bits one code later.
func decodeLZW(_ *Block, dst, src []byte) error {
	old := len(src) >= 2 && src[0] == 0 && src[1]&1 != 0
	early := 1
	if old {
		src, early = reverse(src), 0
	}
	// Each string is in the output already, thus the table has only its position and its length.
	var table [1 << lzwWide]struct{ start, length int }
	var (
		acc             uint64 // The next bits, in the high part.
		have            int    // The number of bits in acc.
		in, out         int
		width           = lzwBits
		next            = lzwFirst
		last, lastCount int // The position and the length of the previous string. The length 0 is for no string.
	)
	for out < len(dst) {
		if have < width {
			if len(src)-in >= 4 {
				acc |= uint64(binary.BigEndian.Uint32(src[in:])) << (32 - have)
				in += 4
				have += 32
			} else {
				for ; in < len(src); in++ {
					acc |= uint64(src[in]) << (56 - have)
					have += 8
				}
				if have < width {
					return errShort
				}
			}
		}
		var code int
		if old {
			code = reverseCode(int(acc>>(64-width)), width)
		} else {
			code = int(acc >> (64 - width))
		}
		acc <<= width
		have -= width

		switch code {
		case lzwClear:
			width, next, lastCount = lzwBits, lzwFirst, 0
			continue
		case lzwEnd:
			return errShort
		}
		// The new string is the previous one and the first byte of this one. These bytes are adjacent in the output.
		if lastCount > 0 && next < len(table) {
			table[next].start, table[next].length = last, lastCount+1
			next++
			if next+early >= 1<<width && width < lzwWide {
				width++
			}
		}
		last = out
		switch {
		case code < lzwClear:
			dst[out] = byte(code)
			out++
			lastCount = 1
		case code < next:
			entry := table[code]
			lastCount = entry.length
			end := min(out+entry.length, len(dst))
			if entry.start+entry.length <= out {
				out += copy(dst[out:end], dst[entry.start:])
			} else { // The string includes its own first byte.
				for i := entry.start; out < end; i++ {
					dst[out] = dst[i]
					out++
				}
			}
		default:
			return corrupt("a code of LZW")
		}
	}
	return nil
}

// reverseCode returns the bits of a code in the opposite order.
//
// Parameters:
//   - code: the code.
//   - width: the number of bits.
func reverseCode(code, width int) int {
	result := 0
	for range width {
		result = result<<1 | code&1
		code >>= 1
	}
	return result
}

// lzwHash is the number of bits for the hash of a string in the writer.
const lzwHash = 14

// encodeLZW writes the codes of LZW.
func encodeLZW(_ *Block, dst *bytes.Buffer, src []byte) error {
	// An element has the string in the high part and its code in the low part. The value 0 is for no string.
	var table [1 << lzwHash]uint32
	w := bitio.Writer{Out: dst.AvailableBuffer()}
	width, next := lzwBits, lzwFirst
	put := func(code int) {
		w.Put(uint32(code), width)
		next++
		switch {
		case next == lzwFull:
			w.Put(lzwClear, width)
			clear(table[:])
			width, next = lzwBits, lzwFirst
		case next >= 1<<width:
			width++
		}
	}
	w.Put(lzwClear, width)
	if len(src) > 0 {
		prefix := int(src[0])
	bytes:
		for _, v := range src[1:] {
			text := uint32(prefix)<<8 | uint32(v)
			h := text * 2654435761 >> (32 - lzwHash)
			for ; table[h] != 0; h = (h + 1) % (1 << lzwHash) {
				if table[h]>>lzwWide == text {
					prefix = int(table[h] & (1<<lzwWide - 1))
					continue bytes
				}
			}
			table[h] = text<<lzwWide | uint32(next)
			put(prefix)
			prefix = int(v)
		}
		put(prefix)
	}
	w.Put(lzwEnd, width)
	w.Align(8)
	dst.Write(w.Out)
	return nil
}
