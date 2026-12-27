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

// Changed: ported to Go from coders/gif.c in ImageMagick 7.1.2-39.

package gif

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/format/internal/dib"
	"github.com/avsuite-go/picturemagic/format/internal/indexed"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
)

// opaque is the value of [decoder.transparent] for an image without a transparent color.
const opaque = -1

// expansion is more than the largest number of pixels that one byte of compressed data can have.
const expansion = 4096

// decoder reads a file.
type decoder struct {
	*format.Source
	o           *format.DecodeOptions
	palette     []raster.Color // The palette for all images without their own palette.
	background  int            // The number of the background color.
	transparent int            // The number of the transparent color, or [opaque].
	comment     *string
	profiles    []profile
	// The settings for the next image. ImageMagick does not reset them after an image.
	page      raster.Page
	animation raster.Animation
	gamma     float64
}

// profile is an application block that the image gets as a profile.
type profile struct {
	name string
	data []byte
}

// decode reads all images of a file. It is the function [format.Format.Decode].
func decode(s *format.Source, o *format.DecodeOptions) ([]*raster.Image, error) {
	d := decoder{Source: s, o: o, transparent: opaque, gamma: 1 / 2.2, animation: raster.Animation{Ticks: 100, Iterations: 1}}
	if mark := strings.ToUpper(string(d.Next(6))); !strings.HasPrefix(mark, "GIF87") && !strings.HasPrefix(mark, "GIF89") {
		return nil, invalid("start of the file")
	}
	d.page.Width, d.page.Height = int(d.Little16()), int(d.Little16())
	head := d.Next(3)
	if head == nil {
		return nil, invalid("header")
	}
	d.background = int(head[1])
	if err := d.commonPalette(head[0]); err != nil {
		return nil, err
	}
	var images []*raster.Image
	for {
		kind, more := d.Byte()
		if !more || kind == blockEnd {
			break
		}
		switch kind {
		case blockExtension:
			if err := d.extension(); err != nil {
				return nil, err
			}
		case blockImage:
			m, err := d.image()
			if err != nil {
				return nil, err
			}
			images = append(images, m)
		}
	}
	if len(images) == 0 {
		return nil, invalid("there is no image")
	}
	return images, nil
}

// commonPalette reads the palette for all images. The file can have no palette, and then all colors are black.
//
// Parameters:
//   - flags: the byte with the size of the palette.
func (d *decoder) commonPalette(flags byte) error {
	if flags&0x80 != 0 {
		var err error
		d.palette, err = d.colors(flags)
		return err
	}
	d.palette = slices.Repeat([]raster.Color{{Alpha: raster.Max}}, 2<<(flags&7))
	return nil
}

// colors reads the colors of a palette.
//
// Parameters:
//   - flags: the byte with the size of the palette.
func (d *decoder) colors(flags byte) ([]raster.Color, error) {
	data := d.Next(3 * 2 << (flags & 7))
	if data == nil {
		return nil, invalid("palette")
	}
	palette := dib.Palette(data, 3)
	for i, c := range palette {
		palette[i].Red, palette[i].Blue = c.Blue, c.Red // A GIF file has the component red first.
	}
	return palette, nil
}

// blocks reads data blocks until there is an empty block. All blocks use the same memory: a short block does not change the bytes
// after it, as in ImageMagick.
//
// Parameters:
//   - buffer: receives the bytes of each block.
//   - use: the function for a block. It can be nil.
func (d *decoder) blocks(buffer *[256]byte, use func(size int)) {
	for {
		size, _ := d.Byte()
		block := d.Next(int(size))
		if len(block) == 0 {
			return
		}
		copy(buffer[:], block)
		if use != nil {
			use(len(block))
		}
	}
}

// extension reads an extension block.
func (d *decoder) extension() error {
	kind, more := d.Byte()
	if !more {
		return invalid("extension")
	}
	var buffer [256]byte
	switch kind {
	case extensionControl:
		d.blocks(&buffer, nil)
		d.animation.Dispose = raster.Dispose(buffer[0] >> 2 & 7)
		d.animation.Delay = int(binary.LittleEndian.Uint16(buffer[1:]))
		if buffer[0]&1 != 0 {
			d.transparent = int(buffer[3])
		}
	case extensionComment:
		var text []byte
		d.blocks(&buffer, func(size int) { text = append(text, buffer[:size]...) })
		text, _, _ = bytes.Cut(text, []byte{0})
		comment := string(text)
		d.comment = &comment
	case extensionApplication:
		size, _ := d.Byte()
		block := d.Next(int(size))
		if len(block) == 0 {
			return nil
		}
		copy(buffer[:], block)
		d.application(&buffer)
	default:
		d.blocks(&buffer, nil)
	}
	return nil
}

