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

// Changed: ported to Go from coders/yuv.c and uyvy.c in ImageMagick 7.1.2-39.

package raw

import (
	"io"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/internal/samples"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// video has the arrangement of a YUV file. The file has light for each pixel, but fewer samples for the color.
type video struct {
	samples.Layout
	horizontal, vertical int  // The numbers of pixels that use the same color sample.
	planar               bool // The file has all light, then all U, and then all V. If not, the order is U Y V Y in each row.
}

// newVideo reads the setting "sampling-factor" and selects the arrangement.
//
// Parameters:
//   - defines: the settings.
//   - order: the interlace method that the user selected.
//   - depth: the number of bits of a sample.
func newVideo(defines *raster.Properties, order raster.Interlace, depth int) (v video, err error) {
	v.Layout = wholeBytes(depth)
	if v.horizontal, v.vertical, err = sampling(defines); err != nil {
		return v, err
	}
	switch order {
	case raster.InterlacePartition:
		return v, errPartition
	case raster.InterlaceUnknown, raster.InterlaceNone:
		if v.planar = v.vertical == 2; !v.planar && v.horizontal != 2 {
			return v, errSampling(v.horizontal, v.vertical)
		}
	default:
		v.planar = true
	}
	return v, nil
}

// resizeColors changes the size of an image in the same way as the YUV coder of ImageMagick.
func resizeColors(m *raster.Image, width, height int) (*raster.Image, error) {
	return transform.Resize(m, width, height, transform.FilterOptions{Filter: transform.FilterTriangle})
}

// decodeYUV reads all images of a YUV file. It is the function [format.Format.Decode].
func decodeYUV(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	r, err := newReader(s, o)
	if err != nil {
		return nil, err
	}
	r.file.Width, r.file.Height = r.width, r.height // This format does not use the size of the full image.
	v, err := newVideo(&o.Defines, interlace(&o.Defines), r.sampleDepth())
	if err != nil {
		return nil, err
	}
	if err := r.skip(); err != nil {
		return nil, err
	}
	unit := v.RowSize(r.width)
	if !v.planar {
		unit *= 2
	}
	return r.all(unit, func() (*raster.Image, error) { return v.read(r, unit) })
}

// read reads one image.
//
// Parameters:
//   - r: the file.
//   - size: the number of bytes of a row with light.
func (v *video) read(r *reader, size int) (*raster.Image, error) {
	light, err := r.rows(r.height, size)
	if err != nil {
		return nil, err
	}
	width, height := (r.width+v.horizontal-1)/v.horizontal, (r.height+v.vertical-1)/v.vertical
	var u, w []byte // The two color components.
	if v.planar {
		if u, err = r.rows(height, v.RowSize(width)); err != nil {
			return nil, err
		}
		if w, err = r.rows(height, v.RowSize(width)); err != nil {
			return nil, err
		}
	}
	m, err := r.image(raster.YCbCr, r.sampleDepth())
	if err != nil {
		return nil, err
	}
	// The channels green and blue of this image have the color. The channel red is not in use.
	chroma, err := r.options.NewImage(width, height, raster.SRGB)
	if err != nil {
		return nil, err
	}
	unpack := v.Unpacker()
	if v.planar {
		row := make([]float32, max(r.width, width))
		// plane reads one component of an image.
		plane := func(m *raster.Image, data []byte, channel int) {
			part, size := row[:m.Width()], v.RowSize(m.Width())
			for y := range m.Height() {
				unpack(part, data[y*size:])
				to := m.Row(y)
				for x, sample := range part {
					to[3*x+channel] = sample
				}
			}
		}
		plane(m, light, 0)
		plane(chroma, u, 1)
		plane(chroma, w, 2)
	} else {
		row := make([]float32, 2*r.width)
		for y := range r.height {
			unpack(row, light[y*size:])
			to, color := m.Row(y), chroma.Row(y)
			for x := range r.width {
				to[3*x] = row[2*x+1]
				color[x/2*3+1+x%2] = row[2*x]
			}
			if r.width%2 != 0 { // The last pixel of an odd row has no V.
				color[len(color)-1] = raster.From8(128)
			}
		}
	}
	if chroma, err = resizeColors(chroma, r.width, r.height); err != nil {
		return nil, err
	}
	for i := 0; i < len(m.Pix); i += 3 {
		m.Pix[i+1], m.Pix[i+2] = chroma.Pix[i+1], chroma.Pix[i+2]
	}
	return m, nil
}

// encodeYUV writes the images one after the other. It is the function [format.Format.Encode].
func encodeYUV(w io.Writer, images []*raster.Image, o *format.EncodeOptions) error {
	for _, m := range images {
		v, err := newVideo(&o.Defines, m.Interlace, m.Depth)
		if err != nil {
			return err
		}
		if err := v.write(w, m); err != nil {
			return err
		}
	}
	return nil
}

// write writes one image. The size becomes a multiple of the sampling factor.
func (v *video) write(w io.Writer, m *raster.Image) error {
	width, height := m.Width()+m.Width()&(v.horizontal-1), m.Height()+m.Height()&(v.vertical-1)
	// convert returns the image with a different size and in the color space of the file.
	convert := func(width, height int) (*raster.Image, error) {
		resized, err := resizeColors(m, width, height)
		if err != nil {
			return nil, err
		}
		return colors.Convert(resized, raster.YCbCr, colors.Options{})
	}
	light, err := convert(width, height)
	if err != nil {
		return err
	}
	chroma, err := convert(width/v.horizontal, height/v.vertical)
	if err != nil {
		return err
	}
	pack, n := v.Packer(), len(light.Channels())
	if v.planar {
		for channel, part := range []*raster.Image{light, chroma, chroma} {
			size, row := v.RowSize(part.Width()), make([]float32, part.Width())
			data := make([]byte, size*part.Height())
			for y := range part.Height() {
				from := part.Row(y)
				for x := range row {
					row[x] = from[x*n+channel]
				}
				pack(data[y*size:], row)
			}
			if _, err := w.Write(data); err != nil {
				return err
			}
		}
		return nil
	}
	size, row := v.RowSize(2*width), make([]float32, 2*width)
	data := make([]byte, size*height)
	for y := range height {
		from, color := light.Row(y), chroma.Row(y)
		for x := range width {
			row[2*x], row[2*x+1] = color[x/2*n+1+x%2], from[x*n]
		}
		pack(data[y*size:], row)
	}
	_, err = w.Write(data)
	return err
}

// decodeUYVY reads a file with 8 bits for each sample and the order U Y V Y. It is the function [format.Format.Decode].
func decodeUYVY(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	r, err := newReader(s, o)
	if err != nil {
		return nil, err
	}
	r.width += r.width % 2
	if err := r.skip(); err != nil {
		return nil, err
	}
	data, err := r.rows(r.height, 2*r.width)
	if err != nil {
		return nil, err
	}
	m, err := r.image(raster.YCbCr, 8)
	if err != nil {
		return nil, err
	}
	pix := m.Pix
	for ; len(data) >= 4; data, pix = data[4:], pix[6:] {
		u, v := raster.From8(data[0]), raster.From8(data[2])
		pix[0], pix[1], pix[2] = raster.From8(data[1]), u, v
		pix[3], pix[4], pix[5] = raster.From8(data[3]), u, v
	}
	return []*raster.Image{m}, nil
}

// encodeUYVY writes one image. It is the function [format.Format.Encode].
func encodeUYVY(w io.Writer, images []*raster.Image, _ *format.EncodeOptions) error {
	m, err := colors.Convert(images[0], raster.YCbCr, colors.Options{})
	if err != nil {
		return err
	}
	pairs, n := (m.Width()+1)/2, len(m.Channels())
	data := make([]byte, 4*pairs*m.Height())
	mean := func(a, b float32) byte { return raster.To8(float32((float64(a) + float64(b)) / 2)) }
	parallel.Rows(m.Height(), func(y, end int) {
		for ; y < end; y++ {
			row, to := m.Row(y), data[4*pairs*y:]
			for x := range pairs {
				p := row[2*x*n:]
				q := p[min(n, len(p)-n):] // An odd row uses the last pixel two times.
				to[4*x], to[4*x+1], to[4*x+2], to[4*x+3] = mean(p[1], q[1]), raster.To8(p[0]), mean(p[2], q[2]), raster.To8(q[0])
			}
		}
	})
	_, err = w.Write(data)
	return err
}
