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

// Package codec has the compression methods of TIFF files. A block is one strip or one tile, or one plane of it.
//
// The functions use samples whose first byte has the low bits, without regard to the order in the file.
package codec

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/bits"
	"slices"

	"github.com/avsuite-go/picturemagic/format"
)

// Method is the number of a compression method in a TIFF file.
type Method uint16

// These are the values of [Method].
const (
	None        Method = 1
	RLE         Method = 2 // The first method for facsimile, where each row starts with a new byte.
	Fax3        Method = 3
	Fax4        Method = 4
	LZW         Method = 5
	OldJPEG     Method = 6
	JPEG        Method = 7
	Deflate     Method = 8
	NeXT        Method = 32766
	RLEW        Method = 32771 // The same as RLE, but each row starts with a new group of 16 bits.
	PackBits    Method = 32773
	ThunderScan Method = 32809
	PixarLog    Method = 32909
	OldDeflate  Method = 32946
	JBIG        Method = 34661
	SGILog      Method = 34676
	SGILog24    Method = 34677
	LERC        Method = 34887
	LZMA        Method = 34925
	Zstd        Method = 50000
	WebP        Method = 50001
)

// Block describes the contents of a strip or a tile.
type Block struct {
	Method    Method
	Predictor int // 1 for no predictor, 2 for differences of integers, or 3 for differences of floating-point numbers.
	Level     int // The level for the writers of Deflate, LZMA and Zstd, or the quality for WebP.
	JPEG      JPEGOptions
	LERC      LERCOptions

	Width    int  // The number of pixels in a row.
	Samples  int  // The number of samples of a pixel in the block.
	Bits     int  // The number of bits of a sample.
	Float    bool // The samples are floating-point numbers.
	RowBytes int  // The number of bytes in a row without compression.

	BigEndian  bool // The first byte of a sample in the file has the high bits.
	Reversed   bool // The first pixel of a byte in the file is in the low bits.
	TwoRows    bool // Fax3 uses the previous row for some rows.
	Luminance  bool // SGILog has only the luminance, and no color.
	FillToByte bool // The writer of Fax3 ends each mark for the end of a row at the end of a byte.
}

// codec has the functions of a method.
type codec struct {
	// decode fills dst.
	decode func(b *Block, dst, src []byte) error
	// encode adds the compressed data to dst. It is nil if the port cannot write the method.
	encode func(b *Block, dst *bytes.Buffer, src []byte) error
	// growth is the highest number of bytes that one byte of the file can give. The value zero is for no limit.
	growth int
	// predict tells that the method permits [Block.Predictor].
	predict bool
	// native tells that decode itself changes the order of the bytes.
	native bool
	// ordered tells that decode itself uses [Block.Reversed].
	ordered bool
	// fixed tells that the bits of a byte always have the same order, and that [Block.Reversed] has no effect.
	fixed bool
}

// codecs has the methods of the port.
var codecs = map[Method]*codec{
	None:        {decode: decodeNone, encode: encodeNone, growth: 1},
	PackBits:    {decode: decodePackBits, encode: encodePackBits, growth: 64},
	LZW:         {decode: decodeLZW, encode: encodeLZW, growth: 4096, predict: true},
	Deflate:     {decode: decodeDeflate, encode: encodeDeflate, growth: 1100, predict: true},
	OldDeflate:  {decode: decodeDeflate, encode: encodeDeflate, growth: 1100, predict: true},
	LZMA:        {decode: decodeLZMA, encode: encodeLZMA, predict: true},
	Zstd:        {decode: decodeZstd, encode: encodeZstd, predict: true},
	RLE:         {decode: decodeFax, ordered: true},
	RLEW:        {decode: decodeFax, ordered: true},
	Fax3:        {decode: decodeFax, encode: encodeFax, ordered: true},
	Fax4:        {decode: decodeFax, encode: encodeFax, ordered: true},
	JPEG:        {decode: decodeJPEG, encode: encodeJPEG, growth: 2000, native: true, fixed: true},
	WebP:        {decode: decodeWebP, encode: encodeWebP},
	JBIG:        {decode: decodeJBIG, ordered: true},
	LERC:        {decode: decodeLERC, encode: encodeLERC},
	NeXT:        {decode: decodeNeXT},
	ThunderScan: {decode: decodeThunder, growth: 32},
	PixarLog:    {decode: decodePixarLog, growth: 2200, native: true},
	SGILog:      {decode: decodeSGILog, growth: 4 * 128, native: true},
	SGILog24:    {decode: decodeSGILog, growth: 4, native: true},
}

