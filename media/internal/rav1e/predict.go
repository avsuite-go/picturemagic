// Copyright (c) 2017-2023, The rav1e contributors. All rights reserved
// Copyright 2026 The PictureMagic authors
//
// This source code is subject to the terms of the BSD 2 Clause License. It is in the file LICENSE of this directory.

// Changed: ported to Go from predict.rs and partition.rs in rav1e 0.8.0.

package rav1e

// mode is the method to predict a block from the samples around it.
type mode uint8

// These are the modes.
const (
	modeMean mode = iota
	modeVertical
	modeHorizontal
	mode45
	mode135
	mode113
	mode157
	mode203
	mode67
	modeSmooth
	modeSmoothVertical
	modeSmoothHorizontal
	modePaeth
	modeLuma // Predict the chroma from the luma.

	lumaModes = 13 // The number of modes for the luma.
)

// These are the limits of the changes of an angle.
const (
	largestChange = 3
	angleStep     = 3
)

// modeAngles has the angles of the modes. It has 0 for a mode without a direction.
var modeAngles = [modeLuma + 1]int{0, 90, 180, 45, 135, 113, 157, 203, 67}

// directional tells if a mode has a direction.
func (m mode) directional() bool { return m >= modeVertical && m <= mode67 }

// smooth tells if a mode uses an interpolation between the edges.
func (m mode) smooth() bool { return m >= modeSmooth && m <= modeSmoothHorizontal }

// edges has the samples around a block. The first sample of each side is the corner.
type edges struct {
	above, left       [2*maxSide + 1]uint16
	hasAbove, hasLeft bool
	x, y              int // The position of the block in the plane.
}

// need tells which samples [edges.load] must supply in addition to the samples next to the block.
type need uint8

// These are the additional samples.
const (
	needAboveRight need = 1 << iota
	needBelowLeft
	needSmoothCorner // Use a mean value for the corner.
)

// needOf returns the samples that a mode needs.
//
// Parameters:
//   - angle: the angle of the mode, or 0.
func needOf(angle int) need {
	switch {
	case angle > 180:
		return needBelowLeft
	case angle > 90 && angle < 180:
		return needSmoothCorner
	case angle > 0 && angle < 90:
		return needAboveRight
	}
	return 0
}

// block is the position and the size of a block in a tile. The unit of the position is 8 luma samples.
type block struct {
	x, y int
	shape
}

// order returns the position of a unit in the order of the blocks in a superblock.
//
// Parameters:
//   - x, y: the position of the unit.
func order(x, y int) int {
	rank := 0
	for i := range superBits - unitBits {
		rank |= (x>>i&1)<<(2*i) | (y>>i&1)<<(2*i+1)
	}
	return rank
}

// aboveRight tells if the file has the samples above and on the right before this block.
func (b *block) aboveRight() bool {
	x, y := b.x%unitsWide, b.y%unitsWide
	right := x + b.width()/unitSide
	return y == 0 || right < unitsWide && order(right, y-1) < order(x, y)
}

// belowLeft tells if the file has the samples below and on the left before this block.
func (b *block) belowLeft() bool {
	x, y := b.x%unitsWide, b.y%unitsWide
	bottom := y + b.height()/unitSide
	return bottom < unitsWide && (x == 0 || order(x-1, bottom) < order(x, y))
}

