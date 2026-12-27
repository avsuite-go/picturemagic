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

// Changed: ported to Go from coders/dds.c in ImageMagick 7.1.2-39.

package dds

import (
	"encoding/binary"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/parallel"
	"github.com/avsuite-go/picturemagic/raster"
)

// errMethod is the error for data that the C program also does not read.
var errMethod = fmt.Errorf("the method for the pixels is not possible: %w", format.ErrUnsupported)

// reader reads the images of a file.
type reader struct {
	header
	extension
	*method
	o       *format.DecodeOptions
	data    []byte // The remaining part of the file.
	mipmaps bool   // The result also has the smaller copies.
	images  []*raster.Image
}

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	r := &reader{o: o, data: s.Next(s.Left()), mipmaps: format.Disabled(&o.Defines, "dds:skip-mipmaps")}
	if len(r.data) < 4 {
		return nil, corrupt("the header")
	}
	size := len(r.data)
	r.data = r.data[4:]
	if err := r.readHeader(); err != nil {
		return nil, err
	}
	var err error
	if r.method, err = r.findMethod(); err != nil {
		return nil, err
	}
	count := 1
	if r.Caps2&capsCube != 0 || r.extension.Flags&extensionCube != 0 {
		count = 0
		for side := r.Caps2 & capsSides; side != 0; side &= side - 1 {
			count++
		}
	}
	if r.Caps2&capsVolume != 0 && r.Depth > 0 {
		// The smaller copies of a volume also have fewer layers. The reader gives only the layers with the full size.
		count = int(r.Depth)
		r.Caps &^= capsMipmap
	}
	const largest = 1 << 28 // This limit prevents an overflow in calculations with the size.
	if r.Width == 0 || r.Height == 0 || max(r.Width, r.Height) > largest || count == 0 || count > size {
		return nil, corrupt("the size of the image")
	}
	for n := range count {
		complete, err := r.texture()
		if err != nil || n == 0 && !complete {
			return nil, err
		}
		if !complete {
			break // ImageMagick keeps the images before the end of the file.
		}
	}
	return r.images, nil
}

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// readHeader reads the header and its extension.
func (r *reader) readHeader() error {
	for _, part := range []any{&r.header, &r.extension} {
		if part == any(&r.extension) && (r.PixelFlags&pixelCode == 0 || r.FourCC != codeDX10) {
			break
		}
		n, err := binary.Decode(r.data, order, part)
		if err != nil {
			return corrupt("the header")
		}
		r.data = r.data[n:]
	}
	if r.Size != headerSize || r.PixelSize != pixelFormatSize || r.header.Flags&necessary != necessary {
		return corrupt("the header")
	}
	return nil
}

// texture reads one image and its smaller copies. The result is false if the file ends too early.
func (r *reader) texture() (bool, error) {
	width, height := int(r.Width), int(r.Height)
	complete, err := r.image(width, height, true)
	if err != nil || !complete || r.Caps&capsMipmap == 0 || r.Caps&capsTexture == 0 && r.Caps2&capsCube == 0 {
		return complete, err
	}
	for n, last := uint32(1), false; n < r.Mipmaps && !last; n++ {
		width, height = half(width), half(height)
		last = width == 1 && height == 1
		if !r.mipmaps {
			r.data = r.data[min(r.size(width, height), len(r.data)):]
			continue
		}
		if complete, err := r.image(width, height, false); err != nil || !complete {
			return complete, err
		}
	}
	return true, nil
}

// half returns the width or the height of the next smaller copy.
func half(v int) int { return max(v/2, 1) }

// image reads one image. The result is false if the file ends too early.
//
// Parameters:
//   - width, height: the size of the image.
//   - first: tells that the image is not a smaller copy.
func (r *reader) image(width, height int, first bool) (bool, error) {
	size := r.size(width, height)
	if size > len(r.data) && len(r.images) == 0 {
		return false, corrupt("the pixels are not complete")
	}
	data := r.data[:min(size, len(r.data))]
	r.data = r.data[len(data):]
	space, more := raster.SRGB, []raster.Channel(nil)
	if r.gray {
		space = raster.GRAY
	}
	if r.alpha || r.maybe && (transparent(data, width, height) || !first && r.images[len(r.images)-1].Has(raster.Alpha)) {
		more = []raster.Channel{raster.Alpha}
	}
	m, err := r.o.NewImage(width, height, space, more...)
	if err != nil {
		return false, err
	}
	m.Depth, m.Compression, m.LittleEndian = 8, r.compression, true
	if first {
		for i := range m.Pix {
			m.Pix[i] = raster.Max
		}
	}
	r.images = append(r.images, m)
	r.unpack(m, data)
	return len(data) == size, nil
}

// unpack changes the data to samples.
//
// Parameters:
//   - m: the image.
//   - data: the blocks. If some are missing, the last pixels do not change.
func (r *reader) unpack(m *raster.Image, data []byte) {
	columns, step := (m.Width()+r.side-1)/r.side, len(m.Channels())
	red, green, blue := m.ColorOffsets()
	alpha := m.Offset(raster.Alpha)
	parallel.Rows((m.Height()+r.side-1)/r.side, func(from, to int) {
		var pixels [16]pixel
		for i := from * columns; i < min(to*columns, len(data)/r.bytes); i++ {
			r.decode(&pixels, data[i*r.bytes:][:r.bytes])
			left, top := i%columns*r.side, i/columns*r.side
			for y := top; y < min(top+r.side, m.Height()); y++ {
				row := m.Row(y)
				for x := left; x < min(left+r.side, m.Width()); x++ {
					p, out := &pixels[(y-top)*r.side+x-left], row[x*step:][:step]
					if !r.onlyAlpha {
						out[red], out[green], out[blue] = float32(p[0]), float32(p[1]), float32(p[2])
					}
					if alpha >= 0 {
						out[alpha] = float32(p[3])
					}
				}
			}
		}
	})
}
