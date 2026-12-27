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

// Changed: ported to Go from coders/rgb.c, bgr.c, gray.c, cmyk.c, ycbcr.c and raw.c in ImageMagick 7.1.2-39.

package raw

import (
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
)

// arrangement tells where the rows of the components are in a file. A run is a row of samples without other samples between them.
type arrangement struct {
	runs     [][]samples.Component // The components of each run.
	size     int                   // The number of bytes of a run.
	height   int                   // The number of rows.
	separate bool                  // The file has all rows of one run before the next run.
}

// arrange returns the arrangement for the setting "interlace".
//
// Parameters:
//   - order: the order of the samples.
//   - e: the encoding of the samples.
//   - width, height: the size of the image in the file.
func (l *layout) arrange(order raster.Interlace, e samples.Encoding, width, height int) (arrangement, error) {
	a := arrangement{height: height}
	switch order {
	case raster.InterlacePartition:
		return a, errPartition
	case raster.InterlaceLine, raster.InterlacePlane:
		components := l.lines
		if a.separate = order == raster.InterlacePlane; a.separate {
			components = l.planes
		}
		if components == nil {
			components = l.pixel
		}
		for i := range components {
			a.runs = append(a.runs, components[i:i+1])
		}
	default:
		a.runs = [][]samples.Component{l.pixel}
	}
	a.size = e.RowSize(width * len(a.runs[0]))
	return a, nil
}

// at returns the bytes of a run in the data of an image.
//
// Parameters:
//   - data: the bytes of the image.
//   - run: the number of the run.
//   - y: the number of the row.
func (a *arrangement) at(data []byte, run, y int) []byte {
	position := y*len(a.runs) + run
	if a.separate {
		position = run*a.height + y
	}
	return data[position*a.size : (position+1)*a.size]
}

// decode reads all images of a file. It is the function [format.Format.Decode].
func (l *layout) decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	r, err := newReader(s, o)
	if err != nil {
		return nil, err
	}
	e := samples.NewEncoding(&o.Defines, r.sampleDepth(), true)
	a, err := l.arrange(interlace(&o.Defines), e, r.file.Width, r.file.Height)
	if err != nil {
		return nil, err
	}
	if err := r.skip(); err != nil {
		return nil, err
	}
	unpack := e.Unpacker()
	return r.all(a.size, func() (*raster.Image, error) {
		data, err := r.rows(r.file.Height*len(a.runs), a.size)
		if err != nil {
			return nil, err
		}
		var more []raster.Channel
		if l.hasAlpha() {
			more = []raster.Channel{raster.Alpha}
		}
		m, err := r.image(l.space, r.sampleDepth(), more...)
		if err != nil {
			return nil, err
		}
		if m.Type = l.kind; l.kind == raster.Grayscale && m.Depth == 1 {
			m.Type = raster.Bilevel
		}
		r.fill(m, &a, data, &e, unpack)
		return m, nil
	})
}

// fill copies the samples of a file to an image. The pixels outside of the image in the file become black.
//
// Parameters:
//   - m: the image.
//   - a: the arrangement of the samples.
//   - data: the bytes of the image.
//   - e: the encoding of the samples.
//   - unpack: the function of the encoding that reads a run.
func (r *reader) fill(m *raster.Image, a *arrangement, data []byte, e *samples.Encoding, unpack func([]float32, []byte)) {
	n := len(m.Channels())
	// These are the columns of the image that are in the file.
	first, last := max(-r.file.X, 0), min(r.file.Width-r.file.X, m.Width())
	outside := first > 0 || last < m.Width() || r.file.Y < 0 || r.file.Y > r.file.Height-m.Height()
	parallel.Rows(m.Height(), func(y, end int) {
		parts := len(a.runs[0])
		run := make([]float32, r.file.Width*parts)
		for ; y < end; y++ {
			row, from := m.Row(y), y+r.file.Y
			if alpha := m.Offset(raster.Alpha); outside && alpha >= 0 {
				for i := alpha; i < len(row); i += n {
					row[i] = raster.Max
				}
			}
			if from < 0 || from >= r.file.Height || first >= last {
				continue
			}
			for i, components := range a.runs {
				unpack(run, a.at(data, i, from))
				for j, c := range components {
					target, source := row[first*n+m.Offset(c.Channel()):], run[(first+r.file.X)*parts+j:]
					e.Scatter(target, source, c, last-first, n, parts)
				}
			}
			if a.runs[0][0] == samples.Gray && m.Has(raster.Green) {
				for ; len(row) >= n; row = row[n:] {
					row[raster.Green], row[raster.Blue] = row[raster.Red], row[raster.Red]
				}
			}
		}
	})
}

