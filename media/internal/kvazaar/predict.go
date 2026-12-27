// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from intra.c, strategies/generic/intra-generic.c and strategies/generic/picture-generic.c in Kvazaar 2.3.2.

package kvazaar

// These are the numbers of the modes of the prediction that have names.
const (
	modePlanar     = 0
	modeAverage    = 1
	modeHorizontal = 10
	modeVertical   = 26
	modeCount      = 35
)

// These tables give the movement of an angular mode for each line, in units of 1/32 sample, and the inverse of the movement. The index
// is the distance from the horizontal or the vertical mode.
var (
	movements        = [9]int{0, 2, 5, 9, 13, 17, 21, 26, 32}
	inverseMovements = [9]int{0, 4096, 1638, 910, 630, 482, 390, 315, 256}
)

// border has the samples adjacent to a block. The first sample is the one in the corner.
type border struct {
	above, left [65]uint8
}

// borders has the samples adjacent to a block, and a smooth version of them.
type borders struct {
	log2     int // The binary logarithm of the size of the block.
	direct   border
	smooth   border
	smoothed bool // The smooth version is available.
}

// filter calculates the smooth version of the samples.
func (b *borders) filter() {
	if b.smoothed {
		return
	}
	b.smoothed = true
	end := 2 << b.log2
	above, left := b.direct.above[:end+1], b.direct.left[:end+1]
	corner := uint8((int(left[1]) + 2*int(left[0]) + int(above[1]) + 2) >> 2)
	b.smooth.above[0], b.smooth.left[0] = corner, corner
	for i := 1; i < end; i++ {
		b.smooth.above[i] = uint8((int(above[i-1]) + 2*int(above[i]) + int(above[i+1]) + 2) >> 2)
		b.smooth.left[i] = uint8((int(left[i-1]) + 2*int(left[i]) + int(left[i+1]) + 2) >> 2)
	}
	b.smooth.above[end], b.smooth.left[end] = above[end], left[end]
}

// samples is a prediction for the largest block. The lines of a smaller block follow each other.
type samples [32 * 32]uint8

// predict calculates the prediction for a block.
//
// Parameters:
//   - mode: the mode of the prediction.
//   - chroma: the block has chroma.
//   - to: the function writes the prediction here.
func (b *borders) predict(mode int, chroma bool, to *samples) {
	size := 1 << b.log2
	from := &b.direct
	fromHorizontal, fromVertical := distance(mode, modeHorizontal), distance(mode, modeVertical)
	if !chroma && mode != modeAverage && size > 4 {
		if mode == modePlanar || min(fromHorizontal, fromVertical) > [4]int{0, 7, 1, 0}[b.log2-2] {
			b.filter()
			from = &b.smooth
		}
	}
	sharp := !chroma && size < 32 // The function filters the edges of the block.
	switch mode {
	case modePlanar:
		from.planar(b.log2, to)
	case modeAverage:
		from.average(b.log2, sharp, to)
	default:
		from.angular(b.log2, mode, sharp, to)
	}
}

// distance gives the distance between two modes.
//
// Parameters:
//   - a, b: the modes.
func distance(a, b int) int {
	return max(a-b, b-a)
}

// planar calculates a prediction that changes smoothly in the two directions.
//
// Parameters:
//   - log2: the binary logarithm of the size of the block.
//   - to: the function writes the prediction here.
func (b *border) planar(log2 int, to *samples) {
	size := 1 << log2
	right, bottom := int(b.above[size+1]), int(b.left[size+1])
	above := b.above[1:][:size]
	for y := range size {
		left := int(b.left[y+1])
		line := to[y<<log2:][:size]
		for x := range line {
			sum := (size-1-x)*left + (x+1)*right + (size-1-y)*int(above[x]) + (y+1)*bottom
			line[x] = uint8((sum + size) >> (log2 + 1))
		}
	}
}

// average calculates a prediction with one value.
//
// Parameters:
//   - log2: the binary logarithm of the size of the block.
//   - sharp: filter the edges.
//   - to: the function writes the prediction here.
func (b *border) average(log2 int, sharp bool, to *samples) {
	size := 1 << log2
	above, left := b.above[1:][:size], b.left[1:][:size]
	sum := size
	for i := range size {
		sum += int(above[i]) + int(left[i])
	}
	value := sum >> (log2 + 1)
	area := to[:size<<log2]
	for i := range area {
		area[i] = uint8(value)
	}
	if !sharp {
		return
	}
	for i := 1; i < size; i++ {
		area[i] = uint8((int(above[i]) + 3*value + 2) >> 2)
		area[i<<log2] = uint8((int(left[i]) + 3*value + 2) >> 2)
	}
	area[0] = uint8((int(left[0]) + 2*value + int(above[0]) + 2) >> 2)
}

