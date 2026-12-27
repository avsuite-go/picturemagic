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

// Changed: ported to Go from coders/jxl.c in ImageMagick 7.1.2-39.

package jxl

import (
	"io"

	codec "github.com/avsuite-go/imagelibs/jxl"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// decode reads all frames of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	d, err := open(s.Next(s.Left()))
	if err != nil {
		return nil, failure(err)
	}
	var images []*raster.Image
	r := newReader(d)
	// The library uses memory for a frame before this package makes the image. Thus, examine the size on a copy of the limits.
	limits := *o
	if err := limits.Reserve(1, r.info.Width, r.info.Height, len(r.space.Channels())+len(r.more)); err != nil {
		return nil, err
	}
	for {
		frame, err := d.Next()
		if err == io.EOF {
			return images, nil
		}
		if err != nil {
			return nil, failure(err)
		}
		m, err := r.image(frame, o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
	}
}

// open reads the headers of a file, and selects the color space of the samples.
//
// The samples have the color space of the original image. But if a file with loss has an ICC profile, the samples are sRGB, or
// linear if they are floating-point numbers.
//
// Parameters:
//   - data: the file.
func open(data []byte) (*codec.Decoder, error) {
	options := codec.DecodeOptions{KeepOrientation: true}
	d, err := codec.NewDecoder(data, options)
	if err != nil || d.Info().Lossless || d.Encoding() != nil {
		return d, err
	}
	kind, _ := sampleLayout(d.Info().BitsPerSample, properties(d.Info()))
	options.SRGB, options.Linear = true, kind == codec.Float32
	return codec.NewDecoder(data, options)
}

// properties returns the properties of the images of a file.
func properties(info *codec.Info) *raster.Properties {
	var p raster.Properties
	if info.ExponentBits != 0 {
		p.Set(quantumFormat, floatingPoint)
	}
	return &p
}

// reader makes the images from the frames.
type reader struct {
	info     *codec.Info
	metadata raster.Metadata // The metadata of all images, without the time information.
	space    raster.Colorspace
	more     []raster.Channel
	kind     codec.SampleType
	unpack   func(dst []float32, src []byte)
	pixels   []byte // The samples of a frame from the library.
}

// newReader makes a reader for the frames of a file.
//
// Parameters:
//   - d: the decoder.
func newReader(d *codec.Decoder) *reader {
	info := d.Info()
	r := &reader{info: info, space: raster.SRGB, metadata: raster.Metadata{Properties: *properties(info)}}
	if info.Gray {
		r.space = raster.GRAY
	}
	if info.Alpha {
		r.more = []raster.Channel{raster.Alpha}
	}
	kind, layout := sampleLayout(info.BitsPerSample, &r.metadata.Properties)
	if info.Premultiplied {
		// The division by alpha needs the precise samples.
		kind, layout = codec.Float32, raster.Layout{Depth: 32, Float: true, LittleEndian: true}
	}
	r.kind, r.unpack = kind, layout.Unpacker()
	r.setColor(d.Encoding())
	r.metadata.SetProfile("icc", d.Profile())
	r.metadata.SetProfile("exif", info.Exif)
	r.metadata.SetProfile("xmp", info.XMP)
	return r
}

// setColor sets the metadata for the color space.
//
// Parameters:
//   - e: the color space, or nil if only a profile describes it.
func (r *reader) setColor(e *codec.Encoding) {
	r.metadata.Chromaticities, r.metadata.Intent = &raster.SRGBPrimaries, raster.Perceptual
	if e == nil {
		return
	}
	const linear = 8 // The number of the linear transfer characteristics in ITU-T H.273.
	r.metadata.Gamma = e.Gamma
	if e.Transfer == linear {
		r.metadata.Gamma, r.space = 1, raster.RGB
		if r.info.Gray {
			r.space = raster.LinearGRAY
		}
	}
	r.setChromaticities(e)
	r.metadata.Intent = map[codec.Intent]raster.Intent{
		codec.Perceptual: raster.Perceptual, codec.Relative: raster.Relative,
		codec.Saturation: raster.Saturation, codec.Absolute: raster.Absolute,
	}[e.Intent]
}

// setChromaticities sets the primary colors and the white point of a file, if they are not usual. ImageMagick ignores those with a name in
// the format, such as Display P3. The profile then has them.
//
// Parameters:
//   - e: the color space.
func (r *reader) setChromaticities(e *codec.Encoding) {
	c := raster.SRGBPrimaries
	point := func(xy [2]float64) raster.Point { return raster.Point{X: xy[0], Y: xy[1]} }
	switch e.White {
	case [2]float64{0.3127, 0.3290}, [2]float64{1.0 / 3, 1.0 / 3}, [2]float64{0.314, 0.351}: // D65, E and DCI.
	default:
		c.White = point(e.White)
	}
	switch e.Red {
	case [2]float64{0.64, 0.33}, [2]float64{0.708, 0.292}, [2]float64{0.680, 0.320}: // sRGB, BT.2100 and P3.
	default:
		c.Red, c.Green, c.Blue = point(e.Red), point(e.Green), point(e.Blue)
	}
	r.metadata.Chromaticities = &c
}

// image makes an image from a frame.
//
// Parameters:
//   - frame: the frame.
//   - o: the options of the caller.
func (r *reader) image(frame *codec.Frame, o *format.DecodeOptions) (*raster.Image, error) {
	m, err := o.NewImage(r.info.Width, r.info.Height, r.space, r.more...)
	if err != nil {
		return nil, err
	}
	step := len(m.Channels())
	samples := codec.PixelFormat{Channels: step, Type: r.kind}
	stride := r.info.Width * samples.PixelSize()
	if r.pixels == nil {
		r.pixels = make([]byte, stride*r.info.Height)
	}
	if err := frame.Read(r.pixels, stride, samples); err != nil {
		return nil, failure(err)
	}
	parallel.Rows(m.Height(), func(from, to int) {
		for y := from; y < to; y++ {
			row := m.Row(y)
			r.unpack(row, r.pixels[y*stride:][:stride])
			if r.info.Premultiplied {
				r.divide(row, step)
			}
		}
	})
	r.describe(m, frame)
	return m, nil
}

// divide divides the color samples by alpha, and gives them the precision of the file.
//
// Parameters:
//   - row: the samples of a row.
//   - step: the number of samples of a pixel. Alpha is the last one.
func (r *reader) divide(row []float32, step int) {
	const smallest = 1.0 / (1 << 26) // This prevents a division by 0.
	kind, _ := sampleLayout(r.info.BitsPerSample, &r.metadata.Properties)
	for ; len(row) >= step; row = row[step:] {
		factor := 1 / max(smallest, row[step-1]/raster.Max)
		for i := range row[:step] {
			if i < step-1 {
				row[i] *= factor
			}
			switch kind {
			case codec.Uint8:
				row[i] = raster.From8(raster.To8(row[i]))
			case codec.Uint16:
				row[i] = raster.From16(raster.To16(row[i]))
			}
		}
	}
}

// describe sets the metadata of an image.
//
// Parameters:
//   - m: the image. It has the usual metadata.
//   - frame: the frame.
func (r *reader) describe(m *raster.Image, frame *codec.Frame) {
	info := r.info
	from := r.metadata.Clone()
	m.Properties, m.Profiles, m.Intent, m.Chromaticities = from.Properties, from.Profiles, from.Intent, from.Chromaticities
	if from.Gamma != 0 {
		m.Gamma = from.Gamma
	}
	m.Interlace = raster.InterlaceNone
	m.Depth, m.Orientation = info.BitsPerSample, raster.Orientation(info.Orientation)
	m.Animation.Delay = int(frame.Duration)
	if a := info.Animation; a != nil {
		m.Animation.Delay *= int(a.TicksDenominator)
		m.Animation.Ticks, m.Animation.Iterations = int(a.TicksNumerator), int(a.Loops)
		if info.Alpha {
			m.Animation.Dispose = raster.DisposeBackground
		}
	}
}
