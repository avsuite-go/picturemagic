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

package png

import (
	"encoding/binary"
	"fmt"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/layers"
	"github.com/avsuite-go/picturemagic/raster"
)

// ImageMagick reads and writes APNG with the program FFmpeg. The port has its own code, from the PNG specification, third edition.

// controlSize is the number of bytes in the chunk fcTL.
const controlSize = 26

// frame is an image of an APNG file.
type frame struct {
	width, height int
	page          raster.Page // The position. Its size is that of the file.
	animation     raster.Animation
	blend         bool     // The image is on top of the images before it, and does not replace their pixels.
	pixels        [][]byte // The contents of the chunks fdAT without the number, or of the chunks IDAT.
}

// frames has the images of an APNG file.
type frames struct {
	list    []frame
	control []byte // The contents of the chunk acTL, or nil.
	next    uint32 // The next number of a chunk.
}

// add reads the chunks acTL, fcTL and fdAT.
//
// Parameters:
//   - d: the decoder, which has the header of the file.
//   - c: the chunk.
func (f *frames) add(d *decoder, c chunk) error {
	wrong := func(reason string) error { return fmt.Errorf("the chunk %s %s: %w", c.name, reason, format.ErrCorrupt) }
	if c.damaged {
		return wrong("has a wrong checksum")
	}
	if c.name == "acTL" {
		if len(c.data) != 8 {
			return wrong("has a wrong size")
		}
		f.control = c.data
		return nil
	}
	if len(c.data) < 4 || c.name == "fcTL" && len(c.data) != controlSize {
		return wrong("has a wrong size")
	}
	if binary.BigEndian.Uint32(c.data) != f.next {
		return wrong("is not in the correct order")
	}
	f.next++
	if c.name == "fcTL" {
		return f.start(d, c.data[4:])
	}
	if len(f.list) == 0 || d.pixels == nil {
		return wrong("is not after a chunk fcTL and the pixels of the first image")
	}
	last := &f.list[len(f.list)-1]
	last.pixels = append(last.pixels, c.data[4:])
	return nil
}

// start adds a frame.
//
// Parameters:
//   - d: the decoder, which has the header of the file.
//   - data: the contents of the chunk fcTL without the number.
func (f *frames) start(d *decoder, data []byte) error {
	number := func(i int) int { return int(binary.BigEndian.Uint32(data[4*i:])) }
	width, height, x, y := number(0), number(1), number(2), number(3)
	dispose, blend := data[20], data[21]
	if width == 0 || height == 0 || x+width > d.width || y+height > d.height || dispose > 2 || blend > 1 {
		return fmt.Errorf("a frame has values that are not possible: %w", format.ErrCorrupt)
	}
	if d.pixels == nil && (len(f.list) > 0 || width != d.width || height != d.height) {
		return fmt.Errorf("the first frame is not the first image: %w", format.ErrCorrupt)
	}
	n := frame{width: width, height: height, page: raster.Page{Width: d.width, Height: d.height, X: x, Y: y}, blend: blend == 1}
	n.animation.Dispose = [...]raster.Dispose{raster.DisposeNone, raster.DisposeBackground, raster.DisposePrevious}[dispose]
	if len(f.list) == 0 && n.animation.Dispose == raster.DisposePrevious { // There is no previous image.
		n.animation.Dispose = raster.DisposeBackground
	}
	setDelay(&n.animation, int(binary.BigEndian.Uint16(data[16:])), int(binary.BigEndian.Uint16(data[18:])))
	f.list = append(f.list, n)
	return nil
}

// setDelay sets the delay from a fraction of a second. The usual tick is 1/100 second.
//
// Parameters:
//   - a: the result.
//   - delay, ticks: the two parts of the fraction. The value 0 for the ticks is the same as 100.
func setDelay(a *raster.Animation, delay, ticks int) {
	const usual = 100
	if a.Delay, a.Ticks = delay, ticks; ticks == 0 {
		a.Ticks = usual
	} else if delay*usual%ticks == 0 {
		a.Delay, a.Ticks = delay*usual/ticks, usual
	}
}

// decodeFrames reads an APNG file. It is the function [format.Format.Decode]. A file without an animation gives one image.
//
// The results are complete images and not only the areas that change, because raster.Animation cannot tell that an area replaces
// transparent pixels. Also ImageMagick gives complete images.
func decodeFrames(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	if s.Size() < smallest || string(s.Next(len(signature))) != signature {
		return nil, fmt.Errorf("there is no signature, or the file is too short: %w", format.ErrCorrupt)
	}
	d := newDecoder(o)
	d.frames = &frames{}
	first, err := d.decode(s)
	if err != nil {
		return nil, err
	}
	f := d.frames
	if f.control == nil || len(f.list) == 0 {
		return []*raster.Image{first}, nil
	}
	iterations := int(binary.BigEndian.Uint32(f.control[4:]))
	transparent := d.hasAlpha() || f.list[0].width != d.width || f.list[0].height != d.height
	for i := range f.list {
		transparent = transparent || f.list[i].animation.Dispose == raster.DisposeBackground
	}
	// The complete images need more memory than the areas in the file.
	if err := o.Reserve(len(f.list), d.width, d.height, len(first.Channels())+1); err != nil {
		return nil, err
	}
	images := make([]*raster.Image, len(f.list))
	for i := range f.list {
		n := &f.list[i]
		m := first
		if n.pixels != nil {
			if m, err = d.frame(n, first); err != nil {
				return nil, fmt.Errorf("the frame %d: %w", i, err)
			}
		} else if i > 0 || !d.included {
			return nil, fmt.Errorf("the frame %d has no pixels: %w", i, format.ErrCorrupt)
		}
		if m, err = m.Direct(transparent, false); err != nil {
			return nil, err
		}
		m.Page, m.Animation = n.page, n.animation
		m.Animation.Iterations = iterations
		if n.blend {
			m.Properties.Set(blendProperty, "AtopBackgroundAlphaBlend")
		} else {
			m.Properties.Set(blendProperty, "AtopPreviousAlphaBlend")
		}
		images[i] = m
	}
	if images, err = layers.Coalesce(images); err != nil {
		return nil, err
	}
	for _, m := range images {
		m.Properties.Delete(blendProperty)
		if m.Animation.Dispose = raster.DisposeNone; transparent { // The next image must not mix with this image.
			m.Animation.Dispose = raster.DisposeBackground
		}
	}
	return images, nil
}

// blendProperty tells [layers.Coalesce] if an image replaces the pixels.
const blendProperty = "webp:mux-blend"

// frame reads the pixels of a frame.
//
// Parameters:
//   - n: the frame.
//   - first: the image from the chunks IDAT. The result has its metadata.
func (d *decoder) frame(n *frame, first *raster.Image) (*raster.Image, error) {
	part := *d // The frame has the header and the palette of the file, but a different size.
	part.width, part.height = n.width, n.height
	r, err := newRowReader(&part.header, n.pixels)
	if err != nil {
		return nil, err
	}
	if err := d.o.Reserve(1, n.width, n.height, len(first.Channels())); err != nil {
		return nil, err
	}
	m, err := first.NewLike(n.width, n.height)
	if err != nil {
		return nil, err
	}
	return m, part.read(m, r)
}
