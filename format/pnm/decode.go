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

// Changed: ported to Go from coders/pnm.c in ImageMagick 7.1.2-39.

package pnm

import (
	"fmt"
	"math"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/raster"
)

// errShort is the error for a file that ends before the last pixel.
var errShort = fmt.Errorf("some pixels are missing: %w", format.ErrCorrupt)

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	var images []*raster.Image
	p := &parser{Source: s}
	if p.next() != 'P' {
		return nil, invalid("start of the file")
	}
	for {
		m, text, err := p.image(o)
		if err != nil {
			return nil, err
		}
		images = append(images, m)
		if !p.more(text) {
			return images, nil
		}
	}
}

// more tells if there is a further image, and reads its first letter.
//
// Parameters:
//   - text: tells if the last image was a text variant. Then the function ignores the remaining part of the line.
func (p *parser) more(text bool) bool {
	for text {
		switch p.next() {
		case 'P':
			return true
		case '\n', -1:
			text = false
		}
	}
	return p.next() == 'P'
}

// image reads one image after the letter P. The second result tells if it is a text variant.
func (p *parser) image(o *format.DecodeOptions) (*raster.Image, bool, error) {
	p.comment.Reset()
	h, err := p.header()
	if err != nil {
		return nil, false, err
	}
	var more []raster.Channel
	if h.alpha {
		more = []raster.Channel{raster.Alpha}
	}
	m, err := o.NewImage(h.width, h.height, h.space, more...)
	if err != nil {
		return nil, false, err
	}
	m.Depth = h.depth()
	text := false
	switch h.variant {
	case '1':
		text, err = true, p.text(m, p.white)
	case '2', '3':
		text, err = true, p.text(m, func() float32 { return raster.FromRange(uint64(p.integer()), h.limit) })
	case '4':
		err = p.packedBits(m)
	case 'f', 'F':
		m.Depth = 32
		err = p.floats(m, h.scale)
	case 'h', 'H':
		m.Depth = 16
		err = p.floats(m, h.scale)
	default:
		err = p.rows(m, raster.Layout{Depth: m.Depth, Limit: h.limit}, false)
	}
	if err != nil {
		return nil, false, err
	}
	m.Type = h.imageType(m)
	if p.comment.Len() > 0 {
		m.Properties.Set(commentProperty, p.comment.String())
	}
	return m, text, nil
}

// imageType returns the type for [raster.Image.Type].
//
// Parameters:
//   - m: the image. For the usual color variants, the function examines the pixels.
func (h *header) imageType(m *raster.Image) raster.Type {
	switch {
	case h.variant == '3' || h.variant == '6':
		return m.GrayType()
	case h.space == raster.SRGB:
		return raster.TrueColor
	case h.space != raster.GRAY:
		return raster.TypeUnknown
	case m.Depth == 1:
		return raster.Bilevel
	default:
		return raster.Grayscale
	}
}

// white reads one digit of a black and white image and returns its sample.
func (p *parser) white() float32 {
	if p.bit() == 0 {
		return raster.Max
	}
	return 0
}

// text reads the pixels of a text variant.
//
// Parameters:
//   - m: the image that receives the samples.
//   - sample: the function that reads one sample.
func (p *parser) text(m *raster.Image, sample func() float32) error {
	// ImageMagick accepts a file that ends in the last pixel.
	last := len(m.Pix) - len(m.Channels())
	for i := range m.Pix {
		m.Pix[i] = sample()
		if i < last && p.Short() {
			return errShort
		}
	}
	return nil
}

// packedBits reads the pixels of the variant 4. A bit with the value 0 is white. Each row starts with a new byte.
//
// Parameters:
//   - m: the image that receives the samples.
func (p *parser) packedBits(m *raster.Image) error {
	for y := range m.Height() {
		src := p.Next((m.Width() + 7) / 8)
		if src == nil {
			return errShort
		}
		for x := range m.Row(y) {
			if src[x/8]>>(7-x%8)&1 == 0 {
				m.Row(y)[x] = raster.Max
			}
		}
	}
	return nil
}

// floats reads the pixels of the floating-point variants. The first row in the file is at the bottom of the image.
//
// Parameters:
//   - m: the image that receives the samples. Its depth selects the size of the numbers.
//   - scale: the factor from the header. ImageMagick uses only its sign if the numbers have 16 bits.
func (p *parser) floats(m *raster.Image, scale float64) error {
	m.LittleEndian = scale < 0
	layout := raster.Layout{Depth: m.Depth, Float: true, Scale: math.Abs(scale), LittleEndian: m.LittleEndian}
	return p.rows(m, layout, true)
}

// rows reads pixels that use full bytes.
//
// Parameters:
//   - m: the image that receives the samples. The channels have the same order as in the file.
//   - layout: the layout of the samples.
//   - upward: tells that the first row in the file is at the bottom of the image.
func (p *parser) rows(m *raster.Image, layout raster.Layout, upward bool) error {
	unpack := layout.Unpacker()
	size := layout.Size() * m.Width() * len(m.Channels())
	for y := range m.Height() {
		src := p.Next(size)
		if src == nil {
			return errShort
		}
		if upward {
			y = m.Height() - 1 - y
		}
		unpack(m.Row(y), src)
	}
	return nil
}
