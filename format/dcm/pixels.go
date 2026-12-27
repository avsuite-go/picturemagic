// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

// Changed: ported to Go from coders/xcf.c in ImageMagick 7.1.2-39.
// Changed: ported to Go from coders/dcm.c in ImageMagick 7.1.2-39.

package dcm

import (
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	segmentTable = 64  // The number of bytes of the table of the segments.
	expansion    = 128 // The highest number of bytes for one byte of the compressed data.
	largest      = 65536
)

// stream reads the bytes of the pixels.
type stream struct {
	source    *format.Source
	runs      bool // The data has run lengths.
	narrow    bool // The high byte of a sample has only four bits.
	remaining int  // The number of bytes of the frame that are not used.
	count     int  // The number of bytes that the current run also gives.
	repeated  int  // The byte of the current run, or -1 if the bytes are different.
	segments  int  // The number of segments in the frame.
}

// raw reads a byte of the file. The result is -1 at the end.
func (s *stream) raw() int {
	if b, found := s.source.Byte(); found {
		return int(b)
	}
	return -1
}

// skip ignores the bytes of the frame that are not used.
func (s *stream) skip() {
	if s.remaining > 0 {
		s.source.Next(min(s.remaining, s.source.Left()))
	}
}

// byte reads one byte. The result is -1 at the end.
func (s *stream) byte() int {
	if !s.runs {
		return s.raw()
	}
	if s.count == 0 {
		s.remaining = max(s.remaining-2, 0)
		count := s.raw()
		b := s.raw()
		switch {
		case count == 128:
			return 0
		case count < 128:
			s.count, s.repeated = count, -1
		default:
			s.count, s.repeated = 256-count, b
		}
		return b
	}
	s.count--
	if s.repeated >= 0 {
		return s.repeated
	}
	s.remaining = max(s.remaining-1, 0)
	return s.raw()
}

// short reads a sample with two bytes.
func (s *stream) short() uint16 {
	if !s.runs {
		return s.source.Little16()
	}
	high, low := uint16(s.byte()), uint16(s.byte())
	if s.narrow {
		return high<<4 | low
	}
	return high<<8 | low
}

// frame has the information to read the pixels of one image.
type frame struct {
	*parameters
	*stream
	m        *raster.Image
	colors   [][3]uint32 // The samples of the palette, without their fractions.
	second   bool        // The bytes are the other half of each sample.
	big      bool        // The bytes of the second segment are the high bytes.
	odd      bool        // The next sample with 12 bits starts in the last byte.
	previous int         // The last byte.
}

// pictures reads the frames that have no other file format.
func (r *reader) pictures() error {
	p := &r.parameters
	if p.sign == math.MaxUint16 {
		p.sign = 0
		if p.stored == 16 {
			p.sign = 1
		}
	}
	if p.depth != 16 {
		size := 1 << p.depth
		if size > len(r.data) {
			return corrupt("the end of the file is missing")
		}
		p.scale = make([]float32, max(size, 256)+1)
		for i := range size {
			p.scale[i] = raster.FromRange(uint64(i), uint64(size-1))
		}
	}
	r.stream.runs = r.compression == raster.CompressionRLE
	if r.stream.runs {
		if err := r.table(); err != nil {
			return err
		}
	}
	palette, err := r.palette()
	if err != nil {
		return err
	}
	for i := range r.frames {
		if i > 0 { // The other images do not have the information of the file.
			r.properties, r.planar = raster.Properties{}, false
		}
		if len(r.images) > len(r.data) { // A damaged table of frames can select the same frame again and again.
			return corrupt("the number of frames")
		}
		if err := r.picture(palette); err != nil {
			return err
		}
	}
	return nil
}

// segments reads the start of a frame with run lengths. It returns the positions of the segments.
func (r *reader) segments() ([15]int, error) {
	var positions [15]int
	r.stream.skip()
	t := r.tag()
	r.stream.remaining = int(r.Little32())
	if t != tagItem || r.stream.remaining <= segmentTable || r.Short() {
		return positions, corrupt("the start of a frame")
	}
	r.stream.count, r.stream.segments = 0, int(r.Little32())
	for i := range positions {
		positions[i] = int(int32(r.Little32()))
	}
	r.stream.remaining -= segmentTable
	return positions, nil
}

