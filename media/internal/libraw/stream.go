// Copyright 2008-2025 LibRaw LLC (info@libraw.org)
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from libraw_datastream.cpp in LibRaw 0.22.3.

package libraw

import "io"

// input reads a file that is in memory.
//
// It follows the rules of the C library: a read behind the end gives less data,
// and a seek behind the end is possible.
type input struct {
	data []byte
	pos  int64
}

// read fills a buffer, and gives the number of bytes.
//
// Parameters:
//   - b: the buffer.
func (in *input) read(b []byte) int {
	if in.pos >= int64(len(in.data)) || in.pos < 0 {
		return 0
	}
	n := copy(b, in.data[in.pos:])
	in.pos += int64(n)
	return n
}

// next gives a part of the file without a copy. It can be shorter than wanted.
//
// Parameters:
//   - n: the number of bytes.
func (in *input) next(n int) []byte {
	if in.pos >= int64(len(in.data)) || in.pos < 0 || n <= 0 {
		return nil
	}
	b := in.data[in.pos:min(in.pos+int64(n), int64(len(in.data)))]
	in.pos += int64(len(b))
	return b
}

// readText reads a field with a fixed size, and gives the text in front of the first zero byte.
//
// Parameters:
//   - n: the number of bytes.
func (in *input) readText(n int) string { return cString(in.next(n)) }

// getChar reads one byte, or gives -1 at the end of the file.
func (in *input) getChar() int {
	if in.pos >= int64(len(in.data)) || in.pos < 0 {
		return -1
	}
	in.pos++
	return int(in.data[in.pos-1])
}

// gets reads one line of text with its line end.
//
// Parameters:
//   - size: the size of the C buffer, one more than the largest length.
func (in *input) gets(size int) string {
	if in.pos >= int64(len(in.data)) || in.pos < 0 {
		return ""
	}
	start := in.pos
	for in.pos < int64(len(in.data)) && in.pos-start < int64(size-1) {
		c := in.data[in.pos]
		in.pos++
		if c == '\n' {
			break
		}
	}
	return cString(in.data[start:in.pos])
}

// seek moves the position, and gives 0 for success.
//
// Parameters:
//   - off: the distance.
//   - whence: the start of the distance, as in the package io.
func (in *input) seek(off int64, whence int) int {
	p := off
	switch whence {
	case io.SeekCurrent:
		p += in.pos
	case io.SeekEnd:
		p += int64(len(in.data))
	}
	if p < 0 {
		return -1
	}
	in.pos = p
	return 0
}

// tell gives the position.
func (in *input) tell() int64 { return in.pos }

// size gives the size of the file.
func (in *input) size() int64 { return int64(len(in.data)) }

// eof tells if the position is at the end.
func (in *input) eof() int { return b2i(in.pos >= int64(len(in.data))) }

// word reads one word of text, up to a space or a length, after white space.
//
// Parameters:
//   - limit: the largest length.
func (in *input) word(limit int) string {
	isSpace := func(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }
	for in.pos < int64(len(in.data)) && isSpace(in.data[in.pos]) {
		in.pos++
	}
	start := in.pos
	for in.pos < int64(len(in.data)) && in.pos-start < int64(limit) && !isSpace(in.data[in.pos]) {
		in.pos++
	}
	if start >= int64(len(in.data)) {
		return ""
	}
	return cString(in.data[start:in.pos])
}

// getLine is gets for a buffer. It gives false at the end of the file.
//
// Parameters:
//   - b: the buffer, with space for a zero byte.
//   - size: the size to use.
func (in *input) getLine(b []byte, size int) bool {
	if in.pos >= int64(len(in.data)) || in.pos < 0 {
		return false
	}
	copyText(b, in.gets(size))
	return true
}

// scanInt reads a decimal integer in text form, and gives the number of values that it found.
//
// Parameters:
//   - v: the place for the value.
func (in *input) scanInt(v *int) int {
	w := in.word(24)
	if w == "" {
		return -1
	}
	if c := w[0]; c != '-' && c != '+' && (c < '0' || c > '9') {
		return 0
	}
	*v = atoi(w)
	return 1
}

// scanFloat reads a decimal number in text form, and gives the number of values that it found.
//
// Parameters:
//   - v: the place for the value.
func (in *input) scanFloat(v *float32) int {
	w := in.word(24)
	if w == "" {
		return -1
	}
	if c := w[0]; c != '-' && c != '+' && c != '.' && (c < '0' || c > '9') {
		return 0
	}
	*v = float32(atof(w))
	return 1
}