// find returns the functions of a method, or an error that names it.
func find(m Method) (*codec, error) {
	if c := codecs[m]; c != nil {
		return c, nil
	}
	name := map[Method]string{
		OldJPEG: "old JPEG",
	}[m]
	if name == "" {
		name = "number " + fmt.Sprint(uint16(m))
	}
	return nil, fmt.Errorf("the compression %s: %w", name, format.ErrUnsupported)
}

// corrupt returns an error for damaged data.
//
// Parameters:
//   - problem: the part of the message that tells the problem.
func corrupt(problem string) error { return fmt.Errorf("%s: %w", problem, format.ErrCorrupt) }

// errShort is the error for compressed data that ends before the last pixel.
var errShort = corrupt("some compressed data are missing")

// Check tells if the port can read a method. It also tells if a number of bytes in a file can be sufficient for an image.
//
// Parameters:
//   - m: the method.
//   - packed: the number of bytes in the file.
//   - size: the number of bytes of the image without compression.
func Check(m Method, packed, size int64) error {
	c, err := find(m)
	if err != nil {
		return err
	}
	if packed == 0 || c.growth > 0 && size/int64(c.growth) > packed {
		return errShort
	}
	return nil
}

// CanEncode tells if the port can write a method.
func CanEncode(m Method) bool { return codecs[m] != nil && codecs[m].encode != nil }

// CanPredict tells if a method permits [Block.Predictor].
func CanPredict(m Method) bool { return codecs[m] != nil && codecs[m].predict }

// Decode removes the compression.
//
// Parameters:
//   - dst: the destination, which gives the number of bytes. Its bytes must be 0.
//   - src: the bytes of the file.
func (b *Block) Decode(dst, src []byte) error {
	c, err := find(b.Method)
	if err != nil {
		return err
	}
	if b.Reversed && !c.ordered && !c.fixed {
		src = reverse(src)
	}
	if err := c.decode(b, dst, src); err != nil {
		return err
	}
	if c.predict && b.Predictor > 1 {
		return b.addDifferences(dst)
	}
	if b.BigEndian && !c.native {
		swap(dst, b.Bits)
	}
	return nil
}

// Encode returns the compressed data for a block. The function can change the bytes of src.
//
// Parameters:
//   - src: the bytes without compression.
func (b *Block) Encode(src []byte) ([]byte, error) {
	c, err := find(b.Method)
	if err != nil {
		return nil, err
	}
	if c.encode == nil {
		return nil, fmt.Errorf("the writer for the compression number %d: %w", b.Method, format.ErrUnsupported)
	}
	if c.predict && b.Predictor > 1 {
		if err := b.takeDifferences(src); err != nil {
			return nil, err
		}
	} else if b.BigEndian {
		swap(src, b.Bits)
	}
	var out bytes.Buffer
	if err := c.encode(b, &out, src); err != nil {
		return nil, err
	}
	if b.Reversed && !c.fixed {
		return reverse(out.Bytes()), nil
	}
	return out.Bytes(), nil
}

// reverse returns a copy where the first bit of each byte is the last one.
func reverse(src []byte) []byte {
	dst := make([]byte, len(src))
	for i, v := range src {
		dst[i] = bits.Reverse8(v)
	}
	return dst
}

// swap changes the order of the bytes in each sample. It does nothing if the samples do not have 16, 24, 32 or 64 bits.
//
// Parameters:
//   - data: the samples.
//   - depth: the number of bits of a sample.
func swap(data []byte, depth int) {
	switch depth {
	case 16:
		for ; len(data) >= 2; data = data[2:] {
			data[0], data[1] = data[1], data[0]
		}
	case 24:
		for ; len(data) >= 3; data = data[3:] {
			data[0], data[2] = data[2], data[0]
		}
	case 32:
		for ; len(data) >= 4; data = data[4:] {
			binary.LittleEndian.PutUint32(data, binary.BigEndian.Uint32(data))
		}
	case 64:
		for ; len(data) >= 8; data = data[8:] {
			slices.Reverse(data[:8])
		}
	}
}

// decodeNone copies data without compression.
func decodeNone(_ *Block, dst, src []byte) error {
	if len(src) < len(dst) {
		return errShort
	}
	copy(dst, src)
	return nil
}

// encodeNone writes data without compression.
func encodeNone(_ *Block, dst *bytes.Buffer, src []byte) error {
	dst.Write(src)
	return nil
}