// load gets the samples around a transform.
//
// Parameters:
//   - from: the area with the samples.
//   - b: the block.
//   - within: the size of the block in this plane.
//   - dx, dy: the position of the transform in the block, in samples of this plane.
//   - x, y: the position of the transform in the area.
//   - size: the size of the transform.
//   - depth: the bit depth.
//   - need: the additional samples.
func (e *edges) load(from *area, b *block, within shape, dx, dy, x, y int, size shape, depth int, need need) {
	middle := uint16(128) << (depth - 8)
	width, height := size.width(), size.height()
	s, stride := from.from(from.left, from.top), from.stride
	e.hasLeft, e.hasAbove = x > 0, y > 0
	e.x, e.y = from.left+x, from.top+y

	above := e.above[1 : 1+width+height]
	count := width // The number of samples that are available
	switch {
	case y > 0:
		if need&needAboveRight != 0 {
			available := dx+width < within.width()
			if dy == 0 && !available {
				available = b.aboveRight()
			}
			if available {
				count += min(width, height)
			}
		}
		count = min(count, from.right-x)
		copy(above, s[(y-1)*stride+x:][:count])
		fill(above[count:], above[count-1])
	case x > 0:
		fill(above, s[x-1])
	default:
		fill(above, middle-1)
	}

	left := e.left[1 : 1+width+height]
	count = height
	switch {
	case x > 0:
		if need&needBelowLeft != 0 {
			available := dx == 0 && (dy+height < within.height() || b.belowLeft())
			if available {
				count += min(width, height)
			}
		}
		count = min(count, from.bottom-y)
		at := y*stride + x - 1
		for i := range left[:count] {
			left[i] = s[at]
			at += stride
		}
		fill(left[count:], left[count-1])
	case y > 0:
		fill(left, s[(y-1)*stride])
	default:
		fill(left, middle+1)
	}

	corner := middle
	switch {
	case x > 0 && y > 0:
		corner = s[(y-1)*stride+x-1]
	case x > 0:
		corner = s[x-1]
	case y > 0:
		corner = s[(y-1)*stride]
	}
	if need&needSmoothCorner != 0 && width+height >= 24 {
		corner = uint16((uint32(left[0])*5 + uint32(corner)*6 + uint32(above[0])*5 + 8) >> 4)
	}
	e.above[0], e.left[0] = corner, corner
}

// fill sets all samples of a list.
//
// Parameters:
//   - to: the list.
//   - v: the value.
func fill(to []uint16, v uint16) {
	for i := range to {
		to[i] = v
	}
}

// predictor has the memory to predict blocks.
type predictor struct {
	edges
	filteredAbove, filteredLeft [4*maxSide + 1]uint16
}

// guess is a selection of a mode with its parameters.
type guess struct {
	mode   mode
	angle  int  // The angle of a mode with a direction.
	factor int  // The factor for the luma, multiplied by 8.
	smooth bool // A block above or on the left uses a smooth mode.
}

// predict writes the predicted samples of a transform to a plane. The function [edges.load] must supply the edges first.
//
// Parameters:
//   - to: the plane.
//   - size: the size of the transform.
//   - g: the mode.
//   - luma: the differences of the luma from its mean, for the mode [modeLuma].
//   - depth: the bit depth.
func (p *predictor) predict(to *plane, size shape, g guess, luma []int16, depth int) {
	out, stride := to.from(p.x, p.y), to.stride
	width, height := size.width(), size.height()
	above, left := p.above[1:1+width], p.left[1:1+height]
	m := g.mode
	if m == modePaeth {
		switch {
		case !p.hasAbove && !p.hasLeft:
			m = modeMean
		case !p.hasLeft:
			m, g.angle = modeVertical, 90
		case !p.hasAbove:
			m, g.angle = modeHorizontal, 180
		}
	}

	switch {
	case m == modeMean || m == modeLuma:
		mean := p.mean(size, depth)
		if m == modeLuma && g.factor != 0 {
			predictFromLuma(out, stride, width, height, int32(mean), int32(g.factor), luma, depth)
			return
		}
		for y := range height {
			fill(out[y*stride:][:width], mean)
		}
	case m == modeVertical && g.angle == 90:
		for y := range height {
			copy(out[y*stride:][:width], above)
		}
	case m == modeHorizontal && g.angle == 180:
		for y, v := range left {
			fill(out[y*stride:][:width], v)
		}
	case m.directional():
		p.predictDirection(to, size, g.angle, g.smooth, depth)
	case m == modePaeth:
		corner := int32(p.above[0])
		for y, l := range left {
			row := out[y*stride:][:width]
			toAbove := int32(l) - corner // The distance of the estimated value from the sample above
			if toAbove < 0 {
				toAbove = -toAbove
			}
			for x, a := range above {
				toLeft := int32(a) - corner
				toCorner := toLeft + int32(l) - corner
				if toLeft < 0 {
					toLeft = -toLeft
				}
				if toCorner < 0 {
					toCorner = -toCorner
				}
				v := uint16(corner)
				if toLeft <= toAbove && toLeft <= toCorner {
					v = l
				} else if toAbove <= toCorner {
					v = a
				}
				row[x] = v
			}
		}
	default:
		columns, rows := smoothWeights[width:][:width], smoothWeights[height:][:height]
		right, below := uint32(above[width-1]), uint32(left[height-1])
		for y, l := range left {
			row := out[y*stride:][:width]
			w := uint32(rows[y])
			for x, a := range above {
				vertical := uint32(a)*w + below*(256-w)
				horizontal := uint32(l)*uint32(columns[x]) + right*(256-uint32(columns[x]))
				switch m {
				case modeSmooth:
					row[x] = uint16((vertical + horizontal + 256) >> 9)
				case modeSmoothVertical:
					row[x] = uint16((vertical + 128) >> 8)
				default:
					row[x] = uint16((horizontal + 128) >> 8)
				}
			}
		}
	}
}

