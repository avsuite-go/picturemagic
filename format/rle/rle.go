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

// Changed: ported to Go from coders/rle.c in ImageMagick 7.1.2-39.

// Package rle reads the images of the Utah Raster Toolkit.
//
// This reader accepts all correct files. ImageMagick 7.1.2-39 gives an error for almost all images with an alpha channel, and for almost
// all images with one plane and a palette of colors.
package rle

import (
	"bytes"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/raster"
)

func init() {
	format.Register(&format.Format{
		Name: "RLE", Description: "Utah Run length encoded image", Single: true, Decode: decode,
		Detect: func(start []byte) bool { return bytes.HasPrefix(start, signature) },
	})
}

var signature = []byte{0x52, 0xcc}

// These bits are the flags of an image.
const (
	flagClear        = 1 // The pixels that are not in the file have the background color.
	flagNoBackground = 2
	flagAlpha        = 4
	flagComment      = 8
)

// These numbers are the operations. A bit tells that the operand has 16 bits.
const (
	skipLines  = 1
	setPlane   = 2
	skipPixels = 3
	byteData   = 5
	runData    = 6
	endOfImage = 7
	long       = 0x40
	operations = 0x3f // The mask for the operation.
)

const (
	longestSide  = 32767
	longestMap   = 21  // The largest logarithm of the number of colors in a palette.
	mostPlanes   = 4   // Without the alpha channel.
	expansion    = 255 // The highest number of bytes of an image for one byte of the file.
	alphaInOrder = 255 // The number of the alpha plane in the operations.
)

// corrupt returns the error for a file with incorrect data.
func corrupt(text string) error { return fmt.Errorf("%s: %w", text, format.ErrCorrupt) }

// reader has the information of one image.
type reader struct {
	*format.Source
	x, y, width, height int
	flags               byte
	planes              int      // The number of bytes of a pixel, with the alpha channel.
	background          []byte   // The background color, or nil.
	palettes            [][]byte // One palette for each plane, or one palette for all planes.
	comment             string
	pixels              []byte // From the top to the bottom.
}

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if !bytes.Equal(s.Next(len(signature)), signature) {
		return nil, corrupt("the signature")
	}
	var images []*raster.Image
	for {
		r := &reader{Source: s}
		if err := r.header(); err != nil {
			return nil, err
		}
		m, err := r.image(o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
		s.Next(1)
		if s.Left() < len(signature) || !bytes.Equal(s.Next(len(signature)), signature) {
			return images, nil
		}
	}
}

// header reads all information before the pixels.
func (r *reader) header() error {
	r.x, r.y = int(r.Little16()), int(r.Little16())
	r.width, r.height = int(r.Little16()), int(r.Little16())
	numbers := r.Next(5)
	if numbers == nil {
		return corrupt("the end of the file is missing")
	}
	r.flags, r.planes = numbers[0], int(numbers[1])
	bits, palettes, logarithm := numbers[2], int(numbers[3]), numbers[4]
	alpha := r.flags&flagAlpha != 0
	switch {
	case logarithm > longestMap || bits != 8:
		return corrupt("the header")
	case r.planes == 0 || r.planes == 2 || r.planes > mostPlanes || alpha && r.planes < 3:
		return corrupt("the number of planes")
	case r.width == 0 || r.width > longestSide || r.height == 0 || r.height > longestSide:
		return corrupt("the size of the image")
	}
	if r.flags&flagNoBackground != 0 {
		r.Next(1)
	} else {
		r.background = r.Next(r.planes)
	}
	r.Next((r.planes + 1) % 2) // The next part starts at an even position.
	if alpha {
		r.planes++
	}
	colors := 1 << logarithm
	if r.width*r.height*r.planes/r.Size() >= expansion || palettes*colors > r.Size() {
		return corrupt("the end of the file is missing")
	}
	r.palettes = make([][]byte, palettes)
	for i := range r.palettes {
		r.palettes[i] = make([]byte, colors)
		for j := range r.palettes[i] {
			r.palettes[i][j] = raster.To8(raster.From16(r.Little16()))
		}
	}
	if r.flags&flagComment != 0 {
		if n := int(r.Little16()); n > 0 {
			text, _, _ := bytes.Cut(r.Next(n-1), []byte{0})
			r.comment = string(text)
			r.Next(1 - n%2)
		}
	}
	if r.Short() {
		return corrupt("the end of the file is missing")
	}
	return nil
}

