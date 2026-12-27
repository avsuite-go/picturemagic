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
	"bytes"
	"fmt"

	"github.com/avsuite-go/imagelibs/webp"

	"github.com/avsuite-go/picturemagic/format"
)

// checkWebP returns an error if WebP cannot have the samples of a block.
func checkWebP(b *Block) error {
	if b.Samples != 3 && b.Samples != 4 || b.Bits != 8 || b.Float {
		return fmt.Errorf("WebP data with %d samples of %d bits in a pixel: %w", b.Samples, b.Bits, format.ErrUnsupported)
	}
	return nil
}

// decodeWebP reads a WebP file.
func decodeWebP(b *Block, dst, src []byte) error {
	if err := checkWebP(b); err != nil {
		return err
	}
	rows := len(dst) / b.RowBytes
	if width, height, err := webp.DecodedSize(src, nil); err != nil || width != b.Width || height < rows {
		return corrupt("the size of the WebP data")
	} else if b.Samples == 3 || height > rows {
		pixels := make([]byte, 4*width*height)
		if err := webp.DecodeRGBA(src, pixels, 4*width, nil); err != nil {
			return fmt.Errorf("the WebP data: %w (%v)", format.ErrCorrupt, err)
		}
		for i := range width * rows {
			copy(dst[i*b.Samples:][:b.Samples], pixels[4*i:])
		}
		return nil
	}
	if err := webp.DecodeRGBA(src, dst, b.RowBytes, nil); err != nil {
		return fmt.Errorf("the WebP data: %w (%v)", format.ErrCorrupt, err)
	}
	return nil
}

// encodeWebP writes a WebP file.
func encodeWebP(b *Block, dst *bytes.Buffer, src []byte) error {
	if err := checkWebP(b); err != nil {
		return err
	}
	o := webp.NewEncodeOptions()
	o.Quality, o.Lossless = float32(b.Level), b.Level >= 100
	o.Exact = o.Lossless // Keep the colors of transparent pixels.
	pixels := src
	if b.Samples == 3 {
		pixels = make([]byte, len(src)/3*4)
		for i := range len(src) / 3 {
			copy(pixels[4*i:], src[3*i:3*i+3])
			pixels[4*i+3] = 0xff
		}
	}
	file, err := webp.EncodeRGBA(pixels, b.Width, len(src)/b.RowBytes, 4*b.Width, o)
	if err != nil {
		return fmt.Errorf("the writer for WebP: %w", err)
	}
	dst.Write(file)
	return nil
}
