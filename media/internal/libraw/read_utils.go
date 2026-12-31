// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from read_utils.cpp in LibRaw 0.22.3.

package libraw

import (
	"encoding/binary"
	"math"
)

// littleEndian is the mark of the byte order "II". Each other value selects the big-endian order.
const littleEndian = 0x4949

// bigEndian is the mark of the byte order "MM".
const bigEndian = 0x4d4d

// byteOrder gives the byte order that a mark selects.
//
// Parameters:
//   - order: the mark.
func byteOrder(order int16) binary.ByteOrder {
	if order == littleEndian {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

// bytes2 reads a 16-bit number.
//
// Parameters:
//   - order: the mark of the byte order.
//   - s: the data.
func bytes2(order int16, s []byte) uint16 {
	if order == littleEndian {
		return uint16(s[0]) | uint16(s[1])<<8
	}
	return uint16(s[0])<<8 | uint16(s[1])
}

// bytes4 reads a 32-bit number.
//
// Parameters:
//   - order: the mark of the byte order.
//   - s: the data.
func bytes4(order int16, s []byte) uint32 {
	if order == littleEndian {
		return binary.LittleEndian.Uint32(s)
	}
	return binary.BigEndian.Uint32(s)
}

// bytesReal reads a number of a TIFF type.
//
// Parameters:
//   - order: the mark of the byte order.
//   - typ: the TIFF type.
//   - s: the data.
func bytesReal(order int16, typ int, s []byte) float64 {
	fraction := func(a, b float64) float64 {
		if b == 0 {
			return a
		}
		return a / b
	}
	switch typ {
	case exiftagTypeShort:
		return float64(bytes2(order, s))
	case exiftagTypeLong:
		return float64(bytes4(order, s))
	case exiftagTypeRational:
		return fraction(float64(bytes4(order, s)), float64(bytes4(order, s[4:])))
	case exiftagTypeSshort:
		return float64(int16(bytes2(order, s)))
	case exiftagTypeSlong:
		return float64(int32(bytes4(order, s)))
	case exiftagTypeSrational:
		return fraction(float64(int32(bytes4(order, s))), float64(int32(bytes4(order, s[4:]))))
	case exiftagTypeFloat:
		return float64(bitsToFloat(bytes4(order, s)))
	case exiftagTypeDouble:
		return math.Float64frombits(byteOrder(order).Uint64(s))
	default:
		return float64(s[0])
	}
}

// bitsToFloat reads the bits of a 32-bit float, and gives 0 for a value that is not finite.
//
// Parameters:
//   - i: the bits.
func bitsToFloat(i uint32) float32 {
	f := math.Float32frombits(i)
	if isNaN(f) || isInf(f) {
		return 0
	}
	return f
}

// sget2Rev reads a 16-bit number in the other byte order. Some fields of Canon files have it.
//
// Parameters:
//   - s: the data.
func (lr *libRaw) sget2Rev(s []byte) uint16 {
	if lr.unpacker.order == 0x4d4d {
		return binary.LittleEndian.Uint16(s)
	}
	return binary.BigEndian.Uint16(s)
}

// sget2 reads a 16-bit number from a buffer.
//
// Parameters:
//   - s: the data.
func (lr *libRaw) sget2(s []byte) uint16 { return bytes2(lr.unpacker.order, s) }

// sget4 reads a 32-bit number from a buffer.
//
// Parameters:
//   - s: the data.
func (lr *libRaw) sget4(s []byte) uint32 { return bytes4(lr.unpacker.order, s) }

// sgetreal reads a number of a TIFF type from a buffer.
//
// Parameters:
//   - typ: the TIFF type.
//   - s: the data.
func (lr *libRaw) sgetreal(typ int, s []byte) float64 { return bytesReal(lr.unpacker.order, typ, s) }

// get2 reads a 16-bit number from the file. Bytes behind the end of the file are 0xff.
func (lr *libRaw) get2() uint16 {
	b := [2]byte{0xff, 0xff}
	lr.source.input.read(b[:])
	return lr.sget2(b[:])
}

// get4 reads a 32-bit number from the file. Bytes behind the end of the file are 0xff.
func (lr *libRaw) get4() uint32 {
	b := [4]byte{0xff, 0xff, 0xff, 0xff}
	lr.source.input.read(b[:])
	return lr.sget4(b[:])
}

// getint reads a 16-bit or a 32-bit number from the file.
//
// Parameters:
//   - typ: the TIFF type.
func (lr *libRaw) getint(typ int) uint32 {
	if typ == exiftagTypeShort {
		return uint32(lr.get2())
	}
	return lr.get4()
}

// getreal reads a number of a TIFF type from the file.
//
// Parameters:
//   - typ: the TIFF type.
func (lr *libRaw) getreal(typ int) float64 {
	n := 0
	switch typ {
	case exiftagTypeShort, exiftagTypeSshort:
		n = 2
	case exiftagTypeLong, exiftagTypeSlong, exiftagTypeFloat:
		n = 4
	case exiftagTypeRational, exiftagTypeSrational, exiftagTypeDouble:
		n = 8
	default:
		return float64(lr.source.input.getChar())
	}
	b := [8]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	lr.source.input.read(b[:n])
	v := lr.sgetreal(typ, b[:n])
	if isNaN(v) || isInf(v) {
		return 0
	}
	return v
}

// getrealf is getreal with 32-bit precision.
//
// Parameters:
//   - typ: the TIFF type.
func (lr *libRaw) getrealf(typ int) float32 { return float32(lr.getreal(typ)) }

// readShorts reads 16-bit numbers in the byte order of the file.
//
// Parameters:
//   - pixel: the place for the numbers. Its length is the number of numbers.
func (lr *libRaw) readShorts(pixel []uint16) {
	b := lr.source.input.next(2 * len(pixel))
	if len(b) < 2*len(pixel) {
		lr.derror()
	}
	pixel = pixel[:len(b)/2]
	if lr.unpacker.order == littleEndian {
		for i := range pixel {
			pixel[i] = binary.LittleEndian.Uint16(b[2*i:])
		}
		return
	}
	for i := range pixel {
		pixel[i] = binary.BigEndian.Uint16(b[2*i:])
	}
}

// swapBytes exchanges the two bytes of each 16-bit number.
//
// Parameters:
//   - b: the data.
func swapBytes(b []byte) {
	for i := 0; i+1 < len(b); i += 2 {
		b[i], b[i+1] = b[i+1], b[i]
	}
}
