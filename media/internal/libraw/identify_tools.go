// Copyright 2019-2025 LibRaw LLC (info@libraw.org)
// Copyright (dcraw.c) 1997-2018 by Dave Coffin
// Copyright 2026 The PictureMagic authors
//
// This file is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public
// License version 2.1 as published by the Free Software Foundation.
//
// This file is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied
// warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the file LICENSE for more details.

// Changed: ported to Go from identify_tools.cpp in LibRaw 0.22.3.

package libraw

import "strings"

// spaces has the characters that C calls white space.
const spaces = " \t\n\v\f\r"

// guessByteOrder finds the byte sequence of samples. With the correct sequence, the
// differences between the samples of one color are small.
//
// Parameters:
//   - words: the number of samples to examine.
func (lr *libRaw) guessByteOrder(words int) int16 {
	// value gives a sample in each of the two sequences.
	value := func(b [2]byte, sequence int) int { return int(b[sequence])<<8 | int(b[1-sequence]) }
	var test [4][2]byte
	var sum [2]float64
	lr.source.input.read(test[0][:])
	lr.source.input.read(test[1][:])
	t := 2
	for i := 2; i < words; i++ {
		lr.source.input.read(test[t][:])
		for sequence := range sum {
			diff := float64(value(test[t^2], sequence) - value(test[t], sequence))
			sum[sequence] += float64(diff * diff)
		}
		t = (t + 1) & 3
	}
	if sum[0] < sum[1] {
		return bigEndian
	}
	return littleEndian
}

// findGreen compares two rows, to find if the green samples of the first row are in the even
// or in the odd columns. The sign of the result tells which.
//
// Parameters:
//   - bps: the number of bits for each sample.
//   - bite: the number of bits to read at a time.
//   - off0, off1: the positions of the two rows.
func (lr *libRaw) findGreen(bps int, bite int, off0 int, off1 int) float32 {
	var bitbuf uint64
	var img [2][2065]uint16
	sum := [2]float32{}
	if lr.sizes.width > 2064 {
		return 0.0
	}
	// too wide
	for c := 0; c < 2; c++ {
		lr.source.input.seek(int64(pick(c != 0, off1, off0)), 0)
		for col, vbits := 0, 0; col < lr.sizes.width; col++ {
			for vbits -= bps; vbits < 0; vbits += bite {
				bitbuf <<= bite
				for i := 0; i < bite; i += 8 {
					bitbuf |= uint64(uint32(lr.source.input.getChar() << i))
				}
			}
			img[c][col] = uint16(bitbuf << (64 - bps - vbits) >> (64 - bps) & 0xffff)
		}
	}
	for c := 0; c < lr.sizes.width-1; c++ {
		sum[c&1] += float32(abs(int(img[0][c]) - int(img[1][c+1])))
		sum[^c&1] += float32(abs(int(img[1][c]) - int(img[0][c+1])))
	}
	if float64(sum[0]) >= 1.0 && float64(sum[1]) >= 1.0 {
		return 100.0 * log32(sum[0]/sum[1])
	} else {
		return 0.0
	}
}

// indexFold gives the position of a text in another one, without regard to case, or -1.
//
// Parameters:
//   - s: the text.
//   - sub: the text to find.
func indexFold(s, sub string) int {
	return strings.Index(strings.ToLower(s), strings.ToLower(sub))
}

// removeFold replaces each occurrence of a word with spaces, without regard to case. Then it
// removes the spaces at both ends.
//
// Parameters:
//   - s: the text.
//   - word: the word to remove.
func removeFold(s, word string) string {
	for i := indexFold(s, word); i >= 0; i = indexFold(s, word) {
		s = s[:i] + strings.Repeat(" ", len(word)) + s[i+len(word):]
	}
	return strings.Trim(s, spaces)
}

// singleSpaces replaces each group of spaces with one space, and removes the spaces at both ends.
//
// Parameters:
//   - s: the text.
func singleSpaces(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' }), " ")
}
