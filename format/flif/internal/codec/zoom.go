// Copyright 2010-2016 Jon Sneyers and Pieter Wuille
// Copyright 2026 The PictureMagic authors
//
// Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// Changed: ported to Go from flif-dec.cpp and common.{hpp,cpp} in FLIF 0.3. One function now does the work for rows and for columns.

package codec

// roughLevels is the number of zoom levels that a writer puts after the trees of an interlaced file. The trees do not help small levels.
const roughLevels = 12

// zoom codes an interlaced file. Each zoom level adds the pixels between those of the level before it. The first levels have no trees.
//
// Parameters:
//   - c: the coder.
func (w *walker) zoom(c *coder) error {
	first := w.zoomLevels()
	rough := int(c.uniform(0, int32(first), int32(max(first-roughLevels, 0))))
	w.setModels(c, nil)
	for p := range w.planes() {
		if r := w.all(p); r.low < r.high {
			for _, f := range w.Frames {
				f.Planes[p][0] = c.uniform(r.low, r.high, f.Planes[p][0])
			}
			w.ready++
		}
	}
	levels := &zoomLevels{walker: w, from: first, to: rough + 1}
	levels.start()
	err := levels.code(c)
	if err == nil && w.total > 1 && (w.quality <= 0 || w.ready >= w.total) {
		err = errStop
	}
	if err == nil {
		levels.from, levels.to = rough, 0
		levels.start()
		err = w.codeTrees(c, func() error {
			ready := w.ready
			defer func() { w.ready = ready; levels.start() }()
			return levels.visit()
		})
	}
	if err == nil {
		err = levels.code(c)
	}
	if err == errStop {
		levels.interpolate()
		return nil
	}
	return err
}

// zoomLevels visits some zoom levels of all planes.
type zoomLevels struct {
	*walker
	from, to   int            // The first and the last level.
	next       [maxPlanes]int // The next level of each plane.
	predictors [maxPlanes]int32
	plane      int // The plane and the row where the reader stopped. The row is -1 between two levels.
	stopped    int
}

// start selects the first level for all planes.
func (z *zoomLevels) start() {
	for p := range z.next {
		z.next[p] = z.from
	}
	for p := range z.predictors {
		z.predictors[p] = z.predictor
	}
	z.stopped = -1
}

// behind has the number of levels that the planes can be behind the most important plane.
var behind = [maxPlanes]int{0, 2, 4, 0, 0}

// usualOrder returns the plane of the next level in the usual order of the format.
//
// Parameters:
//   - begins: this is the first level.
func (z *zoomLevels) usualOrder(begins bool) int {
	main := 0
	if z.planes() > alpha {
		main = z.planes() - 1
	}
	if begins {
		return main
	}
	late := behind
	if r := z.all(luma); r.low >= r.high {
		late[1], late[2] = 0, 1
	}
	plane := main
	for p := range z.planes() {
		if z.next[p] > z.next[main]+late[p] {
			plane = p
		}
	}
	for z.next[plane] < z.to {
		plane = (plane + 1) % z.planes()
	}
	return plane
}

// code codes the order of the levels, and then their pixels.
//
// Parameters:
//   - c: the coder.
func (z *zoomLevels) code(c *coder) error {
	usual := c.flag(true)
	for p := range z.planes() {
		z.predictors[p] = c.uniform(-1, 2, z.predictors[p])
	}
	return z.each(func(first bool) (int, int32) {
		p := 0
		if usual {
			p = z.usualOrder(first)
		} else {
			p = int(c.uniform(0, int32(z.planes()-1), 0))
		}
		predictor := z.predictors[p]
		if r := z.all(p); predictor < 0 && r.low < r.high && z.next[p] >= z.to {
			predictor = c.uniform(0, 2, 0)
		}
		return p, predictor
	})
}

// visit visits the pixels in the usual order. A writer uses it to learn.
func (z *zoomLevels) visit() error {
	return z.each(func(first bool) (int, int32) {
		p := z.usualOrder(first)
		return p, z.predictors[p]
	})
}

// each visits the pixels of all levels.
//
// Parameters:
//   - choose: returns the plane and the predictor for the next level.
func (z *zoomLevels) each(choose func(first bool) (int, int32)) error {
	for i := range z.planes() * (z.from - z.to + 1) {
		p, predictor := choose(i == 0)
		level := z.next[p]
		if level < z.to || p < alpha && z.hidden && level <= z.next[alpha] || p < lookback && z.planes() > lookback && level <= z.next[lookback] {
			return invalid("order of the planes")
		}
		if z.to == 0 && z.enough() {
			return errStop
		}
		if r := z.all(p); r.low < r.high {
			if err := z.codeLevel(p, level, predictor); err != nil {
				return err
			}
		}
		z.next[p]--
	}
	return nil
}