// encode writes the images one after the other. It is the function [format.Format.Encode].
func (l *layout) encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		var err error
		if m.Space != l.space && !(l.space == raster.SRGB && m.Space.IsSRGBCompatible()) {
			if m, err = colors.Convert(m, l.space, colors.Options{}); err != nil {
				return err
			}
		}
		if err := l.write(w, m, o); err != nil {
			return err
		}
	}
	return nil
}

// write writes one image that has the correct color space.
//
// Parameters:
//   - w: the file.
//   - m: the image. If it has no alpha channel, all pixels are opaque.
//   - o: the options with the settings.
func (l *layout) write(w io.Writer, m *raster.Image, o *format.EncodeOptions) error {
	e := samples.NewEncoding(&o.Defines, m.Depth, true)
	a, err := l.arrange(interlace(&o.Defines), e, m.Width(), m.Height())
	if err != nil {
		return err
	}
	data, pack := make([]byte, a.size*len(a.runs)*a.height), e.Packer()
	parallel.Rows(m.Height(), func(y, end int) {
		parts := len(a.runs[0])
		run := make([]float32, m.Width()*parts)
		for ; y < end; y++ {
			for i, components := range a.runs {
				for j, c := range components {
					e.Gather(run[j:], m, y, c, parts)
				}
				pack(a.at(data, i, y), run)
			}
		}
	})
	_, err = w.Write(data)
	return err
}

// single has the functions for the formats with only one component of the image.
type single struct {
	component samples.Component
	inks      bool // The image must have the color space CMYK.
}

// decode reads all images of a file. The result is gray, because the reader does not know the other components.
func (*single) decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	return colorGrays.decode(s, o)
}

// encode writes one component of the images.
func (s *single) encode(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	l := layout{pixel: []samples.Component{s.component}}
	for _, m := range images {
		if s.inks && m.Space != raster.CMYK {
			return errInks
		}
		if l.hasAlpha() && !m.Has(raster.Alpha) {
			return errAlpha
		}
		if err := l.write(w, m, o); err != nil {
			return err
		}
	}
	return nil
}

// decode565 reads files with 5 bits for red, 6 for green and 5 for blue. It is the function [format.Format.Decode].
func decode565(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	packed := *o
	packed.Defines = o.Defines.Clone()
	packed.Defines.Set("depth", "16")
	packed.Defines.Delete("quantum:format")
	images, err := colorGrays.decode(s, &packed)
	for _, m := range images {
		m.Type = raster.TypeUnknown
		for pix := m.Pix; len(pix) >= 3; pix = pix[3:] {
			v := raster.To16(pix[0])
			pix[0], pix[1], pix[2] = expand(v>>11, 5), expand(v>>5&0x3f, 6), expand(v&0x1f, 5)
		}
	}
	return images, err
}

// expand returns the sample for a small integer. It repeats the bits until there are 16 bits.
//
// Parameters:
//   - v: the integer.
//   - depth: the number of its bits, which is 5 or 6.
func expand(v uint16, depth int) float32 {
	bits := uint16(0)
	for shift := 16 - depth; shift > -depth; shift -= depth {
		if shift >= 0 {
			bits |= v << shift
		} else {
			bits |= v >> -shift
		}
	}
	return raster.From16(bits)
}

// wholeBytes returns the layout for samples with 8 or 16 bits that start with the high bits.
//
// Parameters:
//   - depth: the number of bits of the image. If it is more than 8, a sample has 16 bits.
func wholeBytes(depth int) samples.Layout {
	if depth <= 8 {
		return samples.Layout{Depth: 8}
	}
	return samples.Layout{Depth: 16}
}
