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

// Changed: ported to Go from flif-dec.cpp and common.hpp in FLIF 0.3.

package codec

import "errors"

// errStop tells that the reader has sufficient pixels, or that the file is not complete.
var errStop = errors.New("stop")

// walker visits the pixels of all frames in the order of the file. A writer already has the values, and a reader gets them.
type walker struct {
	*Movie
	*options
	models [maxPlanes]*model
}

// middle returns the median of three numbers.
func middle(a, b, c int32) int32 { return max(min(a, b), min(max(a, b), c)) }

// setModels makes the models of all planes.
//
// Parameters:
//   - c: the coder.
//   - trees: the trees of the planes, or nil for models without a tree.
func (w *walker) setModels(c *coder, trees [][]node) {
	for p := range w.planes() {
		nodes := newTree()
		if trees != nil {
			nodes = trees[p]
		}
		w.models[p] = newModel(c, w.adaptation, nodes)
	}
}

// codeTrees codes the trees of all planes, and makes the models. A writer first makes the trees from the pixels.
//
// Parameters:
//   - c: the coder.
//   - visit: visits all pixels.
func (w *walker) codeTrees(c *coder, visit func() error) error {
	trees := make([][]node, w.planes())
	if c.writes {
		if err := w.learn(c, trees, visit); err != nil {
			return err
		}
	}
	for p := range trees {
		if r := w.all(p); r.low < r.high {
			var err error
			if trees[p], err = codeTree(c, propertyRanges(w, p, w.interlaced), trees[p]); err != nil {
				return err
			}
		}
	}
	w.setModels(c, trees)
	return nil
}

// enough tells if a reader has the part of the pixels that the user wants.
func (w *walker) enough() bool { return 100*w.ready > w.quality*w.total }

// scan codes the planes one after the other, and each plane in rows from the top to the bottom.
//
// Parameters:
//   - c: the coder.
func (w *walker) scan(c *coder) error {
	if !c.writes && w.quality < 100 {
		for p := range w.planes() {
			for _, f := range w.Frames {
				w.fill(f, p, w.gray(p))
			}
		}
	}
	if err := w.codeTrees(c, func() error { return w.scanPlanes(c) }); err != nil {
		return err
	}
	if err := w.scanPlanes(c); err != errStop {
		return err
	}
	return nil
}

// gray returns the value in the middle of the range of a plane.
//
// Parameters:
//   - p: the number of the plane.
func (w *walker) gray(p int) int32 { return (w.all(p).low + w.all(p).high) / 2 }

// scanPlanes visits all pixels in rows. The parameter is the coder.
func (w *walker) scanPlanes(c *coder) error {
	w.ready = 0
	for _, p := range planeOrder {
		if p >= w.planes() {
			continue
		}
		if w.enough() {
			return errStop
		}
		if r := w.all(p); r.low >= r.high {
			continue
		}
		for y := range w.Height {
			if c.short() {
				return invalid("pixels")
			}
			for f := range w.Frames {
				w.scanRow(p, f, y)
			}
		}
		w.ready += int64(w.Width) * int64(w.Height)
	}
	return nil
}

// line is a row of a plane in a file without interlacing.
type line struct {
	*walker
	plane       int
	now         []int32 // The row.
	up, up2     []int32 // The rows above it, or nil.
	least, gray int32   // The predictions for the first pixel, and for the first pixel if it is hidden.
}

// row returns a part of a plane.
//
// Parameters:
//   - f: the number of the frame.
//   - p: the number of the plane.
//   - y: the number of the row.
func (w *walker) row(f, p, y int) []int32 {
	if y < 0 {
		return nil
	}
	return w.Frames[f].Planes[p][y*w.Width : (y+1)*w.Width]
}

