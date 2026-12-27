// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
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

// Changed: ported to Go from coders/exr.c in ImageMagick 7.1.2-39.

package exr

import (
	"fmt"
	"strings"
	"sync"

	"github.com/avsuite-go/imagelibs/openexr"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// maxChannels is the number of channels that ImageMagick refuses.
const maxChannels = 64 - 10

// decode reads the first part of the file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	file, err := openexr.Open(s.Next(s.Left()), &openexr.Options{MaxWidth: o.Limits.Width, MaxHeight: o.Limits.Height})
	if err != nil {
		return nil, translate(err)
	}
	part := file.Parts[0]
	if err := examine(part); err != nil {
		return nil, err
	}
	names := shortNames(part.Channels)
	space, more := raster.SRGB, []raster.Channel(nil)
	if len(names) == 1 && channelOf(names[0]) == luma {
		space = raster.GRAY
	}
	for _, name := range names {
		if channelOf(name) == raster.Alpha {
			more = []raster.Channel{raster.Alpha}
		}
	}
	m, err := o.NewImage(part.DataWindow.Width(), part.DataWindow.Height(), space, more...)
	if err != nil {
		return nil, err
	}
	m.Gamma, m.Intent, m.Compression = 1, raster.Perceptual, raster.CompressionNone
	if space == raster.GRAY {
		m.Chromaticities = &raster.SRGBPrimaries
	}
	if c, found := compressions[part.Compression]; found {
		m.Compression = c
	}
	r := &reader{part: part, m: m}
	others := 0
	for i, name := range names {
		channel := channelOf(name)
		switch channel {
		case other:
			m.SetProperty(fmt.Sprintf("exr:meta-channel.%d", others), part.Channels[i].Name)
			others++
			r.offsets = append(r.offsets, -1)
			continue
		case luma:
			channel = raster.Gray
		}
		r.offsets = append(r.offsets, m.Offset(channel))
	}
	return []*raster.Image{m}, r.read()
}

// examine returns an error for a part that ImageMagick does not read.
func examine(p *openexr.Part) error {
	invalid := func(what string) error { return fmt.Errorf("%s: %w", what, format.ErrCorrupt) }
	switch window := p.DataWindow; {
	case window.Width() < 2 || window.Height() < 2:
		return invalid("size") // ImageMagick does not accept an image with only one row or column.
	case p.Storage != openexr.ScanLines && p.Storage != openexr.Tiled:
		return fmt.Errorf("type of storage: %w", format.ErrUnsupported)
	case len(p.Channels) == 0 || len(p.Channels) >= maxChannels:
		return invalid("number of channels")
	}
	if x, y := p.Levels(); p.Storage == openexr.Tiled && (x != 1 || y != 1) {
		return invalid("smaller copies")
	}
	for _, c := range p.Channels {
		if c.Type != openexr.HalfT && c.Type != openexr.Float {
			return invalid("type of a channel")
		}
	}
	return nil
}

// shortNames returns the names of the channels without the name of their layer, if all are in the same layer.
func shortNames(channels []openexr.Channel) []string {
	names := make([]string, len(channels))
	layer := channels[0].Name[:strings.LastIndexByte(channels[0].Name, '.')+1]
	for i, c := range channels {
		if !strings.HasPrefix(c.Name, layer) {
			layer = ""
		}
		names[i] = c.Name
	}
	for i := range names {
		names[i] = names[i][len(layer):]
	}
	return names
}

// These are the results of [channelOf] that are not channels of an image.
const (
	luma  raster.Channel = 254 // The brightness.
	other raster.Channel = 255 // A channel without a color, such as the distance.
)

// channelOf returns the channel for a name. ImageMagick examines only the first letter.
func channelOf(name string) raster.Channel {
	if name == "" {
		return other
	}
	switch name[0] | 0x20 {
	case 'r':
		return raster.Red
	case 'g':
		return raster.Green
	case 'b':
		return raster.Blue
	case 'a':
		return raster.Alpha
	case 'y':
		return luma
	}
	return other
}

// reader puts the samples of a part into an image.
type reader struct {
	part    *openexr.Part
	m       *raster.Image
	offsets []int // The position of each channel in a pixel, or -1 for a channel that the image does not have.
}

// scratch has the memory that one goroutine uses again for each chunk.
type scratch struct {
	chunk openexr.Chunk
	line  []float32
}

// read reads all chunks.
func (r *reader) read() error {
	for _, c := range r.part.Channels {
		if c.XSampling > 1 || c.YSampling > 1 {
			return r.readSampled()
		}
	}
	memory := sync.Pool{New: func() any { return new(scratch) }}
	failures := make([]error, r.part.Chunks())
	parallel.Tasks(len(failures), func(i int) {
		s := memory.Get().(*scratch)
		defer memory.Put(s)
		if failures[i] = r.part.ReadChunk(i, &s.chunk); failures[i] != nil {
			return
		}
		for channel, offset := range r.offsets {
			for y := 0; y < s.chunk.Height && offset >= 0; y++ {
				s.line = s.chunk.Float32s(s.line, channel, y)
				r.store(s.line, s.chunk.X, s.chunk.Y+y, offset)
			}
		}
	})
	for _, err := range failures {
		if err != nil {
			return translate(err)
		}
	}
	return nil
}

// readSampled reads the chunks of a part in which a channel does not have a sample for each pixel. ImageMagick puts the samples of such
// a channel together at the start of the rows. The other pixels keep the samples of the chunk before.
func (r *reader) readSampled() error {
	var s scratch
	width, top := r.m.Width(), r.part.DataWindow.MinY
	planes := make([][]float32, len(r.offsets))
	for i := range planes {
		planes[i] = make([]float32, width*min(r.part.Rows(), r.m.Height()))
	}
	for i := range r.part.Chunks() {
		if err := r.part.ReadChunk(i, &s.chunk); err != nil {
			return translate(err)
		}
		first := s.chunk.Y + top
		for channel, plane := range planes {
			step := max(r.part.Channels[channel].YSampling, 1)
			for y := range s.chunk.Height {
				if s.chunk.Row(channel, y) != nil {
					s.line = s.chunk.Float32s(s.line, channel, y)
					copy(plane[((first+y)/step-first/step)*width:], s.line)
				}
			}
			for y := 0; y < s.chunk.Height && r.offsets[channel] >= 0; y++ {
				r.store(plane[y*width:][:width], 0, s.chunk.Y+y, r.offsets[channel])
			}
		}
	}
	return nil
}

// store writes the samples of one channel to the image.
//
// Parameters:
//   - samples: the samples, where 1 is full intensity.
//   - x, y: the position of the first pixel.
//   - offset: the position of the channel in a pixel.
func (r *reader) store(samples []float32, x, y, offset int) {
	n := len(r.m.Channels())
	row := r.m.Row(y)[x*n+offset:]
	for i, v := range samples {
		row[i*n] = v * raster.Max
	}
}
