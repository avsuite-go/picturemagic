// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from sao.c, encoderstate.c and strategies/generic/sao-generic.c in Kvazaar 2.3.2.

package kvazaar

import "math"

// offsetKind is the method that selects the samples for the offsets.
type offsetKind uint8

const (
	offsetNone offsetKind = iota
	offsetBand            // The value of a sample selects its offset.
	offsetEdge            // The two adjacent samples in one direction select the offset.
)

// largestOffset is the largest offset for a sample.
const largestOffset = 7

// offsets has the offsets for the samples of one square, in the luma or in the two planes with chroma.
type offsets struct {
	kind      offsetKind
	direction uint8       // The direction to the adjacent samples.
	bands     [2]uint8    // The first of the four bands for each plane.
	values    [2][4]int32 // The four offsets for each plane.
}

// squareOffsets has all the offsets for one square.
type squareOffsets struct {
	luma, chroma offsets
	left, above  bool // The offsets are the same as those of the adjacent square.
}

// directions gives the column and the row of an adjacent sample for each direction. The other sample is on the opposite side.
var directions = [4][2]int{{-1, 0}, {0, -1}, {-1, -1}, {1, -1}}

// view is a part of a plane before and after the coding.
type view struct {
	source, decoded             []uint8
	sourceStride, decodedStride int
	width, height               int
}

// offsetSearch finds the offsets for one square.
type offsetSearch struct {
	coder       coder
	lambda      float64
	left, above bool // The adjacent square is available.
}

// searchOffsets finds the best offsets for one square and records them in the image.
//
// Parameters:
//   - x, y: the position of the square in the image.
//   - s: the settings.
//   - c: the contexts of the row.
func (m *image) searchOffsets(x, y int, s *settings, c *contexts) {
	index := y/squareSize*m.columns + x/squareSize
	result := &m.offsets[index]
	search := offsetSearch{coder: coder{contexts: *c, counting: true, fixed: true}, lambda: s.lambda, left: x > 0, above: y > 0}
	var left, above squareOffsets
	if x > 0 {
		left = m.offsets[index-1]
	}
	if y > 0 {
		above = m.offsets[index-m.columns]
	}

	views := m.views(x, y)
	var costs, costsLeft, costsAbove int
	result.luma, costs = search.best(views[:1])
	costsLeft = search.reuse(views[:1], &left.luma, 1)
	costsAbove = search.reuse(views[:1], &above.luma, 2)
	if len(views) > 1 {
		var total int
		result.chroma, total = search.best(views[1:])
		costs += total
		costsLeft += search.reuse(views[1:], &left.chroma, 1)
		costsAbove += search.reuse(views[1:], &above.chroma, 2)
	}
	useAbove := y > 0 && costsAbove <= costs
	useLeft := x > 0 && costsLeft <= costs && (!useAbove || costsLeft < costsAbove)
	if useLeft {
		*result = left
	} else if useAbove {
		*result = above
	}
	result.left, result.above = useLeft, useAbove && !useLeft
}

// views gives the part of each plane that is in a square.
//
// Parameters:
//   - x, y: the position of the square in the image.
func (m *image) views(x, y int) []view {
	result := make([]view, len(m.source))
	for i := range result {
		shift := min(i, 1)
		source, decoded := &m.source[i], &m.decoded[i]
		result[i] = view{
			source: source.samples[y>>shift*source.stride+x>>shift:], sourceStride: source.stride,
			decoded: decoded.samples[y>>shift*decoded.stride+x>>shift:], decodedStride: decoded.stride,
			width: min(squareSize, m.width-x) >> shift, height: min(squareSize, m.height-y) >> shift,
		}
	}
	return result
}

// price converts a number of bits to a distortion.
//
// Parameters:
//   - bits: the number of bits.
func (s *offsetSearch) price(bits float64) int {
	return int(float64(bits*s.lambda) + 0.5)
}

// newBits gives the number of bits for the flags of offsets that are not the same as those of an adjacent square.
//
// Parameters:
//   - none: the square has no offsets.
func (s *offsetSearch) newBits(none bool) float64 {
	s.coder.cost = 0
	if s.left {
		s.coder.bit(contextMerge, 0)
	}
	if s.above {
		s.coder.bit(contextMerge, 0)
	}
	s.coder.bit(contextOffset, number(!none))
	if !none {
		s.coder.plain(1, 1)
	}
	return s.coder.cost.bits()
}

// best finds the best offsets for some planes. The planes use the same method.
//
// Parameters:
//   - views: the planes.
//
// The second result is the cost.
func (s *offsetSearch) best(views []view) (offsets, int) {
	result, total := s.bestEdge(views)
	if band, bandTotal := s.bestBand(views); bandTotal < total {
		result, total = band, bandTotal
	}
	if nothing := s.price(s.newBits(true)); total >= nothing {
		result.kind, total = offsetNone, nothing
	}
	return result, total
}