// angular calculates a prediction that continues the adjacent samples in one direction.
//
// Parameters:
//   - log2: the binary logarithm of the size of the block.
//   - mode: the mode.
//   - sharp: filter the edges.
//   - to: the function writes the prediction here.
func (b *border) angular(log2, mode int, sharp bool, to *samples) {
	size := 1 << log2
	vertical := mode >= 18
	mainLine, sideLine, turn := &b.above, &b.left, mode-modeVertical
	if !vertical {
		mainLine, sideLine, turn = &b.left, &b.above, modeHorizontal-mode
	}
	// line has the samples from which the prediction comes. The position 32 is the corner.
	var line [32 + 65 + 1]uint8
	movement := 0
	if turn >= 0 {
		movement = movements[turn]
		copy(line[32:], mainLine[:2*size+1])
	} else {
		movement = -movements[-turn]
		copy(line[32:], mainLine[:size+1])
		position := 128
		for i := -1; i > (size*movement)>>5; i-- {
			position += inverseMovements[-turn]
			line[32+i] = sideLine[position>>8]
		}
	}
	for y := range size {
		moved := movement * (y + 1)
		from := line[33+moved>>5:][:size+1]
		part := moved & 31
		out := to[y<<log2:][:size]
		if part == 0 {
			copy(out, from)
			continue
		}
		last := int(from[0])
		for x := range out {
			next := int(from[x+1])
			out[x] = uint8((last<<5 + part*(next-last) + 16) >> 5)
			last = next
		}
	}
	if turn == 0 && sharp {
		corner := int32(mainLine[0])
		for i := range size {
			to[i<<log2] = limit8(int32(to[i<<log2]) + (int32(sideLine[i+1])-corner)>>1)
		}
	}
	if !vertical {
		for y := range size {
			for x := y + 1; x < size; x++ {
				to[y<<log2+x], to[x<<log2+y] = to[x<<log2+y], to[y<<log2+x]
			}
		}
	}
}

// difference measures the difference between a prediction and an image after a simple transform.
//
// Parameters:
//   - image: the image, from the first sample of the block.
//   - stride: the distance between the lines of the image.
//   - prediction: the prediction.
//   - log2: the binary logarithm of the size of the block.
func difference(image []uint8, stride int, prediction *samples, log2 int) int {
	if log2 == 2 {
		return (hadamard4(image, stride, prediction) + 1) >> 1
	}
	size := 1 << log2
	sum := 0
	for y := 0; y < size; y += 8 {
		for x := 0; x < size; x += 8 {
			sum += (hadamard8(image[y*stride+x:], stride, prediction[y<<log2+x:], size) + 2) >> 2
		}
	}
	return sum
}

// hadamard4 gives the sum of the magnitudes after a Hadamard transform with 4 samples on each side.
//
// Parameters: refer to [difference].
func hadamard4(image []uint8, stride int, prediction *samples) int {
	var m [4][4]int32
	for y := range 4 {
		a, b := image[y*stride:][:4], prediction[y*4:][:4]
		d0, d1, d2, d3 := int32(a[0])-int32(b[0]), int32(a[1])-int32(b[1]), int32(a[2])-int32(b[2]), int32(a[3])-int32(b[3])
		s0, s1, s2, s3 := d0+d1, d0-d1, d2+d3, d2-d3
		m[y] = [4]int32{s0 + s2, s1 + s3, s0 - s2, s1 - s3}
	}
	sum := int32(0)
	for x := range 4 {
		s0, s1, s2, s3 := m[0][x]+m[1][x], m[0][x]-m[1][x], m[2][x]+m[3][x], m[2][x]-m[3][x]
		sum += absolute(s0+s2) + absolute(s1+s3) + absolute(s0-s2) + absolute(s1-s3)
	}
	return int(sum)
}

// absolute gives the magnitude of a value.
//
// Parameters:
//   - value: the value.
func absolute(value int32) int32 {
	mask := value >> 31
	return (value ^ mask) - mask
}

// hadamard8 gives the sum of the magnitudes after a Hadamard transform with 8 samples on each side.
//
// Parameters:
//   - image: the image, from the first sample of the block.
//   - stride: the distance between the lines of the image.
//   - prediction: the prediction, from the first sample of the block.
//   - width: the distance between the lines of the prediction.
func hadamard8(image []uint8, stride int, prediction []uint8, width int) int {
	var m [8][8]int32
	for y := range 8 {
		a, b := image[y*stride:][:8], prediction[y*width:][:8]
		m[y] = eight(int32(a[0])-int32(b[0]), int32(a[1])-int32(b[1]), int32(a[2])-int32(b[2]), int32(a[3])-int32(b[3]),
			int32(a[4])-int32(b[4]), int32(a[5])-int32(b[5]), int32(a[6])-int32(b[6]), int32(a[7])-int32(b[7]))
	}
	sum := int32(0)
	for x := range 8 {
		for _, value := range eight(m[0][x], m[1][x], m[2][x], m[3][x], m[4][x], m[5][x], m[6][x], m[7][x]) {
			sum += absolute(value)
		}
	}
	return int(sum)
}

// eight transforms 8 values.
//
// Parameters:
//   - a0 to a7: the values.
func eight(a0, a1, a2, a3, a4, a5, a6, a7 int32) [8]int32 {
	b0, b1, b2, b3, b4, b5, b6, b7 := a0+a4, a1+a5, a2+a6, a3+a7, a0-a4, a1-a5, a2-a6, a3-a7
	c0, c1, c2, c3, c4, c5, c6, c7 := b0+b2, b1+b3, b0-b2, b1-b3, b4+b6, b5+b7, b4-b6, b5-b7
	return [8]int32{c0 + c1, c0 - c1, c2 + c3, c2 - c3, c4 + c5, c4 - c5, c6 + c7, c6 - c7}
}

// distortion gives the sum of the squares of the differences between two blocks.
//
// Parameters:
//   - a, b: the images, from the first sample of the block.
//   - strideA, strideB: the distances between the lines of the images.
//   - size: the size of the block.
func distortion(a []uint8, strideA int, b []uint8, strideB, size int) int {
	sum := int32(0)
	for y := range size {
		la, lb := a[y*strideA:][:size], b[y*strideB:][:size]
		for x, value := range la {
			d := int32(value) - int32(lb[x])
			sum += d * d
		}
	}
	return int(sum)
}
