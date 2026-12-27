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

// Changed: ported to Go from MagickCore/cipher.c in ImageMagick 7.1.2-39. AES and SHA-256 are from the Go library.

// Package cipher makes the pixels of an image unreadable without a key.
//
// The size and the metadata stay readable. The package does not find out if a person changed the pixels.
package cipher

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"slices"

	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// ErrKey is the error for a key that is too short.
var ErrKey = errors.New("the key must have two bytes or more")

// These are the properties that tell how the pixels were changed.
const (
	typeProperty  = "cipher:type"
	modeProperty  = "cipher:mode"
	nonceProperty = "cipher:nonce"
)

// Encipher returns an image with unreadable pixels. The new properties of the image tell the method, but not the key.
//
// The samples get the depth of the image, so they can lose precision. The same key gives the same changes for all images with the same
// number of pixels. A person who has two such images can thus find out the difference between them.
//
// Parameters:
//   - m: the image. It does not change.
//   - key: the key, which is usually the contents of a file. It must have two bytes or more, and a random key with 64 bytes is best.
func Encipher(m *raster.Image, key []byte) (*raster.Image, error) {
	if len(key) < 2 {
		return nil, ErrKey
	}
	result, digest, err := change(m, key)
	if err != nil {
		return nil, err
	}
	result.Properties.Set(typeProperty, "AES")
	result.Properties.Set(modeProperty, "CTR")
	result.Properties.Set(nonceProperty, hex.EncodeToString(digest))
	return result, nil
}

// Decipher returns the original image. If the key is not correct, the result has random pixels, and there is no error.
//
// Parameters:
//   - m: an image from [Encipher]. It does not change.
//   - key: the key from the call of [Encipher].
func Decipher(m *raster.Image, key []byte) (*raster.Image, error) {
	result, _, err := change(m, key)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{typeProperty, modeProperty, nonceProperty} {
		result.Properties.Delete(name)
	}
	return result, nil
}

// change combines the bytes of the pixels with a sequence that comes from the key. If you do this two times, you get the original bytes.
//
// Parameters:
//   - m: the image.
//   - key: the key. The first half selects the start of the sequence, and the second half is the key for AES.
func change(m *raster.Image, key []byte) (result *raster.Image, digest []byte, err error) {
	if m, err = m.Direct(false, false); err != nil {
		return nil, nil, err
	}
	result = m.Clone()
	half := len(key) / 2
	block, err := aes.NewCipher(fit(key[half:]))
	if err != nil {
		return nil, nil, err
	}
	start := binary.LittleEndian.AppendUint64(bytes.Clone(key[:half]), uint64(m.Width())*uint64(m.Height()))
	sum := sha256.Sum256(start)
	stream := cipher.NewCTR(block, sum[:aes.BlockSize])

	layout := samples.Layout{Depth: min(max(m.Depth, 1), 64)}
	pack, unpack := layout.Packer(), layout.Unpacker()
	size := layout.RowSize(len(m.Row(0)))
	// Each row starts with a new block of AES. The last block of a row can thus have bytes that are not in use.
	row := make([]byte, (size+aes.BlockSize-1)/aes.BlockSize*aes.BlockSize)
	hasBits := m.Depth <= 1 && m.Space.IsGray() && m.Has(raster.Alpha)
	for y := range m.Height() {
		if hasBits { // In this format, a pixel that is not fully opaque becomes transparent.
			for pixel := range slices.Chunk(result.Row(y), 2) {
				if pixel[1] != raster.Max {
					pixel[1] = 0
				}
			}
		}
		pack(row, result.Row(y))
		stream.XORKeyStream(row, row)
		unpack(result.Row(y), row[:size])
	}
	return result, sum[:], nil
}

// fit returns a key with a length that AES accepts. It adds zeros to a short key, and removes the end of a long key.
func fit(key []byte) []byte {
	size := 16
	switch {
	case len(key) >= 32:
		size = 32
	case len(key) >= 24:
		size = 24
	}
	result := make([]byte, size)
	copy(result, key)
	return result
}