// mean returns the mean of the samples next to a transform.
//
// Parameters:
//   - size: the size of the transform.
//   - depth: the bit depth.
func (p *predictor) mean(size shape, depth int) uint16 {
	sum, count := uint32(0), uint32(0)
	add := func(v []uint16) {
		for _, s := range v {
			sum += uint32(s)
		}
		count += uint32(len(v))
	}
	if p.hasAbove {
		add(p.above[1 : 1+size.width()])
	}
	if p.hasLeft {
		add(p.left[1 : 1+size.height()])
	}
	if count == 0 {
		return 128 << (depth - 8)
	}
	return uint16((sum + count/2) / count)
}

// smoothWeights has the weights for the smooth modes. The weights for a side with n samples start at the index n.
var smoothWeights = [2 * maxSide]uint8{
	0, 0,
	255, 128,
	255, 149, 85, 64,
	255, 197, 146, 105, 73, 50, 37, 32,
	255, 225, 196, 170, 145, 123, 102, 84, 68, 54, 43, 33, 26, 20, 17, 16,
	255, 240, 225, 210, 196, 182, 169, 157, 145, 133, 122, 111, 101, 92, 83, 74,
	66, 59, 52, 45, 39, 34, 29, 25, 21, 17, 14, 12, 10, 9, 8, 8,
	255, 248, 240, 233, 225, 218, 210, 203, 196, 189, 182, 176, 169, 163, 156, 150,
	144, 138, 133, 127, 121, 116, 111, 106, 101, 96, 91, 86, 82, 77, 73, 69,
	65, 61, 57, 54, 50, 47, 44, 41, 38, 35, 32, 29, 27, 25, 22, 20,
	18, 16, 15, 13, 12, 10, 9, 8, 7, 6, 6, 5, 5, 4, 4, 4,
}

// slopes has the distance along the edge for one row, multiplied by 64. The index is the angle divided by 3.
var slopes = [30]int{
	1: 1023, 2: 547, 3: 372, 4: 273, 5: 215, 6: 178, 7: 151, 8: 132, 9: 116, 10: 102,
	12: 90, 13: 80, 14: 71, 15: 64, 16: 57, 17: 51, 18: 45, 19: 40, 20: 35, 21: 31, 22: 27, 23: 23, 24: 19, 25: 15, 27: 11, 28: 7, 29: 3,
}

// slopeOf returns the distance along the edge for one row, multiplied by 64.
//
// Parameters:
//   - angle: the angle between the edge and the direction.
func slopeOf(angle int) int { return slopes[angle/3] }

