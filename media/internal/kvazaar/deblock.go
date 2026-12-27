// Copyright (c) 2021, Tampere University, ITU/ISO/IEC, project contributors
// Copyright 2026 The PictureMagic authors
// All rights reserved.
//
// Use of this source code is governed by the 3-clause BSD license in the file LICENSE of this directory.

// Changed: ported to Go from filter.c in Kvazaar 2.3.2.

package kvazaar

// These tables give the limits for the filter of the edges. The index is the quantizer.
var (
	edgeLimits = [54]uint8{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4,
		5, 5, 6, 6, 7, 8, 9, 10, 11, 13, 14, 16, 18, 20, 22, 24}
	activityLimits = [52]uint8{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 20, 22, 24,
		26, 28, 30, 32, 34, 36, 38, 40, 42, 44, 46, 48, 50, 52, 54, 56, 58, 60, 62, 64}
)

// smoothEdges filters the edges of the blocks in one square, and the last 4 columns of the square to the left.
//
// Parameters:
//   - x, y: the position of the square in the image.
//   - quantizer: the quantizer of the image.
func (m *image) smoothEdges(x, y, quantizer int) {
	right, bottom := min(x+squareSize, m.width), min(y+squareSize, m.height)
	for row := y; row < bottom; row += 8 {
		for column := max(x, 8); column < right; column += 8 {
			if column&m.unit(column, row).edgeMask() == 0 {
				m.smoothEdge(column, row, 8, true, quantizer)
			}
		}
	}
	// The horizontal edges of the last columns wait for the vertical edge to the right of them.
	end := right
	if right < m.width {
		end -= 8
	}
	for row := max(y, 8); row < bottom; row += 8 {
		if x > 0 && row&m.unit(x-8, row).edgeMask() == 0 {
			m.smoothChroma(x-8, row, 8, false, quantizer)
		}
		if x > 0 && row&m.unit(x-4, row).edgeMask() == 0 {
			m.smoothLuma(x-4, row, 4, false, quantizer)
		}
		for column := x; column < end; column += 8 {
			if row&m.unit(column, row).edgeMask() == 0 {
				m.smoothEdge(column, row, 8, false, quantizer)
			}
		}
		if end < right && row&m.unit(end, row).edgeMask() == 0 {
			m.smoothLuma(end, row, 4, false, quantizer)
		}
	}
}

// edgeMask gives the bits of a position that are zero at the edges of the transform.
func (u *unit) edgeMask() int {
	return squareSize>>u.treeDepth - 1
}

// smoothEdge filters a part of an edge in all the planes.
//
// Parameters:
//   - x, y: the position of the first sample after the edge.
//   - length: the length of the part, in samples of the luma.
//   - vertical: the edge is vertical.
//   - quantizer: the quantizer of the image.
func (m *image) smoothEdge(x, y, length int, vertical bool, quantizer int) {
	m.smoothLuma(x, y, length, vertical, quantizer)
	m.smoothChroma(x, y, length, vertical, quantizer)
}

// steps gives the distance between two samples across an edge, and between two samples along the edge.
//
// Parameters:
//   - stride: the distance between the lines.
//   - vertical: the edge is vertical.
func steps(stride int, vertical bool) (across, along int) {
	if vertical {
		return 1, stride
	}
	return stride, 1
}

// smoothLuma filters a part of an edge in the luma.
//
// Parameters: refer to [image.smoothEdge].
func (m *image) smoothLuma(x, y, length int, vertical bool, quantizer int) {
	activity, limit := int32(activityLimits[quantizer]), int32(edgeLimits[quantizer+2])
	p := &m.decoded[0]
	across, along := steps(p.stride, vertical)
	for part := 0; part < length; part += 4 {
		start := y*p.stride + x + part*along - 4*across
		var lines [4][8]int32
		for i := range lines {
			for k := range lines[i] {
				lines[i][k] = int32(p.samples[start+i*along+k*across])
			}
		}
		first, last := &lines[0], &lines[3]
		before0, after0 := absolute(first[1]-2*first[2]+first[3]), absolute(first[4]-2*first[5]+first[6])
		before3, after3 := absolute(last[1]-2*last[2]+last[3]), absolute(last[4]-2*last[5]+last[6])
		before, after := before0+before3, after0+after3
		if before+after >= activity {
			continue
		}
		strong := 2*(before0+after0) < activity>>2 && 2*(before3+after3) < activity>>2 && isFlat(first, activity, limit) &&
			isFlat(last, activity, limit)
		side := (activity + activity>>1) >> 3
		for i := range lines {
			line := &lines[i]
			if strong {
				smoothStrong(line, limit)
			} else if !smoothWeak(line, limit, before < side, after < side) {
				continue
			}
			for k := 1; k < 7; k++ {
				p.samples[start+i*along+k*across] = uint8(line[k])
			}
		}
	}
}

