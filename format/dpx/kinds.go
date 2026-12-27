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

// Changed: ported to Go from coders/dpx.c in ImageMagick 7.1.2-39.

package dpx

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/geometry"
)

// border is a field with four numbers of 16 bits: the width, the height and the position of a border.
type border struct{}

// Text returns the numbers as a geometry.
func (border) Text(data []byte, order binary.ByteOrder) (string, bool) {
	width, height := order.Uint16(data), order.Uint16(data[2:])
	return fmt.Sprintf("%dx%d+%d+%d", width, height, order.Uint16(data[4:]), order.Uint16(data[6:])),
		width != math.MaxUint16 && height != math.MaxUint16
}

// Put writes the numbers of a geometry.
func (border) Put(data []byte, order binary.ByteOrder, text string) {
	v := parse(text)
	for i, number := range []float64{v.Rho, v.Sigma, v.Xi, v.Psi} {
		order.PutUint16(data[2*i:], uint16(int64(number+0.5)))
	}
}

// ratio is a field with two numbers of 32 bits: the relation between the width and the height of a pixel.
type ratio struct{}

// Text returns the two numbers with an "x" between them.
func (ratio) Text(data []byte, order binary.ByteOrder) (string, bool) {
	width, height := order.Uint32(data), order.Uint32(data[4:])
	return fmt.Sprintf("%dx%d", width, height), width != math.MaxUint32 && height != math.MaxUint32
}

// Put writes the first two numbers of a geometry.
func (ratio) Put(data []byte, order binary.ByteOrder, text string) {
	v := parse(text)
	order.PutUint32(data, uint32(int64(v.Rho+0.5)))
	order.PutUint32(data[4:], uint32(int64(v.Sigma+0.5)))
}

// parse returns the numbers of a geometry. A height that is not there is the same as the width.
func parse(text string) geometry.Values {
	v, flags := geometry.Parse(text)
	if !flags.Has(geometry.HasHeight) {
		v.Sigma = v.Rho
	}
	return v
}