// application reads the data of an application block.
//
// Parameters:
//   - buffer: the first block, which has the name of the application.
func (d *decoder) application(buffer *[256]byte) {
	name := string(buffer[:nameSize])
	if strings.EqualFold(name, applicationLoop) {
		d.blocks(buffer, func(int) {
			d.animation.Iterations = int(binary.LittleEndian.Uint16(buffer[1:]))
			if d.animation.Iterations != 0 {
				d.animation.Iterations++ // The file has the number of repetitions.
			}
		})
		return
	}
	var data []byte
	d.blocks(buffer, func(size int) { data = append(data, buffer[:size]...) })
	if len(data) == 0 {
		return
	}
	if strings.EqualFold(name, applicationGamma) {
		const prefix = len("gamma=")
		d.gamma, _ = number.Parse(string(data[min(prefix, len(data)):]))
		return
	}
	for key, value := range profiles {
		if strings.EqualFold(name, value) {
			d.profiles = append(d.profiles, profile{key, data})
			return
		}
	}
	name, _, _ = strings.Cut(name, "\x00")
	d.profiles = append(d.profiles, profile{otherProfile + strings.ToLower(name), data})
}

// image reads one image after its first byte.
func (d *decoder) image() (*raster.Image, error) {
	d.page.X, d.page.Y = int(d.Little16()), int(d.Little16())
	width, height := int(d.Little16()), int(d.Little16())
	flags, more := d.Byte()
	if !more || width == 0 || height == 0 {
		return nil, invalid("size of the image")
	}
	palette, background := slices.Clone(d.palette), true
	if flags&0x80 != 0 {
		var err error
		if palette, err = d.colors(flags); err != nil {
			return nil, err
		}
		background = false // ImageMagick uses the background color only with the common palette.
	}
	var channels []raster.Channel
	if d.transparent > len(palette) {
		d.transparent = opaque
	}
	if d.transparent != opaque {
		if d.transparent == len(palette) {
			palette = append(palette, raster.Color{})
		}
		palette[d.transparent].Alpha = 0
		channels = append(channels, raster.Alpha)
	}
	size, _ := d.Byte()
	if size > maxBits || width*height/expansion > d.Left() {
		return nil, invalid("compressed data")
	}
	space := raster.SRGB
	if d.gamma == 1 {
		if space = raster.RGB; !slices.ContainsFunc(palette, func(c raster.Color) bool { return !c.IsGray() }) {
			space = raster.GRAY
		}
	}
	m, err := d.o.NewImage(width, height, space, append(channels, raster.Index)...)
	if err != nil {
		return nil, err
	}
	m.Palette = palette
	if d.describe(m, flags&0x40 != 0); background {
		m.Background = palette[min(d.background, len(palette)-1)]
		if d.transparent != opaque {
			color := palette[d.transparent]
			m.Transparent = &color
		}
	}
	numbers := make([]byte, width*height)
	if !newExpander(d.Source, int(size)).expand(numbers, len(palette)) {
		return nil, invalid("compressed data")
	}
	painter := indexed.NewPainter(m, palette)
	for y := range order(height, m.Interlace == raster.InterlaceGIF) {
		indexed.Paint(painter, m.Row(y), numbers[:width])
		numbers = numbers[width:]
	}
	d.transparent = opaque
	return m, nil
}

// describe sets the metadata of an image.
//
// Parameters:
//   - m: the image.
//   - interlace: tells if the file is interlaced.
func (d *decoder) describe(m *raster.Image, interlace bool) {
	m.Depth, m.Page, m.Animation = 8, d.page, d.animation
	m.Compression, m.Interlace = raster.CompressionLZW, raster.InterlaceNone
	if interlace {
		m.Interlace = raster.InterlaceGIF
	}
	switch m.Space {
	case raster.GRAY: // ImageMagick sets the usual gamma again.
		m.Type, m.Intent = raster.Grayscale, raster.IntentUnknown
	case raster.RGB:
		m.Gamma, m.Intent = d.gamma, raster.IntentUnknown
	default:
		m.Gamma = d.gamma
	}
	if d.comment != nil {
		m.Properties.Set("comment", *d.comment)
		d.comment = nil
	}
	for _, p := range d.profiles {
		m.Profiles.Set(p.name, p.data)
	}
	d.profiles = nil
}