// segment goes to a segment of a frame, if the file has a table of the frames.
//
// Parameters:
//   - position: the position in the frame.
func (r *reader) segment(position int) {
	if len(r.offsets) > 0 {
		r.seek(r.offsets[0] + position) // ImageMagick always uses the first frame.
	}
}

// picture reads one frame.
//
// Parameters:
//   - palette: the colors for images with one sample, or nil.
func (r *reader) picture(palette []raster.Color) error {
	p := &r.parameters
	depth := p.depth
	var positions [15]int
	r.stream.narrow = depth < 16
	size := int64(p.width) * int64(p.height)
	if r.stream.runs {
		var err error
		if positions, err = r.segments(); err != nil {
			return err
		}
		if r.stream.segments > 1 {
			p.bytes, p.depth = 1, 8
			r.segment(positions[0])
		}
		size /= expansion
	}
	if size > int64(len(r.data)) {
		return corrupt("the end of the file is missing")
	}
	space, gray := raster.RGB, palette != nil
	for _, c := range palette {
		gray = gray && c.IsGray()
	}
	if gray {
		space = raster.GRAY
	}
	more := []raster.Channel(nil)
	if palette != nil && r.stream.segments <= 1 { // The two halves of a sample do not give the number of a color.
		more = append(more, raster.Index)
	}
	m, err := r.o.NewImage(p.width, p.height, space, more...)
	if err != nil {
		return err
	}
	f := &frame{parameters: p, stream: &r.stream, m: m}
	if p.samples > 1 && r.planar {
		f.planes()
	} else {
		r.settings()
		f.big = format.Enabled(&r.o.Defines, "dcm:fix-byte-order")
		for _, c := range palette {
			f.colors = append(f.colors, [3]uint32{uint32(c.Red), uint32(c.Green), uint32(c.Blue)})
		}
		f.pixels()
		if r.stream.segments > 1 {
			r.segment(positions[1])
			f.second = true
			f.pixels()
		}
	}
	if r.Short() {
		return corrupt("the end of the file is missing")
	}
	if !gray && m.GrayType() != raster.TypeUnknown {
		if m, err = m.Arrange(raster.GRAY, more...); err != nil {
			return err
		}
	}
	if len(more) > 0 {
		m.Palette = palette
	}
	m.Depth, m.Properties, m.Compression, m.LittleEndian = depth, r.properties, r.compression, !r.big
	if r.planar {
		m.Interlace = raster.InterlacePlane
	}
	r.images = append(r.images, m)
	return nil
}

// palette returns the colors for images with one sample, or nil. A file without a palette gets a gray ramp.
func (r *reader) palette() ([]raster.Color, error) {
	if r.parameters.samples != 1 {
		return nil, nil
	}
	if r.colors == 0 {
		r.colors = 1 << r.parameters.depth
	}
	if r.colors > largest {
		return nil, corrupt("the number of colors")
	}
	palette := make([]raster.Color, r.colors)
	step := float64(raster.Max) / float64(max(r.colors-1, 1))
	for i := range palette {
		gray := float32(float64(i) * step)
		palette[i] = raster.Color{Red: gray, Green: gray, Blue: gray, Alpha: raster.Max}
	}
	set := func(list []uint16, component func(c *raster.Color) *float32) {
		if list == nil {
			return
		}
		for i := range palette {
			v := float32(0)
			if i < len(list) {
				v = float32(list[i])
			}
			*component(&palette[i]) = v
		}
	}
	red := func(c *raster.Color) *float32 { return &c.Red }
	green := func(c *raster.Color) *float32 { return &c.Green }
	blue := func(c *raster.Color) *float32 { return &c.Blue }
	set(r.red, red)
	set(r.green, green)
	set(r.blue, blue)
	set(r.gray, red)
	set(r.gray, green)
	set(r.gray, blue)
	return palette, nil
}

// settings changes the parameters for the settings of the user.
func (r *reader) settings() {
	p, defines := &r.parameters, &r.o.Defines
	if text, _ := defines.Get("dcm:display-range"); hasPrefixFold(text, "reset") && len(text) == len("reset") {
		p.span = 0
	}
	if text, found := defines.Get("dcm:window"); found {
		v, flags := geometry.Parse(text)
		if flags.Has(geometry.HasWidth) {
			p.center = v.Rho
		}
		if flags.Has(geometry.HasHeight) {
			p.span = v.Sigma
		}
		p.rescale = true
	}
	if _, found := defines.Get("dcm:rescale"); found {
		p.rescale = format.Enabled(defines, "dcm:rescale")
	}
	if p.center != 0 && p.span == 0 {
		p.span = p.center
	}
}

