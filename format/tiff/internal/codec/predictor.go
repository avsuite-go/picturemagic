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

// Changed: ported to Go from tif_predict.c in libtiff 4.5.1.

package codec

import (
	"encoding/binary"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// checkPredictor returns an error if the predictor is not possible for the samples.
func (b *Block) checkPredictor() error {
	switch {
	case b.Predictor == 2 && (b.Bits == 8 || b.Bits == 16 || b.Bits == 32 || b.Bits == 64):
		return nil
	case b.Predictor == 3 && b.Float && (b.Bits == 16 || b.Bits == 24 || b.Bits == 32 || b.Bits == 64):
		return nil
	}
	return fmt.Errorf("the predictor %d with %d bits: %w", b.Predictor, b.Bits, format.ErrUnsupported)
}

// order returns the order of the bytes in the file.
func (b *Block) order() binary.ByteOrder {
	if b.BigEndian {
		return binary.BigEndian
	}
	return binary.LittleEndian
}

// addDifferences changes the differences between adjacent pixels to samples whose first byte has the low bits.
func (b *Block) addDifferences(data []byte) error {
	if err := b.checkPredictor(); err != nil {
		return err
	}
	stride := b.Samples * b.Bits / 8
	if b.RowBytes%stride != 0 {
		return corrupt("the size of a row")
	}
	var plane []byte
	for ; len(data) >= b.RowBytes; data = data[b.RowBytes:] {
		row := data[:b.RowBytes]
		if b.Predictor == 3 {
			addBytes(row, b.Samples)
			plane = append(plane[:0], row...)
			joinBytes(row, plane, b.Bits/8)
			continue
		}
		if b.BigEndian {
			swap(row, b.Bits)
		}
		switch b.Bits {
		case 8:
			addBytes(row, stride)
		case 16:
			for i := stride; i+1 < len(row); i += 2 {
				binary.LittleEndian.PutUint16(row[i:], binary.LittleEndian.Uint16(row[i:])+binary.LittleEndian.Uint16(row[i-stride:]))
			}
		case 32:
			for i := stride; i+3 < len(row); i += 4 {
				binary.LittleEndian.PutUint32(row[i:], binary.LittleEndian.Uint32(row[i:])+binary.LittleEndian.Uint32(row[i-stride:]))
			}
		case 64:
			for i := stride; i+7 < len(row); i += 8 {
				binary.LittleEndian.PutUint64(row[i:], binary.LittleEndian.Uint64(row[i:])+binary.LittleEndian.Uint64(row[i-stride:]))
			}
		}
	}
	return nil
}

// addBytes adds to each byte the byte before it.
//
// Parameters:
//   - row: the bytes.
//   - stride: the distance between the two bytes.
func addBytes(row []byte, stride int) {
	if len(row) < stride {
		return
	}
	before := row[:len(row)-stride]
	after := row[stride:][:len(before)]
	for i := range before {
		after[i] += before[i]
	}
}

// joinBytes makes floating-point numbers. In the file, the first bytes of all numbers come first, and then all second bytes.
//
// Parameters:
//   - dst: the numbers. The first byte has the low bits.
//   - src: the bytes of the file. The first group of bytes has the high bits.
//   - size: the number of bytes of a number.
func joinBytes(dst, src []byte, size int) {
	n := len(src) / size
	for k := range size {
		group := src[k*n:][:n]
		for i, v := range group {
			dst[i*size+size-1-k] = v
		}
	}
}

// takeDifferences is the opposite of [Block.addDifferences]. The result has the order of bytes of the file.
func (b *Block) takeDifferences(data []byte) error {
	if err := b.checkPredictor(); err != nil {
		return err
	}
	stride, order := b.Samples*b.Bits/8, b.order()
	var numbers []byte
	for ; len(data) >= b.RowBytes; data = data[b.RowBytes:] {
		row := data[:b.RowBytes]
		if b.Predictor == 3 {
			numbers = append(numbers[:0], row...)
			splitBytes(row, numbers, b.Bits/8)
			subtractBytes(row, b.Samples)
			continue
		}
		switch b.Bits {
		case 8:
			subtractBytes(row, stride)
		case 16:
			for i := len(row) - 2; i >= 0; i -= 2 {
				v := binary.LittleEndian.Uint16(row[i:])
				if i >= stride {
					v -= binary.LittleEndian.Uint16(row[i-stride:])
				}
				order.PutUint16(row[i:], v)
			}
		case 32:
			for i := len(row) - 4; i >= 0; i -= 4 {
				v := binary.LittleEndian.Uint32(row[i:])
				if i >= stride {
					v -= binary.LittleEndian.Uint32(row[i-stride:])
				}
				order.PutUint32(row[i:], v)
			}
		case 64:
			for i := len(row) - 8; i >= 0; i -= 8 {
				v := binary.LittleEndian.Uint64(row[i:])
				if i >= stride {
					v -= binary.LittleEndian.Uint64(row[i-stride:])
				}
				order.PutUint64(row[i:], v)
			}
		}
	}
	return nil
}

// subtractBytes is the opposite of [addBytes].
func subtractBytes(row []byte, stride int) {
	for i := len(row) - 1; i >= stride; i-- {
		row[i] -= row[i-stride]
	}
}

// splitBytes is the opposite of [joinBytes].
func splitBytes(dst, src []byte, size int) {
	n := len(src) / size
	for k := range size {
		group := dst[k*n:][:n]
		for i := range group {
			group[i] = src[i*size+size-1-k]
		}
	}
}