// scanRow codes one row.
//
// Parameters:
//   - p: the number of the plane.
//   - frame: the number of the frame.
//   - y: the number of the row.
func (w *walker) scanRow(p, frame, y int) {
	f := w.Frames[frame]
	l := &line{w, p, w.row(frame, p, y), w.row(frame, p, y-1), w.row(frame, p, y-2), w.all(p).low, w.gray(p)}
	if f.same >= 0 {
		copy(l.now, w.row(f.same, p, y))
		return
	}
	var opacity, back []int32 // The alpha channel, and the number of frames to go back.
	if w.hidden && p < alpha {
		opacity = w.row(frame, alpha, y)
	}
	if p < lookback && w.planes() > lookback {
		back = w.row(frame, lookback, y)
	}
	begin, end := 0, w.Width
	outside := func(from, to int) {
		before := w.row(frame-1, p, y)
		for x := from; x < to; x++ {
			if opacity != nil && opacity[x] == 0 {
				l.now[x] = l.predict(x, l.gray)
			} else if p != lookback {
				l.now[x] = before[x]
			}
		}
	}
	if frame > 0 {
		begin, end = int(f.begin[y]), int(f.end[y])
		outside(0, begin)
	}
	m := w.models[p]
	var at properties
	for x := begin; x < end; x++ {
		switch {
		case opacity != nil && opacity[x] == 0:
			l.now[x] = l.predict(x, l.gray)
		case back != nil && back[x] > 0:
			l.now[x] = w.row(max(frame-int(back[x]), 0), p, y)[x]
		default:
			l.now[x] = w.sample(m, p, frame, &at, l.describe(&at, frame, x, y), l.now[x])
		}
	}
	if frame > 0 {
		outside(end, w.Width)
	}
}

// prediction has the expected value of a sample, and the values that are possible.
type prediction struct {
	span
	guess int32
}

// sample codes one sample.
//
// Parameters:
//   - m: the model of the plane.
//   - p, frame: the numbers of the plane and the frame.
//   - at: the properties of the pixel.
//   - r: the prediction.
//   - v: the value to write.
func (w *walker) sample(m *model, p, frame int, at *properties, r prediction, v int32) int32 {
	if p == lookback {
		r.high = min(r.high, int32(frame))
		r.guess = r.clip(r.guess)
	}
	if w.loss != nil {
		v = w.nearest(p, r, v)
	}
	return r.guess + m.code(at, r.low-r.guess, r.high-r.guess, v-r.guess)
}

// predict returns the value of a hidden pixel.
//
// Parameters:
//   - x: the position in the row.
//   - first: the value if there are no pixels before this one.
func (l *line) predict(x int, first int32) int32 {
	left, top, corner := l.corner(x, first)
	return middle(left+top-corner, left, top)
}

// corner returns the pixels to the left of a pixel, above it, and at the upper left. Outside the image, other pixels replace them.
//
// Parameters:
//   - x: the position in the row.
//   - first: the value if there are no pixels before this one.
func (l *line) corner(x int, first int32) (left, top, corner int32) {
	switch {
	case x > 0 && l.up != nil:
		return l.now[x-1], l.up[x], l.up[x-1]
	case x > 0:
		return l.now[x-1], l.now[x-1], l.now[x-1]
	case l.up != nil:
		return l.up[x], l.up[x], l.up[x]
	}
	return first, first, first
}

// describe finds the properties of a pixel, and returns the prediction.
//
// Parameters:
//   - at: receives the properties.
//   - frame: the number of the frame.
//   - x, y: the position of the pixel.
func (l *line) describe(at *properties, frame, x, y int) prediction {
	n := l.others(at, frame, l.plane, y*l.Width+x)
	left, top, corner := l.corner(x, l.least)
	gradient := left + top - corner
	r, guess := l.snap(l.plane, at, middle(gradient, left, top))
	which := int32(0)
	switch guess {
	case gradient:
	case left:
		which = 1
	case top:
		which = 2
	}
	list := at[n:]
	list = list[:7]
	list[0], list[1] = guess, which
	list[2], list[3], list[4], list[5], list[6] = 0, 0, 0, 0, 0
	if l.up != nil {
		if x > 0 {
			list[2], list[3] = left-corner, corner-top
		}
		if x+1 < l.Width {
			list[4] = top - l.up[x+1]
		}
	}
	if l.up2 != nil {
		list[5] = l.up2[x] - top
	}
	if x > 1 {
		list[6] = l.now[x-2] - left
	}
	return prediction{r, guess}
}

// others puts the samples of the other planes at the start of the properties. It returns the number of samples.
//
// Parameters:
//   - at: receives the samples.
//   - frame: the number of the frame.
//   - p: the number of the plane.
//   - i: the position of the pixel in the plane.
func (w *walker) others(at *properties, frame, p, i int) int {
	if p >= alpha {
		return 0
	}
	planes := w.Frames[frame].Planes
	for before := range p {
		at[before] = planes[before][i]
	}
	if len(planes) > alpha {
		at[p] = planes[alpha][i]
		return p + 1
	}
	return p
}
