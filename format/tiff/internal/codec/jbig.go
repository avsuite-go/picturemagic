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

package codec

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/jbig"
)

// decodeJBIG reads black and white pixels.
//
// Parameters:
//   - b: the block. As in the C library, the bits of the data are in the opposite order if Reversed is false.
//   - dst: the pixels.
//   - src: the compressed data.
func decodeJBIG(b *Block, dst, src []byte) error {
	if !b.Reversed {
		src = reverse(src)
	}
	h, src, err := jbig.ParseHeader(src)
	if err != nil {
		return err
	}
	if b.Bits != 1 || b.Samples != 1 || h.Planes != 1 {
		return fmt.Errorf("JBIG data with several planes: %w", format.ErrUnsupported)
	}
	rows := len(dst) / b.RowBytes
	if int64(h.Width) != int64(b.Width) || !h.Limit(rows) {
		return corrupt("the size of the JBIG data")
	}
	planes, _, err := h.Decode(src)
	if err != nil {
		return err
	}
	for y := range planes[0].Height {
		packBits(dst[y*b.RowBytes:][:b.RowBytes], planes[0].Row(y))
	}
	return nil
}

// packBits puts eight pixels into each byte. The first pixel is in the high bit.
//
// Parameters:
//   - dst: the bytes, which must be 0.
//   - row: the pixels, with one byte for each of them.
func packBits(dst, row []byte) {
	for i, v := range row {
		dst[i/8] |= v << (7 - i%8)
	}
}
