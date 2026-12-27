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

// Changed: ported to Go from coders/jp2.c in ImageMagick 7.1.2-39.

package jp2

import (
	"fmt"
	"image"
	"math"

	codec "github.com/avsuite-go/imagelibs/openjpeg"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

const (
	minFile       = 16 // The size of the smallest file that ImageMagick accepts.
	maxComponents = 63
)

// decode reads the picture of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	data := s.Next(s.Left())
	if len(data) < minFile || !isFile(data) && !isStream(data) {
		return nil, fmt.Errorf("start of the file: %w", format.ErrCorrupt)
	}
	d, err := codec.NewDecoder(data)
	if err != nil {
		return nil, corrupt(err)
	}
	full, err := d.Header(&codec.DecodeOptions{MaxSamples: math.MaxInt})
	if err != nil {
		return nil, corrupt(err)
	}
	options, err := decodeOptions(full, o)
	if err != nil {
		return nil, err
	}
	h, err := d.Header(options) // Without a limit, because newImage gives the correct error.
	if err != nil {
		return nil, corrupt(err)
	}
	// A small file can have a large picture, because an area with one color needs almost no data. Thus only the limits prevent a
	// picture that is too large, and the reader makes the image before it decodes the samples.
	m, err := newImage(h, o)
	if err != nil {
		return nil, err
	}
	options.MaxSamples = maxSamples(o.Limits)
	picture, err := d.Decode(options)
	if err != nil {
		return nil, corrupt(err)
	}
	if err := setSamples(m, picture.Components); err != nil {
		return nil, err
	}
	return []*raster.Image{m}, nil
}

// corrupt returns the error for a file that the library refuses.
func corrupt(err error) error { return fmt.Errorf("%w: %v", format.ErrCorrupt, err) }

// maxSamples returns the number of samples that the memory limit permits. The value 0 selects the limit of the library.
func maxSamples(l *format.Limits) int { return int(min(l.Memory/4, math.MaxInt)) }

// decodeOptions returns the options for the library.
//
// Parameters:
//   - full: the header of the complete picture.
//   - o: the options of the caller.
func decodeOptions(full *codec.Image, o *format.DecodeOptions) (*codec.DecodeOptions, error) {
	reduce, _ := format.Integer(&o.Defines, "jp2:reduce-factor")
	layers, _ := format.Integer(&o.Defines, "jp2:quality-layers")
	if reduce < 0 {
		return nil, fmt.Errorf("the reduce factor %d is not possible", reduce)
	}
	r := area(&o.Defines)
	if r.Width == 0 || r.Height == 0 {
		// ImageMagick uses the size of the first component as the area on the reference grid. If the first component has fewer
		// samples than the grid, the result is thus only a part of the picture.
		c, round := &full.Components[0], 1<<min(reduce, 32)-1
		r = geometry.Rect{Width: (c.Width + round) >> reduce, Height: (c.Height + round) >> reduce}
	}
	if r.X < 0 || r.Y < 0 {
		return nil, fmt.Errorf("the area starts at the position (%d,%d): %w", r.X, r.Y, raster.ErrSize)
	}
	part := image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height)
	return &codec.DecodeOptions{MaxSamples: math.MaxInt, Reduce: reduce, Layers: max(layers, 0), Area: part}, nil
}

// area returns the part of the picture that the settings "size" and "extract" select. The size is 0 if there is no such setting.
//
// Parameters:
//   - defines: the settings.
func area(defines *raster.Properties) (r geometry.Rect) {
	size, _ := defines.Get("size")
	geometry.Absolute(size, &r)
	if text, found := defines.Get("extract"); found {
		part := geometry.Rect{}
		if flags := geometry.Absolute(text, &part); flags.Has(geometry.HasX | geometry.HasY) {
			return part
		}
	}
	return r
}

