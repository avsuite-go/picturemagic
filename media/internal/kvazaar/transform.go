// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from strategies/generic/dct-generic.c in Kvazaar 2.3.2.

package kvazaar

// block has the samples or the coefficients of the largest transform.
type block [32 * 32]int16

// forward transforms differences to coefficients.
//
// Parameters:
//   - values: the differences, which the coefficients replace.
//   - log2: the binary logarithm of the size of the block.
//   - sine: use the transform for small blocks of the luma.
func forward(values *block, log2 int, sine bool) {
	var middle block
	if sine {
		forwardSine(values, &middle, 1)
		forwardSine(&middle, values, 8)
		return
	}
	forwardLines(values, &middle, log2, log2-1)
	forwardLines(&middle, values, log2, log2+6)
}

// inverse transforms coefficients to differences.
//
// Parameters:
//   - values: the coefficients, which the differences replace.
//   - log2: the binary logarithm of the size of the block.
//   - sine: use the transform for small blocks of the luma.
func inverse(values *block, log2 int, sine bool) {
	var middle block
	if sine {
		inverseSine(values, &middle, 7)
		inverseSine(&middle, values, 12)
		return
	}
	size := 1 << log2
	rows, columns := 1, 1
	for y := range size {
		for x, value := range values[y<<log2:][:size] {
			if value != 0 {
				rows, columns = y+1, max(columns, x+1)
			}
		}
	}
	inverseLines(values, &middle, log2, 7, columns, rows)
	inverseLines(&middle, values, log2, 12, size, columns)
}

// forwardLines transforms each line of a block to a column.
//
// Parameters:
//   - from, to: the blocks.
//   - log2: the binary logarithm of the size of the block.
//   - shift: the number of bits that the function removes from the results.
func forwardLines(from, to *block, log2, shift int) {
	size := 1 << log2
	add := int32(1) << (shift - 1)
	for line := range size {
		var sums, differences [32]int32
		for i, value := range from[line<<log2:][:size] {
			sums[i] = int32(value)
		}
		// Each step calculates the odd coefficients of a transform. The even ones are a transform with half of the size.
		for step := 1; step < size; step *= 2 {
			half := size / step / 2
			for i := range half {
				a, b := sums[i], sums[2*half-1-i]
				sums[i], differences[i] = a+b, a-b
			}
			for k := range half {
				factors := cosines[(2*k+1)*step<<(5-log2)&31][:half]
				sum := add
				for i, d := range differences[:half] {
					sum += factors[i] * d
				}
				to[(2*k+1)*step<<log2+line] = int16(sum >> shift)
			}
		}
		to[line] = int16((64*sums[0] + add) >> shift)
	}
}

// inverseLines transforms each column of a block to a line.
//
// Parameters:
//   - from, to: the blocks.
//   - log2: the binary logarithm of the size of the block.
//   - shift: the number of bits that the function removes from the results.
//   - columns, rows: the size of the part with coefficients. All the other coefficients are zero.
func inverseLines(from, to *block, log2, shift, columns, rows int) {
	size := 1 << log2
	add := int32(1) << (shift - 1)
	for column := range columns {
		var sums [32]int32
		sums[0] = 64*int32(from[column]) + add
		for half := 1; half < size; half *= 2 {
			step := size / half / 2
			var differences [16]int32
			for k := 0; k < half; k++ {
				row := (2*k + 1) * step
				if row >= rows {
					break
				}
				value := int32(from[row<<log2+column])
				if value == 0 {
					continue
				}
				factors := cosines[row<<(5-log2)&31][:half]
				for i := range differences[:half] {
					differences[i] += factors[i] * value
				}
			}
			for i, d := range differences[:half] {
				a := sums[i]
				sums[i], sums[(2*half-1-i)&31] = a+d, a-d
			}
		}
		line := to[column<<log2:][:size]
		for i := range line {
			line[i] = limit16(sums[i] >> shift)
		}
	}
}

// limit16 limits a value to the range of 16 bits.
//
// Parameters:
//   - value: the value.
func limit16(value int32) int16 {
	return int16(min(max(value, -1<<15), 1<<15-1))
}

// limit8 limits a value to the range of a sample.
//
// Parameters:
//   - value: the value.
func limit8(value int32) uint8 {
	return uint8(min(max(value, 0), 255))
}

// sines is the matrix of the transform for small blocks of the luma.
var sines = [4][4]int32{{29, 55, 74, 84}, {74, 74, 0, -74}, {84, -29, -74, 55}, {55, -84, 74, -29}}

// forwardSine transforms each line of a block with 4 samples on each side to a column.
//
// Parameters: refer to [forwardLines].
func forwardSine(from, to *block, shift int) {
	for line := range 4 {
		values := from[line*4:][:4]
		for k, f := range sines {
			sum := f[0]*int32(values[0]) + f[1]*int32(values[1]) + f[2]*int32(values[2]) + f[3]*int32(values[3])
			to[k*4+line] = int16((sum + 1<<(shift-1)) >> shift)
		}
	}
}

// inverseSine transforms each column of a block with 4 samples on each side to a line.
//
// Parameters: refer to [inverseLines].
func inverseSine(from, to *block, shift int) {
	for column := range 4 {
		for i := range 4 {
			sum := int32(1) << (shift - 1)
			for k, f := range sines {
				sum += f[i] * int32(from[k*4+column])
			}
			to[column*4+i] = limit16(sum >> shift)
		}
	}
}