// codeLevel codes the pixels of one level.
//
// Parameters:
//   - p: the number of the plane.
//   - level: the number of the level.
//   - predictor: the number of the predictor.
func (z *zoomLevels) codeLevel(p, level int, predictor int32) error {
	l := z.lattice(level, nil)
	for y := range l.rows() {
		if z.models[p].short() {
			z.plane, z.stopped = p, max(y-1, 0)
			return errStop
		}
		for f := range z.Frames {
			z.codeRow(p, level, f, y, predictor)
		}
	}
	pixels := l.width * l.rows()
	if l.columns {
		pixels = l.width / 2 * l.height
	}
	z.ready += int64(pixels)
	return nil
}

// lattice is a part of the pixels of a plane, for one zoom level. An even level adds the odd rows, and an odd level adds the odd columns.
// The pixels before and after a new pixel are those of the other levels, on the two sides of it. The pixels at the side are in the direction
// of the new row or column.
type lattice struct {
	plane         []int32
	columns       bool // The level adds columns.
	width, height int  // The number of pixels.
	stepX, stepY  int  // The distance between two pixels in the plane.
	toOther       int  // The distance between a pixel and that after it.
	toSide        int  // The distance between a pixel and the next one in the new row or column.
}

// lattice returns the pixels of a zoom level.
//
// Parameters:
//   - level: the number of the level.
//   - plane: the plane.
func (m *Movie) lattice(level int, plane []int32) *lattice {
	rows, columns := 1<<((level+1)/2), 1<<(level/2)
	l := &lattice{
		plane: plane, columns: level%2 == 1, width: 1 + (m.Width-1)/columns, height: 1 + (m.Height-1)/rows,
		stepX: columns, stepY: rows * m.Width,
	}
	l.toOther, l.toSide = l.stepY, l.stepX
	if l.columns {
		l.toOther, l.toSide = l.stepX, l.stepY
	}
	return l
}

// rows returns the number of rows that have new pixels.
func (l *lattice) rows() int {
	if l.columns {
		return l.height
	}
	return l.height / 2
}

// row returns the position of a row with new pixels, and the first position and the distance of its new pixels.
//
// Parameters:
//   - i: the number of the row, without the rows that have no new pixels.
func (l *lattice) row(i int) (y, first, step int) {
	if l.columns {
		return i, 1, 2
	}
	return 2*i + 1, 0, 1
}

// neighbors has the samples near a new pixel. Outside the image, other samples replace them.
type neighbors struct {
	before, after, side     int32
	sideBefore, sideAfter   int32
	otherBefore, otherAfter int32 // The samples on the side that is not complete.
	hasAfter                bool
}

// near returns the samples near a new pixel.
//
// Parameters:
//   - x, y: the position in the lattice.
func (l *lattice) near(x, y int) neighbors {
	i, plane := y*l.stepY+x*l.stepX, l.plane
	hasSide, hasOther, hasAfter := x > 0, x+1 < l.width, y+1 < l.height
	if l.columns {
		hasSide, hasOther, hasAfter = y > 0, hasAfter, hasOther
	}
	n := neighbors{before: plane[i-l.toOther], hasAfter: hasAfter}
	n.side, n.sideBefore, n.otherBefore = n.before, n.before, n.before
	if hasSide {
		n.side, n.sideBefore = plane[i-l.toSide], plane[i-l.toOther-l.toSide]
	}
	if hasOther {
		n.otherBefore = plane[i-l.toOther+l.toSide]
	}
	n.after, n.sideAfter = n.side, n.side
	if hasAfter {
		n.after = plane[i+l.toOther]
		if hasSide {
			n.sideAfter = plane[i+l.toOther-l.toSide]
		}
	}
	n.otherAfter = n.after
	if hasAfter && hasOther {
		n.otherAfter = plane[i+l.toOther+l.toSide]
	}
	return n
}

// guess returns the prediction for a sample.
//
// Parameters:
//   - predictor: the number of the predictor.
//   - after: the sample after the new one.
func (n *neighbors) guess(predictor, after int32) int32 {
	average := (n.before + after) >> 1
	switch predictor {
	case 0:
		return average
	case 1:
		return middle(average, n.side+n.before-n.sideBefore, n.side+after-n.sideAfter)
	}
	return middle(n.before, after, n.side)
}

// predict returns the value of a hidden pixel or of a pixel that is not in the file.
//
// Parameters:
//   - x, y: the position in the lattice.
//   - predictor: the number of the predictor.
func (l *lattice) predict(x, y int, predictor int32) int32 {
	n := l.near(x, y)
	if !n.hasAfter {
		return n.guess(predictor, n.before)
	}
	return n.guess(predictor, n.after)
}