// average gives the offset that is nearest to the average difference.
//
// Parameters:
//   - sum: the sum of the differences.
//   - count: the number of samples.
func average(sum, count int32) int32 {
	if count == 0 {
		return 0
	}
	if sum < 0 {
		return -average(-sum, count)
	}
	return min((sum+count>>1)/count, largestOffset)
}

// change gives the change of the distortion because of an offset.
//
// Parameters:
//   - sum: the sum of the differences.
//   - count: the number of samples.
//   - offset: the offset.
func change(sum, count, offset int32) int {
	return int(count*offset*offset - 2*offset*sum)
}

// bestEdge finds the best offsets that depend on the adjacent samples.
//
// Parameters: refer to [offsetSearch.best].
func (s *offsetSearch) bestEdge(views []view) (offsets, int) {
	var result offsets
	total := math.MaxInt
	for direction := range directions {
		candidate := offsets{kind: offsetEdge, direction: uint8(direction)}
		distortion := 0
		bits := s.newBits(false) + 2
		for i := range views {
			sums, counts := views[i].edges(direction)
			for k := range 4 {
				offset := average(sums[k], counts[k])
				if k < 2 && offset < 0 || k >= 2 && offset > 0 {
					offset = 0
				}
				candidate.values[i][k] = offset
				distortion += change(sums[k], counts[k], offset)
				bits += float64(offsetBits(offset))
			}
		}
		distortion += s.price(bits)
		if distortion < total {
			result, total = candidate, distortion
		}
	}
	return result, total
}

// offsetBits gives an estimate of the number of bits for an offset without its sign.
//
// Parameters:
//   - offset: the offset.
func offsetBits(offset int32) int32 {
	size := absolute(offset)
	if size == 0 || size == largestOffset {
		return size + 1
	}
	return size + 2
}

// bestBand finds the best offsets that depend on the values of the samples.
//
// Parameters: refer to [offsetSearch.best].
func (s *offsetSearch) bestBand(views []view) (offsets, int) {
	result := offsets{kind: offsetBand}
	total := 0
	bits := s.newBits(false)
	for i := range views {
		sums, counts := views[i].bands()
		var values [32]int32
		var changes [32]int
		for band := range values {
			offset := average(sums[band], counts[band])
			best := math.MaxInt
			for offset != 0 {
				if now := change(sums[band], counts[band], offset); now < best {
					best, changes[band], values[band] = now, now, offset
				}
				if offset > 0 {
					offset--
				} else {
					offset++
				}
			}
		}
		best := math.MaxInt
		for band := range 28 {
			if now := changes[band] + changes[band+1] + changes[band+2] + changes[band+3]; now < best {
				best, result.bands[i] = now, uint8(band)
			}
		}
		total += best
		copy(result.values[i][:], values[result.bands[i]:])
		for _, offset := range result.values[i] {
			bits += float64(offsetBits(offset))
			if offset != 0 {
				bits++
			}
		}
		bits += 5
	}
	return result, total + s.price(bits)
}

// reuse gives the cost of the offsets of an adjacent square.
//
// Parameters:
//   - views: the planes.
//   - o: the offsets.
//   - flags: the number of flags in the file: 1 for the square to the left and 2 for the square above.
func (s *offsetSearch) reuse(views []view, o *offsets, flags int) int {
	if flags == 1 && !s.left || flags == 2 && !s.above {
		return 0
	}
	s.coder.cost = 0
	if flags == 2 {
		s.coder.bit(contextMerge, 0)
	}
	s.coder.bit(contextMerge, 1)
	total := s.price(s.coder.cost.bits())
	for i := range views {
		switch o.kind {
		case offsetEdge:
			sums, counts := views[i].edges(int(o.direction))
			for k, offset := range o.values[i] {
				total += change(sums[k], counts[k], offset)
			}
		case offsetBand:
			sums, counts := views[i].bands()
			for k, offset := range o.values[i] {
				band := int(o.bands[i]) + k
				total += change(sums[band], counts[band], offset)
			}
		}
	}
	return total
}

// edges adds the differences for each relation between a sample and the two adjacent samples. The function does not use the samples at
// the edges of the square.
//
// Parameters:
//   - direction: the direction to the adjacent samples.
func (v *view) edges(direction int) (sums, counts [4]int32) {
	step := directions[direction][1]*v.decodedStride + directions[direction][0]
	var allSums, allCounts [5]int32
	for y := 1; y < v.height-1; y++ {
		start := y * v.decodedStride
		line := v.decoded[start+1:][:v.width-2]
		first, second := v.decoded[start+1+step:][:len(line)], v.decoded[start+1-step:][:len(line)]
		source := v.source[y*v.sourceStride+1:][:len(line)]
		for x, value := range line {
			relation := 2 + compare(value, first[x]) + compare(value, second[x])
			allSums[relation] += int32(source[x]) - int32(value)
			allCounts[relation]++
		}
	}
	return [4]int32{allSums[0], allSums[1], allSums[3], allSums[4]}, [4]int32{allCounts[0], allCounts[1], allCounts[3], allCounts[4]}
}

