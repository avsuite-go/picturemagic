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

package psd

import (
	"encoding/binary"
	"slices"
)

// reader reads the parts of a file. Unlike [format.Source], it can move to any position, and it can read numbers in the two orders.
type reader struct {
	data  []byte
	at    int
	order binary.ByteOrder
	large bool // The sizes of the layers have 64 bits. This is the difference between PSB and PSD.
	short bool // The reader tried to read after the end of the file.
}

// next returns the next bytes, or nil if there are not sufficient bytes.
//
// Parameters:
//   - n: the number of bytes.
func (r *reader) next(n int) []byte {
	if n < 0 || n > len(r.data)-r.at {
		r.at, r.short = len(r.data), true
		return nil
	}
	r.at += n
	return r.data[r.at-n : r.at : r.at]
}

// seek moves to a position. A position after the end of the file is an error, which [reader.short] shows.
func (r *reader) seek(position int) {
	r.short = position < 0 || position > len(r.data)
	r.at = min(max(position, 0), len(r.data))
}

// byte returns the next byte.
func (r *reader) byte() byte {
	if b := r.next(1); b != nil {
		return b[0]
	}
	return 0
}

// uint16 returns the next two bytes as a number.
func (r *reader) uint16() int {
	if b := r.next(2); b != nil {
		return int(r.order.Uint16(b))
	}
	return 0
}

// int16 returns the next two bytes as a number that can be negative.
func (r *reader) int16() int { return int(int16(r.uint16())) }

// uint32 returns the next four bytes as a number.
func (r *reader) uint32() int {
	if b := r.next(4); b != nil {
		return int(int64(r.order.Uint32(b)))
	}
	return 0
}

// int32 returns the next four bytes as a number that can be negative.
func (r *reader) int32() int { return int(int32(uint32(r.uint32()))) }

// size returns a size with 32 or 64 bits. A negative result is not correct, and [reader.next] refuses it.
func (r *reader) size() int {
	if !r.large {
		return r.uint32()
	}
	if b := r.next(8); b != nil {
		return int(r.order.Uint64(b))
	}
	return 0
}

// key returns a name with four letters. The letters are numbers for the file, thus their order can be opposite.
func (r *reader) key() string {
	b := r.next(4)
	if r.order == binary.ByteOrder(binary.LittleEndian) {
		b = slices.Clone(b)
		slices.Reverse(b)
	}
	return string(b)
}