// predictDirection predicts a transform from the samples in a direction.
//
// Parameters:
//   - to: the plane.
//   - size: the size of the transform.
//   - angle: the angle.
//   - smooth: a block above or on the left uses a smooth mode.
//   - depth: the bit depth.
func (p *predictor) predictDirection(to *plane, size shape, angle int, smooth bool, depth int) {
	out, stride := to.from(p.x, p.y), to.stride
	width, height := size.width(), size.height()
	var above, left []uint16
	var fineAbove, fineLeft int // 1 if the edge has a sample for each half position
	if angle < 180 {
		more := 0
		if angle < 90 {
			more = height
		}
		above = p.filteredAbove[:]
		copy(above, p.above[:1+width+more])
		fineAbove = prepareEdge(above, width+more, min(width, to.width-p.x)+more, size, angle-90, smooth, depth)
	}
	if angle > 90 {
		more := 0
		if angle > 180 {
			more = width
		}
		left = p.filteredLeft[:]
		copy(left, p.left[:1+height+more])
		fineLeft = prepareEdge(left, height+more, min(height, to.height-p.y)+more, size, angle-180, smooth, depth)
	}

	switch {
	case angle < 90:
		slope := slopeOf(angle)
		last := (width+height-1)<<fineAbove + 1<<fineAbove // The index of the last sample
		for y := range height {
			row := out[y*stride:][:width]
			at := (y + 1) * slope
			part := uint32(at<<fineAbove>>1) & 31
			at = at>>(6-fineAbove) + 1<<fineAbove
			for x := range row {
				if at >= last {
					row[x] = above[last]
				} else {
					row[x] = between(above[at:], part)
				}
				at += 1 << fineAbove
			}
		}
	case angle < 180:
		slopeAbove, slopeLeft := slopeOf(180-angle), slopeOf(angle-90)
		for y := range height {
			row := out[y*stride:][:width]
			for x := range row {
				edge, at, fine := above, x<<6-(y+1)*slopeAbove, fineAbove
				if at>>(6-fine) < -1<<fine {
					edge, at, fine = left, y<<6-(x+1)*slopeLeft, fineLeft
				}
				row[x] = between(edge[at>>(6-fine)+1<<fine:], uint32(at<<fine>>1)&31)
			}
		}
	default:
		slope := slopeOf(270 - angle)
		for x := range width {
			at := (x + 1) * slope
			part := uint32(at<<fineLeft>>1) & 31
			at = at>>(6-fineLeft) + 1<<fineLeft
			for y := range height {
				out[y*stride+x] = between(left[at:], part)
				at += 1 << fineLeft
			}
		}
	}
}

// between returns a value between the first two samples of a list.
//
// Parameters:
//   - v: the list.
//   - part: the position between the samples, multiplied by 32.
func between(v []uint16, part uint32) uint16 {
	return uint16((uint32(v[0])*(32-part) + uint32(v[1])*part + 16) >> 5)
}

// prepareEdge filters an edge. It returns 1 if the edge gets additional samples between the present samples.
//
// Parameters:
//   - edge: the samples. The first one is the corner.
//   - count: the number of samples without the corner.
//   - valid: the number of samples that are in the plane.
//   - size: the size of the transform.
//   - angle: the angle between the direction and the line that goes straight to the edge.
//   - smooth: a block above or on the left uses a smooth mode.
//   - depth: the bit depth.
func prepareEdge(edge []uint16, count, valid int, size shape, angle int, smooth bool, depth int) int {
	if angle < 0 {
		angle = -angle
	}
	sides := size.width() + size.height()
	filterEdge(edge[:valid+1], edgeStrength(sides, angle, smooth))
	if angle == 0 || angle >= 40 || sides > 16 || smooth && sides > 8 {
		return 0
	}

	// Make a sample between each two samples.
	var v [16 + 3]int32
	v[0] = int32(edge[0])
	for i := range count + 1 {
		v[i+1] = int32(edge[i])
	}
	v[count+2] = v[count+1]
	largest := int32(1)<<depth - 1
	for i := range count {
		edge[2*i+1] = uint16(max(min((9*(v[i+1]+v[i+2])-v[i]-v[i+3]+8)/16, largest), 0))
		edge[2*i+2] = uint16(v[i+2])
	}
	return 1
}

// edgeLimits has the smallest angles for the strengths 1, 2 and 3 of the edge filter.
type edgeLimits [3]int

// never is an angle that does not occur.
const never = 360