// compare gives 1 if the first sample is larger, -1 if it is smaller, and 0 if the samples are the same.
//
// Parameters:
//   - a, b: the samples.
func compare(a, b uint8) int {
	d := int(a) - int(b)
	return d>>63 | int(uint(-d)>>63)
}

// bands adds the differences for each band of values.
func (v *view) bands() (sums, counts [32]int32) {
	for y := range v.height {
		line := v.decoded[y*v.decodedStride:][:v.width]
		source := v.source[y*v.sourceStride:][:len(line)]
		for x, value := range line {
			sums[value>>3] += int32(source[x]) - int32(value)
			counts[value>>3]++
		}
	}
	return sums, counts
}

// writeOffsets writes the offsets for one square.
//
// Parameters:
//   - o: the offsets.
//   - left, above: the adjacent square is available.
//   - chroma: the image has chroma.
func (c *coder) writeOffsets(o *squareOffsets, left, above, chroma bool) {
	if left {
		c.bit(contextMerge, number(o.left))
	}
	if above && !o.left {
		c.bit(contextMerge, number(o.above))
	}
	if o.left || o.above {
		return
	}
	c.planeOffsets(&o.luma, 0)
	if chroma {
		c.planeOffsets(&o.chroma, 0)
		c.planeOffsets(&o.chroma, 1)
	}
}

// planeOffsets writes the offsets for one plane.
//
// Parameters:
//   - o: the offsets.
//   - index: 1 for the second plane with chroma, or 0. This plane has no copy of the data that it shares with the first plane.
func (c *coder) planeOffsets(o *offsets, index int) {
	if index == 0 {
		c.bit(contextOffset, number(o.kind != offsetNone))
		if o.kind != offsetNone {
			c.plain(number(o.kind == offsetEdge), 1)
		}
	}
	if o.kind == offsetNone {
		return
	}
	for _, offset := range o.values[index] {
		size := int(absolute(offset))
		if size == largestOffset {
			c.plain(1<<size-1, size)
		} else {
			c.plain(1<<(size+1)-2, size+1)
		}
	}
	if o.kind == offsetEdge {
		if index == 0 {
			c.plain(uint32(o.direction), 2)
		}
		return
	}
	for _, offset := range o.values[index] {
		if offset != 0 {
			c.plain(number(offset < 0), 1)
		}
	}
	c.plain(uint32(o.bands[index]), 5)
}

// applyOffsets adds the offsets to the samples of all the squares.
//
// Parameters:
//   - lines: a function that does the work for each part of a number of rows.
func (m *image) applyOffsets(lines func(n int, work func(from, to int))) {
	for i := range m.decoded {
		p := &m.decoded[i]
		result := make([]uint8, len(p.samples))
		copy(result, p.samples)
		size := squareSize >> min(i, 1)
		lines(m.rows, func(from, to int) {
			for row := from; row < to; row++ {
				for column := range m.columns {
					o := &m.offsets[row*m.columns+column].luma
					if i > 0 {
						o = &m.offsets[row*m.columns+column].chroma
					}
					o.apply(p, result, column*size, row*size, size, max(i-1, 0))
				}
			}
		})
		p.samples = result
	}
}

// apply adds the offsets to the samples of one square.
//
// Parameters:
//   - from: the plane before the function.
//   - to: the samples of the plane after the function.
//   - x, y: the position of the square in the plane.
//   - size: the size of the square.
//   - index: 1 for the second plane with chroma, or 0.
func (o *offsets) apply(from *plane, to []uint8, x, y, size, index int) {
	right, bottom := min(x+size, from.width), min(y+size, from.height)
	switch o.kind {
	case offsetBand:
		var table [256]uint8
		for value := range table {
			table[value] = uint8(value)
			if band := value>>3 - int(o.bands[index]); band >= 0 && band < 4 {
				table[value] = limit8(int32(value) + o.values[index][band])
			}
		}
		for row := y; row < bottom; row++ {
			line := to[row*from.stride:][x:right]
			for i, value := range line {
				line[i] = table[value]
			}
		}
	case offsetEdge:
		column, line := directions[o.direction][0], directions[o.direction][1]
		step := line*from.stride + column
		if column != 0 {
			x, right = max(x, 1), min(right, from.width-1)
		}
		if line != 0 {
			y, bottom = max(y, 1), min(bottom, from.height-1)
		}
		values := [5]int32{o.values[index][0], o.values[index][1], 0, o.values[index][2], o.values[index][3]}
		for row := y; row < bottom; row++ {
			for at := row*from.stride + x; at < row*from.stride+right; at++ {
				value := from.samples[at]
				to[at] = limit8(int32(value) + values[2+compare(value, from.samples[at+step])+compare(value, from.samples[at-step])])
			}
		}
	}
}
