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

// Changed: ported to Go from image/color_range.hpp and the files transform/*.hpp in FLIF 0.3.

package codec

// span is a range of values.
type span struct{ low, high int32 }

// clip returns the nearest value in the range.
//
// Parameters:
//   - v: the value.
func (s span) clip(v int32) int32 { return max(min(v, s.high), s.low) }

// colors gives the values that the planes can have.
type colors interface {
	// planes returns the number of planes.
	planes() int
	// all returns the range of a plane. The range of a plane that does not exist has only the value 0.
	all(p int) span
	// limits returns the range of a sample.
	//
	// Parameters:
	//   - p: the number of the plane.
	//   - before: the samples of the same pixel in the color planes before this one.
	limits(p int, before *properties) span
	// snap returns the range of a sample, and the nearest value to v that is possible. The parameters are the same as those of limits.
	snap(p int, before *properties, v int32) (span, int32)
}

// clipTo returns a range and the nearest value in it. A damaged file can give a range without values, which becomes one value.
//
// Parameters:
//   - s: the range.
//   - v: the value.
func clipTo(s span, v int32) (span, int32) {
	s.high = max(s.high, s.low)
	return s, s.clip(v)
}

// fixed has ranges that do not depend on other samples.
type fixed []span

func (f fixed) planes() int { return len(f) }

func (f fixed) all(p int) span {
	if p >= len(f) {
		return span{}
	}
	return f[p]
}

func (f fixed) limits(p int, _ *properties) span { return f.all(p) }

func (f fixed) snap(p int, _ *properties, v int32) (span, int32) { return clipTo(f.all(p), v) }

// bounded adds limits to other ranges.
type bounded struct {
	colors
	spans fixed
}

func (b *bounded) all(p int) span { return b.spans.all(p) }

// join returns the common part of a range and of the limits of a plane.
//
// Parameters:
//   - p: the number of the plane.
//   - s: the range.
func (b *bounded) join(p int, s span) span {
	own := b.spans[p]
	if s = (span{max(s.low, own.low), min(s.high, own.high)}); s.low > s.high {
		return own // This occurs only after a transparent pixel.
	}
	return s
}

func (b *bounded) limits(p int, before *properties) span {
	if p == luma || p == alpha {
		return b.spans[p]
	}
	return b.join(p, b.colors.limits(p, before))
}

func (b *bounded) snap(p int, before *properties, v int32) (span, int32) {
	if p == luma || p == alpha {
		return b.spans[p], b.spans[p].clip(v)
	}
	s, v := b.colors.snap(p, before, v)
	s = b.join(p, s)
	return s, s.clip(v)
}

// yCoCg has the ranges of the colors Y, Co and Cg.
type yCoCg struct {
	colors
	part int32 // A quarter of the number of intensities.
}

func (c *yCoCg) all(p int) span {
	if p > 2 {
		return c.colors.all(p)
	}
	top := 4*c.part - 1
	if p == luma {
		return span{0, top}
	}
	return span{-top, top}
}

func (c *yCoCg) limits(p int, before *properties) span {
	switch p {
	case 1:
		return c.orange(before[0])
	case 2:
		return c.green(before[0], before[1])
	}
	return c.all(p)
}

func (c *yCoCg) snap(p int, before *properties, v int32) (span, int32) {
	return clipTo(c.limits(p, before), v)
}

// orange returns the range of Co.
//
// Parameters:
//   - y: the value of Y.
func (c *yCoCg) orange(y int32) span {
	n := c.part
	switch {
	case y < n-1:
		return span{-3 - 4*y, 3 + 4*y}
	case y >= 3*n:
		return span{4 * (1 + y - 4*n), 4*n - 4*(1+y-3*n)}
	}
	return span{1 - 4*n, 4*n - 1}
}

// green returns the range of Cg. The range has no values if Co is not possible.
//
// Parameters:
//   - y, co: the values of Y and Co.
func (c *yCoCg) green(y, co int32) span {
	n, size := c.part, max(co, -co)
	if o := c.orange(y); co < o.low || co > o.high {
		return span{8 * n, -8 * n}
	}
	even, next := size/2*2, (1+size)/2*2
	switch {
	case y < n-1:
		return span{-(2*y + 1), 1 + 2*y - even}
	case y >= 3*n:
		return span{next - 2*(4*n-1-y), 2 * (4*n - 1 - y)}
	}
	return span{
		-min(2*n-1+(y-n+1)*2, 2*n+(3*n-1-y)*2-next),
		-max(-4*n+(1+y-2*n)*2, -2*n-(y-n)*2-1+even),
	}
}

// differences has the ranges after a subtraction of the first plane from the next two.
type differences struct {
	colors
	order []int32 // The number of the plane before the change of the order.
}

func (d *differences) all(p int) span {
	if p >= len(d.order) {
		return span{}
	}
	s := d.colors.all(int(d.order[p]))
	if p == 1 || p == 2 {
		first := d.colors.all(int(d.order[0]))
		return span{s.low - first.high, s.high - first.low}
	}
	return s
}

func (d *differences) limits(p int, before *properties) span {
	s := d.colors.all(int(d.order[p]))
	if p == 1 || p == 2 {
		return span{s.low - before[0], s.high - before[0]}
	}
	return s
}

func (d *differences) snap(p int, before *properties, v int32) (span, int32) {
	return clipTo(d.limits(p, before), v)
}

// withLookback adds the plane for the pixels from earlier frames.
type withLookback struct {
	colors
	alpha span
	most  int32 // The largest number of frames to go back.
}

func (w *withLookback) planes() int { return maxPlanes }

func (w *withLookback) all(p int) span {
	switch p {
	case alpha:
		return w.alpha
	case lookback:
		return span{0, w.most}
	}
	return w.colors.all(p)
}

func (w *withLookback) limits(p int, before *properties) span {
	if p >= alpha {
		return w.all(p)
	}
	return w.colors.limits(p, before)
}

func (w *withLookback) snap(p int, before *properties, v int32) (span, int32) {
	if p >= alpha {
		return clipTo(w.all(p), v)
	}
	return w.colors.snap(p, before, v)
}
