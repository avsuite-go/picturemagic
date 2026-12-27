// Copyright (c) 2018, Even Rouault
// Author: <even.rouault at spatialys.com>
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

// Changed: ported to Go from tif_lerc.c in libtiff 4.5.1.

package codec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/tiff/internal/lerc"
)

// These are the values for [LERCOptions.Extra].
const (
	lercOnly = iota
	lercDeflate
	lercZstd
)

// LERCVersion is the version of the format LERC that the port writes. It is the first value of the tag LercParameters.
const LERCVersion = 4

// LERCOptions has the settings that only the LERC method uses.
type LERCOptions struct {
	// Extra is the second value of the tag LercParameters: 0 for LERC only, 1 if Deflate also compresses the data, or 2 for
	// Zstandard. The writer uses only LERC.
	Extra uint32
	// Alpha tells that the last sample is an alpha channel, and that the colors are not multiplied by it. LERC can store such a
	// channel as a mask.
	Alpha bool
	// Signed tells the writer that the samples are integers with a sign.
	Signed bool
}

// lercMargin is the space for data that LERC does not make smaller.
const lercMargin = 1 << 12

// decodeLERC reads data of LERC.
func decodeLERC(b *Block, dst, src []byte) error {
	var err error
	limit := int64(len(dst)) + int64(len(dst)/3) + lercMargin
	switch b.LERC.Extra {
	case lercOnly:
	case lercDeflate:
		src, err = inflate(src, limit)
	case lercZstd:
		src, err = unpackZstd(src, limit)
	default:
		err = fmt.Errorf("the compression number %d for LERC data: %w", b.LERC.Extra, format.ErrUnsupported)
	}
	if err != nil {
		return err
	}
	m, err := lerc.Decode(src, b.Width, len(dst)/b.RowBytes, b.Samples)
	if errors.Is(err, lerc.ErrUnsupported) {
		return fmt.Errorf("%w (%w)", err, format.ErrUnsupported)
	} else if err != nil {
		return fmt.Errorf("%w (%w)", err, format.ErrCorrupt)
	}
	mask := b.LERC.Alpha && m.Type == lerc.Uint8 && m.Depth == b.Samples-1
	if 8*m.Type.Size() != b.Bits || (m.Type >= lerc.Float32) != b.Float || m.Depth != b.Samples && !mask {
		return corrupt("the type of the LERC data")
	}
	if mask {
		for k := range len(dst) / b.Samples {
			pixel := dst[k*b.Samples:][:b.Samples]
			copy(pixel, m.Pix[k*m.Depth:][:m.Depth])
			if m.Valid == nil || m.Valid[k] {
				pixel[m.Depth] = 0xff
			}
		}
		return nil
	}
	copy(dst, m.Pix)
	if b.Float {
		setNaN(dst, m)
	}
	return nil
}

// setNaN writes NaN for the pixels that have no value.
//
// Parameters:
//   - dst: the samples.
//   - m: the image with the mask.
func setNaN(dst []byte, m *lerc.Image) {
	size := m.Type.Size()
	nan := math.Float64bits(math.NaN()) &^ 1
	if m.Type == lerc.Float32 {
		nan = uint64(math.Float32bits(float32(math.NaN())))
	}
	for k, valid := range m.Valid {
		if valid {
			continue
		}
		for i := range m.Depth * size {
			dst[k*m.Depth*size+i] = byte(nan >> (8 * (i % size)))
		}
	}
}

// encodeLERC writes data of LERC without loss. If the alpha channel has only the values 0 and 255, it becomes a mask. Then the colors
// of the transparent pixels are not in the file.
func encodeLERC(b *Block, dst *bytes.Buffer, src []byte) error {
	types := map[int]lerc.Type{8: lerc.Uint8, 16: lerc.Uint16, 32: lerc.Uint32}
	if b.LERC.Signed {
		types = map[int]lerc.Type{8: lerc.Int8, 16: lerc.Int16, 32: lerc.Int32}
	}
	if b.Float {
		types = map[int]lerc.Type{32: lerc.Float32, 64: lerc.Float64}
	}
	t, found := types[b.Bits]
	if !found {
		return fmt.Errorf("LERC data with samples of %d bits: %w", b.Bits, format.ErrUnsupported)
	}
	if b.Float && b.BigEndian && hasNaN(src, b.Bits/8) {
		// TIFF changes the order of the bytes before LERC gets them. Thus normal numbers can look like NaN, and LERC would lose them.
		return fmt.Errorf("LERC data for floating-point numbers with the high byte first: %w", format.ErrUnsupported)
	}
	m := &lerc.Image{Type: t, Width: b.Width, Height: len(src) / b.RowBytes, Depth: b.Samples, Pix: src}
	if t == lerc.Uint8 && b.LERC.Alpha && b.Samples > 1 {
		m = maskFromAlpha(m)
	}
	data, err := lerc.Encode(m)
	if err != nil {
		return fmt.Errorf("the writer for LERC: %w", err)
	}
	dst.Write(data)
	return nil
}

// hasNaN tells if some floating-point numbers are NaN.
//
// Parameters:
//   - data: the numbers, with the low byte first.
//   - size: the number of bytes of a number, 4 or 8.
func hasNaN(data []byte, size int) bool {
	for ; len(data) >= size; data = data[size:] {
		var v float64
		if size == 4 {
			v = float64(math.Float32frombits(binary.LittleEndian.Uint32(data)))
		} else {
			v = math.Float64frombits(binary.LittleEndian.Uint64(data))
		}
		if math.IsNaN(v) {
			return true
		}
	}
	return false
}

// maskFromAlpha returns an image where the mask replaces the alpha channel. If the channel has other values than 0 and 255, it
// returns the image without a change.
//
// Parameters:
//   - m: the image. The last sample of a pixel is the alpha channel.
func maskFromAlpha(m *lerc.Image) *lerc.Image {
	last := m.Depth - 1
	out := *m
	out.Depth, out.Valid = last, make([]bool, m.Width*m.Height)
	out.Pix = make([]byte, 0, last*len(out.Valid))
	for k := range out.Valid {
		pixel := m.Pix[k*m.Depth:][:m.Depth]
		if alpha := pixel[last]; alpha != 0 && alpha != 0xff {
			return m
		}
		out.Valid[k] = pixel[last] != 0
		out.Pix = append(out.Pix, pixel[:last]...)
	}
	return &out
}