// planes reads the pixels of an image with one plane for each component.
func (f *frame) planes() {
	n := len(f.m.Channels())
	for i := range f.samples {
		for y := range f.height {
			row := f.m.Row(y)
			for x := range f.width {
				if b := f.byte(); i < 3 {
					row[x*n+i] = raster.From8(uint8(b))
				}
			}
		}
	}
	for i := 2; f.samples == 2 && i < len(f.m.Pix); i += n {
		f.m.Pix[i] = raster.Max // The usual background.
	}
}

// pixels reads the pixels of an image, or one of the two halves of the samples.
func (f *frame) pixels() {
	n, index := len(f.m.Channels()), f.m.Offset(raster.Index)
	components := n
	if index >= 0 {
		components--
	}
	f.odd = false
	for y := range f.height {
		for row := f.m.Row(y); len(row) >= n; row = row[n:] {
			var pixel [3]uint32
			if f.samples == 1 {
				number := f.index()
				pixel = f.colors[number]
				if index >= 0 {
					row[index] = float32(number)
				}
			} else {
				pixel = f.color()
			}
			for i := range row[:components] {
				v := uint64(pixel[i])
				switch {
				case !f.second:
				case f.big:
					v = v<<8 | uint64(row[i])
				default:
					v |= uint64(row[i]) << 8
				}
				row[i] = float32(v)
			}
		}
	}
}

// color reads a pixel with three components or more.
func (f *frame) color() [3]uint32 {
	var pixel [3]uint32
	for i := range max(f.samples, len(pixel)) {
		var v uint32
		if f.bytes == 1 {
			v = uint32(f.byte())
		} else {
			v = uint32(f.stream.short())
		}
		if i >= len(pixel) {
			continue
		}
		v &= f.mask
		if f.scale != nil && uint64(v) < 1<<f.depth && int(v) < len(f.scale) {
			v = uint32(f.scale[v])
		}
		pixel[i] = v
	}
	return pixel
}

// sample reads a pixel with one sample.
func (f *frame) sample() int32 {
	switch {
	case f.bytes == 1:
		v := int32(f.byte())
		if f.inverse {
			v = int32(f.highest) - v
		}
		return v
	case f.allocated != 12 || f.stored != 12:
		v := int32(f.stream.short())
		if f.sign != 0 {
			v = int32(int16(v))
		}
		if f.inverse {
			v = int32(f.highest) - v
		}
		return v
	}
	// Two samples have three bytes.
	f.odd = !f.odd
	if f.odd {
		v := int32(int16(f.stream.short()))
		f.previous = int(v & 0x0f)
		return v >> 4
	}
	v := int32(f.previous)
	if f.previous = f.byte(); f.previous >= 0 {
		v |= int32(f.previous) << 8
	}
	return v
}

// index reads a pixel with one sample, and returns the number of its color. An incorrect number selects the first color.
func (f *frame) index() int {
	v := f.sample()
	if f.sign == 1 {
		v -= math.MaxInt16
	}
	if f.rescale {
		// The conversions prevent fused operations, which give a different result on some processors.
		scaled := float64(float64(v)*f.slope) + f.intercept
		v = toInteger(scaled)
		if f.span != 0 {
			half := (f.span - 1) / 2
			highest := float64(f.highest)
			switch {
			case scaled <= math.Ceil(f.center-half-0.5):
				v = 0
			case scaled > math.Floor(f.center+half+0.5):
				v = toInteger(highest)
			default:
				v = toInteger(highest * (float64((scaled-f.center-0.5)*number.Reciprocal(f.span-1)) + 0.5))
			}
		}
	}
	if i := int(int64(v) & int64(f.mask)); i < len(f.colors) {
		return i
	}
	return 0
}

// toInteger removes the fraction of a number, and limits it to 32 bits.
func toInteger(v float64) int32 {
	switch {
	case math.IsNaN(v):
		return 0
	case v < math.MinInt32:
		return math.MinInt32
	case v > math.MaxInt32:
		return math.MaxInt32
	}
	return int32(v)
}
