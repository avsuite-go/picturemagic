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

// Changed: ported to Go from coders/viff.c in ImageMagick 7.1.2-39.

package viff

import (
	"encoding/binary"
	"math"
)

// storage is the type of the samples or of the colors.
type storage uint32

// These are the types. The type for floating-point numbers with 64 bits is different for samples and for colors.
const (
	storageBit         storage = 0
	storageByte        storage = 1
	storageShort       storage = 2
	storageLong        storage = 4
	storageFloat       storage = 5
	storageColorDouble storage = 7
	storageDouble      storage = 9
)

// isColor tells if the colors of a palette can have the type.
func (s storage) isColor() bool {
	return s == storageByte || s == storageShort || s == storageLong || s == storageFloat || s == storageColorDouble
}

// isSample tells if samples can have the type.
func (s storage) isSample() bool {
	return s == storageBit || s == storageDouble || s.isColor() && s != storageColorDouble
}

// size returns the number of bytes of a number.
func (s storage) size() int {
	switch s {
	case storageShort:
		return 2
	case storageLong, storageFloat:
		return 4
	case storageColorDouble, storageDouble:
		return 8
	}
	return 1
}

// reader returns the function that reads one number. The integers with more than one byte have a sign.
//
// Parameters:
//   - order: the order of the bytes.
func (s storage) reader(order binary.ByteOrder) func(b []byte) float64 {
	switch s {
	case storageShort:
		return func(b []byte) float64 { return float64(int16(order.Uint16(b))) }
	case storageLong:
		return func(b []byte) float64 { return float64(int32(order.Uint32(b))) }
	case storageFloat:
		return func(b []byte) float64 { return float64(math.Float32frombits(order.Uint32(b))) }
	case storageColorDouble, storageDouble:
		return func(b []byte) float64 { return math.Float64frombits(order.Uint64(b)) }
	}
	return func(b []byte) float64 { return float64(b[0]) }
}