// newImage makes the image for the samples.
//
// Parameters:
//   - h: the header of the picture.
//   - o: the options.
func newImage(h *codec.Image, o *format.DecodeOptions) (*raster.Image, error) {
	components := h.Components
	first, n := &components[0], len(components)
	if n > maxComponents {
		return nil, fmt.Errorf("%d components: %w", n, format.ErrCorrupt)
	}
	for i := range components {
		if c := &components[i]; c.Precision != first.Precision || c.Signed != first.Signed {
			return nil, fmt.Errorf("components with different numbers of bits: %w", format.ErrUnsupported)
		}
	}
	space := raster.SRGB
	switch {
	case n == 1 || h.ColorSpace == codec.ColorGray:
		space = raster.GRAY
	case h.ColorSpace == codec.ColorSYCC:
		space = raster.Rec601YCbCr
	}
	var more []raster.Channel
	if hasAlpha(components, format.Enabled(&o.Defines, "jp2:assume-alpha")) {
		more = append(more, raster.Alpha)
	}
	m, err := o.NewImage(first.Width, first.Height, space, more...)
	if err != nil {
		return nil, err
	}
	m.Depth, m.Compression, m.Interlace = first.Precision, raster.CompressionJPEG2000, raster.InterlaceNone
	m.SetProfile("icc", h.ICCProfile)
	return m, nil
}

// hasAlpha tells if a component has the alpha values.
//
// Parameters:
//   - components: the components.
//   - assume: the user tells that the component after the colors has the alpha values.
func hasAlpha(components []codec.Component, assume bool) bool {
	switch len(components) {
	case 1:
		return components[0].Kind != codec.ChannelColor
	case 2:
		return components[1].Kind != codec.ChannelColor || assume
	case 3:
		return false
	default:
		return components[3].Kind != codec.ChannelColor || assume
	}
}

// sources returns the component for each channel of an image.
//
// Parameters:
//   - m: the image.
//   - components: the components. The image does not have the components after the colors and alpha.
func sources(m *raster.Image, components []codec.Component) []*codec.Component {
	result := make([]*codec.Component, len(m.Channels()))
	red, green, blue := m.ColorOffsets()
	alpha := m.Offset(raster.Alpha)
	first := &components[0]
	result[red], result[green], result[blue] = first, first, first
	switch len(components) {
	case 1:
		if alpha >= 0 {
			result[alpha] = first
		}
	case 2:
		// If the user assumes that this component has the alpha values, ImageMagick uses it for green, and alpha has no definite
		// values. The port uses it for alpha.
		if alpha >= 0 {
			result[alpha] = &components[1]
		} else {
			result[green] = &components[1]
		}
	default:
		// In a gray image the three positions are the same, and the last component has priority.
		result[green] = &components[1]
		result[blue] = &components[2]
		if alpha >= 0 {
			result[alpha] = &components[3]
		}
	}
	return result
}

// setSamples changes the integers of the components to the samples of the image.
//
// Parameters:
//   - m: the image.
//   - components: the components.
func setSamples(m *raster.Image, components []codec.Component) error {
	n, width := len(m.Channels()), m.Width()
	for channel, c := range sources(m, components) {
		scale, add := raster.Max/float64(raster.DepthMax(c.Precision)), 0
		if c.Signed {
			add = 1 << (c.Precision - 1)
		}
		// ImageMagick calculates the position of a sample in this way. For some sizes, this is not the correct sample.
		start := func(y int) int { return y / c.DY * (width + width%c.DX) / c.DX }
		if start(m.Height()-1)+(width-1)/c.DX >= len(c.Samples) {
			return fmt.Errorf("components with different sizes: %w", format.ErrUnsupported)
		}
		parallel.Rows(m.Height(), func(y, end int) {
			for ; y < end; y++ {
				row, from := m.Row(y)[channel:], c.Samples[start(y):]
				if c.DX == 1 {
					for x, v := range from[:width] {
						row[x*n] = float32(scale * float64(int(v)+add))
					}
					continue
				}
				for x := range width {
					row[x*n] = float32(scale * float64(int(from[x/c.DX])+add))
				}
			}
		})
	}
	return nil
}