// isFlat tells if a line across an edge has small differences. Then the filter can be strong.
//
// Parameters:
//   - line: the samples across the edge.
//   - activity, limit: the limits for the filter.
func isFlat(line *[8]int32, activity, limit int32) bool {
	return absolute(line[3]-line[4]) < (5*limit+1)>>1 && absolute(line[0]-line[3])+absolute(line[4]-line[7]) < activity>>3
}

// smoothStrong filters three samples on each side of an edge.
//
// Parameters:
//   - line: the samples across the edge.
//   - limit: half of the largest change.
func smoothStrong(line *[8]int32, limit int32) {
	a, b, c, d, e, f, g, h := line[0], line[1], line[2], line[3], line[4], line[5], line[6], line[7]
	for i, value := range [6]int32{
		(2*a + 3*b + c + d + e + 4) >> 3, (b + c + d + e + 2) >> 2, (b + 2*c + 2*d + 2*e + f + 4) >> 3,
		(c + 2*d + 2*e + 2*f + g + 4) >> 3, (d + e + f + g + 2) >> 2, (d + e + f + 3*g + 2*h + 4) >> 3,
	} {
		line[i+1] = clamp(value, line[i+1]-2*limit, line[i+1]+2*limit)
	}
}

// smoothWeak filters one or two samples on each side of an edge.
//
// Parameters:
//   - line: the samples across the edge.
//   - limit: the largest change.
//   - before, after: filter two samples on this side of the edge.
//
// The result tells if the function changed the line.
func smoothWeak(line *[8]int32, limit int32, before, after bool) bool {
	b, c, d, e, f, g := line[1], line[2], line[3], line[4], line[5], line[6]
	delta := (9*(e-d) - 3*(f-c) + 8) >> 4
	if absolute(delta) >= limit*10 {
		return false
	}
	delta = clamp(delta, -limit, limit)
	line[3], line[4] = clamp(d+delta, 0, 255), clamp(e-delta, 0, 255)
	half := limit >> 1
	if before {
		line[2] = clamp(c+clamp(((b+d+1)>>1-c+delta)>>1, -half, half), 0, 255)
	}
	if after {
		line[5] = clamp(f+clamp(((g+e+1)>>1-f-delta)>>1, -half, half), 0, 255)
	}
	return true
}

// clamp limits a value to a range.
//
// Parameters:
//   - value: the value.
//   - low, high: the range.
func clamp(value, low, high int32) int32 {
	return min(max(value, low), high)
}

// smoothChroma filters a part of an edge in the chroma. The filter only changes edges that have a distance of 16 samples of the luma.
//
// Parameters: refer to [image.smoothEdge].
func (m *image) smoothChroma(x, y, length int, vertical bool, quantizer int) {
	position := y
	if vertical {
		position = x
	}
	if position&15 != 0 {
		return
	}
	limit := int32(edgeLimits[chromaScale[quantizer]+2])
	for plane := 1; plane < len(m.decoded); plane++ {
		p := &m.decoded[plane]
		across, along := steps(p.stride, vertical)
		at := y/2*p.stride + x/2
		for range length / 2 {
			line := p.samples[at-2*across:]
			a, b, c, d := int32(line[0]), int32(line[across]), int32(line[2*across]), int32(line[3*across])
			delta := clamp(((c-b)*4+a-d+4)>>3, -limit, limit)
			line[across], line[2*across] = limit8(b+delta), limit8(c-delta)
			at += along
		}
	}
}
