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

// Changed: ported to Go from tif_packbits.c in libtiff 4.5.1.

package codec

import "bytes"

// decodePackBits reads the runs of bytes of the method PackBits.
func decodePackBits(_ *Block, dst, src []byte) error {
	for len(dst) > 0 {
		if len(src) < 2 {
			return errShort
		}
		n := int(int8(src[0]))
		src = src[1:]
		switch {
		case n == -128: // This code has no function.
		case n < 0:
			n = min(1-n, len(dst))
			for i := range dst[:n] {
				dst[i] = src[0]
			}
			dst, src = dst[n:], src[1:]
		default:
			n = min(n+1, len(dst))
			if len(src) < n {
				return errShort
			}
			copy(dst, src[:n])
			dst, src = dst[n:], src[n:]
		}
	}
	return nil
}

// encodePackBits writes runs of bytes. A run does not continue in the next row.
func encodePackBits(b *Block, dst *bytes.Buffer, src []byte) error {
	const longest = 128
	for len(src) > 0 {
		row := src[:min(b.RowBytes, len(src))]
		src = src[len(row):]
		literal := 0 // The number of bytes at the start of the row that are not in the output.
		for i := 0; i < len(row); {
			run := 1
			for run < longest && i+run < len(row) && row[i+run] == row[i] {
				run++
			}
			// A run of two bytes only makes the output smaller if there is no literal before it.
			if run < 3 && (run < 2 || i > literal) {
				i += run
				continue
			}
			writeLiteral(dst, row[literal:i])
			dst.WriteByte(byte(1 - run))
			dst.WriteByte(row[i])
			i += run
			literal = i
		}
		writeLiteral(dst, row[literal:])
	}
	return nil
}

// writeLiteral writes bytes that have no run.
func writeLiteral(dst *bytes.Buffer, src []byte) {
	for len(src) > 0 {
		n := min(len(src), 128)
		dst.WriteByte(byte(n - 1))
		dst.Write(src[:n])
		src = src[n:]
	}
}