// codeRow codes the new pixels of one row.
//
// Parameters:
//   - p: the number of the plane.
//   - level: the zoom level.
//   - frame: the number of the frame.
//   - i: the number of the row, without the rows that have no new pixels.
//   - predictor: the number of the predictor.
func (z *zoomLevels) codeRow(p, level, frame, i int, predictor int32) {
	f := z.Frames[frame]
	l := z.lattice(level, f.Planes[p])
	y, first, step := l.row(i)
	at := func(x int) int { return y*l.stepY + x*l.stepX }
	if f.same >= 0 {
		for x := first; x < l.width; x += step {
			l.plane[at(x)] = z.Frames[f.same].Planes[p][at(x)]
		}
		return
	}
	var opacity, back []int32 // The alpha channel, and the number of frames to go back.
	if z.hidden && p < alpha {
		opacity = f.Planes[alpha]
	}
	if p < lookback && z.planes() > lookback {
		back = f.Planes[lookback]
	}
	begin, end := first, l.width
	outside := func(from, to int) {
		for x := from; x < to; x += step {
			if opacity != nil && opacity[at(x)] == 0 {
				l.plane[at(x)] = l.predict(x, y, z.invisible)
			} else if p != lookback {
				l.plane[at(x)] = z.Frames[frame-1].Planes[p][at(x)]
			}
		}
	}
	if frame > 0 {
		row := y * l.stepY / z.Width
		begin, end = int(f.begin[row])/l.stepX, 1+(int(f.end[row])-1)/l.stepX
		if l.columns {
			begin, end = max(begin-1, 0)|1, end|1
		}
		outside(first, begin)
	}
	var list properties
	for x := begin; x < min(end, l.width); x += step {
		o := at(x)
		switch {
		case opacity != nil && opacity[o] == 0:
			l.plane[o] = l.predict(x, y, z.invisible)
		case back != nil && back[o] > 0:
			l.plane[o] = z.Frames[max(frame-int(back[o]), 0)].Planes[p][o]
		default:
			l.plane[o] = z.sample(z.models[p], p, frame, &list, z.describe(&list, l, p, frame, x, y, predictor), l.plane[o])
		}
	}
	if frame > 0 {
		outside(end, l.width)
	}
}

// describe finds the properties of a pixel, and returns the prediction.
//
// Parameters:
//   - at: receives the properties.
//   - l: the pixels of the level.
//   - p, frame: the numbers of the plane and the frame.
//   - x, y: the position in the level.
//   - predictor: the number of the predictor.
func (z *zoomLevels) describe(at *properties, l *lattice, p, frame, x, y int, predictor int32) prediction {
	i := y*l.stepY + x*l.stepX
	list := at[z.others(at, frame, p, i):]
	n := l.near(x, y)
	average, gradient := n.guess(0, n.after), n.side+n.before-n.sideBefore
	median, which := middle(average, gradient, n.side+n.after-n.sideAfter), int32(2)
	switch median {
	case average:
		which = 0
	case gradient:
		which = 1
	}
	list[0], list = which, list[1:]
	if p == 1 || p == 2 {
		first, after := z.Frames[frame].Planes[luma], l.toOther
		if !n.hasAfter {
			after = -after
		}
		list[0], list = first[i]-(first[i-l.toOther]+first[i+after])>>1, list[1:]
	}
	r, guess := z.snap(p, at, n.guess(predictor, n.after))
	list = list[:min(len(list), 7)]
	list[0] = n.before - n.after
	list[1] = n.before - (n.sideBefore+n.otherBefore)>>1
	list[2] = n.side - (n.sideAfter+n.sideBefore)>>1
	list[3] = n.after - (n.sideAfter+n.otherAfter)>>1
	list[4] = guess
	if p != 2 {
		left, top := n.side, n.before
		if l.columns {
			left, top = top, left
		}
		list[5], list[6] = 0, 0
		if y > 1 {
			list[5] = l.plane[i-2*l.stepY] - top
		}
		if x > 1 {
			list[6] = l.plane[i-2*l.stepX] - left
		}
	}
	return prediction{r, guess}
}

// interpolate gives values to the pixels that are not in the file, or that the reader did not read.
func (z *zoomLevels) interpolate() {
	if z.stopped >= 0 {
		z.interpolateLevel(z.plane, z.next[z.plane], z.stopped)
		z.next[z.plane]--
	}
	if z.paletted {
		for z.paletted {
			z.undoLast()
		}
		z.next = [maxPlanes]int{z.next[1], z.next[1], z.next[1], z.next[1]}
	}
	for p := range min(z.planes(), lookback) {
		if r := z.all(p); r.low >= r.high {
			continue
		}
		for ; z.next[p] >= 0; z.next[p]-- {
			z.interpolateLevel(p, z.next[p], 0)
		}
	}
}

// interpolateLevel gives values to the new pixels of a level. If the values are the numbers of colors, it copies the samples before them.
//
// Parameters:
//   - p: the number of the plane.
//   - level: the zoom level.
//   - from: the first row, without the rows that have no new pixels.
func (z *zoomLevels) interpolateLevel(p, level, from int) {
	for _, f := range z.Frames {
		l := z.lattice(level, f.Planes[p])
		for i := from; i < l.rows(); i++ {
			y, first, step := l.row(i)
			for x := first; x < l.width; x += step {
				o := y*l.stepY + x*l.stepX
				if z.paletted {
					l.plane[o] = l.plane[o-l.toOther]
				} else {
					l.plane[o] = l.predict(x, y, 0)
				}
			}
		}
	}
}
