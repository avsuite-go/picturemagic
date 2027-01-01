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

// Changed: ported to Go from flif-dec.cpp, common.hpp and image/image.hpp in FLIF 0.3.

// Package codec reads and writes the compressed data of FLIF 0.3 files.
//
// The reader is a port of the decoder of FLIF. The writer is new, and it uses the functions of the reader to write.
package codec

import (
	"fmt"
	"math/bits"

	"github.com/avsuite-go/picturemagic/format"
)

// These are the numbers of the planes. The first three are for the colors, and transforms change their contents.
const (
	luma      = 0
	alpha     = 3
	lookback  = 4 // The number of frames to go back for a pixel that an earlier frame has.
	maxPlanes = 5
)

// planeOrder has the order of the planes in a file without interlacing.
var planeOrder = [maxPlanes]int{lookback, alpha, 0, 1, 2}

// Frame is one image of a file.
type Frame struct {
	Planes [][]int32 // The samples of gray, of RGB, or of RGB and alpha.
	Delay  int       // The time of the frame in an animation, in milliseconds.

	constant   [maxPlanes]bool // The planes with only one value.
	same       int             // The number of an equal frame before this one, or -1.
	begin, end []int32         // The part of each row that is different from the previous frame.
}

// Movie has the contents of a file.
type Movie struct {
	Width, Height int
	Max           int32 // The value of a sample with the full intensity.
	Repeats       int   // The number of times that an animation plays. The value 0 is without an end.
	Frames        []*Frame
	Chunks        map[string][]byte // The metadata, with the compression of the format.

	colors              // The range of the values.
	transforms   []used // The changes of the planes, in the order of the writer.
	hidden       bool   // The colors of transparent pixels are not in the file.
	paletted     bool   // The second plane has the numbers of colors.
	invisible    int32  // The predictor for hidden pixels in an interlaced file.
	predictor    int32  // The predictor that a writer uses in an interlaced file.
	total, ready int64  // The number of pixels in all planes of a frame, and of those that are complete.
}

// invalid returns the error for a damaged part of a file.
//
// Parameters:
//   - part: the name of the part.
func invalid(part string) error { return fmt.Errorf("%s: %w", part, format.ErrCorrupt) }

// channels returns the number of planes in the frames.
func (m *Movie) channels() int { return len(m.Frames[0].Planes) }

// bigDepth tells if a sample needs more than 8 bits.
func (m *Movie) bigDepth() bool { return m.Max > 255 }

// fill gives one value to a plane of a frame.
//
// Parameters:
//   - f: the frame.
//   - p: the number of the plane.
//   - v: the value.
func (m *Movie) fill(f *Frame, p int, v int32) {
	plane := f.Planes[p]
	for i := range plane {
		plane[i] = v
	}
}

// zoomLevels returns the number of the first zoom level. Two levels double the width and the height, and level 0 has all pixels.
func (m *Movie) zoomLevels() int {
	return max(2*bits.Len(uint(m.Height-1))-1, 2*bits.Len(uint(m.Width-1)), 0)
}

// codeMain codes the pixels of all frames.
//
// Parameters:
//   - c: the coder.
//   - o: the options.
func (m *Movie) codeMain(c *coder, o *options) error {
	w := &walker{Movie: m, options: o}
	if !o.interlaced {
		return w.scan(c)
	}
	return w.zoom(c)
}

// options has the settings of the two directions.
type options struct {
	interlaced bool
	adaptation *adaptation
	quality    int64   // A reader stops when it has this percentage of the pixels.
	loss       []int32 // The largest error for each plane of a writer, or nil.
}

// count returns the number of pixels in all planes with more than one value.
func (m *Movie) count() int64 {
	total := int64(0)
	for p := range m.planes() {
		if r := m.all(p); r.low < r.high {
			total += int64(m.Width) * int64(m.Height)
		}
	}
	return total
}

// makeConstant finds the planes with one value, and gives them this value.
func (m *Movie) makeConstant() {
	for p := range min(m.planes(), lookback) {
		r := m.all(p)
		for _, f := range m.Frames {
			if r.low >= r.high {
				m.fill(f, p, r.low)
			}
			f.constant[p] = r.low >= r.high && p != luma
		}
	}
}

// codeSettings codes the parts of the header that the range coder contains.
//
// Parameters:
//   - c: the coder.
//   - o: the options. A reader sets the adaptation.
func (m *Movie) codeSettings(c *coder, o *options) error {
	if len(m.Frames) > 1 {
		m.Repeats = int(c.uniform(0, 100, int32(m.Repeats)))
		for _, f := range m.Frames {
			f.Delay = int(c.uniform(0, maxDelay, int32(f.Delay)))
		}
	}
	o.adaptation = usualAdaptation
	if c.flag(false) {
		cut := c.uniform(1, 128, 0)
		o.adaptation = newAdaptation(int(cut), 0xffffffff/uint32(c.uniform(2, 128, 0)))
		if c.flag(false) {
			return fmt.Errorf("other chances at the start: %w", format.ErrUnsupported)
		}
	}
	return nil
}

// maxDelay is the longest time of a frame.
const maxDelay = 60000
