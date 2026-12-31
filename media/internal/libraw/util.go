// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from utils_dcraw.cpp in LibRaw 0.22.3.

package libraw

import (
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
)

// The errors of the decoders. A decoder stops with a panic that has one of these values.
var (
	errCorrupt     = fmt.Errorf("%w: a value in the raw file is not correct", format.ErrCorrupt)
	errEnd         = fmt.Errorf("%w: the raw file is too short", format.ErrCorrupt)
	errData        = fmt.Errorf("%w: the raw data is not correct", format.ErrCorrupt)
	errNoThumbnail = fmt.Errorf("%w: the raw file has no such thumbnail", format.ErrCorrupt)
	errTooBig      = fmt.Errorf("%w: the raw data needs too much memory", format.ErrLimit)
	errUnsupported = fmt.Errorf("%w: the camera or the type of the raw file is not known", format.ErrUnsupported)
)

// stread reads a field with a fixed size as text.
//
// Parameters:
//   - n: the size of the field.
//   - in: the file.
func stread[T integer](n T, in *input) string {
	if n <= 0 {
		return ""
	}
	b := in.next(int(n))
	if len(b) == int(n) {
		b = b[:len(b)-1]
	}
	return cString(b)
}

// isDigit tells if a byte is a decimal digit.
//
// Parameters:
//   - c: the byte.
func isDigit[T integer](c T) bool { return c >= '0' && c <= '9' }

// isAlnum tells if a byte is a letter or a decimal digit.
//
// Parameters:
//   - c: the byte.
func isAlnum[T integer](c T) bool { return isDigit(c) || c|32 >= 'a' && c|32 <= 'z' }

// isSpace tells if a byte is white space.
//
// Parameters:
//   - c: the byte.
func isSpace[T integer](c T) bool { return c == ' ' || c >= '\t' && c <= '\r' }

// derror notes the position of wrong data in the file. It stops the decoder at the end of the file.
func (lr *libRaw) derror() {
	if lr.damage != 0 {
		return
	}
	if lr.source.input.eof() != 0 {
		panic(errEnd)
	}
	lr.damage = max(lr.source.input.tell(), 1)
}