// These are the limits for the different sizes of the transforms. The size is the sum of the width and the height, and the
// sizes are 8, 16, 24, 32 and larger. The first list is for blocks near a block with a smooth mode.
var (
	smoothLimits = [5]edgeLimits{{40, 64, never}, {20, 48, never}, {never, never, 4}, {0, 0, 0}, {0, 0, 0}}
	otherLimits  = [5]edgeLimits{{56, never, never}, {40, never, never}, {8, 16, 32}, {0, 4, 32}, {0, 0, 0}}
)

// edgeStrength returns the strength of the edge filter, from 0 to 3.
//
// Parameters:
//   - sides: the sum of the width and the height.
//   - angle: the angle between the direction and the line that goes straight to the edge.
//   - smooth: a block above or on the left uses a smooth mode.
func edgeStrength(sides, angle int, smooth bool) int {
	class := min((sides+7)/8, 5) - 1
	limits := &otherLimits[class]
	if smooth {
		limits = &smoothLimits[class]
	}
	for strength := 3; strength > 0; strength-- {
		if angle >= limits[strength-1] {
			return strength
		}
	}
	return 0
}

// filterEdge makes an edge smooth. It does not change the corner.
//
// Parameters:
//   - edge: the samples.
//   - strength: the strength, from 0 to 3.
func filterEdge(edge []uint16, strength int) {
	if strength == 0 {
		return
	}
	weights := [3][3]uint32{{8, 4, 0}, {6, 5, 0}, {4, 4, 2}}[strength-1]
	last := len(edge) - 1
	before2, before, now := uint32(edge[0]), uint32(edge[0]), uint32(edge[0])
	for i := 1; i <= last; i++ {
		before2, before, now = before, now, uint32(edge[i])
		next, next2 := uint32(edge[min(i+1, last)]), uint32(edge[min(i+2, last)])
		edge[i] = uint16((now*weights[0] + (before+next)*weights[1] + (before2+next2)*weights[2] + 8) >> 4)
	}
}

// lumaDifferences computes the differences of the luma of a block from its mean.
//
// Parameters:
//   - out: the memory for the differences.
//   - from: the luma.
//   - x, y: the position of the block in the luma.
//   - size: the size of the block in the chroma.
//   - sampling: the sampling of the chroma.
func lumaDifferences(out []int16, from *plane, x, y int, size shape, sampling Sampling) {
	dx, dy := sampling.shifts()
	width, height := size.width(), size.height()
	in := from.from(x, y)
	sum := int32(0)
	for row := range height {
		line := in[row<<dy*from.stride:]
		to := out[row*width:][:width]
		for i := range to {
			var v uint16
			switch {
			case dy > 0:
				next := line[from.stride+2*i:]
				v = (line[2*i] + line[2*i+1] + next[0] + next[1]) << 1
			case dx > 0:
				v = (line[2*i] + line[2*i+1]) << 2
			default:
				v = line[i] << 3
			}
			to[i] = int16(v)
			sum += int32(int16(v))
		}
	}
	shift := size.w + size.h
	mean := int16((sum + 1<<(shift-1)) >> shift)
	for i := range out[:width*height] {
		out[i] -= mean
	}
}

// predictFromLuma predicts a chroma block from the luma.
//
// Parameters:
//   - out: the samples of the block.
//   - stride: the distance between two rows of samples.
//   - width, height: the size of the block.
//   - mean: the mean of the chroma.
//   - factor: the factor for the luma, multiplied by 8.
//   - luma: the differences of the luma from its mean.
//   - depth: the bit depth.
func predictFromLuma(out []uint16, stride, width, height int, mean, factor int32, luma []int16, depth int) {
	largest := int32(1)<<depth - 1
	for y := range height {
		row := out[y*stride:][:width]
		from := luma[y*width:][:width]
		for x, l := range from {
			v := factor * int32(l)
			sign := v >> 31
			v = ((v^sign-sign+32)>>6 ^ sign) - sign
			row[x] = uint16(max(min(mean+v, largest), 0))
		}
	}
}