// image reads the pixels.
//
// Parameters:
//   - o: the options.
func (r *reader) image(o *format.DecodeOptions) (*raster.Image, error) {
	var more []raster.Channel
	switch {
	case r.planes == 1:
		more = append(more, raster.Index)
	case r.flags&flagAlpha != 0:
		more = append(more, raster.Alpha)
	}
	m, err := o.NewImage(r.width, r.height, raster.SRGB, more...)
	if err != nil {
		return nil, err
	}
	r.pixels = make([]byte, r.width*r.height*max(r.planes+r.planes%2, 4))
	if r.background != nil && r.flags&flagClear != 0 {
		color := make([]byte, r.planes) // The alpha channel is transparent.
		copy(color, r.background)
		for i := range r.width * r.height {
			copy(r.pixels[i*r.planes:], color)
		}
	}
	if err := r.runs(); err != nil {
		return nil, err
	}
	if r.planes == 1 {
		r.paint(m)
	} else {
		r.translate()
		for i := range m.Pix { // As in ImageMagick, a fourth plane without the flag for alpha is not skipped.
			m.Pix[i] = raster.From8(r.pixels[i])
		}
	}
	m.Depth = 16 // The value of ImageMagick.
	m.Page.X, m.Page.Y = r.x, r.y
	if r.comment != "" {
		m.SetProperty("comment", r.comment)
	}
	return m, nil
}

// operand reads the operand of an operation. The value -1 is not permitted, because ImageMagick uses it for the end of the file.
//
// Parameters:
//   - operation: tells the size of the operand.
func (r *reader) operand(operation byte) (int, error) {
	b, _ := r.Byte()
	v := int(b)
	if operation&long != 0 {
		v = int(int16(r.Little16()))
	}
	if v == -1 || r.Short() {
		return 0, corrupt("the end of the pixels")
	}
	return v, nil
}

// runs reads the compressed pixels.
func (r *reader) runs() error {
	x, y, plane := 0, 0, 0
	for {
		operation, found := r.Byte()
		if !found {
			return corrupt("the end of the pixels")
		}
		switch operation & operations {
		case endOfImage:
			return nil
		case skipLines:
			n, err := r.operand(operation)
			if err != nil {
				return err
			}
			x, y = 0, y+n
		case setPlane:
			n, err := r.operand(0)
			if err != nil {
				return err
			}
			if x, plane = 0, n; plane == alphaInOrder {
				plane = r.planes - 1
			}
		case skipPixels:
			n, err := r.operand(operation)
			if err != nil {
				return err
			}
			x += n
		case byteData, runData:
			n, err := r.operand(operation)
			if err != nil {
				return err
			}
			n++
			var data []byte
			if operation&operations == byteData {
				data = r.Next(max(n, 0))
				r.Next(n & 1)
			} else if data = r.Next(2); data != nil {
				data = data[:1]
			}
			if r.Short() {
				return corrupt("the end of the pixels")
			}
			offset := ((r.height-y-1)*r.width+x)*r.planes + plane
			if offset < 0 || offset+n*r.planes < 0 || offset+(n-1)*r.planes >= len(r.pixels) {
				return corrupt("the position of the pixels")
			}
			if y < r.height {
				r.write(offset, min(n, r.width-x), data)
			}
			x += n
		}
	}
}

// write writes the samples of one plane.
//
// Parameters:
//   - offset: the position of the first sample.
//   - count: the number of samples. It can be negative.
//   - data: the samples, or one value for all samples.
func (r *reader) write(offset, count int, data []byte) {
	for i := range max(count, 0) {
		r.pixels[offset+i*r.planes] = data[min(i, len(data)-1)]
	}
}

// translate changes the samples of an image with more than one plane with the palettes.
func (r *reader) translate() {
	switch n := len(r.palettes); {
	case n == 1: // ImageMagick changes only this number of samples, and not all planes.
		for i, b := range r.pixels[:r.width*r.height] {
			r.pixels[i] = r.palettes[0][int(b)&(len(r.palettes[0])-1)]
		}
	case n >= 3:
		for i, b := range r.pixels[:r.width*r.height*r.planes] {
			if plane := i % r.planes; plane < n {
				r.pixels[i] = r.palettes[plane][int(b)&(len(r.palettes[plane])-1)]
			}
		}
	}
}

// paint writes the pixels of an image with one plane.
//
// Parameters:
//   - m: the image.
func (r *reader) paint(m *raster.Image) {
	colors := 256
	component := func(_, i int) byte { return byte(i) }
	if len(r.palettes) > 0 {
		colors = len(r.palettes[0])
	}
	switch {
	case len(r.palettes) == 1:
		r.translate() // The palette changes the gray level.
	case len(r.palettes) > 1:
		component = func(plane, i int) byte {
			if plane >= len(r.palettes) {
				return 0
			}
			return r.palettes[plane][i]
		}
	}
	m.Palette = make([]raster.Color, colors)
	for i := range m.Palette {
		m.Palette[i] = raster.Color{
			Red: raster.From8(component(0, i)), Green: raster.From8(component(1, i)), Blue: raster.From8(component(2, i)), Alpha: raster.Max,
		}
	}
	painter := indexed.NewPainter(m, m.Palette)
	for y := range r.height {
		indexed.Paint(painter, m.Row(y), r.pixels[y*r.width:][:r.width])
	}
}
