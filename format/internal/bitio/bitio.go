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

// Package bitio writes groups of bits.
package bitio

// Writer writes groups of bits. The first bit is in the high part of a byte.
type Writer struct {
	Out  []byte // The full bytes.
	acc  uint64 // The bits that are not in Out, in the low part.
	have int    // The number of these bits.
}

// Put writes some bits.
//
// Parameters:
//   - value: the bits, in the low part. The other bits must be 0.
//   - n: the number of bits, from 0 to 32.
func (w *Writer) Put(value uint32, n int) {
	w.acc = w.acc<<n | uint64(value)
	for w.have += n; w.have >= 8; {
		w.have -= 8
		w.Out = append(w.Out, byte(w.acc>>w.have))
	}
}

// Align writes zeros.
//
// Parameters:
//   - n: the last byte then contains this number of bits. The value 8 is for a full byte.
func (w *Writer) Align(n int) {
	w.Put(0, (n+8-w.have)%8)
}
