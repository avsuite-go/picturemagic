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

// Changed: ported to Go from tif_next.c and tif_thunder.c in libtiff 4.5.1.

package codec

import "encoding/binary"

// decodeNeXT reads the method of the NeXT computers for images with four levels of gray.
func decodeNeXT(b *Block, dst, src []byte) error {
	const (
		literalRow  = 0
		literalSpan = 0x40
	)
	if b.Bits != 2 || b.Samples != 1 {
		return corrupt("the number of bits for NeXT")
	}
	for i := range dst { // The pixels without data are white.
		dst[i] = 0xff
	}
	for ; len(dst) >= b.RowBytes; dst = dst[b.RowBytes:] {
		row := dst[:b.RowBytes]
		if len(src) == 0 {
			return errShort
		}
		code := src[0]
		src = src[1:]
		switch code {
		case literalRow:
			if len(src) < len(row) {
				return errShort
			}
			src = src[copy(row, src):]
		case literalSpan:
			if len(src) < 4 {
				return errShort
			}
			start, n := int(binary.BigEndian.Uint16(src)), int(binary.BigEndian.Uint16(src[2:]))
			src = src[4:]
			if len(src) < n || start+n > len(row) {
				return errShort
			}
			copy(row[start:], src[:n])
			src = src[n:]
		default:
			for x := 0; ; {
				for range min(int(code&0x3f), b.Width-x) {
					shift := 6 - x%4*2
					row[x/4] = row[x/4]&^(3<<shift) | code>>6<<shift
					x++
				}
				if x >= b.Width {
					break
				}
				if len(src) == 0 {
					return errShort
				}
				code = src[0]
				src = src[1:]
			}
		}
	}
	return nil
}

// These are the differences of ThunderScan. The number thunderSkip is for a code without a pixel.
const thunderSkip = 100

var (
	thunderDeltas2 = [4]int{0, 1, thunderSkip, -1}
	thunderDeltas3 = [8]int{0, 1, 2, 3, thunderSkip, -3, -2, -1}
)

// decodeThunder reads the method of ThunderScan for images with 16 levels of gray.
func decodeThunder(b *Block, dst, src []byte) error {
	if b.Bits != 4 || b.Samples != 1 {
		return corrupt("the number of bits for ThunderScan")
	}
	for ; len(dst) >= b.RowBytes; dst = dst[b.RowBytes:] {
		x, last := 0, 0
		put := func(v int) {
			last = v & 15
			if x < b.Width {
				dst[x/2] |= byte(last << (4 - x%2*4))
			}
			x++
		}
		for x < b.Width {
			if len(src) == 0 {
				return errShort
			}
			code := int(src[0])
			src = src[1:]
			switch code >> 6 {
			case 0:
				for range code {
					put(last)
				}
			case 1:
				for shift := 4; shift >= 0; shift -= 2 {
					if d := thunderDeltas2[code>>shift&3]; d != thunderSkip {
						put(last + d)
					}
				}
			case 2:
				for shift := 3; shift >= 0; shift -= 3 {
					if d := thunderDeltas3[code>>shift&7]; d != thunderSkip {
						put(last + d)
					}
				}
			default:
				put(code)
			}
		}
		if x != b.Width {
			return corrupt("the length of a row")
		}
	}
	return nil
}
